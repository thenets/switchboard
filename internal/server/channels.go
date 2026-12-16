package server

// Channels and their task queues (TN-484, docs/channels.md).
//
// A channel is a topic with its own folder (a local clone of a repo, or the
// folder itself) and at most one live worker session. Tasks sent to it wait
// in its queue, without a session, until the dispatcher (run from Tick)
// gives them one: one task at a time per channel.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"switchboard/internal/agent"
	"switchboard/internal/auth"
	"switchboard/internal/node"
)

// Channel is one sub-channel under main.
type Channel struct {
	WorkGeneration uint64 `json:"work_generation,omitempty"`
	ID             string `json:"id"`
	Name           string `json:"name"`
	Topic          string `json:"topic,omitempty"`
	Repo           string `json:"repo"`             // the project folder on the Mac
	Dir            string `json:"dir"`              // where its worker works: a clone of Repo, or Repo
	Branch         string `json:"branch,omitempty"` // the clone's branch ("" = no clone)
	Agent          string `json:"agent"`
	// Machine is the remote machine it works on ("" = this server); its
	// clone is made there (docs/machines.md §7).
	Machine string `json:"machine,omitempty"`
	// Luiz's standing instructions for the channel's worker, sent ahead of
	// each task; and how the channel looks in the app (an SF Symbol name or
	// "check", and an RRGGBB colour). Set with UpdateChannel.
	Instructions string `json:"instructions,omitempty"`
	Icon         string `json:"icon,omitempty"`
	Color        string `json:"color,omitempty"`
	// Pending: the main session asked for it and Luiz has not answered.
	Pending   bool      `json:"pending,omitempty"`
	Archived  bool      `json:"archived,omitempty"`
	CreatedBy string    `json:"created_by,omitempty"`
	Created   time.Time `json:"created"`
}

// ChannelView is a channel as GET /channels shows it.
type ChannelView struct {
	Channel
	Status  string `json:"status"`
	Summary string `json:"summary,omitempty"`
	Queued  int    `json:"queued"`
	// Owner only: the running task and the live session.
	Running *Task  `json:"running,omitempty"`
	Session string `json:"session,omitempty"`
}

// Task origins.
const (
	OriginLuiz     = "luiz"
	OriginMain     = "main"
	OriginSchedule = "schedule"
	OriginEvent    = "event"
)

// Session policies (Settings.SessionPolicy): which session a channel task gets.
const (
	PolicyAuto     = "auto"     // main decides for what it routes; Luiz's messages continue
	PolicyContinue = "continue" // always the live session (scheduled runs still start fresh)
	PolicyNew      = "new"      // always a fresh session
)

// Channel statuses.
const (
	ChanPending  = "pending"
	ChanArchived = "archived"
	ChanWaiting  = "waiting"
	ChanBusy     = "busy"
	ChanDone     = "done"
	ChanFailed   = "failed"
	ChanIdle     = "idle"
)

// Notes that end tasks on Luiz's say-so: never retried.
const (
	noteStopped  = "stopped by Luiz"
	noteArchived = "channel archived"
	noteDenied   = "Luiz denied the channel"
)

var channelNameRe = regexp.MustCompile(`^[a-z0-9-]{1,32}$`)

var (
	channelIconRe  = regexp.MustCompile(`^[a-z0-9]+(\.[a-z0-9]+)*$`)
	channelColorRe = regexp.MustCompile(`^[0-9A-Fa-f]{6}$`)
)

// instructionsMax caps a channel's instructions (they go with every task).
const instructionsMax = 4000

// errNoRoom marks a start refused for lack of memory: the task waits.
var errNoRoom = errors.New("no room")

const summaryMax = 140

func (c Config) channelsDir() string {
	if c.ChannelsDir != "" {
		return c.ChannelsDir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "projects", ".switchboard-channels")
}

// ---- channels ----

// CreateChannel makes a channel on folder. A git repo gets a local clone on
// branch sb/<name>; any other folder is used as is (the channel shares it).
// The main session's request waits for Luiz under main_starts_workers=ask.
func (s *Server) CreateChannel(name, folder, topic, agentName string, caller auth.Caller) (Channel, error) {
	return s.CreateChannelOn(name, folder, topic, agentName, "", caller)
}

