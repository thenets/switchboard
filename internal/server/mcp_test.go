package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"switchboard/internal/agent"
	"switchboard/internal/auth"
	"switchboard/internal/mcpconn"
)

func TestMCPHTTPApprovalAndCallerScope(t *testing.T) {
	s, store := newMCPHTTPServer(t, Config{MCP: true})
	owner := issueMCPBearer(t, store, "iPhone", auth.Owner)
	main := issueMCPBearer(t, store, "main", auth.Main)
	channel, worker := mcpChannelAgent(t, s, store, "selected")
	_, other := mcpChannelAgent(t, s, store, "other")

	const upstreamToken = "fixture-upstream-token"
	var mutations atomic.Int32
	fixture := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer "+upstreamToken {
			t.Errorf("upstream got wrong credential: %q", got)
		}
		serveMCPTools(t, w, r, &mutations)
	}))
	defer fixture.Close()
	h := s.Handler()

	created := mcpHTTPRequest(t, h, owner, http.MethodPost, "/mcp/connections", map[string]any{
		"name": "Test MCP", "url": fixture.URL + "/mcp", "auth": "bearer", "token": upstreamToken,
		"private": true, "private_ca_pem": mcpFixturePEM(fixture), "channels": []string{channel},
	}, http.StatusOK)
	conn := mcpHTTPDecode[mcpconn.Connection](t, created)
	if conn.ID == "" || !conn.Authenticated {
		t.Fatalf("unexpected connector: %+v", conn)
	}
	path := "/mcp/connections/" + conn.ID
	if strings.Contains(created.Body.String(), upstreamToken) || strings.Contains(created.Body.String(), "BEGIN CERTIFICATE") {
		t.Fatal("create response disclosed credential material")
	}
	public := mcpHTTPRequest(t, h, owner, http.MethodGet, "/mcp/connections", nil, http.StatusOK)
	if strings.Contains(public.Body.String(), upstreamToken) || strings.Contains(public.Body.String(), "BEGIN CERTIFICATE") {
		t.Fatal("owner list disclosed credential material")
	}
	mcpHTTPRequest(t, h, main, http.MethodGet, "/mcp/connections", nil, http.StatusForbidden)
	mcpHTTPRequest(t, h, worker, http.MethodGet, "/mcp/connections", nil, http.StatusForbidden)
	mcpHTTPRequest(t, h, "", http.MethodGet, "/mcp/tools", nil, http.StatusUnauthorized)
	mcpHTTPRequest(t, h, owner, http.MethodPatch, path, map[string]any{"auto_tools": []string{"mutate"}}, http.StatusBadRequest)

	for _, scope := range []struct {
		name, bearer string
		visible      bool
	}{
		{"main", main, true},
		{"selected worker", worker, true},
		{"other worker", other, false},
	} {
		t.Run(scope.name, func(t *testing.T) {
			res := mcpHTTPRequest(t, h, scope.bearer, http.MethodGet, "/mcp/tools", nil, http.StatusOK)
			list := mcpHTTPDecode[[]mcpconn.Connection](t, res)
			if scope.visible != slices.ContainsFunc(list, func(c mcpconn.Connection) bool { return c.ID == conn.ID }) {
				t.Errorf("tools list = %+v, expected visibility %t", list, scope.visible)
			}
			wantStatus := http.StatusBadRequest
			if scope.visible {
				wantStatus = http.StatusOK
			}
			mcpHTTPRequest(t, h, scope.bearer, http.MethodGet, "/mcp/tools/"+conn.ID, nil, wantStatus)
		})
	}

	invoke := func(bearer, value string, want int) mcpCallReply {
		t.Helper()
		response := mcpHTTPRequest(t, h, bearer, http.MethodPost, "/mcp/tools/call", map[string]any{
			"connection": conn.ID, "tool": "mutate", "arguments": map[string]string{"value": value},
		}, want)
		if want != http.StatusOK {
			return mcpCallReply{}
		}
		return mcpHTTPDecode[mcpCallReply](t, response)
	}

	invoke(other, "no access", http.StatusBadRequest)
	call := invoke(worker, "approved", http.StatusOK)
	if call.State != "pending" || call.ID == "" || mutations.Load() != 0 {
		t.Fatalf("mutation was not gated correctly: %+v, upstream calls %d", call, mutations.Load())
	}
	if duplicate := invoke(worker, "approved", http.StatusOK); duplicate.ID != call.ID {
		t.Fatalf("retry unexpectedly filed another request: %+v", duplicate)
	}

	requests := mcpHTTPDecode[[]ActionRequest](t, mcpHTTPRequest(t, h, owner, http.MethodGet, "/requests", nil, http.StatusOK))
	approval := slices.IndexFunc(requests, func(r ActionRequest) bool {
		return r.ID == call.ID && r.Channel == channel && r.Target == conn.ID && r.Kind == "mcp.call" && strings.Contains(r.Detail, `"value":"approved"`)
	})
	if approval < 0 {
		t.Fatalf("owner approval card not found: %+v", requests)
	}
	mainRequests := mcpHTTPDecode[[]ActionRequest](t, mcpHTTPRequest(t, h, main, http.MethodGet, "/requests", nil, http.StatusOK))
	if slices.ContainsFunc(mainRequests, func(r ActionRequest) bool { return r.ID == call.ID }) {
		t.Fatal("main received the owner's approval request")
	}
	resultPath := "/mcp/results/" + call.ID
	mcpHTTPRequest(t, h, main, http.MethodGet, resultPath, nil, http.StatusNotFound)
	mcpHTTPRequest(t, h, other, http.MethodGet, resultPath, nil, http.StatusNotFound)
	approve := "/requests/" + call.ID + "/approve"
	mcpHTTPRequest(t, h, main, http.MethodPost, approve, nil, http.StatusForbidden)
	mcpHTTPRequest(t, h, worker, http.MethodPost, approve, nil, http.StatusForbidden)
	if mutations.Load() != 0 {
		t.Fatal("non-owner approval reached the upstream MCP server")
	}
	mcpHTTPRequest(t, h, owner, http.MethodPost, approve, nil, http.StatusOK)
	mcpHTTPRequest(t, h, owner, http.MethodPost, approve, nil, http.StatusNotFound)
	result := awaitMCPResult(t, h, worker, resultPath)
	if result.State != "done" || !strings.Contains(string(result.Result), "saved approved") || mutations.Load() != 1 {
		t.Fatalf("unexpected approved result: %+v, upstream calls %d", result, mutations.Load())
	}

	denied := invoke(main, "denied", http.StatusOK)
	requests = mcpHTTPDecode[[]ActionRequest](t, mcpHTTPRequest(t, h, owner, http.MethodGet, "/requests", nil, http.StatusOK))
	if len(requests) != 1 || requests[0].ID != denied.ID || requests[0].Channel != "" {
		t.Fatalf("expected only the unscoped Main request, got %+v", requests)
	}
	mcpHTTPRequest(t, h, owner, http.MethodPost, "/requests/"+denied.ID+"/deny", nil, http.StatusOK)
	mcpHTTPRequest(t, h, owner, http.MethodPost, "/requests/"+denied.ID+"/approve", nil, http.StatusNotFound)
	if result := awaitMCPResult(t, h, main, "/mcp/results/"+denied.ID); result.State != "denied" {
		t.Fatalf("unexpected denied result: %+v", result)
	}

	updated := invoke(worker, "old revision", http.StatusOK)
	mcpHTTPRequest(t, h, owner, http.MethodPatch, path, map[string]any{"name": "Renamed MCP"}, http.StatusOK)
	mcpHTTPRequest(t, h, owner, http.MethodPost, "/requests/"+updated.ID+"/approve", nil, http.StatusBadRequest)
	if result := awaitMCPResult(t, h, owner, "/mcp/results/"+updated.ID); result.State != "expired" {
		t.Fatalf("request remained valid after update: %+v", result)
	}

	disabled := invoke(main, "disabled", http.StatusOK)
	mcpHTTPRequest(t, h, owner, http.MethodPatch, path, map[string]any{"enabled": false}, http.StatusOK)
	mcpHTTPRequest(t, h, owner, http.MethodPost, "/requests/"+disabled.ID+"/approve", nil, http.StatusBadRequest)
	if result := awaitMCPResult(t, h, owner, "/mcp/results/"+disabled.ID); result.State != "expired" || mutations.Load() != 1 {
		t.Fatalf("request remained valid after disable: %+v, upstream calls %d", result, mutations.Load())
	}
	invoke(main, "disabled", http.StatusBadRequest)
}

