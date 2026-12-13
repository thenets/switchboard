package agent

import (
	"os"
	"os/exec"
	"sort"
	"strings"
	"testing"
)

func TestClaudeScreens(t *testing.T) {
	defs, err := LoadAll("")
	if err != nil {
		t.Fatal(err)
	}
	claude := defs["claude"]
	if claude == nil {
		t.Fatal("no built-in claude key file")
	}
	cases := []struct {
		file   string
		state  State
		prompt string
	}{
		{"claude-trust.txt", Waiting, "trust"},
		{"claude-ready.txt", Idle, ""},
		{"claude-permission.txt", Waiting, "permission"},
		{"claude-busy.txt", Busy, ""},
	}
	for _, c := range cases {
		data, err := os.ReadFile("testdata/" + c.file)
		if err != nil {
			t.Fatal(err)
		}
		r := claude.Classify(string(data))
		got := ""
		if r.Prompt != nil {
			got = r.Prompt.Name
		}
		if r.State != c.state || got != c.prompt {
			t.Errorf("%s: got %s/%q, want %s/%q", c.file, r.State, got, c.state, c.prompt)
		}
	}
	if r := claude.Classify(""); r.State != Starting {
		t.Errorf("blank screen: got %s, want starting", r.State)
	}
}

func TestOpencodeScreens(t *testing.T) {
	defs, err := LoadAll("")
	if err != nil {
		t.Fatal(err)
	}
	oc := defs["opencode"]
	if oc == nil || oc.Container == nil || oc.Container.Image == "" {
		t.Fatal("built-in opencode key file must run in a container")
	}
	for file, want := range map[string]State{"opencode-ready.txt": Idle, "opencode-busy.txt": Busy} {
		data, err := os.ReadFile("testdata/" + file)
		if err != nil {
			t.Fatal(err)
		}
		if r := oc.Classify(string(data)); r.State != want {
			t.Errorf("%s: got %s, want %s", file, r.State, want)
		}
	}
}

func TestParseRejectsBadFiles(t *testing.T) {
	if _, err := Parse([]byte(`name = "x"`)); err == nil {
		t.Error("missing command accepted")
	}
	if _, err := Parse([]byte("name = \"x\"\ncommand = [\"x\"]\n[[prompts]]\nname = \"p\"\n")); err == nil {
		t.Error("prompt without match accepted")
	}
}

// A phone can narrow a terminal (to min_cols): the busy line may then wrap.
func TestBusyLineWrappedInANarrowTerminal(t *testing.T) {
	defs, err := LoadAll("")
	if err != nil {
		t.Fatal(err)
	}
	claude := "✻ Pondering… (12s · ↓ 1.2k tokens · esc to\n  interrupt)\n\n❯ \n"
	if got := defs["claude"].Classify(claude).State; got != Busy {
		t.Fatalf("claude wrapped busy line read as %s", got)
	}
	opencode := "  ┃  Build · Big Pickle\n  ⬝⬝⬝■■  esc\n  interrupt   ctrl+p commands\n"
	if got := defs["opencode"].Classify(opencode).State; got != Busy {
		t.Fatalf("opencode wrapped busy line read as %s", got)
	}
	for name, d := range defs {
		if d.Screen.MinCols < 60 {
			t.Errorf("%s: min_cols %d is too narrow", name, d.Screen.MinCols)
		}
	}
	if defs["opencode"].Screen.MinCols != 70 || defs["claude"].Screen.MinCols != 80 {
		t.Errorf("min_cols: opencode %d, claude %d", defs["opencode"].Screen.MinCols, defs["claude"].Screen.MinCols)
	}
}

// The release workflow pushes the images the Makefile names (make
// agent-images-push) and the server pulls the ones the key files name
// (TN-493): they must be the same tags.
func TestMakefileImagesMatchKeyFiles(t *testing.T) {
	if _, err := exec.LookPath("make"); err != nil {
		t.Skip("no make")
	}
	out, err := exec.Command("make", "-s", "-C", "../..", "print-images").Output()
	if err != nil {
		t.Fatal(err)
	}
	made := strings.Fields(string(out))
	sort.Strings(made)
	defs, err := LoadAll(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var named []string
	for _, d := range defs {
		if d.Container != nil {
			named = append(named, d.Container.Image)
		}
	}
	sort.Strings(named)
	if strings.Join(made, " ") != strings.Join(named, " ") {
		t.Fatalf("Makefile images %v, key files %v", made, named)
	}
}
