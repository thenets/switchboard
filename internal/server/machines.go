package server

// Sessions on remote machines (docs/machines.md). The machines package
// keeps each machine connected and hands back every journal record; this
// file stores them exactly once and keeps sessions stale, never failed,
// while their machine is away.

import (
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"switchboard/internal/agent"
	"switchboard/internal/machines"
	"switchboard/internal/node"
	"switchboard/internal/sshca"
)

// MachineHub is the remote machines (internal/machines.Manager, through Hub).
type MachineHub interface {
	MachineHost(name string) Host
	Known(name string) bool
	Online(name string) bool
	State(name string) (string, time.Time)
	Exe(name string) string
	HasAgent(name, agent string) error
	CheckDir(name, dir, agent string) (string, error)
	Folders(name string) ([]node.Folder, error)
	GitClone(name, repo, channel string) (dir, branch string, err error)
	GitMerge(name, repo, dir, branch string) (string, error)
	GitRemove(name, repo, dir, branch string) (string, error)

	List() []machines.View
	ListMain() []machines.MainView
	Get(name string) (machines.View, error)
	Add(req machines.AddRequest) (machines.View, error)
	Edit(name string, req machines.EditRequest) (machines.View, error)
	Trust(name, fingerprint string) (machines.View, error)
	Check(name string, timeout time.Duration) (machines.View, error)
	Ack(name, id string) (machines.View, error)
	Remove(name string, uninstall, deleteLogs bool) error
	Suggestions() []machines.Suggestion
}

type hub struct{ *machines.Manager }

func (h hub) MachineHost(name string) Host { return h.Manager.Host(name) }

// Hub adapts a machines.Manager for Config.Machines.
func Hub(m *machines.Manager) MachineHub { return hub{m} }

var errNoMachines = fmt.Errorf("this server has no remote machines set up")

// hostFor is the host a session's terminal lives on.
func (s *Server) hostFor(sess *Session) Host { return s.hostOn(sess.Machine) }

func (s *Server) hostOn(machine string) Host {
	if machine == "" || s.cfg.Machines == nil {
		return s.cfg.Host
	}
	return s.cfg.Machines.MachineHost(machine)
}

// machineOnline says whether a session's machine is attached ("" is).
func (s *Server) machineOnline(machine string) bool {
	return machine == "" || (s.cfg.Machines != nil && s.cfg.Machines.Online(machine))
}

// decorate fills in a session copy's stale mark for the API.
func (s *Server) decorate(sess *Session) {
	sess.Incidents = s.watchdogIncidentsLocked(sess)
	if sess.Mode == "" {
		sess.Mode = ModeTerminal // from before modes existed
	}
	if sess.Machine == "" || s.cfg.Machines == nil || !sess.live() || sess.MachineRemoved {
		return
	}
	if err := s.credentialError(sess.Machine); err != nil {
		sess.Stale = true
		sess.SSHError = err.Error()
		var expired sshca.Expired
		if errors.As(err, &expired) {
			sess.ErrorCode = expired.Code()
		}
	}
	st, last := s.cfg.Machines.State(sess.Machine)
	if st != machines.StateOnline {
		sess.Stale = true
	}
	if !last.IsZero() {
		sess.LastHeard = &last
	}
}

// checkMachine refuses a session on a machine that can't take it now.
func (s *Server) checkMachine(agentName, machine, dir string) (string, error) {
	if s.cfg.Machines == nil {
		return "", errNoMachines
	}
	if !s.cfg.Machines.Known(machine) {
		return "", fmt.Errorf("no machine %q", machine)
	}
	if err := s.credentialError(machine); err != nil {
		return "", err
	}
	if !s.cfg.Machines.Online(machine) {
		st, _ := s.cfg.Machines.State(machine)
		return "", fmt.Errorf("%s is not connected (%s): a session can't start on a machine the server can't reach", machine, st)
	}
	if err := s.cfg.Machines.HasAgent(machine, agentName); err != nil {
		return "", err
	}
	return s.cfg.Machines.CheckDir(machine, dir, agentName)
}

// ---- machines.Sink ----

// MachineSeqs lists the sessions on machine whose records are still wanted.
func (s *Server) MachineSeqs(machine string) map[string]uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]uint64{}
	for _, sess := range s.reg.Sessions {
		if sess.Machine == machine && !sess.NodeDone && !sess.MachineRemoved && !sess.PendingStart && !sess.Launching {
			out[sess.Terminal] = sess.NodeSeq
		}
	}
	return out
}

