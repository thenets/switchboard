package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"

	"switchboard/internal/auth"
	"switchboard/internal/diag"
	"switchboard/internal/machines"
	"switchboard/internal/native"
)

// Who may call a route.
type right int

const (
	public  right = iota // no token: claiming a pairing code; GET /health from loopback
	read                 // owner, main
	drive                // owner, main: start workers, send, interrupt
	owner                // owner only: prompts, stopping, devices
	speak                // owner, or the agent of that very session
	anyRole              // any paired caller: owner, main, an agent
)

var errForbidden = errors.New("forbidden: this client may not do that")

type callerKey struct{}

// Handler is the HTTP API. Every check lives here and in Server, never in
// the CLI, so calling the API directly gets around nothing. Every route but
// claiming a pairing code needs a token (internal/auth), and the server only
// speaks TLS (cmd/switchboard).
func (s *Server) Handler() http.Handler {
	m := http.NewServeMux()
	var routes []string
	defer func() {
		s.mu.Lock()
		s.routes = routes
		s.mu.Unlock()
	}()
	handle := func(pattern string, need right, fn http.HandlerFunc) {
		routes = append(routes, pattern)
		m.HandleFunc(pattern, s.cfg.Limits.limit(pattern, func(w http.ResponseWriter, r *http.Request) {
			if need != public {
				c, err := s.caller(r)
				if err != nil {
					fail(w, http.StatusUnauthorized, err)
					return
				}
				if !allowed(c.Role, need) {
					fail(w, http.StatusForbidden, errForbidden)
					return
				}
				// An explicit project rewrite checkpoints its parent link and
				// queued task in one broker transaction, under the owner-turn check.
				if c.Role == auth.Main && r.Header.Get(mainOpHeader) != "" && pattern != "POST /project-actions/{id}/rewrite" {
					c, err = s.bindMainDispatch(c, r)
					if err != nil {
						fail(w, http.StatusConflict, err)
						return
					}
				}
				r = r.WithContext(context.WithValue(r.Context(), callerKey{}, c))
			}
			if op := callerOf(r).MainOp; op != "" {
				s.serveMainDispatch(w, r, op, fn)
			} else {
				fn(w, r)
			}
		}))
	}
	handle("POST /main/project-path", read, s.serveMainProjectPath)
	s.mainHistoryRoutes(handle)
	// The recognizer's word lists (vocab.go, docs/vocab.md): Luiz's phone
	// and CLI only.
	s.mcpRoutes(handle)
	handle("POST /asr", owner, s.recognize)
	handle("POST /tts", owner, s.tts.ServeHTTP)
	handle("GET /project-permissions/rules", owner, func(w http.ResponseWriter, r *http.Request) {
		rules, err := s.ProjectRules(callerOf(r))
		reply(w, rules, err)
	})
	handle("POST /project-permissions/rules", owner, func(w http.ResponseWriter, r *http.Request) {
		var rule ProjectRule
		if decode(w, r, &rule) {
			out, err := s.SetProjectRule(rule, false, callerOf(r))
			reply(w, out, err)
		}
	})
	handle("DELETE /project-permissions/rules/{id}", owner, func(w http.ResponseWriter, r *http.Request) {
		out, err := s.SetProjectRule(ProjectRule{ID: r.PathValue("id")}, true, callerOf(r))
		reply(w, out, err)
	})
	handle("GET /project-actions/{id}", read, func(w http.ResponseWriter, r *http.Request) {
		c := callerOf(r)
		t, err := s.projectActionForCaller(r.PathValue("id"), c)
		reply(w, t, err)
	})
	handle("POST /project-actions/{id}/rewrite", drive, s.serveProjectRewrite)
	handle("POST /sessions/{id}/project-tasks", drive, func(w http.ResponseWriter, r *http.Request) {
		t, err := s.openProjectTask(r.PathValue("id"), callerOf(r))
		reply(w, t, err)
	})
	handle("POST /project-tasks/{id}/finish", drive, func(w http.ResponseWriter, r *http.Request) {
		t, err := s.finishProjectTask(r.PathValue("id"), callerOf(r))
		reply(w, t, err)
	})
	handle("POST /project-tasks/{id}/actions", drive, func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Operation string              `json:"operation"`
			Action    *projectActionInput `json:"action"`
		}
		if !decode(w, r, &in) {
			return
		}
		if in.Action == nil {
			reply(w, nil, errProjectInput)
			return
		}
		t, err := s.queueScopedProjectJob(r.PathValue("id"), in.Operation, ProjectAction(*in.Action), callerOf(r))
		replyProjectAction(w, t, err)
	})
	handle("GET /project-permissions/grants", owner, func(w http.ResponseWriter, r *http.Request) {
		grants, err := s.ProjectGrants(callerOf(r))
		reply(w, grants, err)
	})
	handle("DELETE /project-permissions/grants/{id}", owner, func(w http.ResponseWriter, r *http.Request) {
		reply(w, ok(), s.revokeProjectGrant(r.PathValue("id"), callerOf(r)))
	})
	handle("POST /project-permissions/reviews/{id}/{decision}", owner, func(w http.ResponseWriter, r *http.Request) {
		decision := r.PathValue("decision")
		if decision != "approve" && decision != "deny" {
			reply(w, nil, errors.New("choose approve or deny for the reviewed actions"))
			return
		}
		var in ProjectReviewDecision
		if decode(w, r, &in) {
			card, err := s.answerProjectReview(r.PathValue("id"), in, decision == "approve", callerOf(r))
			reply(w, card, err)
		}
	})
	handle("GET /vocab", owner, s.serveVocab)
	handle("POST /vocab/fixes", owner, s.serveVocabFix)
	handle("DELETE /vocab/fixes", owner, s.serveVocabFix)
	handle("GET /agents", read, func(w http.ResponseWriter, r *http.Request) {
		reply(w, s.agentList(), nil)
	})
	handle("GET /sessions", read, func(w http.ResponseWriter, r *http.Request) {
		all := s.Sessions()
		if callerOf(r).Role == auth.Owner {
			reply(w, all, nil)
			return
		}
		out := []Session{}
		for _, sess := range all {
			if sess.Channel == "" {
				out = append(out, sess)
			}
		}
		reply(w, out, nil)
	})
	handle("POST /sessions", drive, func(w http.ResponseWriter, r *http.Request) {
		// agent or harness: the harness in any spelling ("Claude Code");
		// neither: the machine's default (docs/harnesses.md).
		var in struct{ Agent, Harness, Dir, Name, Machine string }
		if !decode(w, r, &in) {
			return
		}
		if in.Agent == "" {
			in.Agent = in.Harness
		}
		sess, err := s.StartSessionOn(in.Agent, in.Dir, in.Name, in.Machine, callerOf(r))
		reply(w, sess, err)
	})
	handle("GET /harness-preview", owner, func(w http.ResponseWriter, r *http.Request) {
		worker, machine, session := "main", "", ""
		if ref := r.URL.Query().Get("channel"); ref != "" {
			ch, err := s.ChannelInfo(ref, callerOf(r))
			if err != nil {
				reply(w, nil, err)
				return
			}
			worker, machine, session = ch.Agent, ch.Machine, ch.Session
		}
		info := s.harnessInfo(worker, machine)
		// A channel can reuse a worker launched before the isolation changed.
		if session != "" && machine == "" {
			if live, err := s.Session(session); err == nil && live.live() && !live.Launching && !live.PendingStart {
				info.Isolation = isolationHost
				if live.Container != "" {
					info.Isolation = isolationContainer
				}
			}
		}
		reply(w, map[string]harnessInfo{
			"worker":  info,
			"default": s.harnessInfo(s.DefaultHarnessFor(machine), machine),
		}, nil)
	})

	// Harnesses (harness.go): per machine, installed, signed in, ready and
	// the default. The main session reads it to pick where work goes.
	handle("GET /harnesses", read, func(w http.ResponseWriter, r *http.Request) {
		if m := r.URL.Query().Get("machine"); m != "" {
			h, err := s.HarnessesOn(m)
			if err == nil && callerOf(r).Role == auth.Owner {
				s.addHarnessModels(h)
			}
			reply(w, h, err)
			return
		}
		list := s.Harnesses()
		if callerOf(r).Role == auth.Owner {
			for _, h := range list {
				s.addHarnessModels(h)
			}
		}
		reply(w, list, nil)
	})
	handle("POST /machines/{name}/isolation", owner, func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Isolation string `json:"isolation"`
		}
		if !decode(w, r, &in) {
			return
		}
		if r.PathValue("name") != ThisServer || in.Isolation == "" {
			reply(w, nil, fmt.Errorf("use this with isolation host or container"))
			return
		}
		st, err := s.SetSettings(Settings{Isolation: in.Isolation})
		reply(w, map[string]string{"machine": ThisServer, "isolation": st.Isolation}, err)
	})
	// A machine's default harness ("this": this server): Luiz's only.
	handle("POST /machines/{name}/default-harness", owner, func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Harness string `json:"harness"`
		}
		if !decode(w, r, &in) {
			return
		}
		name, err := s.SetDefaultHarness(r.PathValue("name"), in.Harness)
		reply(w, map[string]string{"machine": r.PathValue("name"), "default": name}, err)
	})
	handle("GET /sessions/{id}", read, func(w http.ResponseWriter, r *http.Request) {
		if !s.visible(w, r) {
			return
		}
		sess, err := s.Session(r.PathValue("id"))
		reply(w, sess, err)
	})
	handle("POST /sessions/{id}/recover", owner, func(w http.ResponseWriter, r *http.Request) {
		reply(w, ok(), s.RetryRecovery(r.PathValue("id")))
	})
	handle("DELETE /sessions/{id}", owner, func(w http.ResponseWriter, r *http.Request) {
		reply(w, ok(), s.Stop(r.PathValue("id")))
	})
	handle("GET /sessions/{id}/screen", read, func(w http.ResponseWriter, r *http.Request) {
		if !s.visible(w, r) {
			return
		}
		// ?history=N also returns up to N lines above the screen, and
		// whether a full-screen app holds it (it scrolls itself then).
		if h, _ := strconv.Atoi(r.URL.Query().Get("history")); h > 0 {
			above, scr, alt, err := s.ScreenAll(r.PathValue("id"), min(h, 5000))
			reply(w, map[string]any{"screen": scr, "history": above, "alt": alt}, err)
			return
		}
		scr, err := s.Screen(r.PathValue("id"))
		reply(w, map[string]string{"screen": scr}, err)
	})
	// Luiz typing into a terminal from the phone (owner only): text is typed
	// as is, key is one named key (Enter, BSpace, Up, C-c...).
	handle("POST /sessions/{id}/input", owner, func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Text string `json:"text"`
			Key  string `json:"key"`
		}
		if !decode(w, r, &in) {
			return
		}
		reply(w, ok(), s.Input(r.PathValue("id"), in.Text, in.Key))
	})
	// Scroll a full-screen app (it took the mouse): lines < 0 is older.
	handle("POST /sessions/{id}/scroll", owner, func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Lines int `json:"lines"`
		}
		if !decode(w, r, &in) {
			return
		}
		reply(w, ok(), s.Scroll(r.PathValue("id"), in.Lines))
	})
	// The iPhone sizes a worker's terminal to its screen while it shows it
	// (owner only: a narrow terminal is the phone's view, not an agent's).
	handle("POST /sessions/{id}/size", owner, func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Cols int `json:"cols"`
			Rows int `json:"rows"`
		}
		if !decode(w, r, &in) {
			return
		}
		cols, rows, err := s.Resize(r.PathValue("id"), in.Cols, in.Rows)
		reply(w, map[string]int{"cols": cols, "rows": rows}, err)
	})
	// Naming a session is harmless and reversible: the main session may
	// name its workers (never a channel's session) as Luiz may.
	handle("POST /sessions/{id}/title", drive, func(w http.ResponseWriter, r *http.Request) {
		if !s.visible(w, r) {
			return
		}
		var in struct {
			Title string `json:"title"`
		}
		if !decode(w, r, &in) {
			return
		}
		sess, err := s.Rename(r.PathValue("id"), in.Title)
		reply(w, sess, err)
	})
	// A structured session's transcript (structured.go, internal/native):
	// the folded items (?tail=N: the last N, for the floating card), and
	// the stream of ops after ?after=<seq>.
	handle("GET /sessions/{id}/items", read, func(w http.ResponseWriter, r *http.Request) {
		if !s.visible(w, r) {
			return
		}
		j, err := s.Journal(r.PathValue("id"))
		if err != nil {
			reply(w, nil, err)
			return
		}
		tail, _ := strconv.Atoi(r.URL.Query().Get("tail"))
		writeSessionSnapshot(w, r, j.Snapshot(tail))
	})
	handle("GET /sessions/{id}/stream", read, func(w http.ResponseWriter, r *http.Request) {
		if !s.visible(w, r) {
			return
		}
		s.serveStream(w, r)
	})
	handle("POST /sessions/{id}/background/{item}/stop", owner, func(w http.ResponseWriter, r *http.Request) {
		reply(w, ok(), s.StopBackground(r.PathValue("id"), r.PathValue("item")))
	})
	handle("GET /sessions/{id}/attach", owner, func(w http.ResponseWriter, r *http.Request) {
		argv, err := s.Attach(r.PathValue("id"))
		reply(w, map[string][]string{"command": argv}, err)
	})
	handle("POST /sessions/{id}/messages", drive, func(w http.ResponseWriter, r *http.Request) {
		if !s.visible(w, r) {
			return
		}
		var in struct {
			Action *projectActionInput `json:"action"`
			Text   string
			Voice  bool // dictated: cleaned first (owner only: only the phone dictates)
			// Conversation: a turn of a voice conversation (voice mode),
			// where a spoken goodbye ends it (goodbye.go). Needs voice.
			Conversation bool
			// Interrupted: that turn began by talking over the spoken
			// reply (SendInterrupting). Needs conversation.
			Interrupted bool
			// Heard: a dictated draft as the recognizer wrote it, before
			// Luiz fixed it by hand (vocab.go learns the fixes). Needs voice.
			Heard string
		}
		if !decode(w, r, &in) {
			return
		}
		if in.Action != nil {
			if in.Text != "" || in.Voice || in.Conversation || in.Interrupted || in.Heard != "" {
				reply(w, nil, errors.New("a project action takes one structured action and no message text"))
				return
			}
			t, err := s.queueProjectJob(r.PathValue("id"), false, ProjectAction(*in.Action), callerOf(r))
			replyProjectAction(w, t, err)
			return
		}
		started := time.Now()
		c := callerOf(r)
		var t Task
		var err error
		switch {
		case c.Role == auth.Main:
			t, err = s.send(r.PathValue("id"), in.Text, nil, OriginMain, c)
		case in.Voice:
			t, err = s.sendSpoken(r.PathValue("id"), in.Text, in.Conversation, in.Conversation && in.Interrupted, c)
		default:
			t, err = s.send(r.PathValue("id"), in.Text, nil, OriginLuiz, c)
		}
		if err == nil && callerOf(r).Role == auth.Owner {
			s.vocabLearn(r.PathValue("id"), "", in.Text, in.Voice, in.Heard, t.Status)
		}
		if in.Voice {
			f := map[string]any{"session": r.PathValue("id"), "task": t.ID, "voice": in.Voice, "conversation": in.Conversation,
				"interrupted": in.Interrupted, "client": callerOf(r).Name, "ms": time.Since(started).Milliseconds()}
			if err != nil {
				f["err"] = err.Error()
			}
			s.dlog("srv.msg.in", diag.With(f, "text", in.Text))
		}
		reply(w, t, err)
	})
	answer := func(allow bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			q, err := url.ParseQuery(r.URL.RawQuery)
			if err != nil || len(q["prompt"]) > 1 || (q.Has("request") && (len(q["request"]) != 1 || q.Get("request") == "" || q.Has("prompt"))) {
				fail(w, http.StatusBadRequest, errors.New("invalid approval target"))
				return
			}
			p, err := s.answerPrompt(r.PathValue("id"), allow, q.Get("prompt"), q.Get("request"))
			reply(w, map[string]string{"prompt": p}, err)
		}
	}
	// The main session asks to close a worker; Luiz answers with
	// approve|deny ?prompt=stop (stop.go). Each session holds one request.
	handle("POST /sessions/{id}/stop-request", drive, func(w http.ResponseWriter, r *http.Request) {
		if !s.visible(w, r) {
			return
		}
		var in struct{ Why string }
		if !decode(w, r, &in) {
			return
		}
		sess, filed, err := s.RequestStop(r.PathValue("id"), in.Why, callerOf(r))
		reply(w, map[string]any{"session": sess, "filed": filed}, err)
	})
	// The main session withdraws a worker start it asked for and Luiz has
	// not answered (actions.go).
	handle("POST /sessions/{id}/withdraw", drive, func(w http.ResponseWriter, r *http.Request) {
		if !s.visible(w, r) {
			return
		}
		sess, err := s.WithdrawStart(r.PathValue("id"), callerOf(r))
		reply(w, sess, err)
	})
	handle("POST /sessions/{id}/approve", owner, answer(true))
	handle("POST /sessions/{id}/deny", owner, answer(false))
	handle("POST /sessions/{id}/interrupt", drive, func(w http.ResponseWriter, r *http.Request) {
		if !s.visible(w, r) {
			return
		}
		reply(w, ok(), s.Interrupt(r.PathValue("id")))
	})
	handle("GET /tasks", read, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		main := callerOf(r).Role != auth.Owner
		if q.Has("channel") {
			// Every channel's conversation: Luiz's alone.
			if main {
				fail(w, http.StatusForbidden, errForbidden)
				return
			}
			ch := q.Get("channel")
			if ch == "" {
				ch = "all"
			}
			ts, err := s.ChannelTasks(ch)
			reply(w, ts, err)
			return
		}
		if main && q.Get("session") != "" && s.channelSession(q.Get("session")) {
			reply(w, nil, fmt.Errorf("no session %q", q.Get("session")))
			return
		}
		ts, err := s.Tasks(q.Get("session"))
		if main {
			out := []Task{}
			for _, t := range ts {
				if t.Channel == "" {
					out = append(out, t.sharedProjectTask())
				}
			}
			ts = out
		}
		reply(w, ts, err)
	})
	// Tasks the retention pruning moved out of the registry (retention.go):
	// newest first, a page at a time (?before=<RFC 3339>&limit=N).
	handle("GET /tasks/archive", read, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		aq := ArchiveQuery{Session: q.Get("session"), Channel: q.Get("channel")}
		if q.Has("channel") && aq.Channel == "" {
			aq.Channel = "all"
		}
		if callerOf(r).Role != auth.Owner {
			if q.Has("channel") {
				fail(w, http.StatusForbidden, errForbidden)
				return
			}
			aq.NoChan = true
		}
		if v := q.Get("before"); v != "" {
			t, err := time.Parse(time.RFC3339Nano, v)
			if err != nil {
				fail(w, http.StatusBadRequest, fmt.Errorf("before: %v", err))
				return
			}
			aq.Before = t
		}
		if v := q.Get("limit"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 {
				fail(w, http.StatusBadRequest, errors.New("limit must be a positive number"))
				return
			}
			aq.Limit = n
		}
		ts, err := s.ArchivedTasks(aq)
		if callerOf(r).Role != auth.Owner {
			for i := range ts {
				ts[i] = ts[i].sharedProjectTask()
			}
		}
		reply(w, ts, err)
	})
	handle("GET /tasks/{id}", read, func(w http.ResponseWriter, r *http.Request) {
		t, err := s.Task(r.PathValue("id"))
		if err == nil && callerOf(r).Role != auth.Owner {
			if t.Channel != "" {
				t, err = Task{}, fmt.Errorf("no task %q", r.PathValue("id"))
			} else {
				t = t.sharedProjectTask()
			}
		}
		reply(w, t, err)
	})
	// Luiz cancels a task himself; the main session asks (POST /requests,
	// task.cancel).
	handle("POST /tasks/{id}/cancel", owner, func(w http.ResponseWriter, r *http.Request) {
		t, err := s.CancelTask(r.PathValue("id"))
		reply(w, t, err)
	})
	handle("POST /tasks/{id}/resend", owner, func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Session string }
		if decode(w, r, &in) {
			t, err := s.resendLegacyTask(r.PathValue("id"), in.Session, callerOf(r))
			reply(w, t, err)
		}
	})
	handle("POST /tasks/{id}/resolve", owner, func(w http.ResponseWriter, r *http.Request) {
		t, err := s.ResolveTask(r.PathValue("id"))
		reply(w, t, err)
	})

	// Channels (channels.go) and schedules (schedules.go).
	handle("GET /channels", read, func(w http.ResponseWriter, r *http.Request) {
		// ?archived=1: the main role sees archived channels too (to
		// re-open one); otherwise it never does.
		reply(w, s.ChannelsWith(callerOf(r), r.URL.Query().Get("archived") == "1"), nil)
	})
	// Candidate project folders for a new channel (folders.go).
	// ?machine=NAME: that machine's folders, answered by its sb-node.
	handle("GET /folders", read, func(w http.ResponseWriter, r *http.Request) {
		if m := r.URL.Query().Get("machine"); m != "" {
			if s.cfg.Machines == nil {
				reply(w, nil, errNoMachines)
				return
			}
			fs, err := s.cfg.Machines.Folders(m)
			reply(w, fs, err)
			return
		}
		reply(w, s.Folders(), nil)
	})
	handle("GET /channels/{id}", read, func(w http.ResponseWriter, r *http.Request) {
		v, err := s.ChannelInfo(r.PathValue("id"), callerOf(r))
		reply(w, v, err)
	})
	handle("POST /channels", drive, func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Name, Folder, Topic, Agent, Machine string }
		if !decode(w, r, &in) {
			return
		}
		ch, err := s.CreateChannelOn(in.Name, in.Folder, in.Topic, in.Agent, in.Machine, callerOf(r))
		reply(w, ch, err)
	})
	// Instructions, icon and colour (owner): absent fields keep their value.
	handle("POST /channels/{id}", owner, func(w http.ResponseWriter, r *http.Request) {
		var in ChannelUpdate
		if !decode(w, r, &in) {
			return
		}
		ch, err := s.UpdateChannel(r.PathValue("id"), in)
		reply(w, ch, err)
	})
	handle("POST /channels/{id}/tasks", drive, func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Action                           *projectActionInput `json:"action"`
			Text, Mode, Why                  string
			Voice, Conversation, Interrupted bool   // dictated: cleaned first (owner only)
			Heard                            string // the dictation before hand fixes (vocab.go)
		}
		if !decode(w, r, &in) {
			return
		}
		if in.Action != nil {
			if in.Text != "" || in.Mode != "" || in.Why != "" || in.Voice || in.Conversation || in.Interrupted || in.Heard != "" {
				reply(w, nil, errors.New("a project action takes one structured action and no message text"))
				return
			}
			t, err := s.queueProjectJob(r.PathValue("id"), true, ProjectAction(*in.Action), callerOf(r))
			replyProjectAction(w, t, err)
			return
		}
		if callerOf(r).Role != auth.Owner {
			if _, err := s.ChannelInfo(r.PathValue("id"), callerOf(r)); err != nil {
				reply(w, nil, err)
				return
			}
		}
		sendChannel := s.SendChannel
		if in.Voice && callerOf(r).Role == auth.Owner {
			sendChannel = func(ref, text, mode, why string, caller auth.Caller) (Task, error) {
				return s.sendChannelSpoken(ref, text, mode, why, caller, "", in.Conversation, in.Conversation && in.Interrupted)
			}
		}
		t, err := sendChannel(r.PathValue("id"), in.Text, in.Mode, in.Why, callerOf(r))
		if err == nil && callerOf(r).Role == auth.Owner {
			s.vocabLearn("", r.PathValue("id"), in.Text, in.Voice, in.Heard, t.Status)
		}
		if in.Voice {
			fields := map[string]any{"channel": r.PathValue("id"), "task": t.ID, "conversation": t.Conversation,
				"interrupted": t.Interrupted, "client": callerOf(r).Name}
			if err != nil {
				fields["err"] = err.Error()
			}
			s.dlog("srv.channel.msg.in", diag.With(fields, "text", in.Text))
		}
		if callerOf(r).Role != auth.Owner {
			t = Task{ID: t.ID, Channel: t.Channel, Status: t.Status, Origin: t.Origin, Created: t.Created}
		}
		reply(w, t, err)
	})
	channelOp := func(op func(string) error) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { reply(w, ok(), op(r.PathValue("id"))) }
	}
	handle("POST /channels/{id}/stop", owner, func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Session *string
			Idle    bool
		}
		if r.ContentLength != 0 && !decode(w, r, &in) {
			return
		}
		if in.Idle && in.Session == nil {
			reply(w, nil, errors.New("include the expected session ID to close an idle session"))
			return
		}
		reply(w, ok(), s.stopChannel(r.PathValue("id"), in.Session, in.Idle))
	})
	handle("POST /channels/{id}/session", owner, func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Agent   string
			Session *string
		}
		if !decode(w, r, &in) {
			return
		}
		if in.Session == nil {
			reply(w, nil, errors.New("include the expected session ID, or an empty string if there is no session"))
			return
		}
		v, err := s.ReplaceChannelSession(r.PathValue("id"), in.Agent, *in.Session)
		reply(w, v, err)
	})
	handle("POST /channels/{id}/archive", owner, channelOp(s.ArchiveChannel))
	// Re-opening is harmless and reversible: the main session may too.
	handle("POST /channels/{id}/unarchive", drive, func(w http.ResponseWriter, r *http.Request) {
		reply(w, ok(), s.unarchiveChannel(r.PathValue("id"), callerOf(r)))
	})
	// Renaming a channel and setting its topic: the main session may.
	handle("POST /channels/{id}/rename", drive, func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Name string }
		if !decode(w, r, &in) {
			return
		}
		ch, err := s.RenameChannel(r.PathValue("id"), in.Name, callerOf(r))
		reply(w, ch, err)
	})
	handle("POST /channels/{id}/topic", drive, func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Topic string }
		if !decode(w, r, &in) {
			return
		}
		ch, err := s.SetChannelTopic(r.PathValue("id"), in.Topic, callerOf(r))
		reply(w, ch, err)
	})
	// The main session withdraws a channel it asked for (Luiz denies).
	handle("POST /channels/{id}/withdraw", drive, func(w http.ResponseWriter, r *http.Request) {
		ch, err := s.WithdrawChannel(r.PathValue("id"), callerOf(r))
		reply(w, ch, err)
	})
	handle("DELETE /channels/{id}", owner, channelOp(s.DeleteChannel))
	answerChannel := func(allow bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			ch, err := s.AnswerChannel(r.PathValue("id"), allow)
			reply(w, ch, err)
		}
	}
	handle("POST /channels/{id}/approve", owner, answerChannel(true))
	handle("POST /channels/{id}/deny", owner, answerChannel(false))
	handle("POST /channels/{id}/merge", owner, func(w http.ResponseWriter, r *http.Request) {
		out, err := s.MergeChannel(r.PathValue("id"))
		reply(w, map[string]string{"result": out}, err)
	})
	handle("GET /schedules", read, func(w http.ResponseWriter, r *http.Request) {
		reply(w, s.Schedules(callerOf(r)), nil)
	})
	handle("POST /schedules", drive, func(w http.ResponseWriter, r *http.Request) {
		var in ScheduleSpec
		if !decode(w, r, &in) {
			return
		}
		if callerOf(r).Role != auth.Owner {
			if _, err := s.ChannelInfo(in.Channel, callerOf(r)); err != nil {
				reply(w, nil, err)
				return
			}
		}
		sch, err := s.AddSchedule(in, callerOf(r))
		reply(w, sch, err)
	})
	handle("POST /schedules/{id}/pause", drive, func(w http.ResponseWriter, r *http.Request) {
		why := "paused by Luiz"
		if callerOf(r).Role == auth.Main {
			why = whyMainPaused
		}
		sch, err := s.PauseSchedule(r.PathValue("id"), why)
		reply(w, sch, err)
	})
	// Main may resume its own schedules that it previously paused.
	handle("POST /schedules/{id}/resume", drive, func(w http.ResponseWriter, r *http.Request) {
		sch, err := s.resumeSchedule(r.PathValue("id"), callerOf(r))
		reply(w, sch, err)
	})
	handle("DELETE /schedules/{id}", owner, func(w http.ResponseWriter, r *http.Request) {
		reply(w, ok(), s.DeleteSchedule(r.PathValue("id")))
	})
	// Tasks with plans (plans.go, docs/tasks.md): Luiz's only, like a
	// channel's conversation. The main session keeps /schedules.
	handle("GET /plans", owner, func(w http.ResponseWriter, r *http.Request) {
		ps, err := s.Plans(r.URL.Query().Get("channel"))
		reply(w, ps, err)
	})
	handle("POST /plans", owner, func(w http.ResponseWriter, r *http.Request) {
		var in PlanSpec
		if !decode(w, r, &in) {
			return
		}
		p, err := s.CreatePlan(in, callerOf(r))
		if err == nil && strings.TrimSpace(in.Text) != "" {
			// Planned by conversation: his first words go to the channel.
			if _, err = s.SendPlanMessage(p.ID, in.Text, in.Voice, false, callerOf(r)); err == nil {
				p, err = s.GetPlan(p.ID)
			}
		}
		reply(w, p, err)
	})
	handle("GET /plans/{id}", owner, func(w http.ResponseWriter, r *http.Request) {
		p, err := s.GetPlan(r.PathValue("id"))
		reply(w, p, err)
	})
	handle("POST /plans/{id}/edit", owner, func(w http.ResponseWriter, r *http.Request) {
		var in PlanEdit
		if !decode(w, r, &in) {
			return
		}
		res, err := s.EditPlan(r.PathValue("id"), in, callerOf(r))
		reply(w, res, err)
	})
	handle("POST /plans/{id}/undo", owner, func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Rev int `json:"rev"`
		}
		if !decode(w, r, &in) {
			return
		}
		res, err := s.UndoPlan(r.PathValue("id"), in.Rev, callerOf(r))
		reply(w, res, err)
	})
	// The task's own conversation in its channel (plantools.go).
	handle("GET /plans/{id}/messages", owner, func(w http.ResponseWriter, r *http.Request) {
		ts, err := s.PlanMessages(r.PathValue("id"))
		reply(w, ts, err)
	})
	handle("POST /plans/{id}/messages", owner, func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Text         string `json:"text"`
			Voice        bool   `json:"voice"`
			Conversation bool   `json:"conversation"`
			Heard        string `json:"heard"`
		}
		if !decode(w, r, &in) {
			return
		}
		t, err := s.SendPlanMessage(r.PathValue("id"), in.Text, in.Voice, in.Conversation, callerOf(r))
		if err == nil {
			s.vocabLearn("", t.Channel, in.Text, in.Voice, in.Heard, t.Status)
		}
		reply(w, t, err)
	})
	handle("POST /plans/{id}/run", owner, func(w http.ResponseWriter, r *http.Request) {
		p, err := s.RunPlan(r.PathValue("id"), OriginLuiz)
		reply(w, p, err)
	})
	handle("POST /plans/{id}/skip-ssh/{task}", owner, func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if err := s.SkipSSH(id, r.PathValue("task")); err != nil {
			reply(w, nil, err)
			return
		}
		p, err := s.GetPlan(id)
		reply(w, p, err)
	})
	handle("POST /plans/{id}/cancel", owner, func(w http.ResponseWriter, r *http.Request) {
		p, err := s.CancelRun(r.PathValue("id"))
		reply(w, p, err)
	})
	handle("POST /plans/{id}/pause", owner, func(w http.ResponseWriter, r *http.Request) {
		p, err := s.PausePlan(r.PathValue("id"), "paused by Luiz")
		reply(w, p, err)
	})
	handle("POST /plans/{id}/resume", owner, func(w http.ResponseWriter, r *http.Request) {
		p, err := s.ResumePlan(r.PathValue("id"))
		reply(w, p, err)
	})
	handle("DELETE /plans/{id}", owner, func(w http.ResponseWriter, r *http.Request) {
		reply(w, ok(), s.DeletePlan(r.PathValue("id")))
	})
	// Action requests (actions.go): the main session asks, Luiz answers.
	handle("GET /requests", read, func(w http.ResponseWriter, r *http.Request) {
		all := s.Requests()
		caller := callerOf(r)
		if caller.Role == auth.Owner {
			all = append(all, s.mcpPending()...)
			all = append(all, s.delegationCards()...)
		}
		all = slices.DeleteFunc(all, func(q ActionRequest) bool {
			return q.Kind == ActEnrollMachine && caller.Role == auth.Owner && (q.Enrollment == nil || q.Enrollment.Signer != caller.Device)
		})
		for i := range all {
			all[i].Enrollment = nil
			if caller.Role != auth.Owner {
				all[i].Advisory = nil
			}
		}
		if caller.Role != auth.Owner {
			// A task's step approvals are about a channel's work: Luiz's.
			all = slices.DeleteFunc(all, func(q ActionRequest) bool { return q.Kind == ActApproveStep || q.Kind == ActProjectReview })
		}
		reply(w, all, nil)
	})
	handle("POST /requests", drive, func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Kind, Target, Why string
			Machine           machines.AddRequest
		}
		if !decode(w, r, &in) {
			return
		}
		var req ActionRequest
		var filed bool
		var err error
		if in.Kind == ActEnrollMachine {
			req, filed, err = s.requestEnrollment(r.Context(), callerOf(r), in.Target, in.Machine, in.Why)
		} else {
			req, filed, err = s.RequestAction(in.Kind, in.Target, in.Why, callerOf(r))
		}
		req.Enrollment = nil
		reply(w, map[string]any{"request": req, "filed": filed}, err)
	})
	answerRequest := func(allow bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			id, caller := r.PathValue("id"), callerOf(r)
			if r.URL.Query().Get("voice") == "true" {
				req, err := s.answerDescribedProjectVoice(id, allow, caller)
				reply(w, req, err)
				return
			}
			req, err := s.answerAction(id, allow, false, caller.Device)
			req.Enrollment = nil
			reply(w, req, err)
		}
	}
	handle("POST /requests/{id}/approve", owner, answerRequest(true))
	handle("POST /requests/{id}/deny", owner, answerRequest(false))
	handle("POST /requests/{id}/withdraw", drive, func(w http.ResponseWriter, r *http.Request) {
		req, err := s.WithdrawAction(r.PathValue("id"), callerOf(r))
		req.Enrollment = nil
		reply(w, req, err)
	})
	handle("GET /files/recent", owner, s.serveRecentFiles)
	handle("POST /speak", speak, func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Session, Text, Details string
			// Accept legacy clients. Only the displayed message determines speech.
			Spoken string
			Later  bool
		}
		if !decode(w, r, &in) {
			return
		}
		if c := callerOf(r); c.Role == auth.Agent && c.Session != in.Session {
			fail(w, http.StatusForbidden, errors.New("forbidden: an agent may only speak for its own session"))
			return
		}
		task, err := s.SpeakReply(in.Session, Reply{Text: in.Text, Spoken: in.Spoken, Details: in.Details, Later: in.Later})
		reply(w, map[string]string{"task": task}, err)
	})
	handle("GET /events", read, s.serveEvents)
	s.lifecycleRoutes(handle) // GET /version, GET /health (lifecycle.go)
	s.updateRoutes(handle)    // GET /update, POST /update/check, /update/apply (update.go)
	handle("POST /diag", owner, s.serveDiag)
	s.bugRoutes(handle)

	// Remote machines (machines.go, docs/machines.md §2.4): Luiz alone
	// adds, changes and removes them; the main session may read their
	// names, states, agents and roots, nothing more.
	hub := func(w http.ResponseWriter) MachineHub {
		if s.cfg.Machines == nil {
			reply(w, nil, errNoMachines)
		}
		return s.cfg.Machines
	}
	s.sshRoutes(handle)
	s.enrollmentRoutes(handle)
	handle("GET /machines", read, func(w http.ResponseWriter, r *http.Request) {
		if h := hub(w); h != nil {
			if callerOf(r).Role == auth.Owner {
				reply(w, h.List(), nil)
			} else {
				reply(w, h.ListMain(), nil)
			}
		}
	})
	handle("GET /machines/suggestions", owner, func(w http.ResponseWriter, r *http.Request) {
		if h := hub(w); h != nil {
			reply(w, h.Suggestions(), nil)
		}
	})
	handle("GET /machines/{name}", owner, func(w http.ResponseWriter, r *http.Request) {
		if h := hub(w); h != nil {
			v, err := h.Get(r.PathValue("name"))
			reply(w, v, err)
		}
	})
	handle("POST /machines", owner, func(w http.ResponseWriter, r *http.Request) {
		var in machines.AddRequest
		if h := hub(w); h != nil && decode(w, r, &in) {
			v, err := h.Add(in)
			reply(w, v, err)
		}
	})
	handle("POST /machines/{name}", owner, func(w http.ResponseWriter, r *http.Request) {
		var in machines.EditRequest
		if h := hub(w); h != nil && decode(w, r, &in) {
			if in.DefaultHarness != nil && *in.DefaultHarness != "" {
				name, err := s.resolveHarness(*in.DefaultHarness)
				if err != nil {
					reply(w, nil, err)
					return
				}
				in.DefaultHarness = &name
			}
			v, err := h.Edit(r.PathValue("name"), in)
			reply(w, v, err)
		}
	})
	handle("DELETE /machines/{name}", owner, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		uninstall := q.Get("uninstall") == "1"
		logs := q.Get("logs")
		if logs != "" && logs != "keep" && logs != "delete" {
			reply(w, nil, fmt.Errorf("logs must be keep or delete, not %q", logs))
			return
		}
		if logs == "delete" && !uninstall {
			reply(w, nil, errors.New("logs=delete needs uninstall=1"))
			return
		}
		reply(w, ok(), s.RemoveMachine(r.PathValue("name"), uninstall, logs == "delete"))
	})
	handle("POST /machines/{name}/trust", owner, func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Fingerprint string `json:"fingerprint"`
		}
		if h := hub(w); h != nil && decode(w, r, &in) {
			v, err := h.Trust(r.PathValue("name"), in.Fingerprint)
			reply(w, v, err)
		}
	})
	handle("POST /machines/{name}/check", owner, func(w http.ResponseWriter, r *http.Request) {
		if h := hub(w); h != nil {
			v, err := h.Check(r.PathValue("name"), 90*time.Second)
			reply(w, v, err)
		}
	})
	handle("POST /machines/{name}/ack", owner, func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID string `json:"id"`
		}
		if h := hub(w); h != nil && decode(w, r, &in) {
			v, err := h.Ack(r.PathValue("name"), in.ID)
			reply(w, v, err)
		}
	})

	// Pairing and devices.
	handle("POST /pair", owner, func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Name string
			Role auth.Role
		}
		if !decode(w, r, &in) {
			return
		}
		if in.Role == "" {
			in.Role = auth.Owner
		}
		if in.Name == "" {
			in.Name = "device"
		}
		code, exp, err := s.auth().NewCode(in.Name, in.Role, 10*time.Minute)
		reply(w, map[string]any{"code": code, "expires": exp, "urls": s.remoteURLs(), "pin": s.pin()}, err)
	})
	handle("POST /pair/claim", public, func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Code, Name string }
		if !decode(w, r, &in) {
			return
		}
		tok, dev, err := s.auth().Claim(in.Code, in.Name)
		if err != nil {
			fail(w, http.StatusForbidden, err)
			return
		}
		reply(w, map[string]any{"token": tok, "device": dev}, nil)
	})
	// A new TLS key (switchboard cert rotate): every other owner device
	// must pair again (rotate.go).
	handle("POST /tls/rotate", owner, func(w http.ResponseWriter, r *http.Request) {
		res, err := s.RotateTLS(callerOf(r))
		reply(w, res, err)
	})
	handle("GET /devices", owner, func(w http.ResponseWriter, r *http.Request) {
		reply(w, s.auth().Devices(), nil)
	})
	handle("DELETE /devices/{id}", owner, func(w http.ResponseWriter, r *http.Request) {
		reply(w, ok(), s.auth().Revoke(r.PathValue("id")))
	})
	handle("GET /settings", read, func(w http.ResponseWriter, r *http.Request) {
		reply(w, s.Settings(), nil)
	})
	handle("PUT /settings", owner, func(w http.ResponseWriter, r *http.Request) {
		var in Settings
		if !decode(w, r, &in) {
			return
		}
		st, err := s.SetSettings(in)
		reply(w, st, err)
	})
	// The owner's profile (profile.go): the main session reads it to
	// address him; only he changes it.
	handle("GET /profile", read, func(w http.ResponseWriter, r *http.Request) {
		reply(w, s.Profile(), nil)
	})
	handle("POST /profile", owner, func(w http.ResponseWriter, r *http.Request) {
		var in ProfileUpdate
		if !decode(w, r, &in) {
			return
		}
		p, err := s.SetProfile(in)
		reply(w, p, err)
	})
	handle("GET /whoami", read, func(w http.ResponseWriter, r *http.Request) {
		c := callerOf(r)
		reply(w, map[string]string{"role": string(c.Role), "device": c.Device, "name": c.Name}, nil)
	})
	return m
}

