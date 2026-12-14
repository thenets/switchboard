package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"switchboard/internal/client"
	"switchboard/internal/server"
)

func TestProjectActionRetryDistinguishesRejectionFromAnUncertainOutcome(t *testing.T) {
	for _, tc := range []struct {
		status int
		want   string
	}{
		{http.StatusBadRequest, "project rewrite rejected: fixture response"},
		{http.StatusServiceUnavailable, "project rewrite outcome uncertain; check project-action show blocked-task before retrying"},
	} {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var a server.ProjectAction
				if r.Method != http.MethodPost || r.URL.Path != "/project-actions/blocked-task/rewrite" ||
					r.Header.Get("Switchboard-Main-Turn") != "owner-turn" || r.Header.Get("Switchboard-Main-Operation") != "owner-operation" ||
					json.NewDecoder(r.Body).Decode(&a) != nil || a != (server.ProjectAction{Tool: "edit", Target: "notes.md", Before: "one", Content: "two"}) {
					t.Error("invalid typed CLI retry request")
				}
				w.WriteHeader(tc.status)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "fixture response"})
			}))
			t.Cleanup(srv.Close)
			t.Setenv("SWITCHBOARD_MAIN_TURN", "owner-turn")
			t.Setenv("SWITCHBOARD_MAIN_OPERATION", "owner-operation")
			old := apiClient
			t.Cleanup(func() { apiClient = old })
			apiClient = &client.Client{Base: srv.URL, HTTP: srv.Client()}
			if err := cmdProjectAction([]string{"retry", "blocked-task", "edit", "notes.md", "two", "one"}); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("CLI outcome: %v", err)
			}
		})
	}
}
