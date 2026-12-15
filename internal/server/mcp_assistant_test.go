package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"switchboard/internal/auth"
	"switchboard/internal/mcpconn"
)

func TestMCPAssistantApprovalWithoutWorker(t *testing.T) {
	s, store := newMCPHTTPServer(t, Config{MCP: true})
	owner := issueMCPBearer(t, store, "owner", auth.Owner)
	main := issueMCPBearer(t, store, "main", auth.Main)
	h := s.Handler()
	makeChannel := func(name string) Channel {
		t.Helper()
		ch, err := s.CreateChannel(name, t.TempDir(), "", "fake", luiz)
		if err != nil {
			t.Fatal(err)
		}
		return ch
	}
	makePlan := func(channel, title string) Plan {
		t.Helper()
		plan, err := s.CreatePlan(PlanSpec{Channel: channel, Title: title}, luiz)
		if err != nil {
			t.Fatal(err)
		}
		return plan
	}
	channel, other := makeChannel("assistant"), makeChannel("other")
	plan := makePlan(channel.ID, "First plan")
	second := makePlan(channel.ID, "Second plan")
	otherPlan := makePlan(other.ID, "Other channel's plan")
	caller := newMCPAssistantTurn(s, channel.ID, plan.ID)
	s.mu.Lock()
	worker := s.channelSessionLocked(channel.ID)
	s.mu.Unlock()
	if worker != nil {
		t.Fatal("fixture unexpectedly has a live worker")
	}

	var mutations atomic.Int32
	fixture := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		serveMCPTools(t, w, r, &mutations)
	}))
	defer fixture.Close()
	conn := mcpHTTPDecode[mcpconn.Connection](t, mcpHTTPRequest(t, h, owner, http.MethodPost, "/mcp/connections", map[string]any{
		"name": "Assistant MCP", "url": fixture.URL + "/mcp", "auth": "bearer", "token": "fixture", "private": true,
		"private_ca_pem": mcpFixturePEM(fixture), "channels": []string{channel.ID}, "main": false,
	}, http.StatusOK))
	path := "/mcp/connections/" + conn.ID
	reviews := mcpHTTPDecode[[]mcpToolReview](t, mcpHTTPRequest(t, h, owner, http.MethodGet, path+"/tools", nil, http.StatusOK))
	var inspectToken string
	for _, tool := range reviews {
		if tool.Name == "inspect" {
			inspectToken = tool.ReviewToken
		}
	}
	if inspectToken == "" {
		t.Fatal("missing review token for read-only tool")
	}
	mcpHTTPRequest(t, h, owner, http.MethodPatch, path, map[string]any{
		"tool_approval": mcpToolApproval{Name: "mutate", ReviewToken: inspectToken},
	}, http.StatusBadRequest)
	mcpHTTPRequest(t, h, owner, http.MethodPatch, path, map[string]any{
		"tool_approval": mcpToolApproval{Name: "inspect", ReviewToken: inspectToken},
	}, http.StatusOK)

	for _, scope := range []struct {
		caller auth.Caller
		count  int
	}{
		{caller, 1},
		{assistantCaller(channel.ID, ""), 1},
		{assistantCaller(other.ID, ""), 0},
		{assistantCaller(channel.ID, otherPlan.ID), 0},
	} {
		list, err := s.runMCPWorker(t.Context(), scope.caller, mcpWorkerRequest{Op: "list"})
		if err != nil || len(list.([]map[string]string)) != scope.count {
			t.Fatalf("list for %+v = %v, %v", scope.caller, list, err)
		}
	}
	tools, err := s.runMCPWorker(t.Context(), caller, mcpWorkerRequest{Op: "tools", Connection: conn.Name})
	if err != nil || len(tools.([]mcpconn.Tool)) != 3 {
		t.Fatalf("tools = %v, %v", tools, err)
	}
	if _, err := s.mcpInvoke(t.Context(), assistantCaller(other.ID, ""), conn.ID, "mutate", nil); err == nil {
		t.Fatal("another channel invoked the tool")
	}
	// A valid agent token carries a session ID, even if issued for a string
	// matching the assistant's channel. API payload fields cannot change it.
	spoof := store.AgentToken(channel.ID)
	mcpHTTPRequest(t, h, spoof, http.MethodPost, "/mcp/tools/call", map[string]any{
		"connection": conn.ID, "tool": "mutate", "role": mcpAssistant,
		"assistant_channel": channel.ID, "assistant_plan": plan.ID,
	}, http.StatusBadRequest)

	events, unsubscribe := s.Subscribe()
	defer unsubscribe()
	invoke := func(value string) mcpCallReply {
		t.Helper()
		args, err := json.Marshal(map[string]string{"value": value})
		if err != nil {
			t.Fatal(err)
		}
		call, err := s.mcpInvoke(t.Context(), caller, conn.ID, "mutate", args)
		if err != nil || call.State != "pending" || call.ID == "" {
			t.Fatalf("call = %+v, %v", call, err)
		}
		return call
	}
	call := invoke("approved")
	if retry := invoke("approved"); retry.ID != call.ID || mutations.Load() != 0 {
		t.Fatalf("pending retry = %+v, upstream calls = %d", retry, mutations.Load())
	}
	s.mu.Lock()
	s.finishLocked(s.taskLocked(caller.AssistantTask), TaskDone, "Approval pending", "")
	s.mu.Unlock()
	requests := mcpHTTPDecode[[]ActionRequest](t, mcpHTTPRequest(t, h, owner, http.MethodGet, "/requests", nil, http.StatusOK))
	if len(requests) != 1 || requests[0].ID != call.ID || requests[0].Channel != channel.ID || requests[0].Kind != "mcp.call" {
		t.Fatalf("owner approval card = %+v", requests)
	}
	requests = mcpHTTPDecode[[]ActionRequest](t, mcpHTTPRequest(t, h, main, http.MethodGet, "/requests", nil, http.StatusOK))
	if len(requests) != 0 {
		t.Fatalf("Main received approval card: %+v", requests)
	}
	approve := "/requests/" + call.ID + "/approve"
	mcpHTTPRequest(t, h, main, http.MethodPost, approve, nil, http.StatusForbidden)
	mcpHTTPRequest(t, h, owner, http.MethodPost, approve, nil, http.StatusOK)

	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	wantEvents := map[string]bool{"request.filed": true, "request.answered": true, "mcp.completed": true}
	for len(wantEvents) > 0 {
		select {
		case event := <-events:
			if event.Request != call.ID {
				continue
			}
			if event.Channel != channel.ID || event.Plan != plan.ID || event.Session != "" || forMain(event) {
				t.Fatalf("approval event has incorrect visibility: %+v", event)
			}
			delete(wantEvents, event.Type)
		case <-timer.C:
			t.Fatalf("missing approval events: %v", wantEvents)
		}
	}
	caller = newMCPAssistantTurn(s, channel.ID, plan.ID)
	result, err := s.mcpResult(caller, call.ID)
	if err != nil || result.State != "done" || !strings.Contains(string(result.Result), "saved approved") || mutations.Load() != 1 {
		t.Fatalf("approved result = %+v, %v, upstream calls = %d", result, err, mutations.Load())
	}
	for _, otherCaller := range []auth.Caller{assistantCaller(other.ID, ""), assistantCaller(channel.ID, second.ID), assistantCaller(channel.ID, "")} {
		if _, err := s.mcpResult(otherCaller, call.ID); err == nil {
			t.Fatalf("result visible to %+v", otherCaller)
		}
	}
	mcpHTTPRequest(t, h, spoof, http.MethodGet, "/mcp/results/"+call.ID, nil, http.StatusNotFound)

	revoked := invoke("revoked")
	mcpHTTPRequest(t, h, owner, http.MethodPatch, path, map[string]any{"channels": []string{}}, http.StatusOK)
	if requests := s.mcpPending(); len(requests) != 0 {
		t.Fatalf("revoked approval still visible: %+v", requests)
	}
	if _, err := s.mcpCallConnection(caller, conn.ID); err == nil {
		t.Fatal("assistant retained revoked connection access")
	}
	if _, err := s.mcpResult(caller, call.ID); err == nil {
		t.Fatal("assistant retained revoked result access")
	}
	mcpHTTPRequest(t, h, owner, http.MethodPost, "/requests/"+revoked.ID+"/approve", nil, http.StatusBadRequest)
	result, err = s.mcpResult(auth.Caller{Role: auth.Owner}, revoked.ID)
	if err != nil || result.State != "expired" || mutations.Load() != 1 {
		t.Fatalf("revoked result = %+v, %v, upstream calls = %d", result, err, mutations.Load())
	}
}

