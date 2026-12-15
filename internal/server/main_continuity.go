package server

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"switchboard/internal/auth"
	"switchboard/internal/fsutil"
	"switchboard/internal/redact"
)

const (
	mainStateVersion   = 1
	mainBootstrapLimit = 8 << 10
	mainOpHeader       = "Switchboard-Main-Operation"
	mainTurnHeader     = "Switchboard-Main-Turn"
)

// The registry transaction covers Main's checkpoint, outstanding notifications
// and their visible replies. Terminal logs and the model's SDK session are disposable.
type mainContinuity struct {
	RuntimeEstablished bool                     `json:"runtime_established,omitempty"`
	Version            int                      `json:"version"`
	Cursor             json.RawMessage          `json:"cursor,omitempty"`
	Notices            map[string]mainNotice    `json:"notices,omitempty"`
	Operations         map[string]mainOperation `json:"operations,omitempty"`
	Memories           map[string]MainMemory    `json:"memories,omitempty"`
	Decisions          []MainMemory             `json:"decisions,omitempty"`
	DeletedEvidence    map[string]bool          `json:"deleted_evidence,omitempty"`
}

type mainOperation struct {
	Turn   string `json:"turn"`
	Method string `json:"method"`
	Status int    `json:"status,omitempty"`
	Ref    string `json:"ref,omitempty"`
}

type mainNotice struct {
	ID               string    `json:"id"`
	Task             string    `json:"task"`
	Session          string    `json:"session,omitempty"`
	Channel          string    `json:"channel,omitempty"`
	Status           string    `json:"status"`
	Time             time.Time `json:"time"`
	Seq              int64     `json:"seq,omitempty"`
	Summary          string    `json:"summary,omitempty"`
	Source           string    `json:"source,omitempty"`
	RewriteAvailable bool      `json:"rewrite_available,omitempty"`
}

type mainRuntimeCommand struct {
	Action  string `json:"action"`
	ID      string `json:"id,omitempty"`
	Text    string `json:"text,omitempty"`
	Spoken  string `json:"spoken,omitempty"`
	Details string `json:"details,omitempty"`
}

func (s *Server) mainStateLocked() *mainContinuity {
	if s.reg.MainState == nil {
		s.reg.MainState = &mainContinuity{Version: mainStateVersion}
	}
	m := s.reg.MainState
	if m.Notices == nil {
		m.Notices = make(map[string]mainNotice)
	}
	if m.Operations == nil {
		m.Operations = make(map[string]mainOperation)
	}
	if m.Memories == nil {
		m.Memories = make(map[string]MainMemory)
	}
	if m.DeletedEvidence == nil {
		m.DeletedEvidence = make(map[string]bool)
	}
	return m
}

func (s *Server) mainCallerLocked(c auth.Caller) (*Session, error) {
	for _, sess := range s.reg.Sessions {
		if c.Role == auth.Main && c.Device != "" && sess.MainDevice == c.Device && sess.live() && s.isMainLocked(sess.ID) {
			return sess, nil
		}
	}
	return nil, errForbidden
}

func mainLine(text string, limit int) string {
	return clip(redact.String(text), limit)
}

func (s *Server) mainResultAllowedLocked(t *Task) bool {
	return t.Origin == OriginMain && !s.isMainLocked(t.Session) &&
		(t.Channel != "" || t.Session != "") && t.MainReplyTo == ""
}

func (s *Server) mainTaskSummaryLocked(t *Task) string {
	if t.Channel != "" {
		return channelTaskSummary(t)
	}
	if t.ProjectJob != nil {
		return mainLine(t.projectSummary(), 240)
	}
	return mainLine(firstNonEmpty(t.Reply, firstNonEmpty(t.Final, t.Note)), 240)
}

func mainReplyTaskID(id string) string {
	sum := sha256.Sum256([]byte(id))
	return "t" + hex.EncodeToString(sum[:12])
}

