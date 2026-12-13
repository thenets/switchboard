package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"switchboard/internal/auth"
	"switchboard/internal/machines"
)

func (s *Server) enrollmentManager() (*machines.Manager, error) {
	h, ok := s.cfg.Machines.(hub)
	if !ok || s.cfg.SSH == nil {
		return nil, errNoMachines
	}
	return h.Manager, nil
}

func (s *Server) requestEnrollment(ctx context.Context, caller auth.Caller, target string, in machines.AddRequest, why string) (ActionRequest, bool, error) {
	if caller.Role != auth.Main || target == "" || in.Name != target || in.Key != "" || in.JournalCap != 0 {
		return ActionRequest{}, false, errors.New("only main may request enrollment with name, host, user, port and roots")
	}
	mgr, err := s.enrollmentManager()
	if err != nil {
		return ActionRequest{}, false, err
	}
	candidate, err := mgr.PrepareEnrollment(ctx, in, true)
	if err != nil {
		return ActionRequest{}, false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.reg.Requests {
		if r.Kind == ActEnrollMachine && r.Target == target {
			return *r, false, nil
		}
	}
	for _, r := range s.reg.Enrollments {
		if r.Target == target {
			return ActionRequest{}, false, errors.New("enrollment already approved")
		}
	}
	candidate.Actor = caller.Device
	r := ActionRequest{ID: "r" + candidate.ID, Target: target, Kind: ActEnrollMachine, Label: target, Title: "Enroll " + target + " for SSH?", Detail: candidate.Detail(), Why: clip(why, 200), Asked: s.cfg.SSH.Now(), Enrollment: &candidate}
	s.reg.Requests = append(s.reg.Requests, &r)
	s.emit(Event{Type: "request.filed", Request: r.ID, Status: r.Kind, Text: r.Title})
	s.saveLocked()
	return r, true, nil
}

func (s *Server) answerEnrollmentLocked(r *ActionRequest, allow bool, device string) (ActionRequest, error) {
	ca := s.cfg.SSH
	e := r.Enrollment
	if ca == nil || e == nil || device == "" || device != e.Signer || !ca.Signer(device) {
		return ActionRequest{}, errors.New("answer on the signing iPhone")
	}
	decision, text := "deny", "Declined SSH enrollment for "+r.Target
	if allow {
		decision, text = "allow", "Approved SSH enrollment for "+r.Target+" for ten minutes. Waiting for a valid certificate."
	}
	if err := ca.RecordMachine(decision, device, e.ID, e.Name, e.User+"@"+e.Host, e.Fingerprint, e.SetupFingerprint); err != nil {
		return ActionRequest{}, err
	}
	_, _ = s.takeRequestLocked(r.ID)
	// Copy the candidate. A previously returned card may still be encoding.
	approved := *r
	if allow {
		copy := *e
		copy.Actor = device
		copy.Deadline = ca.Now().Add(machines.EnrollmentWindow)
		approved.Enrollment = &copy
		s.reg.Enrollments = append(s.reg.Enrollments, &approved)
	}
	if err := s.reg.save(s.cfg.registryPath()); err != nil {
		if allow {
			s.reg.Enrollments = s.reg.Enrollments[:len(s.reg.Enrollments)-1]
		}
		s.reg.Requests = append(s.reg.Requests, r)
		return ActionRequest{}, err
	}
	s.emit(Event{Type: "request.answered", Request: r.ID, Status: decision, Text: text})
	s.saveLocked()
	return *r, nil
}

// Tick handles activation, a restart while waiting, and the exclusive
// approval deadline. Consume durably before the first setup login.
func (s *Server) enrollmentsLocked() {
	ca := s.cfg.SSH
	if ca == nil {
		return
	}
	for i, r := range s.reg.Enrollments {
		e := r.Enrollment
		if e == nil {
			continue
		}
		mgr, err := s.enrollmentManager()
		switch {
		case !ca.Now().Before(e.Deadline):
			err = errors.New("SSH enrollment approval expired. Confirm the target again")
		case !ca.Signer(e.Actor):
			err = errors.New("signing phone no longer authorized")
		case err == nil:
			if _, wait := ca.Current(e.Server, e.CA); wait != nil {
				continue
			}
		}
		prev := s.reg.Enrollments
		s.reg.Enrollments = append(prev[:i:i], prev[i+1:]...)
		if s.reg.save(s.cfg.registryPath()) != nil {
			s.reg.Enrollments = prev
			return
		}
		if err != nil {
			_ = ca.RecordMachine("expired or revoked", e.Actor, e.ID, e.Name, e.User+"@"+e.Host, e.Fingerprint, e.SetupFingerprint)
			s.emit(Event{Type: "request.answered", Request: r.ID, Status: "failed", Text: e.Name + ": " + err.Error()})
			return
		}
		s.launches.Add(1)
		go func() {
			defer s.launches.Done()
			if err := mgr.EnrollApproved(*e); err != nil {
				s.mu.Lock()
				defer s.mu.Unlock()
				s.emit(Event{Type: "request.answered", Request: r.ID, Status: "failed", Text: fmt.Sprintf("%s: %v", e.Name, err)})
				s.saveLocked()
			}
		}()
		return
	}
}

func (s *Server) enrollmentRoutes(handle func(string, right, http.HandlerFunc)) {
	handle("POST /machine-enrollments", owner, func(w http.ResponseWriter, r *http.Request) {
		var in machines.AddRequest
		if !decode(w, r, &in) {
			return
		}
		m, err := s.enrollmentManager()
		if err != nil {
			reply(w, nil, err)
			return
		}
		e, err := m.StageOwner(r.Context(), in, callerOf(r).Device)
		reply(w, e, err)
	})
	handle("POST /machine-enrollments/{id}/{operation}", owner, func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Fingerprint string
			Added       bool
		}
		if !decode(w, r, &in) {
			return
		}
		m, err := s.enrollmentManager()
		if err != nil {
			reply(w, nil, err)
			return
		}
		committed, err := m.OwnerDecision(r.Context(), r.PathValue("id"), callerOf(r).Device, r.PathValue("operation"), in.Fingerprint, in.Added)
		reply(w, map[string]bool{"committed": committed}, err)
	})
}
