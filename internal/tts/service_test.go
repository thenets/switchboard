package tts

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	pcmFrame  = "\x00\x00\x00\x02\x34\x12"
	endFrame  = "\x00\x00\x00\x00"
	streamPCM = pcmFrame + "\x00\x00\x00\x04\x78\x56\xfe\xff" + endFrame
)

func TestTTSStreamsPreparedTextAndReusesWorker(t *testing.T) {
	s, _ := fakeWorker(t, "echo")
	for _, locale := range []string{"en-US", "pt-BR"} {
		text := "API returned HTTP 403.\nTry JSON."
		w := httptest.NewRecorder()
		s.ServeHTTP(w, ttsRequest(t, text, locale))
		checkAudio(t, w, streamPCM)
		if !w.Flushed {
			t.Fatal("audio was not flushed")
		}
	}
	w := currentWorker(s)
	data, err := os.ReadFile(os.Getenv("SWITCHBOARD_TEST_TTS_LOG"))
	if err != nil {
		t.Fatal(err)
	}
	d := json.NewDecoder(bytes.NewReader(data))
	for _, locale := range []string{"en-US", "pt-BR"} {
		var got workerCall
		if err := d.Decode(&got); err != nil {
			t.Fatal(err)
		}
		want := request{Text: Prepare("API returned HTTP 403.\nTry JSON.", locale), Locale: locale}
		if got.Request != want || got.PID != w.Process.Pid {
			t.Fatalf("worker got %+v, want %+v from PID %d", got, want, w.Process.Pid)
		}
	}
}

func TestTTSPrewarmAndBoundedQueue(t *testing.T) {
	s, gate := fakeWorker(t, "cold")
	client := pipeClient(t, s)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://tts/tts", strings.NewReader(`{"text":"","locale":"pt-BR"}`))
	if err != nil {
		t.Fatal(err)
	}
	res, err := client.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	cancel()
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("prewarm returned %d", res.StatusCode)
	}
	waitFor(t, func() bool {
		info, err := os.Stat(os.Getenv("SWITCHBOARD_TEST_TTS_LOG"))
		return err == nil && info.Size() > 0
	})
	warm := currentWorker(s)

	synthesis := ttsRequest(t, "Olá", "pt-BR")
	queued := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.ServeHTTP(queued, synthesis)
	}()
	t.Cleanup(func() {
		s.Close()
		<-done
	})
	waitFor(t, func() bool { return len(s.slots) == 2 })
	busy := httptest.NewRecorder()
	s.ServeHTTP(busy, ttsRequest(t, "extra", "pt-BR"))
	if busy.Code != http.StatusServiceUnavailable {
		t.Fatalf("overflow returned %d", busy.Code)
	}
	if err := os.WriteFile(gate, nil, 0600); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("queued synthesis did not finish")
	}
	checkAudio(t, queued, streamPCM)
	if warm == nil || currentWorker(s) != warm {
		t.Fatal("prewarm caller cancellation discarded the worker")
	}
}

func TestTTSMalformedWorkerResponses(t *testing.T) {
	for _, mode := range []string{"odd", "oversized", "truncated", "late-eof"} {
		t.Run(mode, func(t *testing.T) {
			s, _ := fakeWorker(t, mode)
			w := httptest.NewRecorder()
			s.ServeHTTP(w, ttsRequest(t, "hello", "en-US"))
			if mode == "late-eof" {
				checkAudio(t, w, pcmFrame)
			} else if w.Code != http.StatusBadGateway {
				t.Fatalf("got %d, want 502", w.Code)
			}
			failed := currentWorker(s)
			assertReaped(t, failed)
			t.Setenv("SWITCHBOARD_TEST_TTS_MODE", "echo")
			w = httptest.NewRecorder()
			s.ServeHTTP(w, ttsRequest(t, "hello again", "en-US"))
			checkAudio(t, w, streamPCM)
			if currentWorker(s) == failed {
				t.Fatal("failed worker was reused")
			}
		})
	}
}