func (s *Server) recordMainResultLocked(t *Task, seq int64) {
	if t.open() || t.MainHandled || !s.mainResultAllowedLocked(t) {
		return
	}
	m := s.mainStateLocked()
	if !m.RuntimeEstablished && t.MainTurn == "" {
		for _, sess := range s.reg.Sessions {
			if sess.live() && s.isMainLocked(sess.ID) && sess.MainProtocol == 0 {
				return // this completion still belongs to the legacy live stream
			}
		}
	}
	id := "result:" + t.ID
	if t.MainResultSeq == 0 {
		t.MainResultSeq = seq
	}
	if _, exists := m.Notices[id]; exists {
		return
	}
	if reply := s.findTaskLocked(mainReplyTaskID(id)); reply != nil && reply.MainReplyTo == id {
		t.MainHandled = true
		return
	}
	session := t.Session
	if t.Channel != "" {
		session = ""
	}
	m.Notices[id] = mainNotice{ID: id, Task: t.ID, Session: session, Channel: t.Channel, Status: t.Status, Time: taskEnd(t),
		Seq: t.MainResultSeq, Summary: s.mainTaskSummaryLocked(t), Source: "summary:" + t.ID}
}

// A reply event was published only after its reply and ACK were committed.
// A locally retained receipt can therefore survive a registry rollback.
// It restores the existing reply record without announcing it again. Other
// events beyond the restored registry never authorize or recover mutations.
func (s *Server) recoverMainReceiptLocked(e Event, tasks map[string]*Task) bool {
	if e.Type != "task.done" {
		return false
	}
	id, _ := e.Data["main_receipt"].(string)
	kind, sourceID, ok := strings.Cut(id, ":")
	if !ok || e.Task != mainReplyTaskID(id) {
		return false
	}
	t := tasks[sourceID]
	m := s.mainStateLocked()
	switch kind {
	case "result":
		if t == nil || t.open() || !s.mainResultAllowedLocked(t) || t.MainHandled {
			return false
		}
		t.MainHandled = true
	case "turn":
		if t == nil || t.MainCompleted || !s.isMainLocked(t.Session) || !t.MainClaimed {
			return false
		}
		t.MainCompleted = true
		s.clearMainOpsLocked(t.ID)
	default:
		return false
	}
	delete(m.Notices, id)
	if sess, err := s.findLocked(e.Session); tasks[e.Task] == nil && err == nil && s.isMainLocked(sess.ID) && s.sessionHistoryRetainedLocked(sess) {
		reply := &Task{ID: e.Task, Session: e.Session, MainReplyTo: id, Status: TaskDone, Reply: redact.String(e.Text),
			Created: e.Time, Started: &e.Time, Ended: &e.Time}
		s.reg.Tasks = append(s.reg.Tasks, reply)
		tasks[reply.ID] = reply
	}
	return true
}

// Fold retained events in order, then reconcile any missing segment against
// the registry. A checkpoint includes the last event's timestamp to detect
// repeated sequence numbers after an older backup is restored.
type mainCursor struct {
	Seq  int64     `json:"seq"`
	Time time.Time `json:"time,omitempty"`
}

func (s *Server) mainReplayLocked() (bool, error) {
	m := s.mainStateLocked()
	var cursor mainCursor
	corrupt := len(m.Cursor) != 0 && json.Unmarshal(m.Cursor, &cursor) != nil
	if s.mainReplayChecked && len(m.Cursor) != 0 && !corrupt && cursor.Seq == s.reg.Seq {
		rebuilt := false
		for _, t := range s.reg.Tasks {
			_, pending := m.Notices["result:"+t.ID]
			if !pending && !t.open() && !t.MainHandled && s.mainResultAllowedLocked(t) {
				s.recordMainResultLocked(t, 0)
				rebuilt = true
			}
		}
		if !rebuilt {
			return false, nil
		}
		return true, s.reg.save(s.cfg.registryPath())
	}
	last := mainCursor{Seq: s.reg.Seq}
	want := cursor.Seq + 1
	matched := cursor.Seq == 0 || cursor.Time.IsZero()
	gap := corrupt || cursor.Seq > s.reg.Seq || len(m.Cursor) == 0
	tasks := make(map[string]*Task, len(s.reg.Tasks))
	for _, t := range s.reg.Tasks {
		tasks[t.ID] = t
	}
	for _, p := range fsutil.RotatedFiles(s.cfg.eventsPath(), eventsKeep) {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		scan := bufio.NewScanner(f)
		scan.Buffer(make([]byte, 64<<10), 16<<20)
		for scan.Scan() {
			var e Event
			if json.Unmarshal(scan.Bytes(), &e) != nil {
				gap = true
				continue
			}
			if s.recoverMainReceiptLocked(e, tasks) {
				gap = true
			}
			if e.Seq == cursor.Seq && e.Time.Equal(cursor.Time) {
				matched = true
			}
			if e.Seq < want || e.Seq > last.Seq {
				continue
			}
			if e.Seq != want {
				gap = true
			}
			want = e.Seq + 1
			if e.Seq == last.Seq {
				last.Time = e.Time
			}
			if t := tasks[e.Task]; t != nil && e.Type == "task."+t.Status && !t.open() {
				s.recordMainResultLocked(t, e.Seq)
			}
		}
		if scan.Err() != nil {
			gap = true
		}
		f.Close()
	}
	gap = gap || want <= last.Seq || !matched
	if gap {
		for _, t := range s.reg.Tasks {
			s.recordMainResultLocked(t, 0)
		}
	}
	old := m.Cursor
	m.Cursor, _ = json.Marshal(last)
	if err := s.reg.save(s.cfg.registryPath()); err != nil {
		m.Cursor = old
		return gap, err
	}
	s.mainReplayChecked = true
	return gap, nil
}