func TestMCPAssistantCancellationDuringDiscovery(t *testing.T) {
	s, store := newMCPHTTPServer(t, Config{MCP: true})
	owner := issueMCPBearer(t, store, "owner", auth.Owner)
	channel, err := s.CreateChannel("cancel", t.TempDir(), "", "fake", luiz)
	if err != nil {
		t.Fatal(err)
	}
	caller := newMCPAssistantTurn(s, channel.ID, "")
	var mutations atomic.Int32
	var block atomic.Bool
	discovering, resume := make(chan struct{}), make(chan struct{}, 1)
	fixture := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if block.Swap(false) {
			close(discovering)
			select {
			case <-resume:
			case <-r.Context().Done():
				return
			}
		}
		serveMCPTools(t, w, r, &mutations)
	}))
	defer fixture.Close()
	defer func() {
		select {
		case resume <- struct{}{}:
		default:
		}
	}()
	conn := mcpHTTPDecode[mcpconn.Connection](t, mcpHTTPRequest(t, s.Handler(), owner, http.MethodPost, "/mcp/connections", map[string]any{
		"name": "Blocked discovery", "url": fixture.URL + "/mcp", "auth": "bearer", "token": "fixture", "private": true,
		"private_ca_pem": mcpFixturePEM(fixture), "channels": []string{channel.ID},
	}, http.StatusOK))
	block.Store(true)
	finished := make(chan error, 1)
	go func() {
		_, err := s.mcpInvoke(t.Context(), caller, conn.ID, "mutate", nil)
		finished <- err
	}()
	select {
	case <-discovering:
	case <-time.After(2 * time.Second):
		t.Fatal("discovery did not reach the upstream server")
	}
	if _, err := s.CancelTask(caller.AssistantTask); err != nil {
		t.Fatal(err)
	}
	resume <- struct{}{}
	select {
	case err := <-finished:
		if err == nil || err.Error() != "channel turn ended" {
			t.Fatalf("invocation error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("invocation did not finish")
	}
	if requests := s.mcpPending(); len(requests) != 0 || mutations.Load() != 0 {
		t.Fatalf("cancelled invocation deferred work: requests = %+v, upstream calls = %d", requests, mutations.Load())
	}
}

func newMCPAssistantTurn(s *Server, channel, plan string) auth.Caller {
	s.mu.Lock()
	defer s.mu.Unlock()
	task := &Task{ID: newID("t"), Assistant: true, Channel: channel, Plan: plan, Origin: OriginLuiz, Status: TaskRunning, Created: s.now()}
	s.reg.Tasks = append(s.reg.Tasks, task)
	return assistantTurnCaller(channel, plan, task.ID)
}
