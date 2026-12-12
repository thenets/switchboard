package server

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestBodyLimits(t *testing.T) {
	s := newTestServer(t, t.TempDir(), newFakeHost())
	api := s.Handler()
	post := func(path string, body []byte, chunked bool) (int, string) {
		var r *http.Request
		if chunked { // no Content-Length: the cap must hold while reading
			r = httptest.NewRequest("POST", path, io.MultiReader(bytes.NewReader(body)))
			r.ContentLength = -1
		} else {
			r = httptest.NewRequest("POST", path, bytes.NewReader(body))
		}
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	big := func(n int) []byte { // a JSON object of about n bytes
		return []byte(`{"name":"` + strings.Repeat("a", n) + `"}`)
	}
	// A small JSON route: 256 KiB.
	if code, body := post("/pair", big(300<<10), false); code != 413 || !strings.Contains(body, "too large") {
		t.Errorf("300 KiB, Content-Length: %d %s", code, body)
	}
	if code, body := post("/pair", big(300<<10), true); code != 413 || !strings.Contains(body, "too large") {
		t.Errorf("300 KiB, chunked: %d %s", code, body)
	}
	if code, _ := post("/schedules", big(200<<10), false); code == 413 {
		t.Error("200 KiB refused on a small route")
	}
	// The public route too, before any token is looked at.
	if code, _ := post("/pair/claim", big(300<<10), false); code != 413 {
		t.Errorf("claim: %d", code)
	}
	// /diag: up to diag.MaxBody (1 MiB).
	events := `{"events":[` + strings.Repeat(`{"ev":"x","pad":"`+strings.Repeat("p", 1000)+`"},`, 700) + `{"ev":"y"}]}`
	if code, body := post("/diag", []byte(events), false); code != 200 {
		t.Errorf("700 KiB of diagnostics: %d %s", code, body)
	}
	if code, _ := post("/diag", big(1<<20+10), true); code != 413 {
		t.Errorf("over 1 MiB of diagnostics: %d", code)
	}
}

// startHTTP serves h with the server's settings but short timeouts, over
// HTTP/1 or (TLS) HTTP/2.
func startHTTP(t *testing.T, h http.Handler, to Timeouts, h2 bool) (*httptest.Server, *http.Client) {
	t.Helper()
	ts := httptest.NewUnstartedServer(h)
	hs := NewHTTPServer("", h, nil, to)
	ts.Config.ReadHeaderTimeout, ts.Config.ReadTimeout = hs.ReadHeaderTimeout, hs.ReadTimeout
	ts.Config.WriteTimeout, ts.Config.IdleTimeout, ts.Config.MaxHeaderBytes = hs.WriteTimeout, hs.IdleTimeout, hs.MaxHeaderBytes
	if h2 {
		ts.EnableHTTP2 = true
		ts.StartTLS()
	} else {
		ts.Start()
	}
	t.Cleanup(ts.Close)
	c := ts.Client()
	if h2 {
		if tr, ok := c.Transport.(*http.Transport); ok {
			tr.ForceAttemptHTTP2 = true
		}
	}
	return ts, c
}

func shortTimeouts() Timeouts {
	return Timeouts{ReadHeader: 200 * time.Millisecond, Read: 300 * time.Millisecond, Idle: time.Second, Write: 400 * time.Millisecond}
}

func TestReadTimeouts(t *testing.T) {
	s := newTestServer(t, t.TempDir(), newFakeHost())
	ts, _ := startHTTP(t, s.Handler(), shortTimeouts(), false)
	addr := ts.Listener.Addr().String()

	// Headers that never end (slowloris): the connection is closed.
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	fmt.Fprint(c, "GET /sessions HTTP/1.1\r\nHost: x\r\n")
	start := time.Now()
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.ReadAll(c); err != nil {
		t.Fatalf("slow headers: %v", err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("slow headers held the connection %v", d)
	}

	// A body that never comes: answered (or dropped) within ReadTimeout.
	c2, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Close()
	fmt.Fprint(c2, "POST /schedules HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\nContent-Length: 100\r\n\r\n{\"a\":")
	start = time.Now()
	c2.SetReadDeadline(time.Now().Add(5 * time.Second))
	out, _ := io.ReadAll(c2)
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("a stalled body held the connection %v", d)
	}
	if len(out) > 0 && !strings.Contains(string(out), "400") {
		t.Errorf("a stalled body: %q", out)
	}

	// Headers over MaxHeaderBytes: 431.
	req, _ := http.NewRequest("GET", ts.URL+"/sessions", nil)
	req.Header.Set("X-Big", strings.Repeat("h", MaxHeaderBytes+8192))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusRequestHeaderFieldsTooLarge {
		t.Errorf("big headers: %d", resp.StatusCode)
	}
}

// A route that is not streaming gets a write deadline; a slow one is cut.
func TestWriteDeadlinePerRequest(t *testing.T) {
	for _, h2 := range []bool{false, true} {
		t.Run(fmt.Sprintf("h2=%v", h2), func(t *testing.T) {
			lim := Limits{SmallBody: 1 << 10, WriteGET: 150 * time.Millisecond, Write: time.Hour}
			slow := lim.limit("GET /slow", func(w http.ResponseWriter, r *http.Request) {
				for i := 0; i < 20; i++ {
					if _, err := w.Write(bytes.Repeat([]byte("x"), 64<<10)); err != nil {
						return
					}
					http.NewResponseController(w).Flush()
					time.Sleep(50 * time.Millisecond)
				}
			})
			to := shortTimeouts()
			to.Write = time.Hour // the per-request deadline alone
			to.Read = time.Hour
			ts, c := startHTTP(t, slow, to, h2)
			resp, err := c.Get(ts.URL)
			if err != nil {
				return // cut before the headers: fine
			}
			defer resp.Body.Close()
			n, err := io.Copy(io.Discard, resp.Body)
			if err == nil && n == 20*64<<10 {
				t.Fatalf("a slow answer ran %d bytes past its write deadline", n)
			}
		})
	}
}

// The streaming routes outlive ReadTimeout, WriteTimeout and the
// per-request deadline: an event sent after all of them still arrives.
func TestStreamingRoutesAreExempt(t *testing.T) {
	for _, h2 := range []bool{false, true} {
		t.Run(fmt.Sprintf("h2=%v", h2), func(t *testing.T) {
			h := newFakeHost()
			s := newTestServer(t, t.TempDir(), h)
			lim := DefaultLimits()
			lim.WriteGET, lim.Write = 200*time.Millisecond, 200*time.Millisecond
			s.cfg.Limits = lim
			sess, err := s.StartSession("fake", t.TempDir(), "", luiz)
			if err != nil {
				t.Fatal(err)
			}
			ts, c := startHTTP(t, s.Handler(), shortTimeouts(), h2)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			req, _ := http.NewRequestWithContext(ctx, "GET", ts.URL+"/events", nil)
			resp, err := c.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if h2 && resp.ProtoMajor != 2 {
				t.Fatalf("not HTTP/2: %s", resp.Proto)
			}
			// Past every timeout (read 300 ms, write 400 ms, per request 200 ms).
			time.Sleep(time.Second)
			if _, err := s.Rename(sess.ID, "after the timeouts"); err != nil {
				t.Fatal(err)
			}
			sc := bufio.NewScanner(resp.Body)
			for sc.Scan() {
				if strings.Contains(sc.Text(), "after the timeouts") {
					return
				}
			}
			t.Fatalf("the stream ended before the event: %v", sc.Err())
		})
	}
}

// A GET that is not streaming, on a real server with the default limits
// shortened: still answered normally.
func TestNormalRouteUnderLimits(t *testing.T) {
	s := newTestServer(t, t.TempDir(), newFakeHost())
	ts, c := startHTTP(t, s.Handler(), shortTimeouts(), true)
	resp, err := c.Get(ts.URL + "/sessions")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("GET /sessions: %d", resp.StatusCode)
	}
}
