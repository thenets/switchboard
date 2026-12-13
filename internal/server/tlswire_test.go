package server

import (
	"bufio"
	"bytes"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"switchboard/internal/tlsx"
)

// tap is a listener that keeps a copy of every byte that crosses it, both
// ways: what a packet capture on the network would see.
type tap struct {
	net.Listener
	mu  sync.Mutex
	buf bytes.Buffer
}

func (t *tap) Accept() (net.Conn, error) {
	c, err := t.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &tapConn{Conn: c, t: t}, nil
}

func (t *tap) bytes() []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]byte(nil), t.buf.Bytes()...)
}

type tapConn struct {
	net.Conn
	t *tap
}

func (c *tapConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.t.mu.Lock()
	c.t.buf.Write(p[:n])
	c.t.mu.Unlock()
	return n, err
}

func (c *tapConn) Write(p []byte) (int, error) {
	c.t.mu.Lock()
	c.t.buf.Write(p)
	c.t.mu.Unlock()
	return c.Conn.Write(p)
}

// tlsListener starts a ListenerSet the way serve does (its default Serve,
// TLS with the server's own key) on a loopback port, behind a tap.
func tlsListener(t *testing.T, h http.Handler) (addr, pin string, tp *tap) {
	t.Helper()
	cert, pin, err := tlsx.LoadOrCreate(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	l := &ListenerSet{
		Port: "0", Fixed: []string{"127.0.0.1:0"},
		NewServer: func(a string) *http.Server {
			return NewHTTPServer(a, h, tlsx.ServerConfig(cert), DefaultTimeouts())
		},
		Interfaces: func() []Iface { return nil },
		Listen: func(_, _ string) (net.Listener, error) {
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				return nil, err
			}
			tp = &tap{Listener: ln}
			addr = ln.Addr().String()
			return tp, nil
		},
		Every: time.Hour,
	}
	if err := l.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, hs := range l.Close() {
			_ = hs.Close()
		}
	})
	return addr, pin, tp
}

// What crosses the network is TLS only (TN-494, "a packet capture shows
// no readable traffic"): the request line, the token, the body and the
// answer are nowhere in the bytes on the wire.
func TestWireCarriesNoPlainText(t *testing.T) {
	const token = "sbt_WireTokenMustNotShow0123"
	const said = "please merge the vita branch"
	const answer = "secret-answer-from-the-server"
	var got atomic.Value
	addr, pin, tp := tlsListener(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got.Store(r.Header.Get("Authorization") + "|" + string(b))
		io.WriteString(w, answer)
	}))
	hc := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: tlsx.ClientConfig(pin)}}
	req, _ := http.NewRequest("POST", "https://"+addr+"/sessions/main/send", strings.NewReader(`{"text":"`+said+`"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != answer || !strings.Contains(got.Load().(string), token) {
		t.Fatalf("the request did not go through: %q, %v", body, got.Load())
	}
	wire := tp.bytes()
	if len(wire) < 500 {
		t.Fatalf("only %d bytes captured", len(wire))
	}
	for _, plain := range []string{token, "Bearer", "Authorization", "/sessions/main/send", said, answer, "HTTP/1.1", "POST "} {
		if bytes.Contains(wire, []byte(plain)) {
			t.Errorf("%q crossed the wire in plain text", plain)
		}
	}
	if wire[0] != 0x16 { // a TLS handshake record
		t.Errorf("the first byte on the wire is %#x, not a TLS handshake", wire[0])
	}
}

// A plain-HTTP request to the server's port is not served: the handler
// never runs, and nothing but a refusal comes back.
func TestPlainHTTPIsRefused(t *testing.T) {
	var ran atomic.Bool
	addr, _, _ := tlsListener(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ran.Store(true)
		io.WriteString(w, "served")
	}))
	c, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	io.WriteString(c, "GET /sessions HTTP/1.1\r\nHost: x\r\nAuthorization: Bearer sbt_x\r\n\r\n")
	resp, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err == nil {
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode < 400 || strings.Contains(string(b), "served") {
			t.Fatalf("plain HTTP got %d %q", resp.StatusCode, b)
		}
	}
	if ran.Load() {
		t.Fatal("a plain-HTTP request reached the handler")
	}
}

// A client that pinned another key does not connect: no request is
// sent, so no token leaves it.
func TestWrongKeyIsRefusedBeforeAnyRequest(t *testing.T) {
	var ran atomic.Bool
	addr, _, _ := tlsListener(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { ran.Store(true) }))
	_, otherPin, err := tlsx.LoadOrCreate(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	hc := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: tlsx.ClientConfig(otherPin)}}
	if _, err := hc.Get("https://" + addr + "/health"); err == nil || !strings.Contains(err.Error(), "does not match the pinned key") {
		t.Fatalf("a wrong key connected: %v", err)
	}
	// And the default trust (no pin, a CA check) refuses the self-signed key too.
	if _, err := (&http.Client{Timeout: 5 * time.Second}).Get("https://" + addr + "/health"); err == nil {
		t.Fatal("a client with no pin trusted the server")
	}
	if ran.Load() {
		t.Fatal("a request reached the handler")
	}
}
