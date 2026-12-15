package server

import (
	"testing"
	"time"
)

func TestIdleWorkerStop(t *testing.T) {
	for _, tc := range []struct {
		name, screen string
		stop         bool
	}{
		{"idle", "> ", true}, {"busy", "WORKING", false}, {"prompt", "Allow?", false},
		{"unrecognized", "", false}, {"queued", "> ", false}, {"typing", "> ", false},
		{"pending close", "> ", false}, {"recent task", "> ", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newFakeHost()
			s := newTestServer(t, t.TempDir(), h)
			sess, err := s.StartSession("fake", t.TempDir(), "", luiz)
			if err != nil {
				t.Fatal(err)
			}
			h.set(sess.Terminal, "> ")
			s.Tick()
			now := time.Now()
			old := now.Add(-25 * time.Hour)
			s.mu.Lock()
			worker, _ := s.findLocked(sess.ID)
			worker.ActiveAt, worker.Updated = old, old
			switch tc.name {
			case "pending close":
				worker.StopAsked = &old
			case "recent task":
				worker.ActiveAt = now
			}
			s.mu.Unlock()
			h.set(sess.Terminal, tc.screen)
			switch tc.name {
			case "queued":
				if _, err := s.Send(sess.ID, "next"); err != nil {
					t.Fatal(err)
				}
			case "typing":
				if err := s.Input(sess.ID, "hello", ""); err != nil {
					t.Fatal(err)
				}
			}
			s.Tick()
			got, err := s.Session(sess.ID)
			if err != nil || got.live() == tc.stop {
				t.Fatalf("unexpected session status %s, error %v", got.Status, err)
			}
			if tc.stop {
				if exists, _, _ := h.Status(sess.Terminal); exists || got.Status != SessExited {
					t.Fatal("idle worker not stopped")
				}
				events := eventsOf(t, s, "session.status")
				if last := events[len(events)-1]; last.Status != SessExited || last.Text != "idle for over 24 hours" {
					t.Fatalf("last event %+v", last)
				}
			}
		})
	}
}

func TestIdleMainStaysOpen(t *testing.T) {
	s, h, main, _ := withMain(t)
	h.set(main.Terminal, "> ")
	s.Tick()
	s.clock = func() time.Time { return time.Now().Add(48 * time.Hour) }
	s.Tick()
	if got, _ := s.Session(main.ID); got.Status != SessIdle {
		t.Fatalf("main status %s", got.Status)
	}
}

func TestIdleStructuredWorkerWaitsForHelpers(t *testing.T) {
	s := newStructuredServer(t, t.TempDir(), newFakeHost(), true)
	sess, err := s.StartSession("oc", t.TempDir(), "", luiz)
	if err != nil {
		t.Fatal(err)
	}
	appendRaw(t, sess, relayLines(t)[0])
	s.Tick()
	j, err := s.Journal(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	j.Lock().State.Running = 1
	j.Unlock()
	s.clock = func() time.Time { return time.Now().Add(25 * time.Hour) }
	s.Tick()
	if got, _ := s.Session(sess.ID); got.Status != SessIdle {
		t.Fatalf("helper interrupted, status %s", got.Status)
	}
	j.Lock().State.Running = 0
	j.Unlock()
	s.Tick()
	if got, _ := s.Session(sess.ID); got.Status != SessExited {
		t.Fatalf("expired structured worker status %s", got.Status)
	}
}
