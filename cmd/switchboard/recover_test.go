package main

import (
	"net/http"
	"testing"

	"switchboard/internal/client"
)

type recoveryTransport struct{ requests []*http.Request }

func (t *recoveryTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	t.requests = append(t.requests, r)
	return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
}

func TestRecoverCommand(t *testing.T) {
	transport := &recoveryTransport{}
	old := apiClient
	defer func() { apiClient = old }()
	apiClient = &client.Client{Base: "https://example.com", HTTP: &http.Client{Transport: transport}}
	if err := cmdRecover([]string{"#work"}); err != nil {
		t.Fatal(err)
	}
	if cmdRecover(nil) == nil || cmdRecover([]string{"one", "two"}) == nil {
		t.Fatal("expected exactly one session")
	}
	if len(transport.requests) != 1 {
		t.Fatalf("got %d requests", len(transport.requests))
	}
	r := transport.requests[0]
	if r.Method != "POST" || r.URL.Path != "/sessions/#work/recover" {
		t.Errorf("%s %s", r.Method, r.URL.Path)
	}
}
