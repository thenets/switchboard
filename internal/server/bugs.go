package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"switchboard/internal/diag"
	"switchboard/internal/redact"
)

// Reports are an owner-only index, never tasks, notices or model context.
// Only references and fixed categories persist. Resolve chat excerpts on
// demand so deleting the original history also removes its content here.
type bugReport struct {
	ID           string    `json:"id"`
	Kind         string    `json:"kind"`
	Source       string    `json:"source"`
	First        time.Time `json:"first"`
	Last         time.Time `json:"last"`
	Count        int       `json:"count"`
	Session      string    `json:"session,omitempty"`
	Channel      string    `json:"channel,omitempty"`
	Plan         string    `json:"plan,omitempty"`
	Conversation string    `json:"conversation,omitempty"`
	Tasks        []string  `json:"tasks,omitempty"`
	Codes        []int     `json:"codes,omitempty"`
}

type bugTurn struct {
	ID      string    `json:"id"`
	At      time.Time `json:"at"`
	Status  string    `json:"status"`
	Request string    `json:"request,omitempty"`
	Result  string    `json:"result,omitempty"`
}

type bugView struct {
	Trace []bugTrace `json:"trace,omitempty"`
	bugReport
	Title    string    `json:"title"`
	Timeline []bugTurn `json:"timeline,omitempty"`
}

var bugTitles = map[string]string{
	"dispatch":    "Main could not dispatch work to a worker",
	"worker":      "Worker repeatedly failed or exited unexpectedly",
	"assistant":   "Channel assistant could not answer",
	"delivery":    "Assignment delivery is uncertain",
	"connection":  "Call connection interrupted",
	"recognition": "Host speech recognition failed",
	"playback":    "Speech playback failed or fell back",
	"audio":       "Microphone or audio engine failure",
	"send":        "Voice message could not be sent",
	"routing":     "Unexpected message routing",
	"approval":    "Unexpected approval behavior",
	"voice":       "Unexpected voice behavior",
	"reply":       "Unexpected or missing reply",
	"tools":       "Unexpected tool behavior",
	"other":       "Unexpected Switchboard behavior",
}

const bugLimit = 100
const bugLifetime = 7 * 24 * time.Hour

// A closed vocabulary gives sessions no ability to inject instructions,
// name arbitrary tasks, or put transcripts and secrets in the bug index.
const bugInstruction = "If you observe a concrete Switchboard malfunction in this turn, silently mark it with exactly one final line [sb-bug:routing], [sb-bug:approval], [sb-bug:voice], [sb-bug:reply], [sb-bug:tools] or [sb-bug:other]. Exclude normal permission denials, project bugs and ordinary tool errors. For this diagnostic alone, do not ask for confirmation, open a ticket, retry work, or mention the marker. Keep all normal approval rules."
const mainBugInstruction = "\n[Switchboard diagnostics: " + bugInstruction + " Put the marker only in the speak tool's details field. Keep your usual response.]"

var bugMarker = regexp.MustCompile(`(?:^|\n)\[sb-bug:(routing|approval|voice|reply|tools|other)\]$`)

func splitBugMarker(text string) (string, string) {
	match := bugMarker.FindStringSubmatchIndex(strings.TrimSpace(text))
	if match == nil {
		return text, ""
	}
	text = strings.TrimSpace(text)
	return strings.TrimSpace(text[:match[0]]), text[match[2]:match[3]]
}

func (s *Server) pruneBugsLocked(now time.Time) {
	before := len(s.reg.Bugs)
	s.reg.Bugs = slices.DeleteFunc(s.reg.Bugs, func(b bugReport) bool { return now.Sub(b.Last) > bugLifetime })
	if len(s.reg.Bugs) != before {
		s.dirty = true
	}
}