func (s *Server) mainNoticesLocked() []mainNotice {
	m := s.mainStateLocked()
	out := make([]mainNotice, 0, len(m.Notices))
	tasks := make(map[string]*Task, len(s.reg.Tasks))
	for _, t := range s.reg.Tasks {
		tasks[t.ID] = t
	}
	for _, n := range m.Notices {
		if strings.HasPrefix(n.ID, "result:") {
			if t := tasks[n.Task]; t == nil || !s.taskHistoryRetainedLocked(t) {
				n.Source, n.Summary, n.RewriteAvailable = "", "", false
			} else {
				n.Summary = s.mainTaskSummaryLocked(t)
				n.Source = "summary:" + t.ID
				n.RewriteAvailable = t.pendingProjectRewrite()
			}
		}
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Seq != b.Seq {
			return a.Seq < b.Seq
		}
		if !a.Time.Equal(b.Time) {
			return a.Time.Before(b.Time)
		}
		return a.ID < b.ID
	})
	return out
}

func (s *Server) claimMainTurnLocked(sess *Session, id string) (string, error) {
	t := s.findTaskLocked(id)
	if t == nil || t.Session != sess.ID || t.Origin != OriginLuiz || !t.open() || t.Status == TaskQueued ||
		t.MainClaimed || t.MainCompleted {
		return "", errors.New("owner turn is no longer available")
	}
	t.MainClaimed = true
	if err := s.reg.save(s.cfg.registryPath()); err != nil {
		t.MainClaimed = false
		return "", err
	}
	if s.cfg.MainBugHints {
		return pasteText(t) + mainBugInstruction, nil
	}
	return pasteText(t), nil
}

func (s *Server) bindMainDispatch(c auth.Caller, r *http.Request) (auth.Caller, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, err := s.mainCallerLocked(c)
	if err != nil {
		return c, err
	}
	id, op := r.Header.Get(mainTurnHeader), r.Header.Get(mainOpHeader)
	t := s.findTaskLocked(id)
	if t == nil || t.Session != sess.ID || !t.MainClaimed || t.MainCompleted || !t.open() || len(op) > 96 ||
		(r.Method != "POST" && r.Method != "PUT" && r.Method != "DELETE" && r.Method != "PATCH") ||
		strings.HasPrefix(r.URL.Path, "/main/") {
		return c, errors.New("there is no active owner turn for this operation")
	}
	m := s.mainStateLocked()
	if prior, exists := m.Operations[op]; exists {
		for _, work := range s.reg.Tasks {
			if work.MainOp == op {
				return c, errors.New("operation already attempted; existing task " + work.ID + " is " + work.Status)
			}
		}
		if prior.Ref != "" {
			return c, errors.New("operation already attempted; check " + prior.Ref)
		}
		return c, errors.New("operation already attempted; check the existing outcome before retrying")
	}
	if len(m.Operations) >= 1000 {
		return c, errors.New("too many unresolved Main operations")
	}
	m.Operations[op] = mainOperation{Turn: id, Method: r.Method + " " + mainLine(r.URL.Path, 120)}
	if err := s.reg.save(s.cfg.registryPath()); err != nil {
		delete(m.Operations, op)
		return c, err
	}
	c.MainTurn, c.MainOp = id, op
	return c, nil
}