func (s *Server) machineSessionLocked(machine, terminal string) *Session {
	for _, sess := range s.reg.Sessions {
		if sess.Machine == machine && sess.Terminal == terminal && !sess.MachineRemoved {
			return sess
		}
	}
	return nil
}

// MachineRecords stores a session's records: output to its log, replies
// as spoken answers, its end. A record at or below the stored seq was
// stored already and is skipped.
func (s *Server) MachineRecords(machine, terminal string, recs []node.Record) uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.machineSessionLocked(machine, terminal)
	if sess == nil {
		var max uint64
		for _, r := range recs {
			max = r.Seq
		}
		return max // nobody wants them: let sb-node trim
	}
	var logf *os.File
	defer func() {
		if logf != nil {
			_ = logf.Close()
		}
	}()
	for _, r := range recs {
		if r.Seq <= sess.NodeSeq {
			continue
		}
		switch r.Kind {
		case node.KindOut:
			data := sess.logFilter.Filter(string(r.Data))
			if s.rotateMachineLogLocked(sess, len(data)) && logf != nil {
				_ = logf.Close() // that file is terminal.log.1 now
				logf = nil
			}
			if logf == nil {
				if err := ensureDir(sess.Log); err == nil {
					logf, _ = os.OpenFile(sess.Log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
				}
			}
			if logf != nil {
				if n, err := logf.WriteString(data); err == nil {
					sess.NodeLogBytes += int64(n)
				}
			}
		case node.KindSpeak:
			if sess.live() {
				s.speakLocked(sess, Reply{Text: r.Text})
			}
		case node.KindExit:
			sess.NodeDone = true
			if sess.live() {
				why := "agent exited"
				switch r.Reason {
				case node.ReasonRestarted:
					why = "ended: " + machine + " restarted"
				case node.ReasonDaemon:
					why = "ended: Switchboard's layer on " + machine + " stopped"
				case node.ReasonStopped:
					why = "session stopped"
				}
				if r.Reason == node.ReasonRestarted || r.Reason == node.ReasonDaemon {
					s.endSession(sess, SessLost, r.Code, TaskLost, why)
					if !r.Time.IsZero() {
						sess.ActiveAt, sess.Updated = r.Time, r.Time
					}
				} else if r.Reason == node.ReasonStopped {
					s.endSession(sess, SessExited, r.Code, TaskFailed, why)
				} else {
					s.endObservedSession(sess, SessExited, r.Code, TaskFailed, why)
				}
			}
		case node.KindLost:
			s.emit(Event{Type: "machine.history_lost", Session: sess.ID,
				Text: "some terminal history from " + machine + " was lost while it was away"})
		}
		sess.NodeSeq = r.Seq
	}
	s.saveLocked()
	return sess.NodeSeq
}

// MachineGone ends sessions no daemon on the machine knows: their record
// there is gone too.
func (s *Server) MachineGone(machine string, terminals []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range terminals {
		sess := s.machineSessionLocked(machine, t)
		if sess == nil {
			continue
		}
		sess.NodeDone = true
		if sess.live() {
			s.endObservedSession(sess, SessLost, "", TaskLost, "its record on "+machine+" is gone")
		}
	}
	s.saveLocked()
}

// MachineEvent tells subscribers (the main session included) about a
// machine: lost once, back once, other changes as they come.
func (s *Server) MachineEvent(machine, kind, text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.emit(Event{Type: "machine." + kind, Status: machine, Text: text})
	s.saveLocked()
}

// truncateMachineLogs cuts each machine session's log back to what the
// registry says was stored (a crash between writing and saving).
func (s *Server) truncateMachineLogsLocked() {
	for _, sess := range s.reg.Sessions {
		if sess.Machine == "" || sess.NodeDone {
			continue
		}
		if st, err := os.Stat(sess.Log); err == nil && st.Size() > sess.NodeLogBytes {
			_ = os.Truncate(sess.Log, sess.NodeLogBytes)
		}
	}
}