// A rolling group per symptom and conversation. Reposting a diagnostics
// batch or retrying an already recorded turn must not inflate its count.
func (s *Server) recordBugLocked(kind, source string, t *Task, conv string, at time.Time, code int) string {
	now := s.now()
	if bugTitles[kind] == "" || at.IsZero() || now.Sub(at) > bugLifetime || at.After(now.Add(5*time.Minute)) {
		return ""
	}
	s.pruneBugsLocked(now)
	b := bugReport{ID: newID("b"), Kind: kind, Source: source, First: at, Last: at, Conversation: conv}
	if t != nil {
		b.Session, b.Channel, b.Plan = t.Session, t.Channel, t.Plan
	}
	for i := len(s.reg.Bugs) - 1; i >= 0; i-- {
		p := s.reg.Bugs[i]
		if p.Kind != kind || p.Source != source || p.Session != b.Session || p.Channel != b.Channel || p.Plan != b.Plan || p.Conversation != conv {
			continue
		}
		if t != nil && slices.Contains(p.Tasks, t.ID) || conv != "" && !at.After(p.Last) {
			return p.ID
		}
		if at.Before(p.First) || at.Sub(p.Last) > 10*time.Minute {
			continue
		}
		b = p
		if at.After(b.Last) {
			b.Last = at
		}
		s.reg.Bugs = slices.Delete(s.reg.Bugs, i, i+1)
		break
	}
	b.Count++
	if t != nil && t.ID != "" {
		b.Tasks = append(b.Tasks, t.ID)
		if len(b.Tasks) > 6 {
			b.Tasks = b.Tasks[1:]
		}
	}
	if code != 0 && len(b.Codes) < 6 && !slices.Contains(b.Codes, code) {
		b.Codes = append(b.Codes, code)
	}
	// Delayed phone uploads and retrospective captures can arrive out of order.
	pos, _ := slices.BinarySearchFunc(s.reg.Bugs, at, func(r bugReport, ts time.Time) int { return r.Last.Compare(ts) })
	s.reg.Bugs = slices.Insert(s.reg.Bugs, pos, b)
	if len(s.reg.Bugs) > bugLimit {
		s.reg.Bugs = s.reg.Bugs[len(s.reg.Bugs)-bugLimit:]
	}
	s.dirty = true
	return b.ID
}

func (s *Server) taskBugLocked(t *Task) string {
	kind := ""
	switch {
	case t.DeliveryUncertain:
		kind = "delivery"
	case t.Status == TaskFailed && t.Origin == OriginMain && t.Note == guardedTextError().Error():
		kind = "dispatch"
	case t.Assistant && t.Status == TaskFailed && t.Delegation == nil && (strings.HasPrefix(t.Note, "Switchboard couldn't answer") || strings.HasPrefix(t.Note, "Configure the Anthropic")):
		kind = "assistant"
	default:
		return ""
	}
	return s.recordBugLocked(kind, "server", t, "", taskEnd(t), 0)
}

var bugConv = regexp.MustCompile(`^[a-f0-9]{12}$`)

func (s *Server) phoneBugs(events []json.RawMessage) {
	for _, raw := range events {
		if len(raw) > diag.MaxEvent {
			continue
		}
		var e struct {
			T                time.Time
			Ev, Conv, Reason string
			Code, Status     int
		}
		if json.Unmarshal(raw, &e) != nil || !bugConv.MatchString(e.Conv) {
			continue
		}
		kind := ""
		switch e.Ev {
		case "line.error", "line.resync_failed":
			if e.Code == -999 {
				continue
			} // normal URLSession cancellation
			kind = "connection"
		case "bug.mark":
			kind = "other"
		case "turn.send_failed":
			kind = "send"
		case "tts.host_fallback", "tts.fallback", "tts.playback_timeout", "tts.host_playback_failed":
			kind = "playback"
		case "audio.restart_failed", "audio.reactivate_failed", "asr.mic_fallback_failed":
			kind = "audio"
		case "asr.host_fallback":
			if e.Reason != "request" && e.Reason != "capture" {
				continue
			}
			kind = "recognition"
			e.Code = e.Status
		default:
			continue
		}
		s.mu.Lock()
		s.recordBugLocked(kind, "iPhone", nil, e.Conv, e.T, e.Code)
		s.mu.Unlock()
	}
}

