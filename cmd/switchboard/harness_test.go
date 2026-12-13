package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"switchboard/internal/client"
	"testing"
)

// start takes the harness as the positional or --harness, or neither
// (the server then uses the machine's default).
func TestStartBody(t *testing.T) {
	for _, c := range []struct {
		pos     []string
		flag    string
		want    string
		wantErr bool
	}{
		{nil, "", "", false},
		{[]string{"claude"}, "", "claude", false},
		{nil, "Claude Code", "Claude Code", false},
		{[]string{"claude"}, "claude", "claude", false},
		{[]string{"claude"}, "opencode", "", true},
		{[]string{"a", "b"}, "", "", true},
	} {
		b, err := startBody(c.pos, c.flag, "/w", "", "lab")
		if (err != nil) != c.wantErr {
			t.Errorf("%v %q: err %v", c.pos, c.flag, err)
			continue
		}
		if err == nil && (b["agent"] != c.want || b["machine"] != "lab" || b["dir"] != "/w") {
			t.Errorf("%v %q: body %v", c.pos, c.flag, b)
		}
	}
}

func TestMachinesIsolation(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in map[string]string
		if r.Method != "POST" || r.URL.Path != "/machines/this/isolation" || json.NewDecoder(r.Body).Decode(&in) != nil || in["isolation"] != "host" {
			t.Error("incorrect isolation request")
		}
		json.NewEncoder(w).Encode(in)
	}))
	defer srv.Close()
	old := apiClient
	defer func() { apiClient = old }()
	apiClient = &client.Client{Base: srv.URL, HTTP: srv.Client()}
	if err := cmdMachines([]string{"isolation", "this", "host"}); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"isolation", "lab", "host"}, {"isolation", "this", "bad"}, {"isolation", "this"}} {
		if cmdMachines(args) == nil {
			t.Errorf("accepted %v", args)
		}
	}
}
