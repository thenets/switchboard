package server

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"switchboard/internal/auth"
	"switchboard/internal/redact"
)

type historyEntry struct {
	ID      string    `json:"id"`
	Time    time.Time `json:"time"`
	Session string    `json:"session,omitempty"`
	Channel string    `json:"channel,omitempty"`
	Project string    `json:"project,omitempty"`
	Task    string    `json:"task,omitempty"`
	Excerpt string    `json:"excerpt"`
}

type historyQuery struct {
	Term, Session, Channel, Project, Task string
	From, To                              time.Time
	Exact                                 bool
	After                                 historyEntry
}

const historyPageSize = 20

type historyPage struct {
	Hits []historyEntry `json:"hits"`
	Next string         `json:"next,omitempty"`
}

func historyOrder(a, b historyEntry) int {
	if cmp := b.Time.Compare(a.Time); cmp != 0 {
		return cmp
	}
	return strings.Compare(a.ID, b.ID)
}

func (s *Server) sessionHistoryRetainedLocked(sess *Session) bool {
	days := orDefault(s.reg.Settings.RetentionDays, DefaultRetentionDays)
	return days == 0 || sess.live() || !lastSessionActivity(sess).Before(s.now().Add(-time.Duration(days)*24*time.Hour))
}

func (s *Server) taskHistoryRetainedLocked(t *Task) bool {
	if t.open() {
		return true
	}
	if sess, err := s.findLocked(t.Session); err == nil {
		return s.sessionHistoryRetainedLocked(sess)
	}
	days := orDefault(s.reg.Settings.RetentionDays, DefaultRetentionDays)
	return days == 0 || !taskEnd(t).Before(s.now().Add(-time.Duration(days)*24*time.Hour))
}

// Collect from retained originals, with the same scope and redaction for
// searching and resolving an ID. Main's worker/channel entries are summary
// projections. Only the owner path opens a channel session's journal.
func (s *Server) historyEntriesLocked(owner bool, q historyQuery, yield func(historyEntry, string) bool) {
	matchesScope := func(e historyEntry) bool {
		return (q.Session == "" || q.Session == e.Session) && (q.Channel == "" || q.Channel == e.Channel) &&
			(q.Project == "" || q.Project == e.Project) && (q.Task == "" || q.Task == e.Task) &&
			(q.From.IsZero() || !e.Time.Before(q.From)) && (q.To.IsZero() || !e.Time.After(q.To))
	}
	latest := make(map[string]*Task)
	if !owner {
		for _, t := range s.reg.Tasks {
			if t.Channel == "" || t.privateChannelTurn() || t.open() || t.Ended == nil {
				continue
			}
			if prior := latest[t.Channel]; prior == nil || t.Ended.After(*prior.Ended) {
				latest[t.Channel] = t
			}
		}
	}
	for _, t := range s.reg.Tasks {
		if !s.taskHistoryRetainedLocked(t) {
			continue
		}
		main := t.Channel == "" && s.isMainLocked(t.Session)
		e := historyEntry{Time: t.Created, Session: t.Session, Channel: t.Channel, Project: s.historyProjectLocked(t.Session, t.Channel), Task: t.ID}
		if owner || main {
			e.ID = "turn:" + t.ID
			if t.Text != "" && matchesScope(e) && !yield(e, redact.String(t.Text)) {
				return
			}
			e.ID, e.Time = "reply:"+t.ID, taskEnd(t)
			if text := strings.Join([]string{t.Reply, t.Final, t.Details}, "\n"); strings.TrimSpace(text) != "" &&
				matchesScope(e) && !yield(e, redact.String(text)) {
				return
			}
		}
		if main || t.open() {
			continue
		}
		if t.Channel != "" && !owner {
			ch, err := s.findChannelLocked(t.Channel)
			if err != nil {
				continue
			}
			if !s.mainResultAllowedLocked(t) {
				if latest[t.Channel] != t {
					continue
				}
				if status, _ := s.channelStatusLocked(ch); status != ChanDone && status != ChanFailed {
					continue
				}
			}
		}
		if t.Channel != "" && !owner {
			e.Session = ""
		} // the private worker's ID is out of scope
		e.ID, e.Time = "summary:"+t.ID, taskEnd(t)
		if summary := s.mainTaskSummaryLocked(t); summary != "" && matchesScope(e) && !yield(e, summary) {
			return
		}
	}
	if !owner {
		return
	}
	for _, sess := range s.reg.Sessions {
		if !sess.structured() || !s.sessionHistoryRetainedLocked(sess) ||
			(q.Session != "" && q.Session != sess.ID) || (q.Channel != "" && q.Channel != sess.Channel) {
			continue
		}
		project := s.historyProjectLocked(sess.ID, sess.Channel)
		if q.Project != "" && project != q.Project {
			continue
		}
		if _, err := os.Stat(s.itemsPath(sess)); err != nil {
			continue
		}
		journal, err := s.journalLocked(sess)
		if err != nil {
			continue
		}
		for _, item := range journal.Snapshot(0).Items {
			switch item.Type() {
			case "user_message", "assistant_text", "tool_call", "answer", "error":
			default:
				continue
			}
			at := sess.Created
			switch v := item["started"].(type) {
			case time.Time:
				at = v
			case string:
				if parsed, err := time.Parse(time.RFC3339Nano, v); err == nil {
					at = parsed
				}
			}
			e := historyEntry{ID: "item:" + sess.ID + ":" + item.ID(), Time: at, Session: sess.ID, Channel: sess.Channel, Project: project, Task: item.Str("task")}
			if !matchesScope(e) {
				continue
			}
			text := item.Str("text")
			if item.Type() == "tool_call" {
				// Search the transcript's rendered tool record, with private keys
				// and nested credential fields removed by the existing redactor.
				if raw, err := json.Marshal(redact.Value(map[string]any(item))); err == nil {
					text = string(raw)
				}
			}
			if strings.TrimSpace(text) != "" && !yield(e, redact.String(text)) {
				return
			}
		}
	}
}