func (s *Server) bugViewLocked(b bugReport, detail bool) bugView {
	v := bugView{bugReport: b, Title: bugTitles[b.Kind]}
	if !detail || len(b.Tasks) == 0 {
		return v
	}
	last := s.taskLocked(b.Tasks[len(b.Tasks)-1])
	if last == nil {
		return v
	}
	linked := map[string]bool{}
	for _, id := range b.Tasks {
		if t := s.taskLocked(id); t != nil {
			linked[id] = true
			if t.MainTurn != "" {
				linked[t.MainTurn] = true
			} else if t.Origin == OriginMain && t.Channel != "" {
				// Legacy Main has no turn receipt. Include an overlapping
				// owner request only if it is unambiguous.
				var lead string
				for _, other := range s.reg.Tasks {
					if other.Origin != OriginLuiz || other.Channel != "" || other.Started == nil || other.Started.After(t.Created) || (other.Ended != nil && other.Ended.Before(t.Created)) || !s.isMainLocked(other.Session) {
						continue
					}
					if lead != "" {
						lead = ""
						break
					}
					lead = other.ID
				}
				if lead != "" {
					linked[lead] = true
				}
			}
		}
	}
	for i := len(s.reg.Tasks) - 1; i >= 0 && len(v.Timeline) < 10; i-- {
		t := s.reg.Tasks[i]
		if t.ProjectJob != nil || t.ProjectScope != nil {
			continue
		}
		// Show only the immediate lead-up in the exact same conversation.
		same := t.Channel == b.Channel && t.Plan == b.Plan && t.Session == b.Session && (b.Channel != "" || b.Session != "")
		if !linked[t.ID] && !(same && !t.Created.After(last.Created) && last.Created.Sub(t.Created) < 2*time.Minute && t.Origin == OriginLuiz) {
			continue
		}
		v.Timeline = append(v.Timeline, bugTurn{ID: t.ID, At: t.Created, Status: t.Status, Request: clip(redact.String(t.Text), 400), Result: clip(redact.String(firstNonEmpty(t.Reply, t.Note)), 500)})
	}
	slices.Reverse(v.Timeline)
	return v
}

func (s *Server) bugRoutes(handle func(string, right, http.HandlerFunc)) {
	handle("GET /bugs", owner, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		s.mu.Lock()
		s.pruneBugsLocked(s.now())
		out := make([]bugView, 0, len(s.reg.Bugs))
		for i := len(s.reg.Bugs) - 1; i >= 0; i-- {
			out = append(out, s.bugViewLocked(s.reg.Bugs[i], false))
		}
		s.mu.Unlock()
		reply(w, out, nil)
	})
	handle("GET /bugs/{id}", owner, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		s.mu.Lock()
		s.pruneBugsLocked(s.now())
		for _, b := range s.reg.Bugs {
			if b.ID == r.PathValue("id") {
				v := s.bugViewLocked(b, true)
				s.mu.Unlock()
				s.addCallTrace(&v)
				reply(w, v, nil)
				return
			}
		}
		s.mu.Unlock()
		fail(w, 404, errors.New("report unavailable"))
	})
	handle("POST /bugs", owner, func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Task         string `json:"task"`
			Conversation string `json:"conversation"`
		}
		if !decode(w, r, &in) {
			return
		}
		if in.Conversation != "" && in.Task == "" {
			s.captureCall(w, in.Conversation)
			return
		}
		s.mu.Lock()
		t := s.taskLocked(in.Task)
		if t == nil || t.ID == "" || s.now().Sub(taskEnd(t)) > bugLifetime {
			s.mu.Unlock()
			reply(w, nil, errors.New("choose a recent task"))
			return
		}
		id := s.taskBugLocked(t)
		if id == "" {
			id = s.recordBugLocked("other", "owner", t, "", s.now(), 0)
		}
		s.saveLocked()
		s.mu.Unlock()
		reply(w, map[string]string{"id": id}, nil)
	})
	handle("DELETE /bugs/{id}", owner, func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.reg.Bugs = slices.DeleteFunc(s.reg.Bugs, func(b bugReport) bool { return b.ID == r.PathValue("id") })
		s.saveLocked()
		s.mu.Unlock()
		reply(w, ok(), nil)
	})
}

