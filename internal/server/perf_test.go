package server

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"switchboard/internal/native"
	"switchboard/internal/sessionperf"
)

func sessionPerfServer(t testing.TB, ops []native.Op) (*http.Client, string) {
	t.Helper()
	server := newTestServer(t, t.TempDir(), newFakeHost())
	journal, err := sessionperf.OpenJournal(filepath.Join(t.TempDir(), "items.jsonl"), ops)
	if err != nil {
		t.Fatal(err)
	}
	session := &Session{ID: "perf", Status: SessIdle, Mode: ModeStructured, Harness: "claude"}
	server.reg.Sessions = append(server.reg.Sessions, session)
	server.journals[session.ID] = journal
	httpServer := httptest.NewServer(server.Handler())
	t.Cleanup(httpServer.Close)
	client := httpServer.Client()
	client.Timeout = 15 * time.Second
	return client, httpServer.URL + "/sessions/" + session.ID
}

type perfReplayMetrics struct {
	frames        int
	streamBytes   int
	snapshotBytes int64
}

// sessionPerfReplay measures the response bodies needed to reach head. When the
// stream directs a client to /items, that response counts toward the same catch-up.
func sessionPerfReplay(t testing.TB, client *http.Client, sessionURL string, after, head int64, batch bool,
	apply func([]byte), loadSnapshot func(io.Reader)) perfReplayMetrics {
	t.Helper()
	metrics := perfReplayMetrics{}
	path := fmt.Sprintf("%s/stream?after=%d", sessionURL, after)
	if batch {
		path += "&batch=1"
	}
	response := sessionPerfGET(t, client, path)
	defer response.Body.Close()
	r := bufio.NewReader(response.Body)
	readLine := func() []byte {
		line, err := r.ReadBytes('\n')
		if err != nil {
			t.Fatalf("read %s after %d frames: %v", path, metrics.frames, err)
		}
		metrics.streamBytes += len(line)
		return line
	}
	if line := readLine(); !bytes.Equal(line, []byte(": connected\n")) {
		t.Fatalf("missing stream greeting: %q", line)
	}
	if line := readLine(); !bytes.Equal(line, []byte("\n")) {
		t.Fatalf("unexpected stream greeting suffix: %q", line)
	}
	for last := after; last < head; {
		line := readLine()
		data, ok := bytes.CutPrefix(line, []byte("data: "))
		if !ok {
			continue
		}
		metrics.frames++
		if line := readLine(); !bytes.Equal(line, []byte("\n")) {
			t.Fatalf("unexpected event terminator: %q", line)
		}
		var frame struct {
			Op  string `json:"op"`
			Seq int64  `json:"seq"`
		}
		if err := json.Unmarshal(data, &frame); err != nil {
			t.Fatalf("decode stream frame: %v", err)
		}
		if frame.Seq <= last || frame.Seq > head {
			t.Fatalf("frame seq %d after %d outside catch-up ending at %d", frame.Seq, last, head)
		}
		if frame.Op == "snapshot" {
			response.Body.Close()
			metrics.snapshotBytes = sessionPerfSnapshot(t, client, sessionURL+"/items", loadSnapshot)
			break
		}
		if apply != nil {
			apply(data)
		}
		last = frame.Seq
	}
	return metrics
}

func sessionPerfGET(t testing.TB, client *http.Client, path string) *http.Response {
	t.Helper()
	response, err := client.Get(path)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		t.Fatalf("GET %s returned %s", path, response.Status)
	}
	return response
}

