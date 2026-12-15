package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"switchboard/internal/auth"
	"switchboard/internal/mcpconn"
)

// ChannelAssistant can only act through the tools bound to this turn.
// A worker handoff transfers the same owner task back to the normal queue.
type ChannelAssistant interface {
	Answer(context.Context, string, func(string, json.RawMessage) (string, error)) (string, error)
}

var errProposeWorker = errors.New("review a worker assignment")
var errOfferStatus = errors.New("offer to check worker progress")

// An explicit request for another opinion needs a reviewed assignment.
// Merely mentioning a worker or asking for its status is still local.
var askHarness = regexp.MustCompile(`^(?:(?:please|ok|okay|just|now|then|can you|could you|would you|por favor|pode|agora|entao|so) )*(?:ask|consult|talk to|speak to|check with|send (?:this|that|it|the question) to|pergunte (?:a|ao|para|pro)|pergunta (?:a|ao|para|pro)|consulte) (?:(?:the|our|my|o) )?(?:harness|worker|codex|agente)(?: |$)`)

func explicitHarnessQuestion(text string) bool {
	return askHarness.MatchString(strings.Join(foldWords(text), " "))
}

// Conversation ownership stays with the channel across harness changes.
func (s *Server) startAssistantLocked(ch *Channel, t *Task) {
	pending := 0
	for _, other := range s.reg.Tasks {
		if other.Channel == ch.ID && other.Assistant && other.Status == TaskRunning {
			pending++
		}
	}
	sess := s.channelSessionLocked(ch.ID)
	now := s.now()
	t.Assistant, t.Status, t.Started = true, TaskRunning, &now
	s.reg.Tasks = append(s.reg.Tasks, t)
	s.emit(Event{Type: "task.status", Channel: t.Channel, Plan: t.Plan, Task: t.ID, Status: t.Status})
	if pending >= 4 {
		s.finishLocked(t, TaskFailed, "", "Several Switchboard turns are pending. Please try again shortly.")
		s.saveLocked()
		return
	}
	s.saveLocked()
	if s.assistantTail == nil {
		s.assistantTail = make(map[string]chan struct{})
	}
	prev := s.assistantTail[t.Channel]
	done := make(chan struct{})
	s.assistantTail[t.Channel] = done
	var session string
	if sess != nil {
		session = sess.ID
	}
	generation := ch.WorkGeneration
	planRev := 0
	if t.Plan != "" {
		if p, err := s.findPlanLocked(t.Plan); err == nil {
			planRev = p.rev()
		}
	}
	s.voices.Go(func() {
		if prev != nil {
			<-prev
		}
		s.runAssistant(t, session, generation, planRev)
		s.mu.Lock()
		if s.assistantTail[t.Channel] == done {
			delete(s.assistantTail, t.Channel)
		}
		close(done)
		s.mu.Unlock()
	})
}

