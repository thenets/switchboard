package vocab

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func scored(prefix string, n int, top float64) []Scored {
	var out []Scored
	for i := 0; i < n; i++ {
		out = append(out, Scored{Text: fmt.Sprintf("%s%03d", prefix, i), Score: top - float64(i)*0.01})
	}
	return out
}

func count(list []string, prefix string) int {
	n := 0
	for _, w := range list {
		if strings.HasPrefix(w, prefix) {
			n++
		}
	}
	return n
}

// Ranking: highest score first on each side, the best of each kept.
func TestRankOrder(t *testing.T) {
	speech := []Scored{{"Tailscale", 3}, {"Forgejo", 9}, {"opencode", 5}}
	code := []Scored{{"CallAudio", 2}, {"MicEar", 7}}
	got := Rank(speech, code, 100, CodeShare)
	want := []string{"Forgejo", "opencode", "Tailscale", "MicEar", "CallAudio"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	// Only the top ones make a short list.
	got = Rank(scored("s", 10, 10), scored("c", 10, 10), 4, 0.25)
	if !reflect.DeepEqual(got, []string{"s000", "s001", "s002", "c000"}) {
		t.Fatalf("short list: %v", got)
	}
}

// The 25/75 split: with plenty of both, 25 code words and 75 speech words.
func TestRankSplit(t *testing.T) {
	if c, s := Split(100, CodeShare); c != 25 || s != 75 {
		t.Fatalf("split %d/%d", c, s)
	}
	got := Rank(scored("s", 300, 100), scored("c", 300, 1000), Size, CodeShare)
	if len(got) != 100 || count(got, "s") != 75 || count(got, "c") != 25 {
		t.Fatalf("%d words: %d speech, %d code", len(got), count(got, "s"), count(got, "c"))
	}
	// Code scores far higher take no speech slot: the shares are slots, not scores.
	if got[0] != "s000" || got[75] != "c000" {
		t.Fatalf("order: %v %v", got[0], got[75])
	}
}

// Spillover: a new project with little speech gets its empty speech slots
// filled with code words; a project with little code gives its code slots
// to speech.
func TestRankSpillover(t *testing.T) {
	got := Rank(scored("s", 10, 10), scored("c", 300, 10), Size, CodeShare)
	if len(got) != 100 || count(got, "s") != 10 || count(got, "c") != 90 {
		t.Fatalf("speech short: %d words, %d speech, %d code", len(got), count(got, "s"), count(got, "c"))
	}
	got = Rank(nil, scored("c", 300, 10), Size, CodeShare)
	if len(got) != 100 || count(got, "c") != 100 {
		t.Fatalf("no speech: %d words", len(got))
	}
	got = Rank(scored("s", 300, 10), scored("c", 5, 10), Size, CodeShare)
	if len(got) != 100 || count(got, "c") != 5 || count(got, "s") != 95 {
		t.Fatalf("code short: %d speech, %d code", count(got, "s"), count(got, "c"))
	}
	got = Rank(scored("s", 3, 1), scored("c", 4, 1), Size, CodeShare)
	if len(got) != 7 {
		t.Fatalf("both short: %v", got)
	}
}

// A word on both sides counts once, as speech, and doesn't take a code slot.
func TestRankDedup(t *testing.T) {
	got := Rank([]Scored{{"Tailscale", 1}, {"tailscale", 1}}, []Scored{{"tailscale", 5}, {"CallAudio", 1}}, 10, 0.5)
	if !reflect.DeepEqual(got, []string{"Tailscale", "CallAudio"}) {
		t.Fatalf("got %v", got)
	}
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func newClockStore(t *testing.T) (*Store, *clock) {
	t.Helper()
	st, err := Open("")
	if err != nil {
		t.Fatal(err)
	}
	c := &clock{t: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)}
	st.Now = c.now
	return st, c
}

func scoreOf(st *Store, key, word string) float64 {
	for _, w := range st.Speech(key) {
		if strings.EqualFold(w.Text, word) {
			return w.Score
		}
	}
	return 0
}

// Decay on a fake clock: a week halves a score; a word used heavily
// yesterday outranks one used more a month ago; a month unused fades out.
func TestDecay(t *testing.T) {
	st, c := newClockStore(t)
	st.Heard("p", "deploy to Forgejo")
	if s := scoreOf(st, "p", "Forgejo"); s != 1 {
		t.Fatalf("fresh %v", s)
	}
	c.add(HalfLife)
	if s := scoreOf(st, "p", "Forgejo"); s < 0.499 || s > 0.501 {
		t.Fatalf("after a week %v", s)
	}
	c.add(HalfLife)
	if s := scoreOf(st, "p", "Forgejo"); s < 0.249 || s > 0.251 {
		t.Fatalf("after two weeks %v", s)
	}
	// Used again: the decayed score plus one.
	st.Heard("p", "Forgejo again")
	if s := scoreOf(st, "p", "Forgejo"); s < 1.249 || s > 1.251 {
		t.Fatalf("used again %v", s)
	}

	// Heavy a month ago vs. a few times yesterday.
	st2, c2 := newClockStore(t)
	for i := 0; i < 8; i++ {
		st2.Heard("p", "Headscale")
	}
	c2.add(29 * 24 * time.Hour)
	for i := 0; i < 3; i++ {
		st2.Heard("p", "Tailscale")
	}
	c2.add(24 * time.Hour)
	list := Rank(st2.Speech("p"), nil, 10, 0)
	if len(list) != 2 || !strings.EqualFold(list[0], "Tailscale") {
		t.Fatalf("yesterday's word should lead: %v", list)
	}
	// Said once and unused for a month: off the list.
	st3, c3 := newClockStore(t)
	st3.Heard("p", "Kubernetes")
	c3.add(31 * 24 * time.Hour)
	if got := Rank(st3.Speech("p"), nil, 10, 0); len(got) != 0 {
		t.Fatalf("a month-old single use still ranks: %v", got)
	}
	// Retention forgets it altogether later.
	c3.add(30 * 24 * time.Hour)
	st3.Prune()
	if len(st3.projects["p"].Words) != 0 {
		t.Fatalf("not forgotten: %v", st3.projects["p"].Words)
	}
}

// Only interesting words count: no common words, no sentence-initial
// capitals, no digits; a capital the speaker chose is kept.
func TestHeardWords(t *testing.T) {
	st, _ := newClockStore(t)
	got := st.Heard("p", "Please ask the vita worker to check Tailscale and tmux in `go test ./...` 42 times. Deploy it.")
	want := []string{"Tailscale", "tmux"}
	// No "please", "the", "ask", "deploy" (common), "vita", "worker" (the
	// dictionary), digits or code.
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	st.Heard("p", "tailscale is down")
	if l := Rank(st.Speech("p"), nil, 10, 0); l[0] != "Tailscale" {
		t.Fatalf("the capitalised form should be kept: %v", l)
	}
}

// Typed words that are not on the list get the big boost; the ones on it
// only a use.
func TestTypedBoost(t *testing.T) {
	st, _ := newClockStore(t)
	onList := func(w string) bool { return strings.EqualFold(w, "opencode") }
	boosted := st.Typed("p", "restart opencode on Headscale", onList)
	if !reflect.DeepEqual(boosted, []string{"Headscale"}) {
		t.Fatalf("boosted %v", boosted)
	}
	if s := scoreOf(st, "p", "Headscale"); s != Said+TypedBoost {
		t.Fatalf("typed word %v", s)
	}
	if s := scoreOf(st, "p", "opencode"); s != Said {
		t.Fatalf("listed word %v", s)
	}
	// A typed word outranks words said a few times.
	for i := 0; i < 3; i++ {
		st.Heard("p", "Kubernetes")
	}
	if l := Rank(st.Speech("p"), nil, 1, 0); l[0] != "Headscale" {
		t.Fatalf("typed word should lead: %v", l)
	}
}

// Pairs: saved, boosted, refused when unsafe, and which ones are swapped.
func TestFixPairs(t *testing.T) {
	st, _ := newClockStore(t)
	if err := st.Fix("p", "tail scale", "Tailscale", SourceMachine); err != nil {
		t.Fatal(err)
	}
	if s := scoreOf(st, "p", "Tailscale"); s != FixBoost {
		t.Fatalf("fixed word boost %v", s)
	}
	for _, bad := range [][2]string{{"code", "Claude"}, {"", "x"}, {"same", "same"}, {"one two three four five", "x"},
		{"42", "forty"}} {
		if err := st.Fix("p", bad[0], bad[1], SourceMachine); err == nil {
			t.Errorf("accepted %q => %q", bad[0], bad[1])
		}
	}
	// A guessed (typed) pair is swapped only once seen twice.
	st.Fix("p", "pie", "Pi", SourceTyped)
	if len(st.Pairs("p", false)) != 1 {
		t.Fatalf("typed pair active after one: %+v", st.Pairs("p", false))
	}
	st.Fix("p", "pie", "Pi", SourceTyped)
	if len(st.Pairs("p", false)) != 2 {
		t.Fatalf("typed pair not active after two: %+v", st.Pairs("p", false))
	}
	// A less trusted source can't overwrite a machine fix; a machine fix overwrites a typed one.
	if err := st.Fix("p", "tail scale", "Tail Scale Inc", SourceTyped); err == nil {
		t.Fatal("a typed guess overwrote a machine fix")
	}
	if err := st.Fix("p", "pie", "PyPI", SourceMachine); err != nil {
		t.Fatal(err)
	}
	if !st.Forget("p", "PIE") || st.Forget("p", "pie") {
		t.Fatal("forget")
	}
}

// The swap: whole words only, any case, the meant form as saved, never in
// code, longest first, one pass.
func TestSwap(t *testing.T) {
	pairs := []Pair{
		{Heard: "tail scale", Meant: "Tailscale", Count: 1},
		{Heard: "open code", Meant: "opencode", Count: 1},
		{Heard: "pie", Meant: "Pi", Count: 1},
		{Heard: "scale", Meant: "SCALE", Count: 1},
	}
	cases := []struct{ in, want string }{
		{"restart tail scale now", "restart Tailscale now"},
		{"Tail Scale is down", "Tailscale is down"},
		{"TAIL   SCALE", "Tailscale"},
		{"ask open code, then pie.", "ask opencode, then Pi."},
		{"a pied piper and pies", "a pied piper and pies"}, // no partial words
		{"retail scale", "retail SCALE"},                   // "tail" inside "retail" isn't the pair; "scale" alone is
		{"run `tail scale` then tail scale", "run `tail scale` then Tailscale"},
		{"```\ntail scale\n``` and pie", "```\ntail scale\n``` and Pi"},
		{"unclosed `pie", "unclosed `pie"},
		{"nothing to do", "nothing to do"},
		{"pie-chart", "Pi-chart"}, // a hyphen is a word edge
	}
	for _, c := range cases {
		got, _ := Swap(c.in, pairs)
		if got != c.want {
			t.Errorf("Swap(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	// The pairs that changed it are reported; a swapped-in word isn't swapped again.
	got, applied := Swap("tail scale", []Pair{{Heard: "tail scale", Meant: "pie"}, {Heard: "pie", Meant: "Pi"}})
	if got != "pie" || len(applied) != 1 {
		t.Fatalf("chained: %q %v", got, applied)
	}
}

func TestGuessFixes(t *testing.T) {
	prev := "can you restart tail scale on the server"
	if h, m := TypedFix(prev, "Tailscale"); h != "tail scale" || m != "Tailscale" {
		t.Fatalf("typed fix: %q %q", h, m)
	}
	if h, m := TypedFix(prev, "*Tailscale"); h != "tail scale" || m != "Tailscale" {
		t.Fatalf("starred: %q %q", h, m)
	}
	if h, m := TypedFix("ask pie to check", "I meant Pi"); h != "pie" || m != "Pi" {
		t.Fatalf("I meant: %q %q", h, m)
	}
	// Not a fix: a new request, a word nothing sounds like, a word heard right.
	for _, typed := range []string{"also check the logs please", "Kubernetes", "server"} {
		if h, _ := TypedFix(prev, typed); h != "" {
			t.Errorf("TypedFix(%q) = %q", typed, h)
		}
	}
	// Spoken corrections.
	if h, m := SpokenFix(prev, "No, I said Tailscale."); h != "tail scale" || m != "Tailscale" {
		t.Fatalf("spoken: %q %q", h, m)
	}
	if h, m := SpokenFix("", "I said opencode, not open code"); h != "open code" || m != "opencode" {
		t.Fatalf("spoken with not: %q %q", h, m)
	}
	if h, _ := SpokenFix(prev, "I said we should deploy the whole thing tomorrow"); h != "" {
		t.Fatalf("a sentence taken for a fix: %q", h)
	}
	// Edits of a dictated draft.
	got := EditFixes("restart tail scale and ask pie, then deploy", "restart Tailscale and ask Pi, then deploy to prod")
	want := [][2]string{{"tail scale", "Tailscale"}, {"pie", "Pi"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("edit fixes %v", got)
	}
	if got := EditFixes("make the build green", "make the tests pass"); len(got) != 0 {
		t.Fatalf("a rewrite taken for fixes: %v", got)
	}
}

func TestSimilar(t *testing.T) {
	if s := Similar("tail scale", "Tailscale"); s != 1 {
		t.Fatalf("spacing %v", s)
	}
	if s := Similar("for jail", "Forgejo"); s < SimilarEnough {
		t.Fatalf("for jail/Forgejo %v", s)
	}
	if s := Similar("banana", "Tailscale"); s >= SimilarEnough {
		t.Fatalf("unrelated %v", s)
	}
}

func TestIdentifierForms(t *testing.T) {
	cases := map[string][]string{
		"CallAudio":        {"CallAudio"},
		"SwiftUI":          {"SwiftUI"},
		"wait_for_result":  nil,
		"anthropic-sdk-go": {"anthropic", "sdk"},
		"tmux":             {"tmux"},
		"io":               nil,
		"MAX_SANDBOX":      {"MAX", "sandbox"},
		"@scope/headscale": {"scope", "headscale"},
	}
	for in, want := range cases {
		if got := IdentifierForms(in); !reflect.DeepEqual(got, want) {
			t.Errorf("IdentifierForms(%q) = %v, want %v", in, got, want)
		}
	}
}

// Code words: the repo's name first, declarations and file names, more for
// recently changed files, dependencies; build folders and hidden ones skipped.
func TestExtractCode(t *testing.T) {
	root := filepath.Join(t.TempDir(), "switchboard")
	write := func(rel, text string) {
		p := filepath.Join(root, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module switchboard\n\nrequire (\n\tgithub.com/anthropics/anthropic-sdk-go/v2 v2.0.0\n\tgolang.org/x/term v0.1 // indirect\n)\n")
	write("ios/CallAudio.swift", "final class CallAudio {}\nstruct MicEar {}\nlet a = CallAudio()\nlet b = CallAudio()\n")
	write("internal/pacing.go", "package x\nfunc (s *Server) jobObserveLocked() {}\ntype ProgressPace struct{}\n")
	write("node_modules/leftpad/index.js", "function Leftpadder() {}")
	write(".git/HEAD", "ref")
	write("package.json", `{"dependencies": {"@anthropic-ai/claude-agent-sdk": "1", "zod": "3"}}`)

	words := ExtractCode(root, map[string]bool{"internal/pacing.go": true}, DefaultCodeLimits)
	got := map[string]float64{}
	for _, w := range words {
		got[w.Text] = w.Score
	}
	if words[0].Text != "switchboard" {
		t.Fatalf("the repo's name should lead: %v", words[:3])
	}
	for _, w := range []string{"CallAudio", "MicEar", "ProgressPace", "jobObserveLocked", "anthropic", "zod", "claude", "ios", "pacing"} {
		if got[w] == 0 {
			t.Errorf("missing %q in %v", w, words)
		}
	}
	for _, w := range []string{"Leftpadder", "leftpad", "HEAD", "golang", "term"} {
		if got[w] != 0 {
			t.Errorf("%q should be skipped", w)
		}
	}
	// Used twice more than declared: CallAudio outranks MicEar; recent ProgressPace outranks both.
	if !(got["CallAudio"] > got["MicEar"]) || !(got["ProgressPace"] > got["CallAudio"]) {
		t.Errorf("scores: CallAudio %v MicEar %v ProgressPace %v", got["CallAudio"], got["MicEar"], got["ProgressPace"])
	}
	// A folder that isn't there gives just its name.
	if w := ExtractCode(filepath.Join(t.TempDir(), "zeta-project"), nil, DefaultCodeLimits); len(w) != 1 || w[0].Text != "zeta" {
		// "project" is common, so only "zeta" remains of "zeta-project".
		t.Fatalf("missing folder: %v", w)
	}
}

// fakeTimers fires AfterFunc callbacks by hand.
type fakeTimers struct {
	mu     sync.Mutex
	timers []*fakeTimer
}
type fakeTimer struct {
	f       func()
	d       time.Duration
	stopped bool
	fired   bool
}

func (ft *fakeTimers) after(d time.Duration, f func()) Timer {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	t := &fakeTimer{f: f, d: d}
	ft.timers = append(ft.timers, t)
	return &stopper{ft, t}
}

type stopper struct {
	ft *fakeTimers
	t  *fakeTimer
}

func (s *stopper) Stop() bool {
	s.ft.mu.Lock()
	defer s.ft.mu.Unlock()
	if s.t.stopped || s.t.fired {
		return false
	}
	s.t.stopped = true
	return true
}

// fire runs every live timer.
func (ft *fakeTimers) fire() int {
	ft.mu.Lock()
	var due []*fakeTimer
	for _, t := range ft.timers {
		if !t.stopped && !t.fired {
			t.fired = true
			due = append(due, t)
		}
	}
	ft.mu.Unlock()
	for _, t := range due {
		t.f()
	}
	return len(due)
}

// Debounce: a burst of triggers for one key runs once, after the last;
// keys are independent; Stop cancels what waits.
func TestDebounce(t *testing.T) {
	var mu sync.Mutex
	runs := map[string]int{}
	d := NewDebouncer(3*time.Second, func(k string) { mu.Lock(); runs[k]++; mu.Unlock() })
	ft := &fakeTimers{}
	d.AfterFunc = ft.after

	for i := 0; i < 5; i++ {
		d.Trigger("vita")
	}
	d.Trigger("main")
	if !d.Pending("vita") {
		t.Fatal("not pending")
	}
	if n := ft.fire(); n != 2 {
		t.Fatalf("%d timers fired, want 2 (one per key)", n)
	}
	if runs["vita"] != 1 || runs["main"] != 1 {
		t.Fatalf("runs %v", runs)
	}
	if ft.timers[0].d != 3*time.Second {
		t.Fatalf("delay %v", ft.timers[0].d)
	}
	// Later triggers run again; a stop cancels them.
	d.Trigger("vita")
	d.Stop()
	if ft.fire() != 0 || runs["vita"] != 1 {
		t.Fatalf("ran after stop: %v", runs)
	}
	d.Trigger("vita")
	if ft.fire() != 0 {
		t.Fatal("a trigger after stop scheduled a run")
	}
}

// The real timer: a burst gives one run, about Delay after the last trigger.
func TestDebounceRealTime(t *testing.T) {
	done := make(chan time.Time, 10)
	d := NewDebouncer(40*time.Millisecond, func(string) { done <- time.Now() })
	defer d.Stop()
	var last time.Time
	for i := 0; i < 4; i++ {
		d.Trigger("k")
		last = time.Now()
		time.Sleep(10 * time.Millisecond)
	}
	at := <-done
	if at.Sub(last) < 30*time.Millisecond {
		t.Fatalf("ran %v after the last trigger", at.Sub(last))
	}
	select {
	case <-done:
		t.Fatal("ran twice")
	case <-time.After(100 * time.Millisecond):
	}
}

// The store survives a save and load, pruned.
func TestStoreSaveLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vocab.json")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	st.Heard("main", "Forgejo")
	st.Fix("main", "tail scale", "Tailscale", SourceMachine)
	if err := st.Save(); err != nil {
		t.Fatal(err)
	}
	again, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Speech("main")) != 2 || len(again.Pairs("main", false)) != 1 {
		t.Fatalf("reloaded %+v %+v", again.Speech("main"), again.Pairs("main", false))
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm()&0o077 != 0 {
		t.Fatalf("mode %v", fi.Mode())
	}
}

// A fixed dictionary, so results don't depend on the machine's word list.
func TestMain(m *testing.M) {
	SetDictionary([]string{"worker", "session", "flush", "audio", "call", "vita", "scale", "tail"})
	os.Exit(m.Run())
}

// Plain dictionary words take no slot, with their endings too; a capital
// mid-sentence, a capital inside a name or a project's own name keeps one.
func TestDictionaryWords(t *testing.T) {
	st, _ := newClockStore(t)
	got := st.Heard("p", "ask the worker about sessions, then ask Vita to flush Tailscale")
	if !reflect.DeepEqual(got, []string{"Vita", "Tailscale"}) {
		t.Fatalf("heard %v", got)
	}
	if got := IdentifierForms("Sessions"); got != nil {
		t.Fatalf("a plain word identifier: %v", got)
	}
	if got := IdentifierForms("CallAudio"); !reflect.DeepEqual(got, []string{"CallAudio"}) {
		t.Fatalf("a compound: %v", got)
	}
	if got := NameForms("vita"); !reflect.DeepEqual(got, []string{"vita"}) {
		t.Fatalf("a project's name: %v", got)
	}
	for _, w := range []string{"flushed", "flushing", "workers", "sessions"} {
		if !InDictionary(w) {
			t.Errorf("%q not found with its ending", w)
		}
	}
}

// Guessed fixes need a name or term on the meant side.
func TestGuessNeedsAName(t *testing.T) {
	if h, _ := TypedFix("please deploy the site", "deployed"); h != "" {
		t.Fatalf("an ordinary word taken for a fix of %q", h)
	}
	if got := EditFixes("we deployed it", "we deploy it"); len(got) != 0 {
		t.Fatalf("an ordinary edit taken for a fix: %v", got)
	}
}