// Routes are the patterns the last Handler registered ("GET /sessions"),
// for tests that walk every route.
func (s *Server) Routes() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.routes...)
}

func (s *Server) auth() *auth.Store { return s.cfg.Auth }

// remoteURLs are where devices reach the server now.
func (s *Server) remoteURLs() []string {
	if s.cfg.RemoteURLs == nil {
		return []string{}
	}
	return s.cfg.RemoteURLs()
}

// caller authenticates r. Without an auth store (tests only) every caller is
// an owner; cmd/switchboard always sets one.
func (s *Server) caller(r *http.Request) (auth.Caller, error) {
	if s.cfg.Auth == nil {
		return auth.Caller{Role: auth.Owner, Name: "test"}, nil
	}
	return s.cfg.Auth.Authenticate(r)
}

func callerOf(r *http.Request) auth.Caller {
	c, _ := r.Context().Value(callerKey{}).(auth.Caller)
	return c
}

// visible refuses the main role a channel's session (as if it did not
// exist): a sub-channel's conversation is Luiz's, never the main session's.
func (s *Server) visible(w http.ResponseWriter, r *http.Request) bool {
	if callerOf(r).Role == auth.Owner || !s.channelSession(r.PathValue("id")) {
		return true
	}
	reply(w, nil, fmt.Errorf("no session %q", r.PathValue("id")))
	return false
}