func historyExcerpt(text string, at int) string {
	start := max(0, at-80)
	for start < len(text) && !utf8.RuneStart(text[start]) {
		start++
	}
	excerpt := mainLine(text[start:], 240)
	if start > 0 {
		excerpt = "…" + excerpt
	}
	return excerpt
}

func historyMatch(text, term string, exact bool) int {
	at := strings.Index(text, term)
	if !exact {
		return at
	}
	word := func(c byte) bool {
		return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_'
	}
	for at >= 0 {
		end := at + len(term)
		if (at == 0 || !word(text[at-1])) && (end == len(text) || !word(text[end])) {
			return at
		}
		next := strings.Index(text[at+1:], term)
		if next < 0 {
			return -1
		}
		at += next + 1
	}
	return -1
}

func parseHistoryQuery(values url.Values) (historyQuery, error) {
	q := historyQuery{Term: strings.TrimSpace(values.Get("q")), Session: values.Get("session"),
		Channel: values.Get("channel"), Project: values.Get("project"), Task: values.Get("task"), Exact: values.Get("exact") == "true"}
	if q.Term == "" || len(q.Term) > 128 || redact.String(q.Term) != q.Term || strings.Contains(q.Term, redact.Mark) {
		return q, errors.New("enter a keyword of 1 to 128 bytes without protected text")
	}
	for key, dest := range map[string]*time.Time{"from": &q.From, "to": &q.To} {
		if raw := values.Get(key); raw != "" {
			at, err := time.Parse(time.RFC3339, raw)
			if err != nil {
				return q, errors.New("search times must be RFC3339")
			}
			*dest = at
		}
	}
	if !q.To.IsZero() && q.From.After(q.To) {
		return q, errors.New("search start must precede end")
	}
	if token := values.Get("after"); token != "" {
		b, err := base64.RawURLEncoding.DecodeString(token)
		if len(token) > 1024 || err != nil || json.Unmarshal(b, &q.After) != nil || q.After.ID == "" || q.After.Time.IsZero() {
			return q, errors.New("invalid history page cursor")
		}
	}
	return q, nil
}

func (s *Server) searchHistory(owner bool, q historyQuery) historyPage {
	s.mu.Lock()
	defer s.mu.Unlock()
	page := historyPage{Hits: make([]historyEntry, 0, historyPageSize+1)}
	s.historyEntriesLocked(owner, q, func(e historyEntry, text string) bool {
		if q.After.ID != "" && historyOrder(e, q.After) <= 0 {
			return true
		}
		if at := historyMatch(text, q.Term, q.Exact); at >= 0 {
			e.Excerpt = historyExcerpt(text, at)
			i, _ := slices.BinarySearchFunc(page.Hits, e, historyOrder)
			if i <= historyPageSize {
				page.Hits = slices.Insert(page.Hits, i, e)
				if len(page.Hits) > historyPageSize+1 {
					page.Hits = page.Hits[:historyPageSize+1]
				}
			}
		}
		return true
	})
	if len(page.Hits) > historyPageSize {
		page.Hits = page.Hits[:historyPageSize]
		last := page.Hits[historyPageSize-1]
		b, _ := json.Marshal(historyEntry{ID: last.ID, Time: last.Time})
		page.Next = base64.RawURLEncoding.EncodeToString(b)
	}
	return page
}

