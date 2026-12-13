package main

import "testing"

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
