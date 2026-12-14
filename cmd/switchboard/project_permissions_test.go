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

func TestProjectReviewCLIOnlyPostsExplicitDecision(t *testing.T) {
	posted := make(chan server.ProjectReviewDecision, 10)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in server.ProjectReviewDecision
		if r.Method != http.MethodPost || r.URL.Path != "/project-permissions/reviews/review-one/approve" ||
			json.NewDecoder(r.Body).Decode(&in) != nil {
			t.Error("invalid review decision request")
		}
		posted <- in
		_ = json.NewEncoder(w).Encode(server.ActionRequest{Members: []server.ProjectReviewAction{{ID: "r-first"}, {ID: "r-second"}}})
	}))
	defer srv.Close()
	old := apiClient
	defer func() { apiClient = old }()
	apiClient = &client.Client{Base: srv.URL, HTTP: srv.Client()}
	for _, args := range [][]string{
		{"approve-group", "review-one", "r-first", "--remember"},
		{"approve-group", "review-one", "r-first", "--unknown"},
		{"approve-group", "review-one", "r-first", "--remember", "r-other"},
		{"deny-group", "review-one", "r-first", "--remember", "r-first"},
	} {
		if err := cmdRequests(args); err == nil || len(posted) != 0 {
			t.Fatalf("malformed decision %v sent a request or succeeded: %v", args, err)
		}
	}
	if err := cmdRequests([]string{"approve-group", "review-one", "r-first", "r-second", "--remember", "r-second"}); err != nil {
		t.Fatal(err)
	}
	if len(posted) != 1 {
		t.Fatalf("got %d review POSTs", len(posted))
	}
	got := <-posted
	if strings.Join(got.Members, " ") != "r-first r-second" || got.Remember != "r-second" {
		t.Fatalf("CLI changed the reviewed snapshot: %+v", got)
	}
}