// channelSession says whether ref is a channel's session.
func (s *Server) channelSession(ref string) bool {
	sess, err := s.Session(ref)
	return err == nil && sess.Channel != ""
}

// forMain says whether the main role may see e: nothing about a channel's
// sessions or tasks, only channel and schedule summaries.
func forMain(e Event) bool {
	if e.Type == "vocab" {
		return false // the phone's word lists (vocab.go)
	}
	if e.Channel == "" {
		return true
	}
	return e.Session == "" && e.Task == "" &&
		(strings.HasPrefix(e.Type, "channel.") || strings.HasPrefix(e.Type, "schedule."))
}

func allowed(role auth.Role, need right) bool {
	if need == anyRole {
		return role == auth.Owner || role == auth.Main || role == auth.Agent
	}
	switch role {
	case auth.Owner:
		return true
	case auth.Main:
		return need == read || need == drive
	case auth.Agent:
		return need == speak
	}
	return false
}

// Both transports subscribe before acknowledging the connection, and
// share visibility, replay, heartbeats and drain behavior.
func (s *Server) serveEvents(w http.ResponseWriter, r *http.Request) {
	session := r.URL.Query().Get("session")
	main := callerOf(r).Role != auth.Owner
	liveMain := main && r.URL.Query().Get("main_live") == "true"
	ch, cancel := s.Subscribe()
	defer cancel()
	who, since := callerOf(r).Name, time.Now()
	s.dlog("srv.sse.connect", map[string]any{"client": who, "role": string(callerOf(r).Role), "session": session})
	defer func() {
		s.dlog("srv.sse.disconnect", map[string]any{"client": who, "session": session, "secs": time.Since(since).Seconds()})
	}()
	ctx := r.Context()
	var write func(string) bool
	if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		if release, ok := ctx.Value(releaseUpgradeKey{}).(func()); ok {
			defer release()
		}
		defer ws.CloseNow()
		// Only control frames are accepted. Commands stay on authenticated HTTP routes.
		ctx = ws.CloseRead(context.WithoutCancel(ctx))
		write = func(frame string) bool {
			timeout, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			return ws.Write(timeout, websocket.MessageText, []byte(frame)) == nil
		}
	} else {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		rc := http.NewResponseController(w)
		write = func(frame string) bool {
			if !strings.HasPrefix(frame, ":") {
				frame = "data: " + frame
			}
			_, err := fmt.Fprint(w, frame+"\n\n")
			return err == nil && rc.Flush() == nil
		}
	}
	if !write(": connected") {
		return
	}
	// A comment now and then, so a quiet stream isn't taken for a dead one.
	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()
	// send writes e if this client may see it; true once it was the
	// server.restarting event, which every client gets and which ends
	// the stream (lifecycle.go).
	send := func(e Event) bool {
		last := e.Type == EventRestarting
		if !last && session != "" && e.Session != session {
			return false
		}
		if main && !forMain(e) {
			return false
		}
		if liveMain && (strings.HasPrefix(e.Type, "task.") || e.Type == "speak") {
			return false
		}
		if main && strings.HasPrefix(e.Type, "task.") {
			switch e.Type {
			case "task.done", "task.failed", "task.lost":
				e.Text = mainLine(e.Text, 240)
			default:
				e.Text = ""
			}
		}
		data, _ := json.Marshal(e)
		return !write(string(data)) || last
	}
	// ?after=<seq>: the stored events after it first (from the rotated
	// files too), then live ones, none twice (retention.go).
	var last int64
	if q := r.URL.Query(); q.Has("after") {
		after, err := strconv.ParseInt(q.Get("after"), 10, 64)
		if err != nil || after < 0 {
			write(": bad after")
			return
		}
		first := true
		var gap bool
		last, gap = s.replayEvents(after, func(e Event) bool {
			if first && after > 0 && e.Seq > after+1 {
				if !write(": gap") {
					return false
				}
			}
			first = false
			if e.Type != EventRestarting && send(e) {
				return false
			}
			return ctx.Err() == nil
		})
		if gap && first {
			if !write(": gap") {
				return
			}
		}
		// A seq ahead of this server's (a client that remembers another
		// server, or state restored from an older backup) would mute every
		// live event up to it: say so, and go on from now (TN-472).
		if cur := s.currentSeq(); last > cur {
			last = cur
			if !write(": reset") {
				return
			}
		}
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-ping.C:
			if !write(": ping") {
				return
			}
		case e := <-ch:
			if e.Seq <= last && e.Type != EventRestarting {
				continue // replayed already
			}
			if send(e) {
				return
			}
		case <-s.draining():
			// The server is stopping: what is queued, then the
			// restart event (if it was dropped for want of room).
			for {
				select {
				case e := <-ch:
					if send(e) {
						return
					}
					continue
				default:
				}
				break
			}
			send(s.life.restart)
			return
		}
	}
}

