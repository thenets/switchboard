package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"switchboard/internal/auth"
	"switchboard/internal/mcpconn"
)

// Exercise the policy through the same restart and caller path as a phone
// conversation. The provider is a disposable local fixture.
func TestChannelAssistantSavedMCPPolicyAfterRestart(t *testing.T) {
	s, store := newMCPHTTPServer(t, Config{MCP: true})
	owner := issueMCPBearer(t, store, "phone", auth.Owner)
	ch, err := s.CreateChannel("sample", t.TempDir(), "", "fake", luiz)
	if err != nil {
		t.Fatal(err)
	}
	var writes atomic.Int32
	provider := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { serveMCPTools(t, w, r, &writes) }))
	defer provider.Close()
	h := s.Handler()
	conn := mcpHTTPDecode[mcpConnectionView](t, mcpHTTPRequest(t, h, owner, "POST", "/mcp/connections", map[string]any{
		"name": "Fixture", "url": provider.URL + "/mcp", "auth": "bearer", "token": "fixture", "private": true, "private_ca_pem": mcpFixturePEM(provider), "channels": []string{ch.ID}, "main": false,
	}, 200))
	path := "/mcp/connections/" + conn.ID
	mcpHTTPRequest(t, h, owner, "PATCH", path, map[string]any{"approval_mode": mcpconn.AllowReadWrite, "approval_revision": conn.ApprovalRevision}, 200)
	fresh, err := New(s.cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.StopVocab()
	caller := newMCPAssistantTurn(fresh, ch.ID, "")
	for _, name := range []string{"inspect", "mutate"} {
		call, err := fresh.mcpInvoke(t.Context(), caller, conn.ID, name, json.RawMessage(`{"value":"test"}`))
		if err != nil || call.State != "running" {
			t.Fatalf("%s: %v %v", name, call, err)
		}
		if out := awaitMCPResult(t, fresh.Handler(), owner, "/mcp/results/"+call.ID); out.State != "done" {
			t.Fatal(out)
		}
	}
	if writes.Load() != 1 {
		t.Fatalf("writes: %d", writes.Load())
	}
	mcpHTTPRequest(t, fresh.Handler(), owner, "PATCH", path, map[string]any{"approval_mode": mcpconn.AskAlways}, 200)
	call, err := fresh.mcpInvoke(t.Context(), caller, conn.ID, "inspect", nil)
	if err != nil || call.State != "pending" {
		t.Fatalf("revoked: %v %v", call, err)
	}
}
