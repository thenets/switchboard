package asr

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fake(t *testing.T, script string) *Service {
	t.Helper()
	path := filepath.Join(t.TempDir(), "recognizer")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0700); err != nil {
		t.Fatal(err)
	}
	s := New(path)
	t.Cleanup(s.Close)
	return s
}

func post(ctx context.Context, s *Service, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest("POST", "/asr", strings.NewReader(body)).WithContext(ctx))
	return w
}

const clip = `{"locale":"pt-BR","pcm":"AAE=","hints":["Tailscale"]}`

func TestRecognition(t *testing.T) {
	s := fake(t, `while IFS= read -r line; do
 case "$line" in
 *pt-BR*AAE=*Tailscale*) echo '{"text":"  Tailscale  "}';;
 *) exit 1;;
 esac
done`)
	for _, bad := range []string{`{}`, clip + clip, strings.Replace(clip, "pt-BR", "xx", 1), strings.Replace(clip, "AAE=", "AA==", 1), strings.Replace(clip, "Tailscale", strings.Repeat("a", 257), 1)} {
		if w := post(t.Context(), s, bad); w.Code != 400 {
			t.Fatalf("bad input got %d", w.Code)
		}
	}
	for range 2 {
		w := post(t.Context(), s, clip)
		if w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"text":"Tailscale"}` {
			t.Fatal(w.Code, w.Body)
		}
	}
	s.Close()
	if w := post(t.Context(), s, clip); w.Code != 503 {
		t.Fatal(w.Code)
	}
}

func TestCancellationAndRecovery(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "started")
	t.Setenv("ASR_TEST_MARKER", marker)
	s := fake(t, `read -r line
 if [ ! -f "$ASR_TEST_MARKER" ]; then
 : > "$ASR_TEST_MARKER"
 exec sleep 30
 fi
 echo '{"text":"new"}'`)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan int, 1)
	go func() { done <- post(ctx, s, clip).Code }()
	deadline := time.Now().Add(3 * time.Second)
	for {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("worker never started")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if w := post(t.Context(), s, clip); w.Code != 503 {
		t.Fatal(w.Code)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("cancel stalled")
	}
	if w := post(t.Context(), s, clip); w.Code != 200 || !strings.Contains(w.Body.String(), "new") {
		t.Fatal(w.Code, w.Body)
	}
}