type bugTrace struct {
	At    time.Time `json:"at"`
	Event string    `json:"event"`
}

// Never return whole diagnostic events: they contain previews, partial
// transcriptions and device-specific fields. Read outside the registry lock.
var traceLabels = map[string]string{
	"conv.start": "Conversation started", "conv.end": "Conversation ended",
	"line.error": "Connection lost", "line.resync_failed": "Chat sync failed",
	"asr.start": "Listening", "asr.host_success": "Host recognized speech",
	"asr.host_fallback":       "Switched to phone recognition",
	"asr.mic_fallback_failed": "Microphone switch failed",
	"audio.restart_failed":    "Audio engine restart failed", "audio.reactivate_failed": "Audio reactivation failed",
	"turn.sent": "Message sent", "turn.send_failed": "Message failed to send",
	"call.reply": "Reply received", "call.say": "Playback requested", "barge.duck": "Volume lowered",
	"barge.cut": "Reply interrupted", "tts.host_fallback": "Switched to phone speech",
	"tts.playback_timeout": "Playback timed out", "tts.host_playback_failed": "Host speech playback failed",
	"tts.fallback": "Speech engine fallback", "tts.end": "Playback ended",
	"bug.mark": "Problem marked during call",
}

func (s *Server) callEvidence(conv string, since time.Time) ([]diag.Event, error) {
	events, err := diag.NewReader(s.diag.Root).Poll(since)
	if err != nil {
		return nil, err
	}
	return diag.Merge(events, diag.Filter{Since: since, Conv: conv}), nil
}

func (s *Server) addCallTrace(v *bugView) {
	if v.Conversation == "" {
		return
	}
	events, err := s.callEvidence(v.Conversation, v.Last.Add(-90*time.Second))
	if err != nil {
		return
	}
	var after []bugTrace
	for _, e := range events {
		if e.Client == diag.ServerClient || e.Fields["conv"] != v.Conversation || e.T.After(v.Last.Add(30*time.Second)) {
			continue
		}
		name, _ := e.Fields["ev"].(string)
		if label := traceLabels[name]; label != "" {
			item := bugTrace{e.T, label}
			if len(v.Trace) > 0 && v.Trace[len(v.Trace)-1] == item || len(after) > 0 && after[len(after)-1] == item {
				continue
			}
			if e.T.After(v.Last) {
				if len(after) < 8 {
					after = append(after, item)
				}
			} else {
				v.Trace = append(v.Trace, item)
			}
		}
	}
	if len(v.Trace) > 16 {
		v.Trace = v.Trace[len(v.Trace)-16:]
	}
	v.Trace = append(v.Trace, after...)
}

// Re-index the existing diagnostic file without re-posting events or
// repeating the affected operation. Only the owner can request this.
func (s *Server) captureCall(w http.ResponseWriter, conv string) {
	if !bugConv.MatchString(conv) {
		reply(w, nil, errors.New("expected a full conversation ID"))
		return
	}
	events, err := s.callEvidence(conv, s.now().Add(-bugLifetime))
	if err != nil {
		reply(w, nil, err)
		return
	}
	var last time.Time
	for _, e := range events {
		if e.Client == diag.ServerClient || e.Fields["conv"] != conv {
			continue
		}
		last = e.T
		name, _ := e.Fields["ev"].(string)
		if traceLabels[name] == "" {
			continue
		}
		raw, err := json.Marshal(e.Fields)
		if err == nil {
			s.phoneBugs([]json.RawMessage{raw})
		}
	}
	if last.IsZero() {
		reply(w, nil, errors.New("no recent diagnostics for that conversation"))
		return
	}
	s.mu.Lock()
	var id string
	for i := len(s.reg.Bugs) - 1; i >= 0; i-- {
		if s.reg.Bugs[i].Conversation == conv {
			id = s.reg.Bugs[i].ID
			break
		}
	}
	if id == "" {
		id = s.recordBugLocked("other", "owner", nil, conv, last, 0)
	}
	s.saveLocked()
	s.mu.Unlock()
	reply(w, map[string]string{"id": id}, nil)
}

