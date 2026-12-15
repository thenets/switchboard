package server

// The channel's side of a task (TN-502 phase 3). A channel session can't
// reach the server (docs/channels.md, Isolation), so its tools go through
// its outbox, as `switchboard speak` does: the container's `switchboard`
// appends {"plan_tool": {...}} to /switchboard/outbox.jsonl, and the
// server answers in /switchboard/replies/<id>.json, which the command
// waits for (containers/*/switchboard).
//
// The tools: plan (plan_read), plan edit (plan_edit, always with a
// reason), step start, step done, step redo, notes (notes_since) and
// history (by step, by revision, by date range). The server enforces the
// locks: an edit to a step the run finished becomes a new step.

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"switchboard/internal/auth"
)

// stepToolsHelp goes under a step's header.
const stepToolsHelp = `[do this step only, then reply with switchboard speak as usual. Your tools for this task: ` +
	`switchboard plan (read it), switchboard plan edit ... --why "..." (change it: add steps, fix ones that would break), ` +
	`switchboard step done <step> [--result "..."], switchboard step redo <step> --why "...", ` +
	`switchboard notes (changes that came while you worked: check them before you reply), ` +
	`switchboard history [--step s2 | --rev 4 | --from 2026-12-01 --to 2026-12-13]]
`

// planToolsHelp goes under a planning message's header.
const planToolsHelp = `[build the plan with Luiz: keep each step one clear action. Your tools: ` +
	`switchboard plan (read it), ` +
	`switchboard plan edit add "<step>" [--after s1] [--needs-approval] [--depends-on s1,s2] --why "...", ` +
	`switchboard plan edit edit <step> "<text>" --why "...", switchboard plan edit remove <step> --why "...", ` +
	`switchboard plan edit trigger now|every 6h|on 2026-12-20T09:00|event done:<channel> --why "...", ` +
	`switchboard plan edit title "<title>" --why "...", ` +
	`switchboard step start (runs it now, when he says go), switchboard history [...]. ` +
	`Reply with switchboard speak as usual.]
`

// planToolReq is one tool call from the channel.
type planToolReq struct {
	ID   string `json:"id"`
	Op   string `json:"op"` // read, edit, start, done, redo, notes, history
	Task string `json:"task,omitempty"`
	Step string `json:"step,omitempty"`
	// edit: PlanEdit's fields (op as edit_op).
	EditOp        string    `json:"edit_op,omitempty"`
	After         string    `json:"after,omitempty"`
	Text          *string   `json:"text,omitempty"`
	NeedsApproval *bool     `json:"needs_approval,omitempty"`
	DependsOn     *[]string `json:"depends_on,omitempty"`
	Trigger       *Trigger  `json:"trigger,omitempty"`
	Title         *string   `json:"title,omitempty"`
	Why           string    `json:"why,omitempty"`
	Result        string    `json:"result,omitempty"`
	// history and notes.
	Rev  int    `json:"rev,omitempty"`
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
	All  bool   `json:"all,omitempty"`
	// At: an on trigger's time, as typed (2026-12-20T09:00, local to
	// the server, or RFC 3339).
	At string `json:"at,omitempty"`
}

// planToolReply is what the command prints.
type planToolReply struct {
	OK    bool   `json:"ok"`
	Text  string `json:"text,omitempty"`
	Error string `json:"error,omitempty"`
}

var toolIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// planToolLocked answers one tool call of a channel session.
func (s *Server) planToolLocked(sess *Session, req planToolReq) {
	if !toolIDRe.MatchString(req.ID) || sess.Outbox == "" {
		return // nowhere to answer
	}
	text, err := s.doPlanToolLocked(sess, req)
	rep := planToolReply{OK: err == nil, Text: text}
	if err != nil {
		rep.Error = err.Error()
	}
	data, _ := json.Marshal(rep)
	dir := filepath.Join(sess.Outbox, "replies")
	if err := os.MkdirAll(dir, 0o755); err == nil {
		// Read by the container's user: like in.jsonl, world-readable.
		_ = os.Chmod(dir, 0o755)
		tmp := filepath.Join(dir, "."+req.ID+".tmp")
		if os.WriteFile(tmp, data, 0o644) == nil {
			_ = os.Rename(tmp, filepath.Join(dir, req.ID+".json"))
		}
	}
	s.dirty = true
}