func (s *Server) runAssistant(t *Task, session string, generation uint64, planRev int) {
	s.mu.Lock()
	if !t.open() {
		s.mu.Unlock()
		return
	}
	if s.localBugReceiptLocked(t) || s.resolveChannelResponseLocked(t) || s.localDiagnosticLocked(t, session, generation) {
		s.saveLocked()
		s.mu.Unlock()
		return
	}
	dependency := ""
	if active := s.channelRunningLocked(t.Channel); active != nil {
		dependency = active.ID
	}
	language := s.profileLocked().Language
	worker := s.workerSummaryLocked(t.Channel, t.Plan)
	// Include only recent owner conversation in this channel and plan. Never
	// forward the terminal, project files, other plans or the main transcript.
	var recent []map[string]string
	for i := len(s.reg.Tasks) - 1; i >= 0 && len(recent) < 12; i-- {
		p := s.reg.Tasks[i]
		if p.Created.After(t.Created) || p == t || p.Channel != t.Channel || p.Plan != t.Plan || p.Origin != OriginLuiz || p.ProjectJob != nil || p.ProjectScope != nil {
			continue
		}
		entry := map[string]string{"id": p.ID, "user": clip(p.Text, 400), "reply": clip(p.Reply, 600), "status": p.Status, "time": p.Created.Format(time.RFC3339), "actor": "worker"}
		if p.Assistant {
			entry["actor"] = "switchboard"
		}
		if p.Delegation != nil {
			entry["assignment"] = p.Delegation.Objective
			entry["delivery"] = p.Delegation.State
		}
		recent = append(recent, entry)
	}
	s.mu.Unlock()
	// Broker lock order: never take the broker lock under the registry lock.
	var requests []map[string]string
	if s.mcp != nil {
		s.mcp.mu.Lock()
		s.mcp.prune(time.Now())
		for _, i := range s.mcp.calls {
			if mcpSameCaller(i.caller, assistantCaller(t.Channel, t.Plan)) && time.Since(i.created) < mcpResultTTL {
				if c, err := s.mcpCallConnection(i.caller, i.conn.ID); err != nil || c.Revision != i.conn.Revision {
					continue
				}
				requests = append(requests, map[string]string{"request": i.id, "state": i.state, "tool": i.tool.Name, "time": i.created.Format(time.RFC3339)})
			}
		}
		s.mcp.mu.Unlock()
	}
	explicit := explicitHarnessQuestion(t.Text)
	voice := t.Voice || t.Conversation
	detailed := wantsDetailedChannelSpeech(t.Text)
	input, _ := json.Marshal(map[string]any{"response_language": language, "explicit_harness_question": explicit, "recent_newest_first": recent, "worker": worker, "current_task": t.Plan, "user": t.Text, "recent_mcp_requests": requests, "voice": voice, "detailed_speech": detailed})
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	changed := false
	var proposal struct {
		Objective string `json:"objective"`
	}
	external := false
	discovered := false
	answer, err := s.cfg.ChannelAssistant.Answer(ctx, string(input), func(name string, data json.RawMessage) (string, error) {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if explicit && name != "propose_worker" {
			return "", errors.New("this question needs a reviewed harness assignment")
		}
		effect, known := channelEffects[name]
		if !known {
			return "", errors.New("unknown channel tool")
		}
		s.dlog("srv.channel.tool", map[string]any{"task": t.ID, "tool": name})
		if name == "offer_status" && !changed && dependency != "" {
			return "", errOfferStatus
		}
		if name == "propose_worker" {
			if changed || external || discovered {
				return "", errors.New("ask for a new instruction before delegating after a tool action")
			}
			if err := json.Unmarshal(data, &proposal); err != nil {
				return "", err
			}
			return "", errProposeWorker
		}
		if effect == channelReview || effect == channelDraft || effect == channelExternalCall {
			if changed || external || discovered && effect != channelExternalCall {
				return "", errors.New("only one action per turn. Ask the user before another action")
			}
			changed = true
		}
		if effect == channelDiscovery {
			discovered = true
		}
		if effect == channelExternalCall || effect == channelExternalResult {
			external = true
		}

		return s.assistantTool(ctx, t, name, data)
	})
	s.mu.Lock()
	defer s.mu.Unlock()
	if !t.open() {
		return
	}
	defer s.saveLocked()
	defer func() {
		fields := map[string]any{"channel": t.Channel, "task": t.ID, "status": t.Status, "ms": time.Since(t.Created).Milliseconds()}
		if err != nil && !errors.Is(err, errProposeWorker) {
			fields["error_type"] = fmt.Sprintf("%T", err)
		}
		s.dlog("srv.channel.assistant", fields)
	}()
	switch {
	case errors.Is(err, errProposeWorker) && !changed:
		if explicit && strings.TrimSpace(proposal.Objective) == "" {
			s.assistantReplyLocked(t, "What specific question should I send to the harness? Nothing has been sent.")
			return
		}
		if t.Plan != "" {
			if p, e := s.findPlanLocked(t.Plan); e != nil || p.rev() != planRev {
				s.assistantReplyLocked(t, "The Task changed while I was preparing the assignment. Review it before asking again.")
				return
			}
		}
		if ch, e := s.findChannelLocked(t.Channel); e != nil || ch.WorkGeneration != generation {
			s.assistantReplyLocked(t, "The worker changed during this turn. Please review the current work and ask again.")
			return
		}
		if issue := s.proposeDelegationLocked(t, proposal.Objective, session, dependency); issue != nil {
			s.assistantReplyLocked(t, issue.Error()+" No assignment was sent.")
		}
	case errors.Is(err, errOfferStatus) && !changed:
		t.Question = &ChannelQuestion{Kind: "worker_status", Session: session, WorkerTask: dependency, Expires: s.now().Add(90 * time.Second)}
		s.assistantReplyLocked(t, "Would you like me to check the worker's progress?")
	case explicit && err == nil:
		s.assistantReplyLocked(t, "What specific question should I send to the harness? Nothing has been sent.")
	case errors.Is(err, errAssistantKey):
		s.finishLocked(t, TaskFailed, "", "Configure the Anthropic API key on the host to enable channel conversations. Nothing was sent to the worker.")
	case err != nil || strings.TrimSpace(answer) == "":
		note := "Switchboard couldn't answer this turn."
		if changed {
			note += " Check any changes before retrying."
		}
		s.finishLocked(t, TaskFailed, "", note)
	default:
		answer, outerKind := splitBugMarker(answer)
		text := channelAssistantReply(answer, voice)
		text, kind := splitBugMarker(text)
		kind = firstNonEmpty(kind, outerKind)
		if kind != "" {
			s.recordBugLocked(kind, "channel", t, "", s.now(), 0)
			if text == "" {
				text = "I recorded the problem locally."
			}
		}
		s.finishChannelReplyLocked(t, text)
	}
}

