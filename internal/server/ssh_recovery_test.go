package server

import (
	"testing"
	"time"

	"switchboard/internal/sshca"
)

type expiredHub struct {
	*fakeHub
	err error
}

func (h *expiredHub) CredentialError(string) error { return h.err }

func TestSSHInterruptedOnly(t *testing.T) {
	for _, op := range []string{"renew", "cancel", "skip", "uncertain"} {
		t.Run(op, func(t *testing.T) {
			s, host, p := planServer(t, StepSpec{Text: "first"}, StepSpec{Text: "approved", NeedsApproval: true, DependsOn: []string{"s1"}}, StepSpec{Text: "last", DependsOn: []string{"s2"}})
			now := time.Unix(1800000000, 0).UTC()
			h := &expiredHub{&fakeHub{h: host}, sshca.Expired{At: now}}
			s.cfg.Machines = h
			s.reg.Channels[0].Machine = "lab"
			plan := s.reg.Plans[0]
			plan.Trigger = Trigger{Kind: TrigEvery, Every: "5m", NextRun: &now}
			s.plansLocked(now)
			r := plan.activeRun()
			first := s.findTaskLocked(r.Steps[0].Task)
			first.Session = "prior"
			s.finishLocked(first, TaskDone, "done", "")
			if _, err := s.AnswerAction(r.Steps[1].Request, true, false); err != nil {
				t.Fatal(err)
			}
			old := s.findTaskLocked(r.Steps[1].Task)
			if op == "uncertain" {
				s.deliveryLostLocked(dispatch{task: old.ID, text: "approved", machine: "lab"}, h.err)
			}
			s.dispatchLocked(now)
			if op == "uncertain" {
				if old.Status != TaskQueued || r.Steps[1].Task != old.ID {
					t.Fatal("ambiguous paste replaced")
				}
				return
			}
			if old.Status != TaskFailed || old.Note != h.err.Error() || r.Status != RunWaiting || r.Steps[1].State != "needs_ssh" {
				t.Fatalf("no hold: %+v %+v", old, r)
			}
			s.saveLocked()
			restarted, err := New(s.cfg)
			if err != nil {
				t.Fatal(err)
			}
			s = restarted
			plan = s.reg.Plans[0]
			r = plan.activeRun()
			if op == "cancel" {
				if _, err := s.CancelRun(p.ID); err != nil {
					t.Fatal(err)
				}
			}
			if op == "skip" {
				if err := s.SkipSSH(p.ID, old.ID); err != nil {
					t.Fatal(err)
				}
			}
			plan.Paused = true
			h.err = nil
			h.setOnline(true)
			later := now.Add(24 * time.Hour)
			s.plansLocked(later)
			if len(s.reg.Tasks) != 2 {
				t.Fatal("resumed paused")
			}
			plan.Paused = false
			s.plansLocked(later)
			s.plansLocked(later)
			if op != "renew" {
				if r.open() || r.Steps[2].State != RSSkipped {
					t.Fatal("hold survived")
				}
				return
			}
			if len(s.reg.Tasks) != 3 || len(plan.Runs) != 1 || plan.Failures != 0 || !plan.Trigger.NextRun.After(later) {
				t.Fatal("missed ticks or missing recovery", len(s.reg.Tasks))
			}
			next := s.reg.Tasks[2]
			if next.ID == old.ID || next.Attempt != 0 || next.RetryAt != nil || next.Continues != "prior" || next.Text != old.Text || r.Steps[1].Task != next.ID || r.Steps[0].State != RSDone || len(s.reg.Requests) != 0 {
				t.Fatalf("bad resume %+v", next)
			}
		})
	}
}

func TestSSHLegacyAndRemoval(t *testing.T) {
	for _, op := range []string{"legacy", "remove", "edit"} {
		t.Run(op, func(t *testing.T) {
			s, host, p := planServer(t, StepSpec{Text: "approved text"})
			now := time.Unix(1800000000, 0).UTC()
			h := &expiredHub{&fakeHub{h: host}, sshca.Expired{At: now}}
			s.cfg.Machines = h
			ch := s.reg.Channels[0]
			ch.Machine = "lab"
			plan := s.reg.Plans[0]
			plan.Trigger = Trigger{Kind: TrigEvery, Every: "5m", NextRun: &now}
			if op == "legacy" {
				plan.LastTask = "old"
				s.queueLocked(&Task{ID: "old", Schedule: p.ID, Channel: ch.ID, Origin: OriginSchedule, Status: TaskQueued, Attempt: 1, Text: "retry"})
			} else {
				s.plansLocked(now)
			}
			s.dispatchLocked(now)
			if plan.heldSSH() == "" {
				t.Fatal("no hold")
			}
			later := now.Add(12 * time.Hour)
			s.plansLocked(later)
			if !plan.Trigger.NextRun.After(later) {
				t.Fatal("accumulated ticks")
			}
			switch op {
			case "remove":
				if err := s.RemoveMachine("lab", false, false); err != nil {
					t.Fatal(err)
				}
				if plan.heldSSH() != "" || plan.activeRun() != nil {
					t.Fatal("removed machine still held")
				}
			case "edit":
				text := "new work"
				if _, err := s.EditPlan(p.ID, PlanEdit{Op: RevEdit, Step: "s1", Text: &text}, luiz); err == nil {
					t.Fatal("modified held step")
				}
			case "legacy":
				h.err = nil
				h.setOnline(true)
				s.plansLocked(later)
				s.plansLocked(later)
				if len(s.reg.Tasks) != 2 || plan.heldSSH() != "" || s.reg.Tasks[1].Attempt != 1 || s.reg.Tasks[1].RetryAt != nil {
					t.Fatal("legacy replay")
				}
			}
		})
	}
}