// Hold the response until the dispatch result is checkpointed. The body
// remains the original route's response. Only stable IDs survive in state.
type mainDispatchResponse struct {
	http.ResponseWriter
	body   bytes.Buffer
	status int
}

func (r *mainDispatchResponse) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
}

func (r *mainDispatchResponse) Write(b []byte) (int, error) { return r.body.Write(b) }

func (s *Server) serveMainDispatch(w http.ResponseWriter, r *http.Request, op string, fn http.HandlerFunc) {
	response := &mainDispatchResponse{ResponseWriter: w}
	fn(response, r)
	status := response.status
	if status == 0 {
		status = http.StatusOK
	}
	var out struct {
		ID      string
		Task    string
		Request *struct{ ID string }
	}
	_ = json.Unmarshal(response.body.Bytes(), &out)
	ref := firstNonEmpty(out.ID, out.Task)
	if out.Request != nil {
		ref = firstNonEmpty(ref, out.Request.ID)
	}
	s.mu.Lock()
	m := s.mainStateLocked()
	var err error
	if before, exists := m.Operations[op]; exists {
		after := before
		after.Status, after.Ref = status, mainLine(ref, 80)
		m.Operations[op] = after
		if err = s.reg.save(s.cfg.registryPath()); err != nil {
			m.Operations[op] = before
		}
	}
	s.mu.Unlock()
	if err != nil {
		fail(w, http.StatusServiceUnavailable, errors.New("operation outcome could not be checkpointed; check existing work before retrying"))
		return
	}
	w.WriteHeader(status)
	_, _ = w.Write(response.body.Bytes())
}

func (s *Server) recoverMainTurnsLocked() {
	m := s.mainStateLocked()
	work := make(map[string][]*Task)
	for _, task := range s.reg.Tasks {
		if task.MainTurn != "" {
			work[task.MainTurn] = append(work[task.MainTurn], task)
		}
	}
	for _, t := range s.reg.Tasks {
		if t.MainCompleted || (!t.MainClaimed && !(t.OwnerDevice != "" && t.Origin == OriginLuiz &&
			s.isMainLocked(t.Session) && t.Started != nil && t.Status == TaskLost)) {
			continue
		}
		id := "turn:" + t.ID
		if _, exists := m.Notices[id]; exists {
			continue
		}
		if t.Status == TaskDone && t.Reply != "" {
			t.MainCompleted = true
			s.clearMainOpsLocked(t.ID)
			continue
		}
		var found []string
		known := make(map[string]bool)
		uncertain := !t.MainClaimed
		for _, task := range work[t.ID] {
			known[task.MainOp] = true
			found = append(found, task.ID+" ("+task.Status+")")
			uncertain = uncertain || task.Status == TaskLost || task.DeliveryUncertain
		}
		for key, op := range m.Operations {
			if op.Turn != t.ID || known[key] {
				continue
			}
			if op.Ref != "" && op.Status >= 200 && op.Status < 300 {
				found = append(found, op.Ref)
			} else if op.Status == 0 || op.Status >= 500 {
				uncertain = true
			}
		}
		sort.Strings(found)
		summary := "The previous turn was interrupted. Ask the owner how to proceed."
		if len(found) > 0 {
			summary = "The previous turn was interrupted. The registry has " + strings.Join(found, ", ") + ". Check current status before taking action."
		}
		if uncertain {
			summary = "The previous turn was interrupted and an operation's outcome is uncertain. Ask the owner to verify it before retrying."
			if len(found) > 0 {
				summary += " Related records: " + strings.Join(found, ", ") + "."
			}
		}
		if t.open() {
			now := s.now()
			t.Status, t.Ended, t.Note = TaskLost, &now, "Main's turn was interrupted; see the recovery notice"
		}
		m.Notices[id] = mainNotice{ID: id, Task: t.ID, Status: "interrupted", Time: s.now(), Summary: mainLine(summary, 420), Source: "turn:" + t.ID}
	}
}