// CreateChannelOn is CreateChannel on a remote machine ("" = this server):
// the folder is on that machine and so is the clone (docs/machines.md §7).
func (s *Server) CreateChannelOn(name, folder, topic, agentName, machine string, caller auth.Caller) (Channel, error) {
	if !channelNameRe.MatchString(name) || name == "main" || name == "all" {
		return Channel{}, fmt.Errorf("a channel name is 1 to 32 of a-z, 0-9 and -, and not main or all: %q", name)
	}
	if isThisServer(machine) {
		machine = ""
	}
	if caller.Role == auth.Main {
		if agentName == "" {
			agentName = "project"
		}
		if machine != "" {
			return Channel{}, fmt.Errorf("Main can create channels on the local Mac. %s", brokerHint)
		}
	}
	folder = filepath.Clean(folder)
	var def *agent.Def
	if agentName == "project" || caller.Role == auth.Main {
		if machine != "" {
			return Channel{}, errors.New("verified project actions require a local project")
		}
		project, err := s.configuredProject(folder)
		if err != nil {
			return Channel{}, err
		}
		folder = project
		if agentName != "project" {
			picked, err := s.pickHarness(agentName, "")
			if err != nil {
				return Channel{}, err
			}
			if !known(picked) {
				return Channel{}, guardedTextError()
			}
			agentName = picked
		}
	} else {
		// Use the named harness or the machine's default.
		picked, err := s.pickHarness(agentName, machine)
		if err != nil {
			return Channel{}, err
		}
		agentName = picked
		def = s.cfg.Agents[agentName]
		if def == nil || def.IsMain() {
			return Channel{}, fmt.Errorf("unknown worker agent %q (have: %s)", agentName, strings.Join(agent.Names(s.cfg.Agents), ", "))
		}
		if err := s.checkHarnessReady(agentName, machine, false); err != nil {
			return Channel{}, err
		}
		if machine != "" {
			d, err := s.checkMachine(agentName, machine, folder)
			if err != nil {
				return Channel{}, err
			}
			folder = d
		} else if err := s.checkPlace(def, "", folder); err != nil {
			return Channel{}, err
		}
	}
	ch := &Channel{ID: newID("c"), Name: name, Topic: strings.TrimSpace(topic), Repo: folder, Dir: folder,
		Agent: agentName, Machine: machine, Created: time.Now(), CreatedBy: OriginLuiz}
	if caller.Role == auth.Main {
		ch.CreatedBy = OriginMain
		if strings.HasPrefix(folder+"/", s.cfg.channelsDir()+"/") || (machine != "" && inMachineClones(folder)) {
			return Channel{}, errors.New("a channel's folder is another channel's clone")
		}
	}
	if def != nil && machine == "" && isGitRepo(folder) {
		ch.Dir = filepath.Join(s.cfg.channelsDir(), filepath.Base(folder)+"-"+name)
		ch.Branch = "sb/" + name
		if def.Container != nil && !s.hostWorker(def) && s.cfg.Sandbox != nil {
			if err := s.cfg.Sandbox.CheckProjectDir(ch.Dir); err != nil {
				return Channel{}, fmt.Errorf("the channel's clone %s: %w", ch.Dir, err)
			}
		}
	}

	s.chanMu.Lock() // one create or delete at a time: names stay unique
	defer s.chanMu.Unlock()
	s.mu.Lock()
	for _, o := range s.reg.Channels {
		if o.Name == name {
			s.mu.Unlock()
			return Channel{}, fmt.Errorf("a channel is already named %q", name)
		}
	}
	if caller.Role == auth.Main && agentName != "project" {
		if err := s.mainRestrictedCodexLocked(); err != nil {
			s.mu.Unlock()
			return Channel{}, err
		}
	}
	if caller.Role == auth.Main && s.settingsLocked().MainStartsWorkers == StartAsk {
		ch.Pending = true
		s.reg.Channels = append(s.reg.Channels, ch)
		s.emit(Event{Type: "channel.prompt", Channel: ch.ID, Status: "create",
			Text: mainChannelPrompt(ch)})
		s.saveLocked()
		s.mu.Unlock()
		return *ch, nil
	}
	s.mu.Unlock()

	if err := s.makeClone(ch); err != nil {
		return Channel{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reg.Channels = append(s.reg.Channels, ch)
	s.emit(Event{Type: "channel.created", Channel: ch.ID, Text: ch.Name})
	s.saveLocked()
	return *ch, nil
}

func mainChannelPrompt(ch *Channel) string {
	text := fmt.Sprintf("The main session wants a channel %q on %s (%s).", ch.Name, ch.Dir, ch.Agent)
	if ch.Agent != "project" && ch.Agent != "codex" {
		text += " Main assignments for this channel use restricted Codex after assignment review."
	}
	return text
}

// ChannelUpdate is what UpdateChannel changes: a nil field keeps its value,
// an empty one clears it.
type ChannelUpdate struct {
	Instructions *string `json:"instructions"`
	Icon         *string `json:"icon"`
	Color        *string `json:"color"`
}

// UpdateChannel sets a channel's instructions, icon and colour.
func (s *Server) UpdateChannel(ref string, in ChannelUpdate) (Channel, error) {
	if in.Instructions != nil {
		v := strings.TrimSpace(*in.Instructions)
		if n := len([]rune(v)); n > instructionsMax {
			return Channel{}, fmt.Errorf("instructions are at most %d characters, not %d", instructionsMax, n)
		}
		in.Instructions = &v
	}
	if in.Icon != nil && *in.Icon != "" && (len(*in.Icon) > 64 || !channelIconRe.MatchString(*in.Icon)) {
		return Channel{}, fmt.Errorf("an icon is a symbol name like folder or chart.bar, not %q", *in.Icon)
	}
	if in.Color != nil && *in.Color != "" && !channelColorRe.MatchString(*in.Color) {
		return Channel{}, fmt.Errorf("a colour is six hex digits (RRGGBB), not %q", *in.Color)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ch, err := s.findChannelLocked(ref)
	if err != nil {
		return Channel{}, err
	}
	if in.Instructions != nil {
		ch.Instructions = *in.Instructions
	}
	if in.Icon != nil {
		ch.Icon = *in.Icon
	}
	if in.Color != nil {
		ch.Color = strings.ToUpper(*in.Color)
	}
	s.emit(Event{Type: "channel.updated", Channel: ch.ID, Text: ch.Name})
	s.saveLocked()
	return *ch, nil
}

// channelInstructionsLocked is what goes ahead of a channel task's text:
// the channel's instructions, marked, or "".
func (s *Server) channelInstructionsLocked(t *Task) string {
	if t.Channel == "" {
		return ""
	}
	ch, err := s.findChannelLocked(t.Channel)
	if err != nil || ch.Instructions == "" {
		return ""
	}
	return "[#" + ch.Name + " channel instructions: follow them for this task]\n" +
		ch.Instructions + "\n[end of channel instructions]\n\n"
}

// AnswerChannel approves or denies a channel the main session asked for.
func (s *Server) AnswerChannel(ref string, allow bool) (Channel, error) {
	s.chanMu.Lock()
	defer s.chanMu.Unlock()
	s.mu.Lock()
	ch, err := s.findChannelLocked(ref)
	if err == nil && !ch.Pending {
		err = fmt.Errorf("channel %s is not waiting for an answer", ch.Name)
	}
	if err != nil {
		s.mu.Unlock()
		return Channel{}, err
	}
	if !allow {
		s.failChannelTasksLocked(ch.ID, noteDenied)
		s.removeChannelLocked(ch.ID)
		s.emit(Event{Type: "channel.denied", Channel: ch.ID, Text: ch.Name})
		s.saveLocked()
		s.mu.Unlock()
		return *ch, nil
	}
	if ch.CreatedBy == OriginMain {
		if ch.Machine != "" || ch.Branch != "" || ch.Dir != ch.Repo || (ch.Agent != "project" && !known(ch.Agent)) {
			s.mu.Unlock()
			return Channel{}, guardedTextError()
		}
		if _, err := s.configuredProject(ch.Dir); err != nil {
			s.mu.Unlock()
			return Channel{}, err
		}
		if ch.Agent != "project" {
			if err := s.mainRestrictedCodexLocked(); err != nil {
				s.mu.Unlock()
				return Channel{}, err
			}
		}
	}
	work := *ch
	s.mu.Unlock()
	if err := s.makeClone(&work); err != nil {
		return Channel{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ch.Dir, ch.Branch = work.Dir, work.Branch
	ch.Pending = false
	s.emit(Event{Type: "channel.created", Channel: ch.ID, Text: ch.Name, Status: "allow"})
	s.saveLocked()
	return *ch, nil
}

// Channels lists channels, oldest first. The main role sees no archived
// channel and nothing of their conversations.
func (s *Server) Channels(caller auth.Caller) []ChannelView { return s.ChannelsWith(caller, false) }

// ChannelsWith is Channels; archived also shows the main role the archived
// channels (by name and status, to re-open one).
func (s *Server) ChannelsWith(caller auth.Caller, archived bool) []ChannelView {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []ChannelView{}
	for _, ch := range s.reg.Channels {
		if caller.Role == auth.Main && ch.Archived && !archived {
			continue
		}
		out = append(out, s.channelViewLocked(ch, caller.Role == auth.Owner))
	}
	return out
}

// ChannelInfo is one channel.
func (s *Server) ChannelInfo(ref string, caller auth.Caller) (ChannelView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ch, err := s.findChannelLocked(ref)
	if err != nil || (caller.Role == auth.Main && ch.Archived) {
		return ChannelView{}, fmt.Errorf("no channel %q", ref)
	}
	return s.channelViewLocked(ch, caller.Role == auth.Owner), nil
}

func (s *Server) channelViewLocked(ch *Channel, full bool) ChannelView {
	v := ChannelView{Channel: *ch}
	v.Status, v.Summary = s.channelViewStatusLocked(ch, full)
	for _, t := range s.reg.Tasks {
		if t.Channel == ch.ID && t.Status == TaskQueued && t.Session == "" {
			v.Queued++
		}
	}
	if full {
		if t := s.channelRunningLocked(ch.ID); t != nil {
			c := *t
			v.Running = &c
		}
		if sess := s.channelSessionLocked(ch.ID); sess != nil {
			v.Session = sess.ID
		}
	}
	return v
}

// SendChannel queues a task on a channel. mode is auto, continue or fresh;
// why is the main session's reason for routing it here.
func (s *Server) SendChannel(ref, text, mode, why string, caller auth.Caller) (Task, error) {
	return s.sendChannel(ref, text, mode, why, caller, nil, "")
}

// SendChannelSpoken is SendChannel for words Luiz said: the cleanup fixes
// misheard words first (cleanup.go), outside the lock, with the channel's
// conversation as context, and the task keeps what was heard.
func (s *Server) SendChannelSpoken(ref, text, mode, why string, caller auth.Caller) (Task, error) {
	return s.sendChannelSpoken(ref, text, mode, why, caller, "", false, false)
}

// sendChannelSpoken: plan, when set, makes the message part of that
// task's conversation (plantools.go); conversation marks a turn of a voice
// conversation.
func (s *Server) sendChannelSpoken(ref, text, mode, why string, caller auth.Caller, plan string, conversation, interrupted bool) (Task, error) {
	text = strings.TrimSpace(text)
	if err := checkChannelSend(text, mode); err != nil {
		return Task{}, err
	}
	s.mu.Lock()
	if conversation && caller.Role == auth.Owner {
		profile := s.profileLocked()
		if ch, err := s.findChannelLocked(ref); err == nil && !ch.Archived && !ch.Pending {
			if IsVoiceGoodbye(text, profile.Name, profile.CallMe) {
				now := s.now()
				task := &Task{ID: newID("t"), Channel: ch.ID, Plan: plan, Origin: OriginLuiz, Text: text,
					Status: TaskRunning, Created: now, Started: &now, Voice: true, Conversation: true}
				s.reg.Tasks = append(s.reg.Tasks, task)
				s.endChannelConversationLocked(task)
				finished := *task
				s.mu.Unlock()
				return finished, nil
			}
			if line := voiceCallEndClarification(text, profile.Name, profile.CallMe); line != "" {
				task := s.voiceStatusReplyLocked("", ch.ID, plan, text, line)
				s.saveLocked()
				s.mu.Unlock()
				return task, nil
			}
			if IsStatusQuestion(text, profile.Name, profile.CallMe, ch.Name) {
				if line := s.watchdogChannelStatusLocked(ch.ID, plan); line != "" {
					task := s.voiceStatusReplyLocked("", ch.ID, plan, text, line)
					s.saveLocked()
					s.mu.Unlock()
					return task, nil
				}
			}
		}
	}
	if ack, _ := channelAcknowledgment(text); ack != "" && caller.Role == auth.Owner && s.cfg.ChannelAssistant != nil {
		s.mu.Unlock()
		return s.sendChannel(ref, text, mode, why, caller, &spoken{raw: text, conversation: conversation, interrupted: interrupted}, plan)
	}
	key := s.vocabKeyLocked("", ref)
	swapped := s.vocabSwapLocked(key, text) // known mishearings (vocab.go)
	var in *CleanupInput
	if ch, err := s.findChannelLocked(ref); err == nil && !ch.Archived && s.cleanupOnLocked() {
		in = s.cleanupInputLocked(swapped, ch.ID, "")
	}
	s.mu.Unlock()
	cleaned := swapped
	if in != nil {
		cleaned = s.cleanVoice(in)
	}
	t, err := s.sendChannel(ref, cleaned, mode, why, caller, &spoken{raw: text, conversation: conversation, interrupted: interrupted}, plan)
	if err == nil {
		s.vocabSpoken(key, text, swapped, cleaned)
	}
	return t, err
}

func checkChannelSend(text, mode string) error {
	if text == "" {
		return errors.New("empty message")
	}
	switch mode {
	case "", PolicyAuto, PolicyContinue, "fresh":
		return nil
	}
	return fmt.Errorf("mode must be auto, continue or fresh, not %q", mode)
}

func (s *Server) sendChannel(ref, text, mode, why string, caller auth.Caller, sp *spoken, plan string) (Task, error) {
	text = strings.TrimSpace(text)
	if err := checkChannelSend(text, mode); err != nil {
		return Task{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ch, err := s.findChannelLocked(ref)
	if err != nil {
		return Task{}, err
	}
	if ch.Archived {
		return Task{}, fmt.Errorf("channel %s is archived", ch.Name)
	}
	t := &Task{ID: newID("t"), Channel: ch.ID, Text: text, Status: TaskQueued, Created: time.Now(),
		Origin: OriginLuiz, Fresh: mode == "fresh", Route: strings.TrimSpace(why)}
	if caller.Role == auth.Main {
		t.Origin, t.MainTurn, t.MainOp = OriginMain, caller.MainTurn, caller.MainOp
		s.jobHandoffLocked(ch.ID, ch.Name) // a voice job follows it (pacing.go)
	}
	if mode == PolicyContinue {
		if sess := s.channelSessionLocked(ch.ID); sess != nil {
			t.Continues = sess.ID
		}
	}
	sp.mark(t)
	t.Plan = plan
	if caller.Role == auth.Owner && s.cfg.ChannelAssistant != nil {
		if ch.Pending {
			return Task{}, errors.New("approve the channel before sending messages")
		}
		t.OwnerDevice = caller.Device
		s.startAssistantLocked(ch, t)
		return *t, nil
	}
	if reviewed, err := s.reviewMainChannelLocked(ch, t); reviewed {
		return *t, err
	}
	s.queueLocked(t)
	return *t, nil
}

func (s *Server) queueLocked(t *Task) {
	s.reg.Tasks = append(s.reg.Tasks, t)
	text := t.Text
	if t.Route != "" {
		text += " (routed: " + t.Route + ")"
	}
	s.emit(Event{Type: "task.queued", Channel: t.Channel, Task: t.ID, Status: t.Status, Text: text})
	s.saveLocked()
}

// StopChannel kills the channel's session and fails its running task
// "stopped by Luiz"; the queue goes on with a new session, so nothing the
// old one says leaks into the next task.
func (s *Server) StopChannel(ref string) error {
	return s.stopChannel(ref, nil, false)
}

func (s *Server) stopChannel(ref string, expected *string, idle bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ch, err := s.findChannelLocked(ref)
	if err != nil {
		return err
	}
	if expected != nil {
		if idle {
			_, err = s.channelReplaceableLocked(ch, *expected)
		} else {
			_, err = s.channelSessionExpectedLocked(ch.ID, *expected)
		}
		if err != nil {
			return err
		}
	}
	if t := s.channelRunningLocked(ch.ID); t != nil && t.ProjectJob != nil {
		if err := s.cancelProjectJobLocked(t, noteStopped); err != nil {
			return err
		}
	}
	for _, sess := range s.reg.Sessions {
		if sess.Channel == ch.ID && sess.live() {
			s.killLocked(sess, TaskFailed, noteStopped)
		} else if sess.Channel == ch.ID && s.recoverableLocked(sess) {
			sess.Status = SessExited
		}
	}
	s.saveLocked()
	return nil
}

// ArchiveChannel stops the channel's session, pauses its schedules, fails
// its queued tasks and hides it from the main session. The clone stays.
func (s *Server) ArchiveChannel(ref string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ch, err := s.findChannelLocked(ref)
	if err != nil {
		return err
	}
	if ch.Pending {
		return fmt.Errorf("channel %s waits for an answer: approve or deny it", ch.Name)
	}
	if t := s.channelRunningLocked(ch.ID); t != nil && t.ProjectJob != nil {
		if err := s.cancelProjectJobLocked(t, noteArchived); err != nil {
			return err
		}
	}
	for _, sess := range s.reg.Sessions {
		if sess.Channel == ch.ID && sess.live() {
			s.killLocked(sess, TaskFailed, noteArchived)
		} else if sess.Channel == ch.ID && s.recoverableLocked(sess) {
			sess.Status = SessExited
		}
	}
	s.failChannelTasksLocked(ch.ID, noteArchived)
	for _, p := range s.reg.Plans {
		if p.Channel == ch.ID && !p.Paused {
			p.Paused, p.PausedWhy = true, noteArchived
		}
	}
	ch.Archived = true
	s.emit(Event{Type: "channel.archived", Channel: ch.ID, Text: ch.Name})
	s.saveLocked()
	return nil
}

// UnarchiveChannel brings an archived channel back, with the schedules
// archiving paused.
func (s *Server) UnarchiveChannel(ref string) error {
	return s.unarchiveChannel(ref, auth.Caller{Role: auth.Owner})
}

func (s *Server) unarchiveChannel(ref string, caller auth.Caller) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ch, err := s.findChannelLocked(ref)
	if err != nil {
		return err
	}
	if !ch.Archived {
		return fmt.Errorf("channel %s is not archived", ch.Name)
	}
	ch.Archived = false
	for _, p := range s.reg.Plans {
		if p.Channel != ch.ID || !p.Paused || p.PausedWhy != noteArchived {
			continue
		}
		if caller.Role == auth.Main && p.CreatedBy != OriginMain {
			p.PausedWhy = "reopened by Main; Luiz can resume this schedule"
		} else {
			p.Paused, p.PausedWhy = false, ""
		}
	}
	s.emit(Event{Type: "channel.unarchived", Channel: ch.ID, Text: ch.Name})
	s.saveLocked()
	return nil
}

// DeleteChannel removes an archived channel, its schedules and its tasks.
// Its clone goes too, but only if it is clean and its branch has nothing
// the repo lacks; otherwise it refuses and says why. The branch's commits
// stay in the repo if they were fetched.
func (s *Server) DeleteChannel(ref string) error {
	s.chanMu.Lock()
	defer s.chanMu.Unlock()
	s.mu.Lock()
	ch, err := s.findChannelLocked(ref)
	if err == nil && !ch.Archived && !ch.Pending {
		err = fmt.Errorf("archive channel %s before deleting it", ch.Name)
	}
	if err != nil {
		s.mu.Unlock()
		return err
	}
	c := *ch
	s.mu.Unlock()
	if c.Branch != "" && !c.Pending && c.Machine != "" {
		if s.cfg.Machines == nil || !s.cfg.Machines.Known(c.Machine) {
			// The machine was removed: its clone is out of reach.
		} else {
			why, err := s.cfg.Machines.GitRemove(c.Machine, c.Repo, c.Dir, c.Branch)
			if err != nil {
				return err
			}
			if why != "" {
				return fmt.Errorf("not deleting channel %s: %s", c.Name, why)
			}
		}
	} else if c.Branch != "" && !c.Pending {
		why, err := cloneRemovable(c.Repo, c.Dir, c.Branch)
		if err != nil {
			return err
		}
		if why != "" {
			return fmt.Errorf("not deleting channel %s: %s", c.Name, why)
		}
		if err := os.RemoveAll(c.Dir); err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failChannelTasksLocked(c.ID, noteArchived)
	s.removeChannelLocked(c.ID)
	s.emit(Event{Type: "channel.deleted", Channel: c.ID, Text: c.Name})
	s.saveLocked()
	return nil
}

// MergeChannel fetches the channel's branch into its repo and merges it
// (owner only: this is Luiz's approval of the channel's work).
func (s *Server) MergeChannel(ref string) (string, error) {
	s.mu.Lock()
	ch, err := s.findChannelLocked(ref)
	if err == nil && ch.Branch == "" {
		err = fmt.Errorf("channel %s works in %s itself: nothing to merge", ch.Name, ch.Repo)
	}
	if err == nil && ch.Pending {
		err = fmt.Errorf("channel %s has not been approved", ch.Name)
	}
	if err != nil {
		s.mu.Unlock()
		return "", err
	}
	c := *ch
	s.mu.Unlock()
	var out string
	if c.Machine != "" {
		if s.cfg.Machines == nil {
			return "", errNoMachines
		}
		out, err = s.cfg.Machines.GitMerge(c.Machine, c.Repo, c.Dir, c.Branch)
	} else {
		out, err = mergeChannel(c.Repo, c.Dir, c.Branch)
	}
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	s.emit(Event{Type: "channel.merged", Channel: c.ID, Text: out})
	s.saveLocked()
	s.mu.Unlock()
	return out, nil
}

func (s *Server) removeChannelLocked(id string) {
	var chans []*Channel
	for _, ch := range s.reg.Channels {
		if ch.ID != id {
			chans = append(chans, ch)
		}
	}
	s.reg.Channels = chans
	var plans []*Plan
	for _, p := range s.reg.Plans {
		if p.Channel != id && p.Trigger.onChannel() != id {
			plans = append(plans, p)
		}
	}
	s.reg.Plans = plans
	var tasks []*Task
	for _, t := range s.reg.Tasks {
		if t.Channel != id {
			tasks = append(tasks, t)
		}
	}
	s.reg.Tasks = tasks
	delete(s.chanStatus, id)
}

func (s *Server) failChannelTasksLocked(id, note string) {
	for _, p := range s.reg.Plans {
		if p.Channel == id && p.heldSSH() != "" {
			p.SSHHold = ""
			if r := p.activeRun(); r != nil {
				s.endRunLocked(p, r, RunCancelled, note)
			}
		}
	}
	for _, t := range s.reg.Tasks {
		if t.Channel == id && t.open() {
			s.finishLocked(t, TaskFailed, "", note)
		}
	}
}

// ---- tasks by channel ----

// ChannelTasks lists the tasks of one channel ("all": every channel's),
// newest first. Owner only, in the API.
func (s *Server) ChannelTasks(ref string) ([]Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := ""
	if ref != "all" {
		ch, err := s.findChannelLocked(ref)
		if err != nil {
			return nil, err
		}
		id = ch.ID
	}
	out := []Task{}
	for i := len(s.reg.Tasks) - 1; i >= 0; i-- {
		t := s.reg.Tasks[i]
		if t.Channel != "" && (id == "" || t.Channel == id) {
			out = append(out, s.watchdogTaskLocked(t))
		}
	}
	return out, nil
}

// ---- the dispatcher (called from Tick) ----

// dispatchLocked hands each channel's next task a session, enforces
// scheduled runs' time limits and stops idle channel sessions. It returns
// the sessions to launch, outside the lock: docker is slow.
func (s *Server) dispatchLocked(now time.Time) []*Session {
	var launches []*Session
	s.expireDelegationsLocked(now)
	for _, ch := range s.reg.Channels {
		if ch.Archived || ch.Pending {
			continue
		}
		// Protected work never reaches an existing agent or a fresh launch.
		if t := s.nextChannelTaskLocked(ch.ID, now); !s.channelBusyLocked(ch.ID) && t != nil {
			if t.ProjectJob != nil {
				s.projectTaskLocked(t)
				continue
			}
			if s.mainDispatchedLocked(t) && !(t.approvedMainAssignment() && t.Delegation.State == "queued" && s.mainReviewEnabledLocked()) || ch.Agent == "project" {
				s.blockWorkerTaskLocked(t, guardedTextError().Error())
				continue
			}
		}
		if err := s.credentialError(ch.Machine); err != nil {
			for _, t := range s.reg.Tasks {
				if t.Channel == ch.ID && t.Status == TaskQueued && (t.RetryAt == nil || !now.Before(*t.RetryAt)) {
					s.failExpiredLocked(t, ch.Machine, err)
				}
			}
		}
		if !s.machineOnline(ch.Machine) {
			// Its tasks wait for the machine, however long (§7).
			note := "waiting for " + ch.Machine
			for _, t := range s.reg.Tasks {
				if t.Channel == ch.ID && t.Status == TaskQueued && t.Session == "" && t.Note != note {
					t.Note = note
					s.emit(Event{Type: "task.waiting", Channel: ch.ID, Task: t.ID, Status: t.Status, Text: note})
				}
			}
			continue
		}
		sess := s.channelSessionLocked(ch.ID)

		// Over the time limit: the session goes, and the task fails.
		if run := s.channelRunningLocked(ch.ID); run != nil && run.LimitMin > 0 && run.Started != nil &&
			now.Sub(*run.Started) > time.Duration(run.LimitMin)*time.Minute {
			if rs, _ := s.findLocked(run.Session); rs != nil && rs.live() {
				s.killLocked(rs, TaskFailed, fmt.Sprintf("over its time limit (%d min)", run.LimitMin))
			} else {
				s.finishLocked(run, TaskFailed, "", fmt.Sprintf("over its time limit (%d min)", run.LimitMin))
			}
			sess = s.channelSessionLocked(ch.ID)
		}

		if sess != nil && sess.Launching {
			continue
		}
		if s.channelBusyLocked(ch.ID) {
			continue
		}
		t := s.nextChannelTaskLocked(ch.ID, now)
		var lost *Session
		if sess == nil && (t == nil || t.Delegation == nil && !s.wantsFreshLocked(t)) {
			lost = s.lostChannelLocked(ch)
			if lost != nil && s.recoveryNeedsDockerLocked(lost) &&
				(!s.imagesReady() || s.now().Before(s.channelRecoverySandboxRetryAt)) {
				continue
			}
		}
		if t == nil && lost == nil {
			continue
		}
		if sess != nil {
			cont := t.Continues == sess.ID && (s.settingsLocked().SessionPolicy != PolicyNew || t.Run != "")
			if t.Delegation != nil || cont || !s.wantsFreshLocked(t) {
				s.assignLocked(t, sess)
				continue
			}
			// A fresh session replaces the live one, but never under a
			// session that is working or waits on Luiz.
			if sess.Status != SessIdle {
				continue
			}
			s.killLocked(sess, TaskFailed, "replaced by a fresh session")
		}
		worker := ch.Agent
		if t != nil && t.approvedMainAssignment() {
			worker = t.Delegation.Worker
		}
		def := s.cfg.Agents[worker]
		if def == nil {
			why := fmt.Sprintf("could not start: unknown agent %q", worker)
			if lost != nil {
				s.failRecoveryLocked(lost, errors.New(why))
			}
			if t != nil {
				s.finishLocked(t, TaskFailed, "", why)
			}
			continue
		}
		ns := s.newChannelSession(ch, worker, now)
		if lost != nil {
			if err := restoreLaunch(ns, lost, def); err != nil {
				s.failRecoveryLocked(lost, err)
				continue
			}
			// Reserve the channel before launching. Publish the replacement
			// once the attempt runs, since a sandbox outage can defer it.
			lost.RecoveryAttempted, lost.ReplacedBy = true, ns.ID
			s.dirty = true
		}
		s.reg.Sessions = append(s.reg.Sessions, ns)
		if lost == nil {
			s.emitChannelLaunchingLocked(ns)
		}
		if t != nil {
			if lost != nil {
				t.Session = ns.ID
			} else {
				s.assignLocked(t, ns)
			}
		}
		launches = append(launches, ns)
	}
	return launches
}

func (s *Server) wantsFreshLocked(t *Task) bool {
	if t.Run != "" && t.Continues != "" {
		return false // a run's later step: the run's own session
	}
	if t.Origin == OriginSchedule || t.Origin == OriginEvent {
		return true
	}
	switch s.settingsLocked().SessionPolicy {
	case PolicyNew:
		return true
	case PolicyContinue:
		return false
	}
	return t.Fresh
}

func (s *Server) assignLocked(t *Task, sess *Session) {
	if t.StartTries > 0 || strings.HasPrefix(t.Note, "waiting for ") {
		t.Note = ""
	}
	if ch, err := s.findChannelLocked(t.Channel); err == nil {
		ch.WorkGeneration++
		if t.Delegation != nil {
			d := *t.Delegation
			d.Generation = ch.WorkGeneration
			t.Delegation = &d
		}
	}
	if t.Delegation != nil && t.Delegation.Session == "" {
		d := *t.Delegation
		d.Session = sess.ID
		t.Delegation = &d
	}
	t.Session = sess.ID
	s.emit(Event{Type: "task.assigned", Session: sess.ID, Task: t.ID, Status: t.Status})
}

// nextChannelTaskLocked is the oldest queued task of the channel that is due.
func (s *Server) nextChannelTaskLocked(id string, now time.Time) *Task {
	for _, t := range s.reg.Tasks {
		if t.Channel == id && t.Status == TaskQueued && t.Session == "" &&
			(t.RetryAt == nil || !now.Before(*t.RetryAt)) {
			return t
		}
	}
	return nil
}

// channelBusyLocked: a task of the channel is on a session (queued there,
// running or waiting). Direct sends count: they are channel tasks too.
func (s *Server) channelBusyLocked(id string) bool {
	for _, t := range s.reg.Tasks {
		if t.Channel == id && t.open() && (t.Session != "" || t.ProjectJob != nil && t.Status != TaskQueued) {
			return true
		}
	}
	return false
}

func (s *Server) channelRunningLocked(id string) *Task {
	for _, t := range s.reg.Tasks {
		if t.Channel == id && !t.Assistant && (t.Status == TaskRunning || t.Status == TaskWaiting) {
			return t
		}
	}
	return nil
}

// channelSessionLocked is the channel's live session (one at most).
func (s *Server) channelSessionLocked(id string) *Session {
	for i := len(s.reg.Sessions) - 1; i >= 0; i-- {
		if sess := s.reg.Sessions[i]; sess.Channel == id && sess.live() {
			return sess
		}
	}
	return nil
}

// killLocked ends a live session now: its terminal and container go, its
// running task ends with why, and its tasks still queued on it go back to
// their channel's queue.
func (s *Server) killLocked(sess *Session, taskStatus, why string) {
	if !sess.Launching && !sess.PendingStart && sess.Terminal != "" {
		_ = s.hostFor(sess).Kill(sess.Terminal)
	}
	sess.PendingStart = false
	s.endSession(sess, SessExited, "", taskStatus, why)
}

// launchChannel starts a session the dispatcher made, off the lock.
func (s *Server) launchChannel(sess *Session) {
	_, _ = s.launchChannelSession(sess, nil)
}

// A channel supplied here has already passed preflight. Its selected harness
// becomes the channel default once the launch succeeds.
func (s *Server) launchChannelSession(sess *Session, ch *Channel) (ChannelView, error) {
	s.mu.Lock()
	work := *sess // launch fills in fields; never touch the registry's copy unlocked
	containerRecovery := work.Recovering && s.recoveryNeedsDockerLocked(&work)
	s.mu.Unlock()
	def := s.cfg.Agents[work.Agent]
	var err error
	if ch == nil {
		err = s.checkWorker(def, work.Machine, work.Dir)
	}
	// A Docker outage can surface as a failed image or room check before
	// launch reaches Prepare. Probe outside the registry lock, before any
	// process could have started.
	waitForSandbox := err != nil && containerRecovery && s.cfg.Sandbox != nil && s.cfg.Sandbox.Prepare() != nil
	if err == nil {
		err = s.launch(&work, def)
		waitForSandbox = work.Recovering && errors.Is(err, errSandboxUnavailable)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.saveLocked()
	if !sess.live() { // stopped while it launched: undo it
		if err == nil {
			_ = s.hostFor(&work).Kill(work.Terminal)
			if work.Container != "" && s.cfg.Sandbox != nil {
				_ = s.cfg.Sandbox.Remove(work.Container)
			}
		}
		sess.Launching = false
		return ChannelView{}, errors.New("the channel session was stopped while it was starting")
	}
	sess.Launching = false
	if work.Recovering {
		for _, old := range s.reg.Sessions {
			if old.ReplacedBy != sess.ID {
				continue
			}
			if waitForSandbox {
				s.channelRecoverySandboxRetryAt = s.now().Add(5 * time.Second)
				old.RecoveryAttempted, old.ReplacedBy = false, ""
				for _, t := range s.reg.Tasks {
					if t.Session == sess.ID && t.Status == TaskQueued {
						t.Session = ""
					}
				}
				s.removeUnlaunchedLocked(sess)
				return ChannelView{}, err
			}
			s.emit(Event{Type: "session.replaced", Session: old.ID, Text: sess.ID, Channel: sess.Channel})
			break
		}
		s.emitChannelLaunchingLocked(sess)
		for _, t := range s.reg.Tasks {
			if t.Session == sess.ID && t.Status == TaskQueued {
				s.assignLocked(t, sess)
			}
		}
	}
	if err != nil {
		now := time.Now()
		for _, t := range s.reg.Tasks {
			if t.Session != sess.ID || !t.open() {
				continue
			}
			if s.failExpiredLocked(t, sess.Machine, err) {
				continue
			}
			if errors.Is(err, errNoRoom) {
				// Not the task's fault: it waits its turn again, later.
				t.Session = ""
				t.StartTries++
				at := now.Add(startBackoff(t.StartTries))
				t.RetryAt = &at
				t.Note = err.Error() + "; trying again at " + at.Format("15:04")
				s.emit(Event{Type: "task.deferred", Task: t.ID, Channel: t.Channel, Status: t.Status, Text: t.Note})
			} else {
				s.finishLocked(t, TaskFailed, "", "could not start: "+err.Error())
			}
		}
		// Retain a failed replacement so the link resolves and it cannot loop.
		if sess.Recovering {
			sess.NodeDone = true
			s.failRecoveryLocked(sess, err)
			return ChannelView{}, err
		}
		s.emit(Event{Type: "session.status", Session: sess.ID, Status: SessExited, Text: "could not start: " + err.Error()})
		// It never had a terminal: no record of it is kept.
		s.removeUnlaunchedLocked(sess)
		return ChannelView{}, err
	}
	sess.Container, sess.Outbox, sess.MainDevice = work.Container, work.Outbox, work.MainDevice
	sess.Mode, sess.ModeNote, sess.Harness = work.Mode, work.ModeNote, work.Harness
	sess.Persistent = work.Persistent
	sess.LogPipe = work.LogPipe
	s.started(sess)
	if ch == nil {
		return ChannelView{}, nil
	}
	ch.Agent = sess.Agent
	s.emit(Event{Type: "channel.updated", Channel: ch.ID, Text: ch.Name})
	return s.channelViewLocked(ch, true), nil
}

func (s *Server) removeUnlaunchedLocked(sess *Session) {
	for i, other := range s.reg.Sessions {
		if other == sess {
			s.reg.Sessions = slices.Delete(s.reg.Sessions, i, i+1)
			return
		}
	}
}

// startBackoff: 1, 2, 4, 8 minutes, then every 15.
func startBackoff(tries int) time.Duration {
	d := time.Minute << min(tries-1, 4)
	return min(d, 15*time.Minute)
}

// WaitLaunches waits for the dispatcher's launches in flight (tests).
func (s *Server) WaitLaunches() { s.launches.Wait() }

// ---- status ----

// channelStatusLocked: waiting (its session waits on Luiz), busy (an open
// task), the last finished task's done or failed, else idle; and a summary.
// Main and the shared event stream see work status. An independent chat
// with the owner must never masquerade as the result of that work.
func (t *Task) privateChannelTurn() bool {
	return t.Channel != "" && t.Origin == OriginLuiz && (t.Assistant || t.HungUp)
}

func (s *Server) channelStatusLocked(ch *Channel) (string, string) {
	return s.channelViewStatusLocked(ch, false)
}

func (s *Server) channelViewStatusLocked(ch *Channel, owner bool) (string, string) {
	switch {
	case ch.Pending:
		return ChanPending, "waiting for Luiz to approve it"
	case ch.Archived:
		return ChanArchived, ""
	}
	running := s.channelRunningLocked(ch.ID)
	var queued, last *Task
	for _, t := range s.reg.Tasks {
		if t.Channel != ch.ID || !owner && t.privateChannelTurn() {
			continue
		}
		if t.open() && queued == nil {
			queued = t
		}
		if !t.open() && t.Ended != nil && (last == nil || t.Ended.After(*last.Ended)) {
			last = t
		}
	}
	if running != nil && running.ProjectJob != nil && running.Status == TaskWaiting {
		return ChanWaiting, "project action needs Luiz"
	}
	if sess := s.channelSessionLocked(ch.ID); sess != nil && sess.Status == SessWaiting {
		text := "needs Luiz"
		if running != nil {
			text = running.Text
		}
		return ChanWaiting, clip(text, summaryMax)
	}
	if running != nil {
		return ChanBusy, clip(running.Text, summaryMax)
	}
	if queued != nil && queued.Origin == OriginMain && queued.Delegation != nil && queued.Delegation.State == "awaiting_approval" {
		return ChanWaiting, "Review the restricted Codex assignment in Pending approvals."
	}
	if queued != nil {
		return ChanBusy, clip(queued.Text, summaryMax)
	}
	if last != nil {
		st := ChanDone
		if last.Status != TaskDone {
			st = ChanFailed
		}
		return st, channelTaskSummary(last)
	}
	return ChanIdle, ""
}

// Channel users and Main's retained summaries use the same projection.
func channelTaskSummary(t *Task) string {
	text := t.Reply
	if t.ProjectJob != nil {
		text = t.projectSummary()
	}
	return mainLine(firstNonEmpty(text, t.Note), summaryMax)
}

// syncChannelStatusLocked emits channel.status for each channel whose
// status or summary changed.
func (s *Server) syncChannelStatusLocked() {
	for _, ch := range s.reg.Channels {
		st, sum := s.channelStatusLocked(ch)
		key := st + "\x00" + sum
		if s.chanStatus[ch.ID] == key {
			continue
		}
		s.chanStatus[ch.ID] = key
		s.emit(Event{Type: "channel.status", Channel: ch.ID, Status: st, Text: ch.Name + ": " + sum})
	}
}

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// ---- lookups (s.mu held) ----

func (s *Server) findChannelLocked(ref string) (*Channel, error) {
	for _, ch := range s.reg.Channels {
		if ch.ID == ref || ch.Name == ref {
			return ch, nil
		}
	}
	return nil, fmt.Errorf("no channel %q", ref)
}

// channelOfLocked says which channel an event is about.
func (s *Server) channelOfLocked(e Event) string {
	if e.Plan != "" {
		if p, err := s.findPlanLocked(e.Plan); err == nil {
			return p.Channel
		}
	}
	if e.Task != "" {
		for _, t := range s.reg.Tasks {
			if t.ID == e.Task {
				return t.Channel
			}
		}
	}
	if e.Session != "" {
		for _, sess := range s.reg.Sessions {
			if sess.ID == e.Session {
				return sess.Channel
			}
		}
	}
	return ""
}

// A pending channel reserves its workspace until the owner approves or denies it.
func (s *Server) mainChannelFolderErrorLocked(dir string) error {
	for _, ch := range s.reg.Channels {
		if ch.Archived || ch.Machine != "" || (dir != ch.Dir && !strings.HasPrefix(dir, ch.Dir+"/")) {
			continue
		}
		if ch.Pending {
			return fmt.Errorf("channel #%s reserves that folder and is awaiting approval. Ask Luiz to approve or deny it in Pending approvals", ch.Name)
		}
		if ch.Agent == "project" {
			return fmt.Errorf("channel #%s uses the project harness. Use run_project_action for a verified action, or ask Luiz to work directly in a coding harness", ch.Name)
		}
		return fmt.Errorf("that folder belongs to channel #%s. Use send_to_channel to request a reviewed assignment", ch.Name)
	}
	if strings.HasPrefix(dir+"/", s.cfg.channelsDir()+"/") {
		return errors.New("select a configured project outside the channel clone directory")
	}
	return nil
}

// inMachineClones: dir is in a machine's channels folder.
func inMachineClones(dir string) bool {
	return strings.Contains(filepath.ToSlash(dir)+"/", "/"+node.ChannelsDirName+"/")
}

// makeClone makes a channel's clone, on its machine or here, and sets its
// dir and branch.
func (s *Server) makeClone(ch *Channel) error {
	if ch.Machine != "" {
		if s.cfg.Machines == nil {
			return errNoMachines
		}
		dir, branch, err := s.cfg.Machines.GitClone(ch.Machine, ch.Repo, ch.Name)
		if err != nil {
			return err
		}
		ch.Dir, ch.Branch = dir, branch
		return nil
	}
	if ch.Branch != "" {
		return cloneChannel(ch.Repo, ch.Dir, ch.Branch)
	}
	return nil
}