func (s *Server) doPlanToolLocked(sess *Session, req planToolReq) (string, error) {
	if sess.Channel == "" {
		return "", errors.New("only a channel's session has tasks")
	}
	p, err := s.toolPlanLocked(sess, req.Task)
	if err != nil {
		return "", err
	}
	run := p.activeRun()
	switch req.Op {
	case "read":
		return s.planSummaryLocked(p, 5), nil
	case "edit":
		if req.Trigger != nil && req.At != "" {
			at, err := parseAt(req.At)
			if err != nil {
				return "", err
			}
			req.Trigger.At = &at
		}
		e := PlanEdit{Op: req.EditOp, Step: req.Step, After: req.After, Text: req.Text, NeedsApproval: req.NeedsApproval,
			DependsOn: req.DependsOn, Trigger: req.Trigger, Title: req.Title, Why: req.Why}
		res, err := s.editPlanLocked(p.ID, e, AuthorChannel)
		if err != nil {
			return "", err
		}
		out := fmt.Sprintf("Done: change %d.", res.Rev)
		if res.Step != "" && e.Op == RevAdd {
			out = fmt.Sprintf("Done: change %d added step %s.", res.Rev, res.Step)
		}
		if res.Note != "" {
			out += " " + res.Note + "."
		}
		return out + " Luiz sees who made it and why, and can undo it.", nil
	case "start":
		if run == nil {
			if len(p.Steps) == 0 {
				return "", errors.New("the task has no steps yet: add some first")
			}
			r := s.startRunLocked(p, AuthorChannel, false, time.Now())
			s.saveLocked()
			return fmt.Sprintf("Started run %d. Its steps come to you one at a time, as messages after this one.", r.N), nil
		}
		cur := run.current()
		if cur == nil {
			return "", fmt.Errorf("run %d is %s: no step is in progress", run.N, run.Status)
		}
		if req.Step != "" && req.Step != cur.Step {
			return "", fmt.Errorf("step %s is not the one in progress: %s is", req.Step, cur.Step)
		}
		st := p.step(cur.Step)
		out := fmt.Sprintf("Step %s is yours, in run %d: %s", cur.Step, run.N, firstNonEmpty(cur.Text, stepText(st)))
		if notes := s.takeNotesLocked(run, false); len(notes) > 0 {
			out += "\nChanges since your last step:"
			for _, n := range notes {
				out += "\n" + n.line()
			}
		}
		return out, nil
	case "done":
		if run == nil {
			return "", errors.New("no run is going")
		}
		rs := run.runStep(req.Step)
		if rs == nil {
			return "", fmt.Errorf("no step %q in run %d", req.Step, run.N)
		}
		if rs.State != RSRunning {
			return "", fmt.Errorf("step %s is %s, not in progress", rs.Step, rs.State)
		}
		now := time.Now()
		rs.State, rs.Ended, rs.Result = RSDone, &now, clip(oneLine(req.Result), 500)
		s.planLogLocked(p, "step", run.ID, rs.Step, "The channel finished step "+rs.Step+".")
		s.emit(Event{Type: "plan.step", Channel: p.Channel, Plan: p.ID, Status: RSDone, Text: rs.Step})
		return fmt.Sprintf("Step %s is done and locked for this run. Reply as usual; the next step comes after.", rs.Step), nil
	case "redo":
		if run == nil {
			return "", errors.New("no run is going")
		}
		if strings.TrimSpace(req.Why) == "" {
			return "", errors.New("say why (--why)")
		}
		rs := run.runStep(req.Step)
		if rs == nil {
			return "", fmt.Errorf("no step %q in run %d", req.Step, run.N)
		}
		switch rs.State {
		case RSRunning, RSDone:
		default:
			return "", fmt.Errorf("step %s is %s: only a step in progress or done can be redone", rs.Step, rs.State)
		}
		rs.State = RSRedone
		s.planLogLocked(p, "step", run.ID, rs.Step, "The channel redoes step "+rs.Step+": "+clip(oneLine(req.Why), 200))
		s.emit(Event{Type: "plan.step", Channel: p.Channel, Plan: p.ID, Status: RSRedone, Text: rs.Step})
		return fmt.Sprintf("Step %s will be sent to you again once you reply to this message, with the plan as it is then.", rs.Step), nil
	case "notes":
		if run == nil {
			return "No run is going: no notes.", nil
		}
		notes := s.takeNotesLocked(run, req.All)
		if len(notes) == 0 {
			return "No new notes.", nil
		}
		var b strings.Builder
		for _, n := range notes {
			b.WriteString(n.line() + "\n")
		}
		return strings.TrimSpace(b.String()), nil
	case "history":
		return s.planHistoryLocked(p, req)
	}
	return "", fmt.Errorf("unknown tool %q", req.Op)
}

