package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// `switchboard speak "<written>" [--spoken "<as said aloud>"]` (TN-492):
// --spoken may come before or after the text.
func TestSpeakArgs(t *testing.T) {
	cases := []struct {
		args         []string
		text, spoken string
	}{
		{[]string{"Done, two files."}, "Done, two files.", ""},
		{[]string{"On", "sb/vita,", "26dce8a."}, "On sb/vita, 26dce8a.", ""},
		{[]string{"On sb/vita.", "--spoken", "On sb slash vita."}, "On sb/vita.", "On sb slash vita."},
		{[]string{"--spoken", "On sb slash vita.", "On sb/vita."}, "On sb/vita.", "On sb slash vita."},
		{[]string{"--spoken=On sb slash vita.", "On sb/vita."}, "On sb/vita.", "On sb slash vita."},
		{[]string{"--", "--spoken is a flag"}, "--spoken is a flag", ""},
	}
	for _, c := range cases {
		text, spoken, err := speakArgs(c.args)
		if err != nil || text != c.text || spoken != c.spoken {
			t.Errorf("%q: %q %q %v", c.args, text, spoken, err)
		}
	}
	for _, bad := range [][]string{nil, {"--spoken", "only spoken"}, {"text", "--spoken"}} {
		if _, _, err := speakArgs(bad); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}

// The agent images' own `switchboard speak` (a shell script that writes
// the outbox) takes --spoken too, and writes it next to the text.
func TestContainerSpeakScript(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not here")
	}
	for _, image := range []string{"opencode", "claude", "codex"} {
		box := filepath.Join(t.TempDir(), "outbox.jsonl")
		script := filepath.Join("..", "..", "containers", image, "switchboard")
		run := func(args ...string) {
			cmd := exec.Command("sh", append([]string{script, "speak"}, args...)...)
			cmd.Env = append(os.Environ(), "SWITCHBOARD_OUTBOX="+box)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%s %q: %v %s", image, args, err, out)
			}
		}
		run("On sb/vita, the latest commit is 26dce8a.", "--spoken", "On sb slash vita, the latest commit is two six d c e eight a.")
		run("Done.")
		data, _ := os.ReadFile(box)
		lines := strings.Split(strings.TrimSpace(string(data)), "\n")
		if len(lines) != 2 {
			t.Fatalf("%s: %q", image, data)
		}
		var first, second struct{ Text, Spoken string }
		json.Unmarshal([]byte(lines[0]), &first)
		json.Unmarshal([]byte(lines[1]), &second)
		if first.Text != "On sb/vita, the latest commit is 26dce8a." ||
			first.Spoken != "On sb slash vita, the latest commit is two six d c e eight a." ||
			second.Text != "Done." || second.Spoken != "" || strings.Contains(lines[1], "spoken") {
			t.Fatalf("%s: %q", image, data)
		}
	}
}