// A request to report Switchboard itself is private. Keep project bugs and
// explicit task or ticket requests on the normal planning path.
var reportRequest = regexp.MustCompile(`\b(?:(?:create|file|save|log|submit) (?:a |the |this )?bug report|report (?:this|that|a) bug)\b`)
var reportExcluded = regexp.MustCompile(`\b(?:dont|do not|never|shouldnt|should not) (?:create|file|save|log|submit|report)\b|\b(?:openlinear|github|ticket|draft|project|jira)\b`)
var approvalProblem = regexp.MustCompile(`\b(?:allow|approval|approvals|permission|permissions|approve)\b`)
var switchboardProblem = regexp.MustCompile(`\b(?:switchboard|you have (?:another |a )?bug|you (?:always |keep )?ask(?:ing)?|harness|codex|voice mode)\b`)

func privateReportKind(words string) string {
	if !reportRequest.MatchString(words) || reportExcluded.MatchString(words) || !switchboardProblem.MatchString(words) {
		return ""
	}
	if approvalProblem.MatchString(words) {
		return "approval"
	}
	return "other"
}

// Accept a bounded completion condition, including common ASR contractions.
// Never treat an arbitrary phrase ending in "finish this call" as a goodbye.
var reportGoodbye = regexp.MustCompile(`^(?:(?:yeah|yes|ok|okay|great|that sounds great|so|thanks|thank you) )*if (?:you(?:ve|re)? (?:already )?(?:created|filed|saved|reported|logged)(?: it| the (?:bug )?report)?|the (?:bug )?report is (?:ready|saved|filed|created)) (?:then )?(?:we can|you can|lets) (?:(?:finish|end) (?:this|the) call|hang up)(?: now)?$`)

func (s *Server) localBugReceiptLocked(t *Task) bool {
	words := strings.Join(foldWords(t.Text), " ")
	raw := strings.Join(foldWords(t.Raw), " ")
	if kind := privateReportKind(words); kind != "" && (raw == "" || privateReportKind(raw) == kind) {
		line := "I couldn’t save the report."
		if s.recordBugLocked(kind, "channel", t, "", s.now(), 0) != "" {
			line = "I saved the issue in Switchboard’s private Bug reports."
			if kind == "approval" {
				line = "I saved the approval issue in Switchboard’s private Bug reports."
			}
		}
		s.assistantReplyLocked(t, line)
		return true
	}
	if t.Conversation && reportGoodbye.MatchString(words) && (raw == "" || reportGoodbye.MatchString(raw)) {
		if s.previousReportLocked(t, true) {
			s.endChannelConversationLocked(t)
		} else {
			s.assistantReplyLocked(t, "I couldn’t verify a saved report. Say “end the call” to hang up anyway.")
		}
		return true
	}
	switch words {
	case "did you report it", "did you report the bug", "did you log it", "can you create the bug report for this":
		if s.previousReportLocked(t, false) {
			s.assistantReplyLocked(t, "Yes. I recorded it locally in Switchboard’s Bug reports.")
			return true
		}
	}
	return false
}

// Only acknowledge a diagnostic tied to the immediately preceding request
// from this device. A model's statement that it filed something is not proof.
func (s *Server) previousReportLocked(t *Task, inCall bool) bool {
	for i := len(s.reg.Tasks) - 1; i >= 0; i-- {
		prior := s.reg.Tasks[i]
		if prior == t || prior.Channel != t.Channel || prior.Plan != t.Plan || prior.Created.After(t.Created) {
			continue
		}
		if prior.OwnerDevice != t.OwnerDevice || prior.Origin != OriginLuiz || !prior.Assistant || prior.Status != TaskDone {
			return false
		}
		if inCall && (!prior.Conversation || prior.HungUp || t.Created.Sub(taskEnd(prior)) > 2*time.Minute) {
			return false
		}
		for _, report := range s.reg.Bugs {
			if report.Source == "channel" && report.Channel == t.Channel && report.Plan == t.Plan && slices.Contains(report.Tasks, prior.ID) {
				return true
			}
		}
		return false
	}
	return false
}