// Write the existing JSON representation without allocating an encoded copy
// of the entire transcript. The journal captured all items at one cursor.
func writeSessionSnapshot(w http.ResponseWriter, r *http.Request, snapshot native.Snapshot) {
	w.Header().Set("Content-Type", "application/json")
	if _, err := fmt.Fprintf(w, `{"seq":%d,"items":[`, snapshot.Seq); err != nil {
		return
	}
	for i, item := range snapshot.Items {
		if r.Context().Err() != nil {
			return
		}
		data, err := json.Marshal(item)
		if err != nil {
			return
		}
		if i != 0 {
			if _, err := io.WriteString(w, ","); err != nil {
				return
			}
		}
		if _, err := w.Write(data); err != nil {
			return
		}
	}
	if _, err := io.WriteString(w, `],"state":`); err != nil {
		return
	}
	state, err := json.Marshal(snapshot.State)
	if err == nil {
		_, _ = w.Write(append(state, '}', '\n'))
	}
}

const (
	sessionReplayIndividual = 32
	sessionReplayBatch      = 512
	sessionReplayProbe      = 4096
	sessionReplayCheapBytes = 256 << 10
	sessionBatchOps         = 128
	sessionBatchBytes       = 128 << 10
	sessionBatchPrefix      = `data: {"op":"batch","ops":[`
	// Reserve room for the envelope, 64-bit sequences and the SSE framing.
	sessionBatchOverhead = len(sessionBatchPrefix + `],"from":9223372036854775807,"seq":9223372036854775807}` + "\n\n")
)

