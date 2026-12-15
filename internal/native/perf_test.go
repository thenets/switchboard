package native_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"switchboard/internal/native"
	"switchboard/internal/sessionperf"
)

func sessionJournal(t testing.TB, ops []native.Op) *native.Journal {
	t.Helper()
	journal, err := sessionperf.OpenJournal(filepath.Join(t.TempDir(), "items.jsonl"), ops)
	if err != nil {
		t.Fatal(err)
	}
	return journal
}

func TestSessionJournalWorkload(t *testing.T) {
	for _, profile := range sessionperf.Profiles {
		t.Run(profile.Name, func(t *testing.T) {
			ops := sessionperf.Operations(profile.Count)
			journal := sessionJournal(t, ops)
			head := int64(profile.Count)
			snapshot := journal.Snapshot(0)
			if snapshot.Seq != head || len(snapshot.Items) != profile.Count/10 {
				t.Fatalf("snapshot seq %d with %d items", snapshot.Seq, len(snapshot.Items))
			}
			var top []native.Item
			for _, item := range snapshot.Items {
				if item["parent"] == nil {
					top = append(top, item)
				}
			}
			tail := journal.Snapshot(10)
			assertSameJSON(t, tail, native.Snapshot{Seq: head, Items: top[len(top)-10:], State: snapshot.State})
			for _, missed := range sessionperf.ReplayDistances(profile.Count) {
				replayed, _, cancel, known := journal.Since(head - int64(missed))
				cancel()
				if !known || len(replayed) != missed {
					t.Fatalf("replay %d: known %t, received %d ops", missed, known, len(replayed))
				}
				if missed > 0 {
					assertSameJSON(t, replayed, ops[profile.Count-missed:])
				}
			}
			// Even a client already at the head creates a live subscription.
			// Its allocation budget must stay independent of stored history.
			if allocs := testing.AllocsPerRun(10, func() {
				_, _, cancel, _ := journal.Since(head)
				cancel()
			}); allocs > 8 {
				t.Fatalf("replaying at the head allocated %.1f times, want at most 8", allocs)
			}
		})
	}
}

func assertSameJSON(t *testing.T, got, want any) {
	t.Helper()
	actual, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	expected, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(actual, expected) {
		t.Fatalf("wire payload differs (%d bytes, want %d bytes)", len(actual), len(expected))
	}
}

func BenchmarkSessionJournal(b *testing.B) {
	for _, profile := range sessionperf.Profiles {
		b.Run(profile.Name, func(b *testing.B) {
			ops := sessionperf.Operations(profile.Count)
			journal := sessionJournal(b, ops)
			b.Run("snapshot/full", func(b *testing.B) { benchmarkSnapshot(b, journal, 0) })
			b.Run("snapshot/tail-10", func(b *testing.B) { benchmarkSnapshot(b, journal, 10) })
			for _, missed := range sessionperf.ReplayDistances(profile.Count) {
				name := fmt.Sprintf("replay/%d", missed)
				if missed == profile.Count {
					name = "replay/full"
				}
				b.Run(name, func(b *testing.B) {
					after := int64(profile.Count - missed)
					b.ReportAllocs()
					for b.Loop() {
						past, _, cancel, known := journal.Since(after)
						cancel()
						if !known || len(past) != missed {
							b.Fatalf("expected replay of %d, got %d (known %t)", missed, len(past), known)
						}
					}
				})
			}
			for _, name := range []string{"replay-100", "snapshot-full", "snapshot-tail-10"} {
				b.Run("concurrent-append/"+name, func(b *testing.B) {
					journal := sessionJournal(b, ops)
					finish := startBenchmarkAppends(journal)
					defer func() {
						result := finish()
						if result.err != nil {
							b.Error(result.err)
						}
						b.ReportMetric(float64(result.elapsed.Nanoseconds())/float64(result.count), "ns/append")
						b.ReportMetric(float64(result.count)/float64(b.N), "appends/op")
					}()
					switch name {
					case "replay-100":
						benchmarkConcurrentReplay(b, journal)
					case "snapshot-full":
						benchmarkSnapshot(b, journal, 0)
					case "snapshot-tail-10":
						benchmarkSnapshot(b, journal, 10)
					}
				})
			}
		})
	}
}

func benchmarkSnapshot(b *testing.B, journal *native.Journal, tail int) {
	b.ReportAllocs()
	for b.Loop() {
		snapshot := journal.Snapshot(tail)
		if len(snapshot.Items) == 0 {
			b.Fatal("empty snapshot")
		}
	}
}

type appendBenchmarkResult struct {
	count   int
	elapsed time.Duration
	err     error
}

func startBenchmarkAppends(journal *native.Journal) func() appendBenchmarkResult {
	stop := make(chan struct{})
	ready := make(chan struct{})
	result := make(chan appendBenchmarkResult, 1)
	state := &native.State{Status: "busy", Busy: true, Online: true, Activity: "Running replay tests"}
	go func() {
		stats := appendBenchmarkResult{}
		for {
			start := time.Now()
			journal.Lock()
			journal.Add(native.Op{Op: "state", Session: state})
			stats.err = journal.Flush(0)
			journal.Unlock()
			stats.elapsed += time.Since(start)
			stats.count++
			if stats.count == 1 {
				close(ready)
			}
			if stats.err != nil {
				result <- stats
				return
			}
			select {
			case <-stop:
				result <- stats
				return
			default:
			}
		}
	}()
	<-ready
	return func() appendBenchmarkResult {
		close(stop)
		return <-result
	}
}

func benchmarkConcurrentReplay(b *testing.B, journal *native.Journal) {
	b.ReportAllocs()
	for b.Loop() {
		head := journal.Lock().Seq
		journal.Unlock()
		past, _, cancel, known := journal.Since(head - 100)
		cancel()
		if !known || len(past) < 100 {
			b.Fatalf("concurrent replay received %d ops (known %t)", len(past), known)
		}
	}
}