func TestMCPHTTPIndividualToolApprovals(t *testing.T) {
	s, store := newMCPHTTPServer(t, Config{MCP: true})
	owner := issueMCPBearer(t, store, "iPhone", auth.Owner)
	main := issueMCPBearer(t, store, "main", auth.Main)
	var mutations atomic.Int32
	var changed atomic.Bool
	fixture := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		description := "Read a fixture value"
		if changed.Load() {
			description = "Read the modified fixture value"
		}
		serveMCPToolsWithDescription(t, w, r, &mutations, description)
	}))
	defer fixture.Close()
	h := s.Handler()
	input := map[string]any{
		"name": "Fixture", "url": fixture.URL + "/mcp", "auth": "bearer", "token": "fixture-token",
		"private": true, "private_ca_pem": mcpFixturePEM(fixture), "main": false,
	}
	for _, mode := range []mcpconn.ApprovalMode{mcpconn.AllowReadOnly, mcpconn.AllowReadWrite} {
		input["approval_mode"] = mode
		mcpHTTPRequest(t, h, owner, http.MethodPost, "/mcp/connections", input, http.StatusBadRequest)
	}
	delete(input, "approval_mode")
	conn := mcpHTTPDecode[mcpconn.Connection](t, mcpHTTPRequest(t, h, owner, http.MethodPost, "/mcp/connections", input, http.StatusOK))
	path := "/mcp/connections/" + conn.ID
	mcpHTTPRequest(t, h, main, http.MethodGet, "/mcp/tools/Fixture", nil, http.StatusBadRequest)
	mcpHTTPRequest(t, h, owner, http.MethodPatch, path, map[string]string{"approval_mode": "anything"}, http.StatusBadRequest)

	discover := func() map[string]mcpToolReview {
		t.Helper()
		tools := mcpHTTPDecode[[]mcpToolReview](t, mcpHTTPRequest(t, h, owner, http.MethodGet, path+"/tools", nil, http.StatusOK))
		found := make(map[string]mcpToolReview, len(tools))
		for _, tool := range tools {
			found[tool.Name] = tool
		}
		return found
	}
	update := func(bearer, name, review string, status int) {
		t.Helper()
		mcpHTTPRequest(t, h, bearer, http.MethodPatch, path, map[string]any{
			"tool_approval": mcpToolApproval{Name: name, ReviewToken: review},
		}, status)
	}
	call := func(name, want string) {
		t.Helper()
		result := mcpHTTPDecode[mcpCallReply](t, mcpHTTPRequest(t, h, main, http.MethodPost, "/mcp/tools/call",
			map[string]any{"connection": conn.ID, "tool": name}, http.StatusOK))
		if result.State != want {
			t.Fatalf("%s state = %q, want %q", name, result.State, want)
		}
		if want == "running" && awaitMCPResult(t, h, main, "/mcp/results/"+result.ID).State != "done" {
			t.Fatalf("%s failed after automatic approval", name)
		}
	}

	beforeEnrollment := discover()["inspect"].ReviewToken
	mcpHTTPRequest(t, h, owner, http.MethodPatch, path, map[string]any{"main": true}, http.StatusOK)
	mcpHTTPRequest(t, h, main, http.MethodGet, "/mcp/tools/fixture", nil, http.StatusOK)
	update(owner, "inspect", beforeEnrollment, http.StatusBadRequest)
	tools := discover()
	inspect := tools["inspect"]
	if inspect.ReviewToken == "" || inspect.AutoApproved || tools["mutate"].ReviewToken != "" {
		t.Fatalf("unexpected review options: %+v", tools)
	}
	update(main, "inspect", inspect.ReviewToken, http.StatusForbidden)
	update(owner, "mutate", inspect.ReviewToken, http.StatusBadRequest)
	call("inspect", "pending")
	call("mutate", "pending")
	update(owner, "inspect", inspect.ReviewToken, http.StatusOK)
	if !discover()["inspect"].AutoApproved {
		t.Fatal("saved tool approval is missing from discovery")
	}
	call("inspect", "running")
	call("inspect_other", "pending")
	call("mutate", "pending")
	beforeChange := discover()["inspect"].ReviewToken
	changed.Store(true)
	update(owner, "inspect", beforeChange, http.StatusBadRequest)
	update(owner, "inspect_other", discover()["inspect_other"].ReviewToken, http.StatusOK)
	call("inspect", "pending")
	if discover()["inspect"].AutoApproved {
		t.Fatal("another approval renewed a changed tool grant")
	}
	update(owner, "inspect", discover()["inspect"].ReviewToken, http.StatusOK)
	call("inspect", "running")
	call("inspect_other", "running")
	update(owner, "inspect", "", http.StatusOK)
	call("inspect", "pending")
	call("inspect_other", "running")
	mcpHTTPRequest(t, h, owner, http.MethodPatch, path, map[string]any{"auto_tools": []string{}}, http.StatusOK)
	call("inspect_other", "pending")
	if mutations.Load() != 0 {
		t.Fatalf("upstream mutations = %d, want 0", mutations.Load())
	}
}