func (s *Server) recordMainDecisionLocked(e Event) {
	if !forMain(e) {
		return
	}
	scope, topic, status := "", "", e.Status
	switch e.Type {
	case "request.answered":
		scope, topic = "approval:"+e.Request, "request"
	case "session.answered":
		scope, topic = "session:"+e.Session, "session-prompt"
	case "session.stop_answered":
		scope, topic = "session:"+e.Session, "stop-worker"
	case "channel.created":
		scope, topic = "channel:"+e.Channel, "start-channel"
	case "channel.denied":
		scope, topic, status = "channel:"+e.Channel, "start-channel", "deny"
	default:
		return
	}
	if status != "allow" && status != "deny" {
		return
	}
	m := s.mainStateLocked()
	ref := e.Time.UTC().Format(time.RFC3339Nano) + ":" + strconv.FormatInt(e.Seq, 10)
	if len(m.Decisions) >= 32 {
		m.Decisions = append([]MainMemory(nil), m.Decisions[len(m.Decisions)-31:]...)
	}
	m.Decisions = append(m.Decisions, MainMemory{ID: ref, Kind: "confirmed", Scope: scope, Topic: topic,
		Text: status, Source: "event:" + ref, Time: e.Time})
}

func (s *Server) clearMainOpsLocked(turn string) {
	for id, op := range s.mainStateLocked().Operations {
		if op.Turn == turn {
			delete(s.reg.MainState.Operations, id)
		}
	}
}

// Checkpoint the reply and result handling in the same registry write. The
// reply's task ID is used by the app's normal conversation view and events.
func (s *Server) checkpointMainLocked(sess *Session, cmd mainRuntimeCommand, notification bool) error {
	m := s.mainStateLocked()
	var source *Task
	if notification {
		n, pending := m.Notices[cmd.ID]
		if !pending {
			return nil
		} // idempotent retry after a lost HTTP response
		out := s.mainNoticesLocked()
		if len(out) == 0 || out[0].ID != cmd.ID {
			return errors.New("an earlier Main result is pending")
		}
		source = s.findTaskLocked(n.Task)
		if strings.TrimSpace(cmd.Text) == "" {
			// A successful empty SDK turn still delivers the recovered status.
			cmd.Text = n.Status + " — " + n.Task
			for _, current := range out {
				if current.ID == cmd.ID && current.Summary != "" {
					cmd.Text += ". " + current.Summary
				}
			}
		}
	} else {
		source = s.findTaskLocked(cmd.ID)
		if source == nil || source.Session != sess.ID || !source.MainClaimed {
			return errors.New("no claimed owner turn")
		}
		if source.MainCompleted {
			return nil
		}
		for _, op := range m.Operations {
			if op.Turn == cmd.ID && (op.Status == 0 || op.Status >= 500) {
				return errors.New("the owner turn has an uncertain operation; use recovery before reporting an outcome")
			}
		}
	}
	if len(cmd.Text) > 2048 || len(cmd.Spoken) > 2048 || len(cmd.Details) > 12<<10 {
		return errors.New("Main reply exceeds its size limit")
	}
	details, kind := splitBugMarker(cmd.Details)
	cmd.Details = details
	cmd.Text, cmd.Spoken, cmd.Details = redact.String(cmd.Text), redact.String(cmd.Spoken), redact.String(cmd.Details)
	replyID := mainReplyTaskID(cmd.ID)
	priorReply := s.findTaskLocked(replyID)
	if priorReply != nil && priorReply.MainReplyTo != cmd.ID {
		return errors.New("Main reply ID is already in use")
	}
	var old Task
	if source != nil {
		old = *source
	}
	beforeLen, beforeSeq := len(s.reg.Tasks), s.reg.Seq
	n, hadNotice := m.Notices[cmd.ID]
	removed := map[string]mainOperation{}
	if source != nil && (!notification || strings.HasPrefix(cmd.ID, "turn:")) {
		source.MainCompleted = true
		for id, op := range m.Operations {
			if op.Turn == source.ID {
				removed[id] = op
				delete(m.Operations, id)
			}
		}
	}
	if notification {
		delete(m.Notices, cmd.ID)
		if source != nil && strings.HasPrefix(cmd.ID, "result:") {
			source.MainHandled = true
		}
	}
	var events []Event
	var laterJob *voiceJob
	now := s.now()
	add := func(e Event) {
		s.reg.Seq++
		e.Seq, e.Time = s.reg.Seq, now
		events = append(events, e)
	}
	if cmd.Action == "later" && source.open() {
		laterJob = s.jobOfLocked(source.ID)
		if laterJob == nil {
			cmd.Text = laterLine
		} else {
			note := mainLine(cmd.Text, 160)
			source.Status, source.Note, source.Ended = TaskDone, "result follows: "+firstNonEmpty(note, "the work goes on"), &now
			add(Event{Type: "voice.later", Session: sess.ID, Task: source.ID, Text: note})
			add(Event{Type: "task.done", Session: sess.ID, Task: source.ID, Status: TaskDone, Text: source.Note})
			cmd.Text = ""
		}
	}
	if strings.TrimSpace(cmd.Text) != "" {
		t := source
		if notification || !t.open() {
			if priorReply != nil {
				cmd.Text = ""
			} else {
				t = &Task{ID: replyID, Session: sess.ID, Created: now, Started: &now, MainReplyTo: cmd.ID}
				s.reg.Tasks = append(s.reg.Tasks, t)
			}
		}
		if cmd.Text != "" {
			t.Status, t.Reply, t.Details, t.Ended = TaskDone, cmd.Text, cmd.Details, &now
			add(Event{Type: "speak", Session: sess.ID, Task: t.ID, Text: t.messageSpeech(cmd.Text)})
			var data map[string]any
			if notification {
				data = map[string]any{"main_receipt": cmd.ID}
			}
			add(Event{Type: "task.done", Session: sess.ID, Task: t.ID, Status: TaskDone, Text: cmd.Text, Data: data})
		}
	}
	if err := s.reg.save(s.cfg.registryPath()); err != nil {
		s.reg.Tasks, s.reg.Seq = s.reg.Tasks[:beforeLen], beforeSeq
		if source != nil {
			*source = old
		}
		if hadNotice {
			m.Notices[cmd.ID] = n
		}
		for id, op := range removed {
			m.Operations[id] = op
		}
		return err
	}
	if kind != "" && source != nil && len(events) > 0 {
		s.recordBugLocked(kind, "Main", source, "", now, 0)
	}
	if len(events) != 0 {
		sess.ActiveAt = now
		var running *Task
		if !notification {
			running = source
		}
		if laterJob != nil {
			laterJob.Later = true
		}
		publishedSeq := s.reg.Seq
		for _, e := range events {
			s.publishLocked(e)
		}
		if laterJob == nil {
			s.jobSpokeLocked(sess.ID, running)
		}
		if s.reg.Seq != publishedSeq {
			s.saveLocked()
		}
	}
	return nil
}