// serveStream sends historical ops, then live ones. Clients opt into batch
// frames and snapshot hints with batch=1.
func (s *Server) serveStream(w http.ResponseWriter, r *http.Request) {
	if _, ok := w.(http.Flusher); !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	j, err := s.Journal(r.PathValue("id"))
	if err != nil {
		reply(w, nil, err)
		return
	}
	q := r.URL.Query()
	after, _ := strconv.ParseInt(q.Get("after"), 10, 64)
	past, live, cancel, known := j.Subscribe(after)
	defer cancel()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	stream := sessionStream{w: w, rc: http.NewResponseController(w), ctx: r.Context()}
	defer stream.clearDeadline()
	if !stream.write([]byte(": connected\n\n")) {
		return
	}
	if !known {
		stream.notice("reset", 0)
		return
	}
	batched := q.Get("batch") == "1" && past.Len() > sessionReplayIndividual
	force := q.Get("replay") == "1"
	if batched && !force && stream.snapshotNeeded(past) {
		stream.notice("snapshot", past.Seq)
		return
	}
	if !stream.replay(past, batched, force) {
		return
	}

	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.draining():
			// The server is stopping: the client reconnects with its
			// last seq (a comment, so no op decoder trips on it).
			if stream.write([]byte(": " + EventRestarting + "\n\n")) {
				stream.flush()
			}
			return
		case <-ping.C:
			if !stream.write([]byte(": ping\n\n")) || !stream.flush() {
				return
			}
		case op, open := <-live:
			if !open || !stream.send(op) {
				return
			}
			// Read only what's already queued so a burst cannot delay the flush.
			for range len(live) {
				op, open = <-live
				if !open {
					break
				}
				if !stream.send(op) {
					return
				}
			}
			if !stream.flush() || !open {
				return
			}
		}
	}
}