func stepText(st *Step) string {
	if st == nil {
		return ""
	}
	return st.Text
}

// current is the run's step in progress.
func (r *Run) current() *RunStep {
	for _, rs := range r.Steps {
		if rs.State == RSRunning {
			return rs
		}
	}
	return nil
}

// toolPlanLocked is the task a tool call means: the one named (on the
// session's own channel only), else the one the session's message in
// progress belongs to, else the last one it worked on.
func (s *Server) toolPlanLocked(sess *Session, ref string) (*Plan, error) {
	if ref != "" {
		p, err := s.findPlanLocked(ref)
		if err != nil || p.Channel != sess.Channel {
			return nil, fmt.Errorf("no task %q in this channel", ref)
		}
		return p, nil
	}
	if t := s.runningTaskLocked(sess.ID); t != nil && t.Plan != "" {
		return s.findPlanLocked(t.Plan)
	}
	for i := len(s.reg.Tasks) - 1; i >= 0; i-- {
		if t := s.reg.Tasks[i]; t.Session == sess.ID && t.Plan != "" {
			return s.findPlanLocked(t.Plan)
		}
	}
	return nil, errors.New("this message is not about a task: name one with --task")
}

// takeNotesLocked returns the notes the channel has not had (all: every
// note of the run) and marks them sent.
func (s *Server) takeNotesLocked(run *Run, all bool) []*RunNote {
	var out []*RunNote
	for _, n := range run.Notes {
		if all || !n.Sent {
			out = append(out, n)
			if !n.Sent {
				n.Sent = true
				s.dirty = true
			}
		}
	}
	return out
}

func (n *RunNote) line() string {
	l := fmt.Sprintf("- %s %s %s", n.Time.Local().Format("15:04"), whoName(n.Author), n.Text)
	if n.Why != "" {
		l += " (why: " + n.Why + ")"
	}
	if n.Step != "" {
		l += fmt.Sprintf(" [came while step %s was in progress]", n.Step)
	}
	return l
}