func (s *Server) assistantTool(ctx context.Context, t *Task, name string, data json.RawMessage) (string, error) {
	s.mu.Lock()
	ch, err := s.findChannelLocked(t.Channel)
	if err != nil || ch.Pending || ch.Archived || !t.open() || !t.Assistant {
		s.mu.Unlock()
		return "", errors.New("channel turn ended")
	}
	switch name {
	case "list_mcp", "tools_mcp", "call_mcp", "result_mcp":
		if s.mcp == nil {
			s.mu.Unlock()
			return "", errors.New("MCP unavailable")
		}
		caller := assistantTurnCaller(ch.ID, t.Plan, t.ID)
		s.mu.Unlock()
		return s.assistantMCP(ctx, caller, name, data)
	}
	defer s.mu.Unlock()
	switch name {
	case "worker_status":
		return s.workerSummaryLocked(ch.ID, t.Plan), nil
	case "list_tasks":
		var lines []string
		for _, p := range s.reg.Plans {
			if p.Channel == t.Channel {
				lines = append(lines, p.ID+" "+p.Title)
			}
		}
		return strings.Join(lines, "\n"), nil
	case "create_task":
		var spec PlanSpec
		if err := json.Unmarshal(data, &spec); err != nil {
			return "", err
		}
		p, err := s.createPlanLocked(PlanSpec{Channel: t.Channel, Title: spec.Title, Steps: spec.Steps}, AuthorChannel, "")
		if err != nil {
			return "", err
		}
		return "Created " + p.ID, nil
	case "read_task", "edit_task", "start_task":
		var req planToolReq
		if err := json.Unmarshal(data, &req); err != nil {
			return "", err
		}
		if req.Task == "" {
			req.Task = t.Plan
		}
		if req.Task == "" {
			return "", errors.New("choose a task from list_tasks")
		}
		req = planToolReq{Op: "read", Task: req.Task, EditOp: req.EditOp, Step: req.Step, Text: req.Text, After: req.After, Title: req.Title, Why: req.Why}
		if name == "start_task" {
			p, err := s.toolPlanLocked(&Session{Channel: ch.ID}, req.Task)
			if err != nil {
				return "", err
			}
			if p.activeRun() != nil {
				return "A run is already active.", nil
			}
			if p.Trigger.Kind != TrigNow || len(p.Steps) == 0 || p.CreatedBy == OriginMain || p.Paused {
				return "", errors.New("select an active draft with local steps")
			}
			r := s.startRunLocked(p, AuthorChannel, false, s.now())
			s.saveLocked()
			if !r.open() {
				return "", errors.New(firstNonEmpty(r.Note, "the Task could not start"))
			}
			return "A run is open. Review the step on screen before any work is dispatched.", nil
		}
		if name == "edit_task" {
			plan, err := s.toolPlanLocked(&Session{Channel: ch.ID}, req.Task)
			if err != nil {
				return "", err
			}
			if plan.activeRun() != nil || plan.scheduled() || plan.Trigger.Kind != TrigNow {
				return "", errors.New("edit a running or scheduled Task on its page")
			}
			req.Op = "edit"
			switch req.EditOp {
			case "add", "edit", "title", "remove":
			default:
				return "", errors.New("unsupported task edit")
			}
		}
		return s.doPlanToolLocked(&Session{Channel: ch.ID}, req)
	}
	return "", errors.New("unknown channel tool")
}

func (s *Server) assistantMCP(ctx context.Context, caller auth.Caller, name string, data json.RawMessage) (string, error) {
	var req mcpWorkerRequest
	if err := json.Unmarshal(data, &req); err != nil {
		return "", err
	}
	req.Op = strings.TrimSuffix(name, "_mcp")
	value, err := s.runMCPWorker(ctx, caller, req)
	if err != nil {
		return "", err
	}
	if tools, ok := value.([]mcpconn.Tool); ok {
		var query struct{ Filter string }
		if err := json.Unmarshal(data, &query); err != nil {
			return "", err
		}
		filtered := make([]mcpconn.Tool, 0, len(tools))
		for _, tool := range tools {
			if strings.Contains(strings.ToLower(tool.Name), strings.ToLower(query.Filter)) {
				tool.Description = clip(tool.Description, 240)
				filtered = append(filtered, tool)
			}
		}
		value = filtered
	}
	if r, ok := value.(mcpCallReply); ok {
		for r.State == "running" {
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(250 * time.Millisecond):
			}
			r, err = s.mcpResult(caller, r.ID)
			if err != nil {
				return "", err
			}
		}
		value = r
	}
	b, err := json.Marshal(value)
	return string(b), err
}