// RemoveMachine takes a machine off the server (§2.2): with uninstall,
// its sessions are stopped there and its layer removed (and with
// deleteLogs, its folder). Its sessions here stay in the history, marked
// "machine removed"; its channels are archived.
func (s *Server) RemoveMachine(name string, uninstall, deleteLogs bool) error {
	if s.cfg.Machines == nil {
		return errNoMachines
	}
	if err := s.cfg.Machines.Remove(name, uninstall, deleteLogs); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, ch := range s.reg.Channels {
		if ch.Machine != name || ch.Archived {
			continue
		}
		s.failChannelTasksLocked(ch.ID, "machine removed")
		for _, p := range s.reg.Plans {
			if p.Channel == ch.ID && !p.Paused {
				p.Paused, p.PausedWhy = true, "machine removed"
			}
		}
		ch.Archived = true
		s.emit(Event{Type: "channel.archived", Channel: ch.ID, Text: ch.Name})
	}
	for _, sess := range s.reg.Sessions {
		if sess.Machine != name || sess.MachineRemoved {
			continue
		}
		if sess.live() {
			sess.PendingStart = false
			s.endSession(sess, SessExited, "", TaskFailed, "machine removed")
		}
		sess.MachineRemoved, sess.NodeDone = true, true
	}
	s.emit(Event{Type: "machine.removed", Status: name, Text: name + ": removed"})
	s.saveLocked()
	return nil
}

// launchOnMachine starts a session through the machine's sb-node, directly as
// its SSH user. With remote MCP enabled, a channel session receives only the
// pinned broker address and its own session credential for making MCP calls.
func (s *Server) launchOnMachine(sess *Session, def *agent.Def) error {
	if s.cfg.Machines == nil {
		return errNoMachines
	}
	if err := ensureDir(sess.Log); err != nil {
		return err
	}
	exe := s.cfg.Machines.Exe(sess.Machine)
	argv := make([]string, len(def.Command))
	for i, a := range def.Command {
		argv[i] = strings.ReplaceAll(a, ExePlaceholder, exe)
	}
	env := map[string]string{}
	if s.mcp != nil && s.cfg.MCPWorkerURL != "" && sess.Channel != "" && s.cfg.AgentEnv != nil && s.cfg.Auth != nil {
		token := s.cfg.AgentEnv(sess.ID)["SWITCHBOARD_TOKEN"]
		if pin := s.pin(); pin != "" && token == s.cfg.Auth.AgentToken(sess.ID) {
			env = map[string]string{
				"SWITCHBOARD_MCP_URL":   s.cfg.MCPWorkerURL,
				"SWITCHBOARD_MCP_PIN":   pin,
				"SWITCHBOARD_MCP_TOKEN": token,
			}
		}
	}
	return s.hostFor(sess).Start(sess.Terminal, sess.Dir, env, argv, sess.Log)
}

// markWaitingLocked notes on a stale session's queued tasks that they wait
// for its machine; they go out, in order, when it is back.
func (s *Server) markWaitingLocked(sess *Session) {
	note := "waiting for " + sess.Machine
	for _, t := range s.reg.Tasks {
		if t.Session == sess.ID && t.Status == TaskQueued && t.Note != note {
			t.Note = note
			s.emit(Event{Type: "task.waiting", Session: sess.ID, Task: t.ID, Status: t.Status, Text: note})
		}
	}
}

// deliveryLostLocked handles a delivery cut short because the machine
// can't be reached. Nothing typed: the task goes back to the queue and
// waits for the machine; its paste carries the task's ID as a once-key,
// so if the text did get there before the answer was lost, delivering it
// again types nothing twice. Typed but not submitted (or a resubmit): it
// stays running and the submit key is pressed once the machine answers
// again, unless the agent is already working.
func (s *Server) deliveryLostLocked(d dispatch, err error) {
	for _, t := range s.reg.Tasks {
		if t.ID != d.task || !t.open() {
			continue
		}
		t.DeliveryUncertain = true
		if d.text != "" && !d.pasted {
			t.Status, t.Started = TaskQueued, nil
			t.Note = "waiting for " + d.machine
			for _, sess := range s.reg.Sessions {
				if sess.ID != t.Session {
					continue
				}
				if d.primed {
					sess.Primed = false
				}
				if sess.Status == SessBusy {
					sess.Status = SessIdle
				}
			}
			s.emit(Event{Type: "task.waiting", Session: t.Session, Task: t.ID, Status: t.Status, Text: t.Note})
		} else {
			t.lastSubmit, t.SubmitLost = time.Time{}, true
		}
		log.Printf("switchboard: task %s on %s: delivery cut short, it waits: %v", t.ID, d.machine, err)
		return
	}
}