func (s *Server) historySource(c auth.Caller, id string) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	owner := c.Role == auth.Owner
	prefix, ref, _ := strings.Cut(id, ":")
	switch prefix {
	case "project-result":
		t, err := s.projectJobForCallerLocked(ref, c.Device, owner)
		if err == nil && s.taskHistoryRetainedLocked(&t) {
			return map[string]any{"task": t.ID, "status": t.Status, "reply": redact.String(t.Reply), "note": redact.String(t.Note)}, nil
		}
	case "work", "session", "channel", "approval", "plan":
		for _, work := range s.mainWorkLocked() {
			if work.ID == id {
				return work, nil
			}
		}
	case "result":
		for _, notice := range s.mainNoticesLocked() {
			if notice.ID == id {
				return notice, nil
			}
		}
		if t := s.findTaskLocked(ref); t != nil && !t.open() && s.mainResultAllowedLocked(t) && s.taskHistoryRetainedLocked(t) {
			n := mainNotice{ID: id, Task: t.ID, Channel: t.Channel, Status: t.Status, Time: taskEnd(t), Summary: s.mainTaskSummaryLocked(t), Source: "summary:" + t.ID}
			if t.Channel == "" {
				n.Session = t.Session
			}
			return n, nil
		}
	case "memory":
		for _, memory := range s.mainMemoryListLocked(owner) {
			if memory.ID == ref {
				return memory, nil
			}
		}
	default:
		var result *historyEntry
		s.historyEntriesLocked(owner, historyQuery{}, func(e historyEntry, text string) bool {
			if e.ID != id {
				return true
			}
			e.Excerpt = mainLine(text, 1000)
			result = &e
			return false
		})
		if result != nil {
			return result, nil
		}
	}
	return nil, errors.New("source is unavailable")
}

type MainMemory struct {
	ID             string    `json:"id"`
	Kind           string    `json:"kind"`
	Scope          string    `json:"scope"`
	Topic          string    `json:"topic"`
	Text           string    `json:"text"`
	Source         string    `json:"source"`
	Time           time.Time `json:"time"`
	SourceRetained bool      `json:"source_retained"`
	Excerpt        string    `json:"excerpt,omitempty"`
}