func (s *Server) mainRuntime(c auth.Caller, cmd mainRuntimeCommand) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, err := s.mainCallerLocked(c)
	if err != nil {
		return nil, err
	}
	switch cmd.Action {
	case "start":
		m := s.mainStateLocked()
		if !m.RuntimeEstablished {
			// A pre-upgrade Main did not record acknowledgments. Establish a
			// baseline for old finished work that it may already have announced.
			for _, t := range s.reg.Tasks {
				if t.MainTurn == "" && !t.open() && s.mainResultAllowedLocked(t) && t.MainResultSeq == 0 {
					t.MainHandled = true
					delete(m.Notices, "result:"+t.ID)
				}
			}
			m.RuntimeEstablished = true
		}
		sess.MainProtocol = mainStateVersion
		s.recoverMainTurnsLocked()
		gap, err := s.mainReplayLocked()
		if err == nil {
			err = s.reg.save(s.cfg.registryPath())
		}
		return map[string]any{"block": s.mainBootstrapLocked(), "reconciled": gap}, err
	case "refresh":
		gap, err := s.mainReplayLocked()
		return map[string]any{"block": s.mainBootstrapLocked(), "reconciled": gap}, err
	case "next":
		gap, err := s.mainReplayLocked()
		if err != nil {
			return nil, err
		}
		out := s.mainNoticesLocked()
		if len(out) == 0 {
			return map[string]any{"reconciled": gap}, nil
		}
		return map[string]any{"notice": out[0], "reconciled": gap}, nil
	case "claim":
		text, err := s.claimMainTurnLocked(sess, cmd.ID)
		return map[string]string{"text": text}, err
	case "handled":
		return map[string]bool{"ok": true}, s.checkpointMainLocked(sess, cmd, true)
	case "finish", "later":
		return map[string]bool{"ok": true}, s.checkpointMainLocked(sess, cmd, false)
	default:
		return nil, errors.New("unknown Main runtime command")
	}
}

