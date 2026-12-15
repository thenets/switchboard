package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// The app-wide feed also replays after a disconnect. Keep its cost separate
// from transcript catch-up. Includes the local upgrade and client decoding.
func BenchmarkEventsReconnect(b *testing.B) {
	s := newTestServer(b, b.TempDir(), newFakeHost())
	const total = 2000
	s.mu.Lock()
	for i := 0; i < total; i++ {
		s.emit(Event{Type: "task.status", Task: "synthetic", Status: "running", Session: "worker"})
	}
	s.mu.Unlock()
	head := s.currentSeq()
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	for _, n := range []int{10, total} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			url := fmt.Sprintf("%s/events?after=%d", srv.URL, head-int64(n))
			b.ReportAllocs()
			var size int
			for b.Loop() {
				size = 0
				ctx, cancel := context.WithTimeout(b.Context(), 10*time.Second)
				ws, _, err := websocket.Dial(ctx, url, nil)
				if err != nil {
					cancel()
					b.Fatal(err)
				}
				for seq := head - int64(n) + 1; seq <= head; {
					_, data, err := ws.Read(ctx)
					if err != nil {
						ws.CloseNow()
						cancel()
						b.Fatal(err)
					}
					if len(data) > 0 && data[0] == ':' {
						continue
					}
					var e Event
					if err := json.Unmarshal(data, &e); err != nil || e.Seq != seq || e.Task != "synthetic" {
						ws.CloseNow()
						cancel()
						b.Fatalf("want event %d, got %s (%v)", seq, data, err)
					}
					size += len(data)
					seq++
				}
				ws.CloseNow()
				cancel()
			}
			b.ReportMetric(float64(n), "records/op")
			b.ReportMetric(float64(size), "payload-B/op")
		})
	}
}