func TestTTSInterruptsStreamingWorker(t *testing.T) {
	for _, action := range []string{"cancel", "close"} {
		t.Run(action, func(t *testing.T) {
			s, _ := fakeWorker(t, "stall")
			client := pipeClient(t, s)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			r, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://tts/tts", strings.NewReader(`{"text":"hello","locale":"en-US"}`))
			if err != nil {
				t.Fatal(err)
			}
			res, err := client.Do(r)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			first := make([]byte, len(pcmFrame))
			if _, err := io.ReadFull(res.Body, first); err != nil || string(first) != pcmFrame {
				t.Fatalf("first frame while worker stalled: %x, %v", first, err)
			}
			p := currentWorker(s)
			if action == "cancel" {
				cancel()
			} else {
				s.Close()
				if rest, err := io.ReadAll(res.Body); err != nil || len(rest) != 0 {
					t.Fatalf("bytes after shutdown: %x, %v", rest, err)
				}
			}
			assertReaped(t, p)
			t.Setenv("SWITCHBOARD_TEST_TTS_MODE", "echo")
			w := httptest.NewRecorder()
			s.ServeHTTP(w, ttsRequest(t, "next", "en-US"))
			if action == "cancel" {
				checkAudio(t, w, streamPCM)
			} else if w.Code != http.StatusServiceUnavailable {
				t.Fatalf("after Close got %d, want 503", w.Code)
			}
		})
	}
}

func TestTTSValidation(t *testing.T) {
	for _, tc := range []struct {
		command, body string
		status        int
	}{
		{"", `{"text":"hi","locale":"en-US"}`, 503},
		{"relative", `{"text":"hi","locale":"en-US"}`, 503},
		{"/unused", `{"text":"hi","locale":"es-ES"}`, 400},
		{"/unused", `{"locale":"en-US"}`, 400},
		{"/unused", `{"text":null,"locale":"en-US"}`, 400},
		{"/unused", `{"text":"hi","locale":"en-US"} {}`, 400},
		{"/unused", strings.Repeat(" ", maxBody+1), 413},
	} {
		s := New(tc.command)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/tts", strings.NewReader(tc.body)))
		s.Close()
		if w.Code != tc.status {
			t.Errorf("command %q: got %d, want %d", tc.command, w.Code, tc.status)
		}
	}
}

// Use a real HTTP client and server without requiring a listening socket.
func pipeClient(t *testing.T, handler http.Handler) *http.Client {
	t.Helper()
	listener := &pipeListener{incoming: make(chan net.Conn), closed: make(chan struct{})}
	server := &http.Server{Handler: handler}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = server.Serve(listener)
	}()
	t.Cleanup(func() {
		_ = server.Close()
		<-done
	})
	return &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			client, peer := net.Pipe()
			select {
			case listener.incoming <- peer:
				return client, nil
			case <-ctx.Done():
			case <-listener.closed:
			}
			_ = client.Close()
			_ = peer.Close()
			return nil, net.ErrClosed
		},
	}}
}

type pipeListener struct {
	incoming chan net.Conn
	closed   chan struct{}
}

func (l *pipeListener) Addr() net.Addr { return &net.TCPAddr{} }
func (l *pipeListener) Close() error   { close(l.closed); return nil }
func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case p := <-l.incoming:
		return p, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func ttsRequest(t *testing.T, text, locale string) *http.Request {
	t.Helper()
	body, err := json.Marshal(request{Text: text, Locale: locale})
	if err != nil {
		t.Fatal(err)
	}
	return httptest.NewRequest(http.MethodPost, "/tts", bytes.NewReader(body))
}

func currentWorker(s *Service) *worker {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.worker
}

func checkAudio(t *testing.T, w *httptest.ResponseRecorder, want string) {
	t.Helper()
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/octet-stream" || w.Body.String() != want {
		t.Fatalf("got %d %s %x, want 200 application/octet-stream %x", w.Code, w.Header().Get("Content-Type"), w.Body.Bytes(), want)
	}
}

func assertReaped(t *testing.T, p *worker) {
	t.Helper()
	if p == nil {
		t.Fatal("missing worker")
	}
	select {
	case <-p.Done:
	case <-time.After(5 * time.Second):
		t.Fatal("worker was not reaped")
	}
}