func TestMCPHTTPConnectionApprovalModes(t *testing.T) {
	s, store := newMCPHTTPServer(t, Config{MCP: true})
	owner := issueMCPBearer(t, store, "iPhone", auth.Owner)
	main := issueMCPBearer(t, store, "main", auth.Main)
	var mutations atomic.Int32
	fixture := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		serveMCPTools(t, w, r, &mutations)
	}))
	defer fixture.Close()
	h := s.Handler()
	conn := mcpHTTPDecode[mcpConnectionView](t, mcpHTTPRequest(t, h, owner, http.MethodPost, "/mcp/connections", map[string]any{
		"name": "Fixture", "url": fixture.URL + "/mcp", "auth": "bearer", "token": "fixture-token",
		"private": true, "private_ca_pem": mcpFixturePEM(fixture),
	}, http.StatusOK))
	path := "/mcp/connections/" + conn.ID
	load := func() mcpConnectionView {
		t.Helper()
		connections := mcpHTTPDecode[[]mcpConnectionView](t, mcpHTTPRequest(t, h, owner, http.MethodGet, "/mcp/connections", nil, http.StatusOK))
		for _, c := range connections {
			if c.ID == conn.ID {
				return c
			}
		}
		t.Fatal("connection missing from owner list")
		return mcpConnectionView{}
	}
	call := func(tool, want string) {
		t.Helper()
		result := mcpHTTPDecode[mcpCallReply](t, mcpHTTPRequest(t, h, main, http.MethodPost, "/mcp/tools/call",
			map[string]string{"connection": conn.ID, "tool": tool}, http.StatusOK))
		if result.State != want {
			t.Fatalf("%s state = %q, want %q", tool, result.State, want)
		}
		if want == "running" && awaitMCPResult(t, h, main, "/mcp/results/"+result.ID).State != "done" {
			t.Fatalf("%s failed after automatic approval", tool)
		}
	}
	change := func(mode mcpconn.ApprovalMode) {
		t.Helper()
		input := map[string]any{"approval_mode": mode}
		if mode.AllowsUnreviewedTools() {
			input["approval_revision"] = load().ApprovalRevision
		}
		updated := mcpHTTPDecode[mcpConnectionView](t, mcpHTTPRequest(t, h, owner, http.MethodPatch, path, input, http.StatusOK))
		if updated.ApprovalMode != mode || len(updated.AutoTools) != 0 {
			t.Fatalf("updated connection = %+v, want %q", updated, mode)
		}
	}
	call("inspect", "pending")
	mcpHTTPRequest(t, h, main, http.MethodPatch, path, map[string]string{"approval_mode": "allow_read_write"}, http.StatusForbidden)
	mcpHTTPRequest(t, h, owner, http.MethodPatch, path, map[string]string{"approval_mode": "allow_read_write"}, http.StatusBadRequest)
	mcpHTTPRequest(t, h, owner, http.MethodPatch, path, map[string]bool{"main": false}, http.StatusOK)
	previous := load()
	mcpHTTPRequest(t, h, owner, http.MethodPatch, path, map[string]bool{"main": true}, http.StatusOK)
	mcpHTTPRequest(t, h, owner, http.MethodPatch, path, map[string]string{
		"approval_mode": "allow_read_write", "approval_revision": previous.ApprovalRevision,
	}, http.StatusBadRequest)
	call("mutate", "pending")
	change(mcpconn.AllowReadOnly)
	call("inspect", "running")
	call("mutate", "pending")
	change(mcpconn.AllowReadWrite)
	call("mutate", "running")
	mcpHTTPRequest(t, h, owner, http.MethodPatch, path, map[string]any{
		"tool_approval": mcpToolApproval{Name: "inspect"},
	}, http.StatusBadRequest)
	tools := mcpHTTPDecode[[]mcpToolReview](t, mcpHTTPRequest(t, h, owner, http.MethodGet, path+"/tools", nil, http.StatusOK))
	var reviewToken string
	for _, tool := range tools {
		if !tool.AutoApproved {
			t.Fatalf("%s was not listed as automatically approved", tool.Name)
		}
		if tool.Name == "inspect" {
			reviewToken = tool.ReviewToken
		}
	}
	if reviewToken == "" {
		t.Fatal("missing read-only review token")
	}
	mcpHTTPRequest(t, h, owner, http.MethodPatch, path, map[string]any{
		"tool_approval": mcpToolApproval{Name: "inspect", ReviewToken: reviewToken},
	}, http.StatusOK)
	call("inspect", "running")
	call("inspect_other", "pending")
	call("mutate", "pending")
	change(mcpconn.AskAlways)
	call("inspect", "pending")
	change(mcpconn.AllowReadWrite)
	mcpHTTPRequest(t, h, owner, http.MethodPatch, path, map[string]string{"token": "replacement-token"}, http.StatusOK)
	call("mutate", "pending")
	if mutations.Load() != 1 {
		t.Fatalf("upstream mutations = %d, want 1", mutations.Load())
	}
}