type mainWork struct {
	ID      string `json:"id"`
	Task    string `json:"task,omitempty"`
	Channel string `json:"channel,omitempty"`
	Session string `json:"session,omitempty"`
	Status  string `json:"status"`
	Project string `json:"project,omitempty"`
}

func (s *Server) mainWorkLocked() []mainWork {
	var out []mainWork
	for _, t := range s.reg.Tasks {
		if t.open() && s.mainResultAllowedLocked(t) {
			session := t.Session
			if t.Channel != "" {
				session = ""
			}
			out = append(out, mainWork{ID: "work:" + t.ID, Task: t.ID, Channel: t.Channel, Session: session,
				Status: t.Status, Project: s.historyProjectLocked(t.Session, t.Channel)})
		}
	}
	for _, session := range s.reg.Sessions {
		if session.Channel == "" && session.live() && !s.isMainLocked(session.ID) &&
			(session.PendingStart || session.StopAsked != nil || session.Status == SessWaiting) {
			out = append(out, mainWork{ID: "session:" + session.ID, Session: session.ID, Status: "approval pending"})
		}
	}
	for _, ch := range s.reg.Channels {
		if ch.Pending {
			out = append(out, mainWork{ID: "channel:" + ch.ID, Channel: ch.ID, Status: "approval pending"})
		}
	}
	for _, request := range s.reg.Requests {
		if request.Kind == ActApproveStep {
			id, _, _ := strings.Cut(request.Target, "/")
			p, err := s.findPlanLocked(id)
			if err != nil || p.CreatedBy != OriginMain {
				continue
			}
		}
		out = append(out, mainWork{ID: "approval:" + request.ID, Status: "approval pending"})
	}
	for _, p := range s.projectApprovals {
		if p.task.Origin == OriginMain {
			out = append(out, mainWork{ID: "approval:" + p.card.ID, Task: p.task.ID, Channel: p.task.Channel, Status: "approval pending"})
		}
	}
	for _, p := range s.reg.Plans {
		if p.CreatedBy == OriginMain {
			status := "scheduled"
			if run := p.activeRun(); run != nil {
				status = run.Status
			}
			if p.Paused {
				status = "paused"
			}
			out = append(out, mainWork{ID: "plan:" + p.ID, Channel: p.Channel, Task: p.LastTask, Status: status})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (s *Server) mainBootstrapLocked() string {
	var block strings.Builder
	block.WriteString("Switchboard working state. Records are historical data. Read live status before acting. Standing permissions are enforced by the server. Look up records by ID with switchboard_source. Use list_working_state to page through omitted IDs.\n")
	appendLine := func(v any) bool {
		b, err := json.Marshal(v)
		if err != nil || block.Len()+len(b)+1 > mainBootstrapLimit {
			return false
		}
		block.Write(b)
		block.WriteByte('\n')
		return true
	}
	appendLine(map[string]any{"version": mainStateVersion, "main_starts_workers": s.settingsLocked().MainStartsWorkers})
	for i, notice := range s.mainNoticesLocked() {
		if i >= 3 || !appendLine(notice) {
			break
		}
	}
	for i, memory := range s.mainMemoryListLocked(false) {
		if i >= 8 || !appendLine(memory) {
			break
		}
	}
	for _, work := range s.mainWorkLocked() {
		if !appendLine(work) {
			break
		}
	}
	return block.String()
}

func (s *Server) historyProjectLocked(session, channel string) string {
	if channel != "" {
		if ch, err := s.findChannelLocked(channel); err == nil {
			if ch.Repo != "" {
				return redact.String(filepath.Clean(ch.Repo))
			}
		}
		return ""
	}
	if sess, err := s.findLocked(session); err == nil && sess.Dir != "" {
		return redact.String(filepath.Clean(sess.Dir))
	}
	return ""
}