func waitFor(t *testing.T, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ready() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for worker")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func fakeWorker(t *testing.T, mode string) (*Service, string) {
	t.Helper()
	dir := t.TempDir()
	gate := filepath.Join(dir, "ready")
	t.Setenv("SWITCHBOARD_TEST_TTS_MODE", mode)
	t.Setenv("SWITCHBOARD_TEST_TTS_LOG", filepath.Join(dir, "requests"))
	t.Setenv("SWITCHBOARD_TEST_TTS_GATE", gate)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SWITCHBOARD_TEST_TTS_EXE", exe)
	command := filepath.Join(dir, "fake tts worker")
	if err := os.WriteFile(command, []byte("#!/bin/sh\nexec \"$SWITCHBOARD_TEST_TTS_EXE\" -test.run='^TestTTSWorkerProcess$'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	s := New(command)
	t.Cleanup(s.Close)
	return s, gate
}

type workerCall struct {
	Request request
	PID     int
}

// The fake runs in its own process and exits without writing testing output.
func TestTTSWorkerProcess(t *testing.T) {
	mode := os.Getenv("SWITCHBOARD_TEST_TTS_MODE")
	if mode == "" {
		return
	}
	log, err := os.OpenFile(os.Getenv("SWITCHBOARD_TEST_TTS_LOG"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		os.Exit(2)
	}
	scan := bufio.NewScanner(os.Stdin)
	for scan.Scan() {
		var req request
		if err := json.Unmarshal(scan.Bytes(), &req); err != nil {
			os.Exit(2)
		}
		if err := json.NewEncoder(log).Encode(workerCall{Request: req, PID: os.Getpid()}); err != nil {
			os.Exit(2)
		}
		if req.Text == "" {
			for mode == "cold" {
				if _, err := os.Stat(os.Getenv("SWITCHBOARD_TEST_TTS_GATE")); err == nil {
					break
				}
				time.Sleep(5 * time.Millisecond)
			}
			fmt.Fprint(os.Stdout, endFrame)
			continue
		}
		switch mode {
		case "odd":
			fmt.Fprint(os.Stdout, "\x00\x00\x00\x03")
		case "oversized":
			fmt.Fprint(os.Stdout, "\x00\x00\x80\x02")
		case "truncated":
			fmt.Fprint(os.Stdout, pcmFrame[:5])
		case "late-eof", "stall":
			fmt.Fprint(os.Stdout, pcmFrame)
			if mode == "stall" {
				time.Sleep(time.Minute)
			}
		default:
			fmt.Fprint(os.Stdout, streamPCM)
			continue
		}
		os.Exit(1)
	}
	os.Exit(0)
}

func TestTTSConfirmedWarmup(t *testing.T) {
	s, gate := fakeWorker(t, "cold")
	warm := func() *http.Request {
		r := ttsRequest(t, "", "en-US")
		r.Header.Set("X-Switchboard-Warmup", "wait")
		return r
	}
	first := httptest.NewRecorder()
	done := make(chan struct{})
	req := warm()
	go func() { defer close(done); s.ServeHTTP(first, req) }()
	t.Cleanup(func() { s.Close(); <-done })
	waitFor(t, func() bool {
		info, err := os.Stat(os.Getenv("SWITCHBOARD_TEST_TTS_LOG"))
		return err == nil && info.Size() > 0
	})
	select {
	case <-done:
		t.Fatal("reported ready before worker finished")
	default:
	}
	busy := httptest.NewRecorder()
	s.ServeHTTP(busy, warm())
	if busy.Code != http.StatusTooManyRequests {
		t.Fatalf("busy warm-up: %d", busy.Code)
	}
	worker := currentWorker(s)
	if err := os.WriteFile(gate, nil, 0600); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not acknowledge")
	}
	if first.Code != 204 || first.Header().Get("X-Switchboard-Warmup") != "ready" {
		t.Fatal(first.Code, first.Header())
	}
	reply := httptest.NewRecorder()
	s.ServeHTTP(reply, ttsRequest(t, "hello", "en-US"))
	checkAudio(t, reply, streamPCM)
	if worker == nil || worker != currentWorker(s) {
		t.Fatal("first reply lost the warm worker")
	}
}