func TestMCPHTTPBearerRotationRequiresNewToolReview(t *testing.T) {
	s, store := newMCPHTTPServer(t, Config{MCP: true})
	owner := issueMCPBearer(t, store, "iPhone", auth.Owner)
	main := issueMCPBearer(t, store, "main", auth.Main)
	const initialToken = "initial-fixture-token"
	const rotatedToken = "rotated-fixture-token"
	var rotating atomic.Bool
	var mutations atomic.Int32
	fixture := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		want := initialToken
		if rotating.Load() {
			want = rotatedToken
		}
		if r.Header.Get("Authorization") != "Bearer "+want {
			t.Error("broker used an unexpected credential")
		}
		serveMCPTools(t, w, r, &mutations)
	}))
	defer fixture.Close()
	h := s.Handler()
	created := mcpHTTPDecode[mcpconn.Connection](t, mcpHTTPRequest(t, h, owner, http.MethodPost, "/mcp/connections", map[string]any{
		"name": "Trusted read-only MCP", "url": fixture.URL + "/mcp", "auth": "bearer", "token": initialToken,
		"private": true, "private_ca_pem": mcpFixturePEM(fixture),
	}, http.StatusOK))
	path := "/mcp/connections/" + created.ID
	tools := mcpHTTPDecode[[]mcpToolReview](t, mcpHTTPRequest(t, h, owner, http.MethodGet, path+"/tools", nil, http.StatusOK))
	at := slices.IndexFunc(tools, func(tool mcpToolReview) bool { return tool.Name == "inspect" })
	if at == -1 || tools[at].ReviewToken == "" {
		t.Fatalf("missing review token: %+v", tools)
	}
	review := mcpToolApproval{Name: "inspect", ReviewToken: tools[at].ReviewToken}
	mcpHTTPRequest(t, h, owner, http.MethodPatch, path, map[string]any{"tool_approval": review}, http.StatusOK)
	inspect := func() mcpCallReply {
		t.Helper()
		return mcpHTTPDecode[mcpCallReply](t, mcpHTTPRequest(t, h, main, http.MethodPost, "/mcp/tools/call", map[string]any{
			"connection": created.ID, "tool": "inspect", "arguments": map[string]string{},
		}, http.StatusOK))
	}
	if trusted := inspect(); trusted.State != "running" {
		t.Fatalf("reviewed tool did not start automatically: %+v", trusted)
	} else if result := awaitMCPResult(t, h, main, "/mcp/results/"+trusted.ID); result.State != "done" {
		t.Fatalf("reviewed tool did not finish: %+v", result)
	}
	rotating.Store(true)
	rotated := mcpHTTPDecode[mcpconn.Connection](t, mcpHTTPRequest(t, h, owner, http.MethodPatch, path, map[string]any{
		"token": rotatedToken, "tool_approval": review,
	}, http.StatusOK))
	if !rotated.Authenticated || len(rotated.AutoTools) != 0 {
		t.Fatalf("replacement credential inherited old tool trust: %+v", rotated)
	}
	if pending := inspect(); pending.State != "pending" {
		t.Fatalf("tool did not require a new review after credential replacement: %+v", pending)
	}
}