type sessionStream struct {
	w       http.ResponseWriter
	rc      *http.ResponseController
	ctx     context.Context
	writing bool
}

// Each group of writes gets a deadline so an idle stream stays open while a
// client that stops reading cannot hold the connection indefinitely.
func (s *sessionStream) write(data []byte) bool {
	if s.ctx.Err() != nil {
		return false
	}
	if !s.writing {
		_ = s.rc.SetWriteDeadline(time.Now().Add(10 * time.Second))
		s.writing = true
	}
	_, err := s.w.Write(data)
	return err == nil
}

func (s *sessionStream) clearDeadline() {
	if s.writing {
		_ = s.rc.SetWriteDeadline(time.Time{})
		s.writing = false
	}
}

func (s *sessionStream) flush() bool {
	err := s.rc.Flush()
	s.clearDeadline()
	return err == nil
}

func (s *sessionStream) send(v any) bool {
	data, err := json.Marshal(v)
	return err == nil && s.data(data)
}

func (s *sessionStream) data(data []byte) bool {
	return s.write([]byte("data: ")) && s.write(data) && s.write([]byte("\n\n"))
}

func (s *sessionStream) notice(op string, seq int64) {
	if s.send(native.Op{Op: op, Seq: seq}) {
		s.flush()
	}
}