// planSummaryLocked is the plan as the channel reads it: the steps with
// their state in the open run, the trigger, and the last few changes (a
// short summary: older history is for the history tool).
func (s *Server) planSummaryLocked(p *Plan, recent int) string {
	var b strings.Builder
	name := p.Channel
	if ch, err := s.findChannelLocked(p.Channel); err == nil {
		name = ch.Name
	}
	fmt.Fprintf(&b, "Task %s %q on #%s, runs %s", p.ID, p.Title, name, p.Trigger.describe())
	if p.Trigger.NextRun != nil {
		fmt.Fprintf(&b, " (next %s)", p.Trigger.NextRun.Local().Format("Jan 2 15:04"))
	}
	if p.Paused {
		b.WriteString(", paused: " + p.PausedWhy)
	}
	fmt.Fprintf(&b, ". Change %d.\n", p.rev())
	run := p.activeRun()
	if run != nil {
		fmt.Fprintf(&b, "Run %d is %s (started %s):\n", run.N, run.Status, run.Started.Local().Format("Jan 2 15:04"))
	} else {
		b.WriteString("No run is going. Steps:\n")
	}
	if len(p.Steps) == 0 {
		b.WriteString("  (no steps yet)\n")
	}
	for _, st := range p.Steps {
		state := ""
		if run != nil {
			if rs := run.runStep(st.ID); rs != nil {
				state = rs.State
				if run.locked(st.ID) {
					state += ", locked"
				}
				state = " [" + state + "]"
			}
		}
		fmt.Fprintf(&b, "  %s%s %s", st.ID, state, st.Text)
		var extra []string
		if st.NeedsApproval {
			extra = append(extra, "needs Luiz's approval")
		}
		if len(st.DependsOn) > 0 {
			extra = append(extra, "after "+strings.Join(st.DependsOn, ", "))
		}
		by := "by " + whoName(st.Author)
		if st.Why != "" {
			by += ": " + st.Why
		}
		extra = append(extra, by)
		fmt.Fprintf(&b, " (%s)\n", strings.Join(extra, "; "))
	}
	if n := len(p.Revs); n > 0 && recent > 0 {
		b.WriteString("Recent changes:\n")
		for _, r := range p.Revs[max(0, n-recent):] {
			b.WriteString("  " + r.line() + "\n")
		}
		if n > recent {
			fmt.Fprintf(&b, "  (%d older: switchboard history)\n", n-recent)
		}
	}
	return strings.TrimSpace(b.String())
}

func (r *Revision) line() string {
	l := fmt.Sprintf("#%d %s %s %s", r.N, r.Time.Local().Format("Jan 2 15:04"), whoName(r.Author), r.summary())
	if r.Why != "" {
		l += " (why: " + r.Why + ")"
	}
	return l
}

// historyMax caps the lines a history lookup returns.
const historyMax = 80

// planHistoryLocked looks up a plan's history: one revision (rev), all
// about one step (step), or everything in a date range (from, to: a date
// or an RFC 3339 time). It reads the registry and the history file.
func (s *Server) planHistoryLocked(p *Plan, req planToolReq) (string, error) {
	if req.Rev > 0 {
		if req.Rev > len(p.Revs) {
			return "", fmt.Errorf("no change %d (the task has %d)", req.Rev, len(p.Revs))
		}
		r := p.Revs[req.Rev-1]
		out := r.line()
		if r.Before != nil {
			out += "\n  before: " + r.Before.Text
		}
		if r.After != nil {
			out += "\n  after:  " + r.After.Text
		}
		return out, nil
	}
	from, to := time.Time{}, time.Now().Add(time.Minute)
	var err error
	if req.From != "" {
		if from, err = parseWhen(req.From, false); err != nil {
			return "", err
		}
	}
	if req.To != "" {
		if to, err = parseWhen(req.To, true); err != nil {
			return "", err
		}
	}
	type item struct {
		at   time.Time
		line string
	}
	var items []item
	in := func(t time.Time) bool { return !t.Before(from) && t.Before(to) }
	for _, r := range p.Revs {
		if (req.Step == "" || r.Step == req.Step) && in(r.Time) {
			items = append(items, item{r.Time, "change " + r.line()})
		}
	}
	runLine := func(r *Run) {
		if !in(r.Started) {
			return
		}
		if req.Step == "" {
			items = append(items, item{r.Started, fmt.Sprintf("run %d %s %s%s", r.N, r.Started.Local().Format("Jan 2 15:04"), r.Status, prefixed(": ", r.Note))})
			return
		}
		if rs := r.runStep(req.Step); rs != nil {
			items = append(items, item{r.Started, fmt.Sprintf("run %d %s step %s %s%s", r.N, r.Started.Local().Format("Jan 2 15:04"), rs.Step, rs.State, prefixed(": ", rs.Result))})
		}
	}
	logLine := func(l *PlanLog) {
		if in(l.Time) && (req.Step == "" || l.Step == req.Step) {
			items = append(items, item{l.Time, fmt.Sprintf("note %s %s", l.Time.Local().Format("Jan 2 15:04"), l.Text)})
		}
	}
	// The history file first (older), then the registry.
	if f, err := os.Open(s.planHistPath()); err == nil {
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64<<10), 4<<20)
		for sc.Scan() {
			var h planHistLine
			if json.Unmarshal(sc.Bytes(), &h) != nil || h.Plan != p.ID {
				continue
			}
			switch h.Kind {
			case "run":
				var r Run
				if json.Unmarshal(h.Data, &r) == nil {
					runLine(&r)
				}
			case "log":
				var l PlanLog
				if json.Unmarshal(h.Data, &l) == nil {
					logLine(&l)
				}
			}
		}
		f.Close()
	}
	for _, r := range p.Runs {
		runLine(r)
	}
	for _, l := range p.Log {
		logLine(l)
	}
	slices.SortStableFunc(items, func(a, b item) int { return a.at.Compare(b.at) })
	if len(items) == 0 {
		return "Nothing in that range.", nil
	}
	var b strings.Builder
	if len(items) > historyMax {
		fmt.Fprintf(&b, "(%d entries; the last %d. Narrow it with --step, --from, --to.)\n", len(items), historyMax)
		items = items[len(items)-historyMax:]
	}
	for _, it := range items {
		b.WriteString(it.line + "\n")
	}
	return strings.TrimSpace(b.String()), nil
}