func TestMCPHTTPOAuthInvalidIssuerLeavesConfigUntouched(t *testing.T) {
	s, store := newMCPHTTPServer(t, Config{MCP: true})
	owner := issueMCPBearer(t, store, "iPhone", auth.Owner)
	h := s.Handler()
	created := mcpHTTPDecode[mcpconn.Connection](t, mcpHTTPRequest(t, h, owner, http.MethodPost, "/mcp/connections", map[string]any{
		"name": "OAuth MCP", "url": "https://connector.example/mcp", "auth": "oauth",
		"client_id": "test-client", "client_secret": "test-secret", "client_issuer": "https://issuer.example",
	}, http.StatusOK))
	prior, err := s.mcp.broker.Get(created.ID)
	if err != nil {
		t.Fatal(err)
	}
	priorOAuth, err := os.ReadFile(s.mcp.oauth.file)
	if err != nil {
		t.Fatal(err)
	}
	for _, issuer := range []string{"", "http://issuer.example"} {
		mcpHTTPRequest(t, h, owner, http.MethodPatch, "/mcp/connections/"+created.ID, map[string]any{
			"name": "Unexpected name", "enabled": false, "main": false, "client_issuer": issuer,
		}, http.StatusBadRequest)
		after, err := s.mcp.broker.Get(created.ID)
		if err != nil || after.Revision != prior.Revision || after.Name != prior.Name || after.Enabled != prior.Enabled || after.Main != prior.Main {
			t.Fatalf("rejected issuer %q changed connector configuration: %+v, %v", issuer, after, err)
		}
		afterOAuth, err := os.ReadFile(s.mcp.oauth.file)
		if err != nil || !bytes.Equal(afterOAuth, priorOAuth) {
			t.Fatalf("rejected issuer %q changed persisted OAuth configuration: %v", issuer, err)
		}
	}
}