func (s *sessionStream) snapshotNeeded(past native.Replay) bool {
	if past.Len() <= sessionReplayBatch || past.Len() <= past.Total/4 {
		return false
	}
	if past.Len() > sessionReplayProbe {
		return true
	}
	bytes := 0
	for i := range past.Len() {
		if s.ctx.Err() != nil {
			return false
		}
		data, err := json.Marshal(past.At(i))
		if err != nil || len(data)+sessionBatchOverhead > sessionBatchBytes {
			return true
		}
		bytes += len(data)
		if bytes > sessionReplayCheapBytes {
			return true
		}
	}
	return false
}

func (s *sessionStream) replay(past native.Replay, batched, force bool) bool {
	if !batched {
		for i := range past.Len() {
			if !s.send(past.At(i)) || ((i+1)%sessionBatchOps == 0 && !s.flush()) {
				return false
			}
		}
		return s.flush()
	}
	var batch []byte
	var first, last int64
	count := 0
	budget := sessionBatchBytes - sessionBatchOverhead + len(sessionBatchPrefix)
	flush := func() bool {
		if count > 0 {
			batch = append(batch, `],"from":`...)
			batch = strconv.AppendInt(batch, first, 10)
			batch = append(batch, `,"seq":`...)
			batch = strconv.AppendInt(batch, last, 10)
			batch = append(batch, "}\n\n"...)
			if !s.write(batch) {
				return false
			}
			batch = batch[:len(sessionBatchPrefix)]
			count = 0
		}
		return s.flush()
	}
	for i := range past.Len() {
		if s.ctx.Err() != nil {
			return false
		}
		op := past.At(i)
		data, err := json.Marshal(op)
		if err != nil {
			return false
		}
		if len(data)+sessionBatchOverhead > sessionBatchBytes {
			if !force {
				s.notice("snapshot", past.Seq)
				return false
			}
			if !flush() || !s.data(data) || !s.flush() {
				return false
			}
			continue
		}
		if count == sessionBatchOps || (count > 0 && len(batch)+len(data)+1 > budget) {
			if !flush() {
				return false
			}
		}
		if batch == nil {
			capacity := min(sessionBatchBytes, max(4096, len(data)*min(past.Len(), sessionBatchOps)+sessionBatchOverhead))
			batch = append(make([]byte, 0, capacity), sessionBatchPrefix...)
		}
		if count == 0 {
			first = op.Seq
		} else {
			batch = append(batch, ',')
		}
		last = op.Seq
		batch = append(batch, data...)
		count++
	}
	return flush()
}

func ok() map[string]bool { return map[string]bool{"ok": true} }

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			fail(w, http.StatusRequestEntityTooLarge, fmt.Errorf("%w (at most %d bytes)", errTooLarge, tooBig.Limit))
			return false
		}
		reply(w, nil, fmt.Errorf("bad request body: %w", err))
		return false
	}
	return true
}

func fail(w http.ResponseWriter, code int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func reply(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		code := http.StatusBadRequest
		if m := err.Error(); strings.HasPrefix(m, "no session") || strings.HasPrefix(m, "no task") || strings.HasPrefix(m, "no machine") ||
			strings.HasPrefix(m, "no channel") || strings.HasPrefix(m, "no schedule") || strings.HasPrefix(m, "no request") {
			code = http.StatusNotFound
		}
		if errors.Is(err, errChannelSessionChanged) || errors.Is(err, errChannelSessionActive) {
			code = http.StatusConflict
		}
		w.WriteHeader(code)
		body := map[string]string{"error": err.Error()}
		var typed interface{ Code() string }
		if errors.As(err, &typed) {
			body["error_code"] = typed.Code()
		}
		_ = json.NewEncoder(w).Encode(body)
		return
	}
	_ = json.NewEncoder(w).Encode(v)
}