func prefixed(p, s string) string {
	if s == "" {
		return ""
	}
	return p + s
}

// parseAt reads an on trigger's time: RFC 3339, or local
// 2006-01-02T15:04 or 2006-01-02 15:04.
func parseAt(v string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return t, nil
	}
	for _, f := range []string{"2006-01-02T15:04", "2006-01-02 15:04", "2006-01-02T15:04:05"} {
		if t, err := time.ParseInLocation(f, v, time.Local); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("%q is not a time (2026-12-20T09:00)", v)
}

// parseWhen reads a date (2026-12-13: the day's start, or end when end)
// or an RFC 3339 time.
func parseWhen(v string, end bool) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return t, nil
	}
	if t, err := time.ParseInLocation("2006-01-02", v, time.Local); err == nil {
		if end {
			t = t.AddDate(0, 0, 1)
		}
		return t, nil
	}
	return time.Time{}, fmt.Errorf("%q is not a date (2026-12-13) or a time (2026-12-13T09:00:00Z)", v)
}

// ---- the task's conversation (Luiz's side) ----

// SendPlanMessage sends Luiz's words to the task's channel, as part of the
// task's own conversation there: the channel gets the plan with them, and
// its tools. It continues the channel's session. voice: dictated (cleaned
// first, as on a channel's page); conversation: a turn of a live voice
// conversation.
func (s *Server) SendPlanMessage(id, text string, voice, conversation bool, caller auth.Caller) (Task, error) {
	s.mu.Lock()
	p, err := s.findPlanLocked(id)
	if err != nil {
		s.mu.Unlock()
		return Task{}, err
	}
	ch := p.Channel
	s.mu.Unlock()
	if voice {
		return s.sendChannelSpoken(ch, text, PolicyContinue, "", caller, id, conversation, false)
	}
	return s.sendChannel(ch, text, PolicyContinue, "", caller, nil, id)
}

// PlanMessages is the task's conversation: every message about it (its
// planning and its runs' steps), oldest first.
func (s *Server) PlanMessages(id string) ([]Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.findPlanLocked(id); err != nil {
		return nil, err
	}
	out := []Task{}
	for _, t := range s.reg.Tasks {
		if t.Plan == id {
			out = append(out, s.watchdogTaskLocked(t))
		}
	}
	return out, nil
}
