package server

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"switchboard/internal/client"
	"switchboard/internal/tlsx"
)

// Run both sides of a pinned HTTPS upgrade over net.Pipe.
type eventPipe struct {
	incoming chan net.Conn
	done     chan struct{}
}

func (p *eventPipe) Accept() (net.Conn, error) {
	select {
	case c := <-p.incoming:
		return c, nil
	case <-p.done:
		return nil, net.ErrClosed
	}
}
func (p *eventPipe) Close() error   { close(p.done); return nil }
func (p *eventPipe) Addr() net.Addr { return &net.TCPAddr{} }

func TestWebSocketEventsResumeAfterRotationDisconnect(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now(), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	pin, err := tlsx.Pin(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	s := newTestServer(t, t.TempDir(), newFakeHost())
	emit := func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.emit(Event{Type: "example", Session: "one"})
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	pipe := &eventPipe{incoming: make(chan net.Conn), done: make(chan struct{})}
	h := s.Handler()
	queries := make(chan string, 3)
	hs := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || r.Header.Get("Upgrade") != "websocket" || r.Header.Get("Authorization") != "Bearer synthetic" || r.URL.Query().Get("session") != "one" {
			t.Error("missing authenticated WebSocket upgrade or session filter")
			http.Error(w, "bad handshake", 400)
			return
		}
		queries <- r.URL.Query().Get("after")
		h.ServeHTTP(w, r)
	})}
	var conns Conns
	conns.Track(hs)
	hs.TLSConfig = tlsx.ServerConfig(tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key})
	go hs.ServeTLS(pipe, "", "")
	defer hs.Close()
	c, err := client.New(client.Credentials{URL: "https://example.invalid", Pin: pin, Token: "synthetic"})
	if err != nil {
		t.Fatal(err)
	}
	c.HTTP.Transport.(*http.Transport).DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
		a, b := net.Pipe()
		select {
		case pipe.incoming <- a:
			return b, nil
		case <-ctx.Done():
			a.Close()
			b.Close()
			return nil, ctx.Err()
		}
	}
	go func() {
		select {
		case <-ctx.Done():
			return
		case <-queries:
		}
		// Once the server has subscribed the first event is live.
		for ctx.Err() == nil {
			s.mu.Lock()
			ready := len(s.subs) > 0
			s.mu.Unlock()
			if ready {
				emit()
				return
			}
			time.Sleep(time.Millisecond)
		}
	}()
	var seen []int64
	err = c.Events(ctx, "one", func(data []byte) {
		var e Event
		if err := json.Unmarshal(data, &e); err != nil {
			t.Error(err)
		}
		seen = append(seen, e.Seq)
		if len(seen) == 1 {
			if conns.Len() != 1 {
				t.Error("upgrade escaped rotation tracking")
			}
			// Let Events read the TLS close notification while CloseAll writes it.
			go func() { conns.CloseAll(); emit() }()
		} else {
			cancel()
		}
	})
	if err != nil || len(seen) != 2 || seen[1] != seen[0]+1 {
		t.Fatalf("received %v, err %v", seen, err)
	}
	if got := <-queries; got != strconv.FormatInt(seen[0], 10) {
		t.Fatalf("resume cursor %q", got)
	}
}

// A paired phone running the previous build makes an ordinary GET.
func TestLegacyEventStreamStillReplaysSSE(t *testing.T) {
	s := newTestServer(t, t.TempDir(), newFakeHost())
	s.mu.Lock()
	s.emit(Event{Type: "legacy"})
	s.mu.Unlock()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/events?after=0", nil)
	out := httptest.NewRecorder()
	s.Handler().ServeHTTP(out, req)
	if out.Header().Get("Content-Type") != "text/event-stream" || !strings.HasPrefix(out.Body.String(), ": connected\n\ndata: {") || !strings.Contains(out.Body.String(), `"type":"legacy"`) {
		t.Errorf("legacy response: %q", out.Body)
	}
}