var memoryTopic = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,47}$`)

func (s *Server) updateMainMemory(c auth.Caller, in MainMemory, turn string, inferred bool) (MainMemory, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	in.Kind, in.Text, in.Scope, in.Topic = "confirmed", strings.TrimSpace(in.Text), strings.TrimSpace(in.Scope), strings.TrimSpace(in.Topic)
	if !memoryTopic.MatchString(in.Topic) || in.Text == "" || len(in.Text) > 320 || redact.String(in.Text) != in.Text {
		return MainMemory{}, errors.New("memory needs a topic and up to 320 bytes of unprotected text")
	}
	prefix, scope, _ := strings.Cut(in.Scope, ":")
	if in.Scope != "global" {
		if prefix != "channel" {
			return MainMemory{}, errors.New("use global or channel:<id> scope")
		}
		ch, err := s.findChannelLocked(scope)
		if err != nil {
			return MainMemory{}, errors.New("scope is unavailable")
		}
		in.Scope = "channel:" + ch.ID
	}
	m := s.mainStateLocked()
	in.Time = s.now()
	in.Excerpt, in.SourceRetained = "", false
	if inferred {
		sess, err := s.mainCallerLocked(c)
		if err != nil {
			return MainMemory{}, err
		}
		t := s.findTaskLocked(turn)
		if t == nil || t.Session != sess.ID || !t.MainClaimed || t.MainCompleted || !t.open() ||
			t.Origin != OriginLuiz || t.OwnerDevice == "" || !s.taskHistoryRetainedLocked(t) ||
			!strings.Contains(redact.String(t.Text), in.Text) {
			return MainMemory{}, errors.New("an inferred preference must quote the current owner turn")
		}
		in.Kind, in.Source = "inferred", "turn:"+t.ID
		if m.DeletedEvidence[in.Source] {
			return MainMemory{}, errors.New("the owner deleted memory from this evidence")
		}
	} else {
		if c.Role != auth.Owner {
			return MainMemory{}, errForbidden
		}
		in.Source = "owner:" + c.Device
	}
	for id, prior := range m.Memories {
		if prior.Kind == in.Kind && prior.Scope == in.Scope && prior.Topic == in.Topic && (inferred && prior.Source == in.Source || !inferred) {
			in.ID = id
			m.Memories[id] = in
			if err := s.reg.save(s.cfg.registryPath()); err != nil {
				m.Memories[id] = prior
				return MainMemory{}, err
			}
			return in, nil
		}
	}
	if len(m.Memories) >= 1000 {
		return MainMemory{}, errors.New("the Main memory store is full")
	}
	in.ID = newID("mem")
	m.Memories[in.ID] = in
	if err := s.reg.save(s.cfg.registryPath()); err != nil {
		delete(m.Memories, in.ID)
		return MainMemory{}, err
	}
	return in, nil
}

func (s *Server) mainMemoryListLocked(owner bool) []MainMemory {
	out := []MainMemory{}
	if s.reg.MainState == nil {
		return out
	}
	m := s.reg.MainState
	out = append(out, m.Decisions...)
	confirmed := make(map[[2]string]bool)
	for _, v := range m.Memories {
		if v.Kind == "confirmed" {
			confirmed[[2]string{v.Scope, v.Topic}] = true
		}
	}
	for _, v := range m.Memories {
		if v.Kind == "inferred" && !owner && (confirmed[[2]string{v.Scope, v.Topic}] || confirmed[[2]string{"global", v.Topic}]) {
			continue
		}
		if id, ok := strings.CutPrefix(v.Source, "turn:"); ok {
			if t := s.findTaskLocked(id); t != nil && s.isMainLocked(t.Session) && s.taskHistoryRetainedLocked(t) {
				v.SourceRetained, v.Excerpt = true, mainLine(t.Text, 240)
			}
		}
		out = append(out, v)
	}
	slices.SortFunc(out, func(a, b MainMemory) int {
		if a.Kind != b.Kind {
			return strings.Compare(a.Kind, b.Kind)
		}
		if cmp := b.Time.Compare(a.Time); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

func (s *Server) deleteMainMemory(c auth.Caller, id string) error {
	if c.Role != auth.Owner {
		return errForbidden
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.mainStateLocked()
	entry, exists := m.Memories[id]
	if !exists {
		return nil
	}
	if entry.Kind != "inferred" {
		return errors.New("only inferred preferences can be deleted")
	}
	deleted := m.DeletedEvidence[entry.Source]
	m.DeletedEvidence[entry.Source] = true
	delete(m.Memories, id)
	if err := s.reg.save(s.cfg.registryPath()); err != nil {
		m.Memories[id] = entry
		if !deleted {
			delete(m.DeletedEvidence, entry.Source)
		}
		return err
	}
	return nil
}

func (s *Server) mainHistoryRoutes(handle func(string, right, http.HandlerFunc)) {
	handle("GET /history/search", read, func(w http.ResponseWriter, r *http.Request) {
		q, err := parseHistoryQuery(r.URL.Query())
		if err != nil {
			reply(w, nil, err)
			return
		}
		reply(w, s.searchHistory(callerOf(r).Role == auth.Owner, q), nil)
	})
	handle("GET /history/source", read, func(w http.ResponseWriter, r *http.Request) {
		v, err := s.historySource(callerOf(r), r.URL.Query().Get("id"))
		reply(w, v, err)
	})
	handle("GET /main/work", read, func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		work, after := s.mainWorkLocked(), r.URL.Query().Get("after")
		start := 0
		for start < len(work) && work[start].ID <= after {
			start++
		}
		end := min(start+historyPageSize, len(work))
		page := map[string]any{"entries": work[start:end]}
		if end < len(work) {
			page["next"] = work[end-1].ID
		}
		reply(w, page, nil)
	})
	handle("GET /main/memory", read, func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		owner := callerOf(r).Role == auth.Owner
		all := s.mainMemoryListLocked(owner)
		if owner {
			reply(w, all, nil)
			return
		}
		after := r.URL.Query().Get("after")
		start := 0
		for after != "" && start < len(all) && all[start].ID != after {
			start++
		}
		if after != "" && start < len(all) {
			start++
		}
		end := min(start+historyPageSize, len(all))
		page := map[string]any{"entries": all[start:end]}
		if end < len(all) {
			page["next"] = all[end-1].ID
		}
		reply(w, page, nil)
	})
	handle("POST /main/memory", owner, func(w http.ResponseWriter, r *http.Request) {
		var entry MainMemory
		if decode(w, r, &entry) {
			v, err := s.updateMainMemory(callerOf(r), entry, "", false)
			reply(w, v, err)
		}
	})
	handle("DELETE /main/memory/{id}", owner, func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]bool{"ok": true}, s.deleteMainMemory(callerOf(r), r.PathValue("id")))
	})
	handle("POST /main/memory/inferred", drive, func(w http.ResponseWriter, r *http.Request) {
		c := callerOf(r)
		if c.Role != auth.Main {
			fail(w, http.StatusForbidden, errForbidden)
			return
		}
		var in struct {
			MainMemory
			Turn string `json:"turn"`
		}
		if decode(w, r, &in) {
			v, err := s.updateMainMemory(c, in.MainMemory, in.Turn, true)
			reply(w, v, err)
		}
	})
	handle("POST /main/runtime", drive, func(w http.ResponseWriter, r *http.Request) {
		c := callerOf(r)
		if c.Role != auth.Main {
			fail(w, http.StatusForbidden, errForbidden)
			return
		}
		var command mainRuntimeCommand
		if decode(w, r, &command) {
			v, err := s.mainRuntime(c, command)
			reply(w, v, err)
		}
	})
}