func sessionPerfSnapshot(t testing.TB, client *http.Client, path string, load func(io.Reader)) int64 {
	t.Helper()
	response := sessionPerfGET(t, client, path)
	defer response.Body.Close()
	if load != nil {
		data, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		load(bytes.NewReader(data))
		return int64(len(data))
	}
	n, err := io.Copy(io.Discard, response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSessionHTTPWorkload(t *testing.T) {
	profile := sessionperf.Profiles[1]
	ops := sessionperf.Operations(profile.Count)
	fixture := sessionperf.Build(profile)
	client, sessionURL := sessionPerfServer(t, ops)
	head := int64(profile.Count)
	for _, missing := range []int64{0, 10, 100, 2_000} {
		t.Run(fmt.Sprint(missing), func(t *testing.T) {
			after := head - missing
			legacy := sessionPerfReplay(t, client, sessionURL, after, head, false, nil, nil)
			if legacy.frames != int(missing) || legacy.snapshotBytes != 0 {
				t.Fatalf("legacy emitted %+v for %d missed ops", legacy, missing)
			}
			var got []native.Op
			apply := func(data []byte) {
				var payload struct {
					Op  string      `json:"op"`
					Ops []native.Op `json:"ops"`
				}
				if err := json.Unmarshal(data, &payload); err != nil {
					t.Fatal(err)
				}
				if payload.Op == "batch" {
					got = append(got, payload.Ops...)
				} else {
					var op native.Op
					if err := json.Unmarshal(data, &op); err != nil {
						t.Fatal(err)
					}
					got = append(got, op)
				}
			}
			var snapshot native.Snapshot
			load := func(body io.Reader) {
				if err := json.NewDecoder(body).Decode(&snapshot); err != nil {
					t.Fatal(err)
				}
			}
			batched := sessionPerfReplay(t, client, sessionURL, after, head, true, apply, load)
			switch missing {
			case 0, 10:
				if batched != legacy {
					t.Fatalf("small replay changed: legacy %+v, opt-in %+v", legacy, batched)
				}
			case 100:
				if batched.frames > 10 || batched.snapshotBytes != 0 {
					t.Fatalf("100 missed ops exceeded 10 SSE frames: %+v", batched)
				}
			case 2_000:
				total := int64(batched.streamBytes) + batched.snapshotBytes
				if batched.frames != 1 || batched.snapshotBytes == 0 || total > int64(legacy.streamBytes)*9/10 {
					t.Fatalf("snapshot catch-up exceeded one event or 90%% of legacy bytes: legacy %+v, opt-in %+v", legacy, batched)
				}
			}
			if batched.snapshotBytes > 0 {
				assertPerfJSON(t, snapshot, fixture.Snapshot)
			} else if missing > 0 {
				assertPerfJSON(t, got, ops[after:])
			}
		})
	}
}

func assertPerfJSON(t *testing.T, got, want any) {
	t.Helper()
	a, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, b) {
		t.Fatalf("wire payload differs (%d bytes, want %d bytes)", len(a), len(b))
	}
}

func BenchmarkSessionHTTP(b *testing.B) {
	for _, profile := range sessionperf.Profiles {
		b.Run(profile.Name, func(b *testing.B) {
			client, sessionURL := sessionPerfServer(b, sessionperf.Operations(profile.Count))
			for _, tail := range []string{"full", "tail-10"} {
				b.Run("snapshot/"+tail, func(b *testing.B) {
					path := sessionURL + "/items"
					if tail == "tail-10" {
						path += "?tail=10"
					}
					b.ReportAllocs()
					var wireBytes int64
					for b.Loop() {
						wireBytes += sessionPerfSnapshot(b, client, path, nil)
					}
					b.ReportMetric(float64(wireBytes)/float64(b.N), "wire-B/op")
				})
			}
			head := int64(profile.Count)
			for _, mode := range []string{"legacy", "batch"} {
				for _, missed := range sessionperf.ReplayDistances(profile.Count) {
					distance := fmt.Sprint(missed)
					if missed == profile.Count {
						distance = "full"
					}
					b.Run(mode+"/"+distance, func(b *testing.B) {
						var frames, streamBytes, snapshotBytes int64
						b.ReportAllocs()
						for b.Loop() {
							metrics := sessionPerfReplay(b, client, sessionURL, head-int64(missed), head, mode == "batch", nil, nil)
							frames += int64(metrics.frames)
							streamBytes += int64(metrics.streamBytes)
							snapshotBytes += metrics.snapshotBytes
						}
						b.ReportMetric(float64(frames)/float64(b.N), "frames/op")
						b.ReportMetric(float64(streamBytes)/float64(b.N), "SSE-B/op")
						b.ReportMetric(float64(snapshotBytes)/float64(b.N), "snapshot-B/op")
						b.ReportMetric(float64(streamBytes+snapshotBytes)/float64(b.N), "wire-B/op")
					})
				}
			}
		})
	}
}