func TestMCPHTTPOAuthPairedDeviceBinding(t *testing.T) {
	s, store := newMCPHTTPServer(t, Config{MCP: true, MCPOAuthRedirect: "https://switchboard.example/mcp/oauth/callback"})
	owner := issueMCPBearer(t, store, "first iPhone", auth.Owner)
	other := issueMCPBearer(t, store, "second iPhone", auth.Owner)
	main := issueMCPBearer(t, store, "main", auth.Main)

	const clientID = "fixture-client"
	const accessToken = "fixture-oauth-access-token"
	const rotatedAccessToken = "fixture-oauth-rotated-token"
	const reauthorizedToken = "fixture-oauth-new-account-token"
	const refreshToken = "fixture-oauth-refresh-token"
	var endpoint, challenge string
	var exchanges, refreshes, mutations atomic.Int32
	fixture := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/mcp":
			if r.Method == http.MethodGet {
				w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer resource_metadata=%q, scope="fixture:read"`, endpoint+"/prm"))
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			want := rotatedAccessToken
			if exchanges.Load() == 2 {
				want = reauthorizedToken
			}
			if got := r.Header.Get("Authorization"); got != "Bearer "+want {
				t.Errorf("wrong upstream token: %q", got)
			}
			serveMCPTools(t, w, r, &mutations)
		case "/prm":
			fmt.Fprintf(w, `{"resource":%q,"authorization_servers":[%q]}`, endpoint+"/mcp", endpoint)
		case "/.well-known/oauth-authorization-server":
			fmt.Fprintf(w, `{"issuer":%q,"authorization_endpoint":%q,"token_endpoint":%q,"registration_endpoint":%q,"code_challenge_methods_supported":["S256"],"authorization_response_iss_parameter_supported":true}`,
				endpoint, endpoint+"/authorize", endpoint+"/token", endpoint+"/register")
		case "/register":
			w.WriteHeader(http.StatusCreated)
			fmt.Fprintf(w, `{"client_id":%q}`, clientID)
		case "/token":
			if err := r.ParseForm(); err != nil {
				t.Error(err)
			}
			if r.Form.Get("resource") != endpoint+"/mcp" || r.Form.Get("client_id") != clientID {
				t.Errorf("unexpected grant details: %v", r.Form)
			}
			switch r.Form.Get("grant_type") {
			case "authorization_code":
				count := exchanges.Add(1)
				digest := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
				if got := base64.RawURLEncoding.EncodeToString(digest[:]); got != challenge || r.Form.Get("code") != "fixture-code" {
					t.Errorf("bad authorization code or verifier: %v", r.Form)
				}
				if count == 1 {
					fmt.Fprintf(w, `{"access_token":%q,"refresh_token":%q,"token_type":"Bearer","expires_in":1}`, accessToken, refreshToken)
				} else {
					fmt.Fprintf(w, `{"access_token":%q,"token_type":"Bearer","expires_in":3600}`, reauthorizedToken)
				}
			case "refresh_token":
				refreshes.Add(1)
				if r.Form.Get("refresh_token") != refreshToken {
					t.Errorf("bad refresh credential: %v", r.Form)
				}
				fmt.Fprintf(w, `{"access_token":%q,"refresh_token":"rotated-refresh-token","token_type":"Bearer","expires_in":3600}`, rotatedAccessToken)
			default:
				t.Errorf("unexpected grant type: %v", r.Form)
				http.Error(w, "bad grant", http.StatusBadRequest)
			}
		default:
			t.Errorf("unexpected fixture request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer fixture.Close()
	endpoint = fixture.URL

	h := s.Handler()
	create := func(name string) mcpconn.Connection {
		t.Helper()
		return mcpHTTPDecode[mcpconn.Connection](t, mcpHTTPRequest(t, h, owner, http.MethodPost, "/mcp/connections", map[string]any{
			"name": name, "url": endpoint + "/mcp", "auth": "oauth", "private": true,
			"private_ca_pem": mcpFixturePEM(fixture),
		}, http.StatusOK))
	}
	conn, second := create("MCP OAuth"), create("Second MCP OAuth")
	path := "/mcp/connections/" + conn.ID + "/oauth"
	mcpHTTPRequest(t, h, main, http.MethodPost, path+"/begin", nil, http.StatusForbidden)
	mcpHTTPRequest(t, h, "", http.MethodPost, path+"/begin", nil, http.StatusUnauthorized)
	start := func() url.Values {
		t.Helper()
		begin := mcpHTTPRequest(t, h, owner, http.MethodPost, path+"/begin", nil, http.StatusOK)
		if begin.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("authorization launch may be cached")
		}
		location, err := url.Parse(mcpHTTPDecode[map[string]string](t, begin)["authorization_url"])
		if err != nil || location.Host == "" {
			t.Fatalf("missing authorization URL: %v", err)
		}
		query := location.Query()
		challenge = query.Get("code_challenge")
		if challenge == "" || query.Get("state") == "" || query.Get("code_challenge_method") != "S256" ||
			query.Get("scope") != "fixture:read" || query.Get("resource") != endpoint+"/mcp" {
			t.Fatalf("incorrect authorization query: %v", query)
		}
		return query
	}
	invalid := start()
	mcpHTTPRequest(t, h, owner, http.MethodPost, path+"/finish", map[string]string{
		"state": invalid.Get("state"), "code": "fixture-code", "iss": endpoint + "/wrong-issuer",
	}, http.StatusBadRequest)
	mcpHTTPRequest(t, h, owner, http.MethodPost, path+"/finish", map[string]string{
		"state": invalid.Get("state"), "code": "fixture-code", "iss": endpoint,
	}, http.StatusBadRequest)

	query := start()
	callback := map[string]string{"state": query.Get("state"), "code": "fixture-code", "iss": endpoint}
	mcpHTTPRequest(t, h, main, http.MethodPost, path+"/finish", callback, http.StatusForbidden)
	mcpHTTPRequest(t, h, other, http.MethodPost, path+"/finish", callback, http.StatusBadRequest)
	mcpHTTPRequest(t, h, owner, http.MethodPost, "/mcp/connections/"+second.ID+"/oauth/finish", callback, http.StatusBadRequest)
	if exchanges.Load() != 0 {
		t.Fatalf("wrong device, connector, or issuer triggered %d exchanges", exchanges.Load())
	}
	relayQuery := url.Values{"state": {callback["state"]}, "code": {callback["code"]}, "iss": {callback["iss"]}, "redirect": {"https://other.example"}}
	redirect := mcpHTTPRequest(t, h, "", http.MethodGet, "/mcp/oauth/callback?"+relayQuery.Encode(), nil, http.StatusSeeOther)
	destination, err := url.Parse(redirect.Header().Get("Location"))
	if err != nil || destination.Scheme != "switchboard" || destination.Query().Get("state") != callback["state"] ||
		destination.Query().Get("iss") != endpoint || destination.Query().Has("redirect") || exchanges.Load() != 0 {
		t.Fatalf("unsafe or invalid public relay: %+v, %v", destination, err)
	}
	finished := mcpHTTPRequest(t, h, owner, http.MethodPost, path+"/finish", callback, http.StatusOK)
	if conn := mcpHTTPDecode[mcpconn.Connection](t, finished); !conn.Authenticated || exchanges.Load() != 1 {
		t.Fatalf("OAuth sign-in failed: %+v, exchanges %d", conn, exchanges.Load())
	}
	if strings.Contains(finished.Body.String(), accessToken) || strings.Contains(finished.Body.String(), refreshToken) ||
		strings.Contains(finished.Body.String(), clientID) {
		t.Fatal("OAuth callback response disclosed credential material")
	}
	mcpHTTPRequest(t, h, owner, http.MethodPost, path+"/finish", callback, http.StatusBadRequest)
	mcpHTTPRequest(t, h, main, http.MethodGet, "/mcp/tools/"+conn.ID, nil, http.StatusOK)
	if refreshes.Load() != 1 || exchanges.Load() != 1 {
		t.Fatalf("unexpected credential use: refreshes %d, exchanges %d", refreshes.Load(), exchanges.Load())
	}
	oldApproval := mcpHTTPDecode[mcpCallReply](t, mcpHTTPRequest(t, h, main, http.MethodPost, "/mcp/tools/call", map[string]any{
		"connection": conn.ID, "tool": "mutate", "arguments": map[string]string{"value": "first account"},
	}, http.StatusOK))
	if oldApproval.State != "pending" {
		t.Fatalf("mutation did not wait for approval: %+v", oldApproval)
	}
	query = start()
	callback["state"] = query.Get("state")
	mcpHTTPRequest(t, h, owner, http.MethodPost, path+"/finish", callback, http.StatusOK)
	mcpHTTPRequest(t, h, owner, http.MethodPost, "/requests/"+oldApproval.ID+"/approve", nil, http.StatusBadRequest)
	if result := awaitMCPResult(t, h, owner, "/mcp/results/"+oldApproval.ID); result.State != "expired" || mutations.Load() != 0 {
		t.Fatalf("old approval remained usable after reauthorization: %+v, upstream mutations %d", result, mutations.Load())
	}
	mcpHTTPRequest(t, h, main, http.MethodGet, "/mcp/tools/"+conn.ID, nil, http.StatusOK)
}

func newMCPHTTPServer(t *testing.T, cfg Config) (*Server, *auth.Store) {
	t.Helper()
	dir := t.TempDir()
	store, err := auth.Open(filepath.Join(dir, "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	def, err := agent.Parse([]byte(testAgent))
	if err != nil {
		t.Fatal(err)
	}
	cfg.StateDir, cfg.URL, cfg.Exe = dir, "http://switchboard", "/opt/sb/switchboard"
	cfg.Auth, cfg.Agents, cfg.Host, cfg.AllowHost = store, map[string]*agent.Def{"fake": def}, newFakeHost(), true
	cfg.Sandbox = &fakeSandbox{}
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.StopVocab)
	return s, store
}

func issueMCPBearer(t *testing.T, store *auth.Store, name string, role auth.Role) string {
	t.Helper()
	token, _, err := store.Issue(name, role)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func mcpChannelAgent(t *testing.T, s *Server, store *auth.Store, slug string) (string, string) {
	t.Helper()
	channel, err := s.CreateChannel(slug, t.TempDir(), "", "fake", luiz)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SendChannel(channel.ID, "fixture work", "", "", luiz); err != nil {
		t.Fatal(err)
	}
	tick(s)
	session := channelSession(t, s, slug)
	return channel.ID, store.AgentToken(session.ID)
}

func mcpFixturePEM(server *httptest.Server) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}))
}

func serveMCPTools(t *testing.T, w http.ResponseWriter, r *http.Request, mutations *atomic.Int32) {
	t.Helper()
	serveMCPToolsWithDescription(t, w, r, mutations, "Read a fixture value")
}

func serveMCPToolsWithDescription(t *testing.T, w http.ResponseWriter, r *http.Request, mutations *atomic.Int32, readDescription string) {
	t.Helper()
	var request struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Method  string          `json:"method"`
		Params  struct {
			Name      string            `json:"name"`
			Arguments map[string]string `json:"arguments"`
		} `json:"params"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		t.Errorf("invalid MCP request: %v", err)
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	result := json.RawMessage("{}")
	switch request.Method {
	case "server/discover":
	case "tools/list":
		result = json.RawMessage(fmt.Sprintf(`{"tools":[{"name":"mutate","description":"Set a fixture value","inputSchema":{"type":"object"},"annotations":{"readOnlyHint":false}},{"name":"inspect","description":%q,"inputSchema":{"type":"object"},"annotations":{"readOnlyHint":true}},{"name":"inspect_other","description":"Read another fixture value","inputSchema":{"type":"object"},"annotations":{"readOnlyHint":true}}]}`, readDescription))
	case "tools/call":
		switch request.Params.Name {
		case "mutate":
			mutations.Add(1)
			result = json.RawMessage(fmt.Sprintf(`{"content":[{"type":"text","text":%q}]}`, "saved "+request.Params.Arguments["value"]))
		case "inspect", "inspect_other":
			result = json.RawMessage(`{"content":[{"type":"text","text":"inspected"}]}`)
		default:
			t.Errorf("unexpected mutation parameters: %+v", request.Params)
		}
	default:
		t.Errorf("unexpected MCP method: %s", request.Method)
		http.Error(w, "unexpected method", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":%s}`, request.ID, result)
}

func mcpHTTPRequest(t *testing.T, handler http.Handler, bearer, method, path string, body any, status int) *httptest.ResponseRecorder {
	t.Helper()
	var encoded []byte
	if body != nil {
		var err error
		encoded, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, strings.NewReader(string(encoded)))
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != status {
		t.Fatalf("%s %s returned %d, want %d: %s", method, path, rec.Code, status, rec.Body.String())
	}
	return rec
}

func mcpHTTPDecode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(rec.Body.Bytes(), &value); err != nil {
		t.Fatalf("decode response %s: %v", rec.Body.String(), err)
	}
	return value
}

func awaitMCPResult(t *testing.T, h http.Handler, bearer, path string) mcpCallReply {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		result := mcpHTTPDecode[mcpCallReply](t, mcpHTTPRequest(t, h, bearer, http.MethodGet, path, nil, http.StatusOK))
		if result.State != "running" && result.State != "pending" {
			return result
		}
	}
	t.Fatal("MCP result did not reach a terminal state")
	return mcpCallReply{}
}

func TestMCPHTTPPhoneLoopbackRedirect(t *testing.T) {
	s, store := newMCPHTTPServer(t, Config{MCP: true})
	owner := issueMCPBearer(t, store, "iPhone", auth.Owner)
	var endpoint string
	var registrations atomic.Int32
	fixture := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/mcp":
			w.Header().Set("WWW-Authenticate", fmt.Sprintf("Bearer resource_metadata=%q", endpoint+"/prm"))
			w.WriteHeader(http.StatusUnauthorized)
		case "/prm":
			fmt.Fprintf(w, `{"resource":%q,"authorization_servers":[%q]}`, endpoint+"/mcp", endpoint)
		case "/.well-known/oauth-authorization-server":
			fmt.Fprintf(w, `{"issuer":%q,"authorization_endpoint":%q,"token_endpoint":%q,"registration_endpoint":%q,"code_challenge_methods_supported":["S256"]}`,
				endpoint, endpoint+"/authorize", endpoint+"/token", endpoint+"/register")
		case "/register":
			var in struct {
				RedirectURIs []string `json:"redirect_uris"`
			}
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil || len(in.RedirectURIs) != 1 || in.RedirectURIs[0] != mcpPhoneLoopback {
				w.WriteHeader(http.StatusBadRequest)
				fmt.Fprint(w, `{"error":"invalid_redirect_uri"}`)
				return
			}
			registrations.Add(1)
			fmt.Fprint(w, `{"client_id":"phone-fixture"}`)
		case "/token":
			if err := r.ParseForm(); err != nil || r.Form.Get("redirect_uri") != mcpPhoneLoopback || r.Form.Get("code") != "phone-code" {
				t.Error("phone redirect did not survive the code exchange")
				http.Error(w, "bad request", http.StatusBadRequest)
				return
			}
			fmt.Fprint(w, `{"access_token":"phone-fixture-access","token_type":"Bearer"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer fixture.Close()
	endpoint = fixture.URL
	h := s.Handler()
	conn := mcpHTTPDecode[mcpconn.Connection](t, mcpHTTPRequest(t, h, owner, http.MethodPost, "/mcp/connections", map[string]any{
		"name": "phone loopback", "url": fixture.URL + "/mcp", "auth": "oauth", "private": true, "private_ca_pem": mcpFixturePEM(fixture),
	}, http.StatusOK))
	path := "/mcp/connections/" + conn.ID + "/oauth"
	mcpHTTPRequest(t, h, owner, http.MethodPost, path+"/begin", nil, http.StatusBadRequest)
	start := mcpHTTPDecode[struct {
		URL      string `json:"authorization_url"`
		Loopback bool   `json:"phone_loopback"`
	}](t, mcpHTTPRequest(t, h, owner, http.MethodPost, path+"/begin", map[string]bool{"phone_loopback": true}, http.StatusOK))
	link, err := url.Parse(start.URL)
	if err != nil || !start.Loopback || link.Query().Get("redirect_uri") != mcpPhoneLoopback {
		t.Fatalf("phone authorization URL: %v, %v", start, err)
	}
	finish := mcpHTTPDecode[mcpconn.Connection](t, mcpHTTPRequest(t, h, owner, http.MethodPost, path+"/finish", map[string]string{
		"state": link.Query().Get("state"), "code": "phone-code",
	}, http.StatusOK))
	if !finish.Authenticated || registrations.Load() != 1 {
		t.Fatal("phone loopback did not authorize")
	}
}
