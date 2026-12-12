package server

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeTitler struct {
	mu      sync.Mutex
	answers []string
	calls   []string // the "current" title each call got
	works   []string
	err     error
}

func (f *fakeTitler) Title(_ context.Context, current, work string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, current)
	f.works = append(f.works, work)
	if f.err != nil {
		return "", f.err
	}
	a := f.answers[0]
	if len(f.answers) > 1 {
		f.answers = f.answers[1:]
	}
	return a, nil
}

func (f *fakeTitler) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func TestSessionsGetHumanTitles(t *testing.T) {
	h := newFakeHost()
	s := newTestServer(t, t.TempDir(), h)
	titler := &fakeTitler{answers: []string{`"Listing the project files."`, "Listing the project files", "Fixing the login bug"}}
	s.cfg.Titler = titler
	sess, err := s.StartSession("fake", t.TempDir(), "demo", luiz)
	if err != nil {
		t.Fatal(err)
	}
	h.set(sess.Terminal, "> ")
	s.Tick()

	round := func(text, reply string) {
		t.Helper()
		task, err := s.Send("demo", text)
		if err != nil {
			t.Fatal(err)
		}
		s.Tick()
		if _, err := s.Speak(sess.ID, reply); err != nil {
			t.Fatal(err)
		}
		if tk, _ := s.Task(task.ID); tk.Status != TaskDone {
			t.Fatalf("task %s", tk.Status)
		}
		s.Tick()
	}
	title := func() string {
		got, _ := s.Session("demo")
		return got.Title
	}
	waitFor := func(what string, ok func() bool) {
		t.Helper()
		for i := 0; i < 200 && !ok(); i++ {
			time.Sleep(5 * time.Millisecond)
		}
		if !ok() {
			t.Fatalf("waited for %s; titler calls %v, title %q", what, titler.calls, title())
		}
	}

	// After the first finished task: a title, cleaned of quotes and period.
	round("list the files", "Three files, all Go.")
	waitFor("the first title", func() bool { return title() == "Listing the project files" })
	if !strings.Contains(titler.works[0], "Asked: list the files") || strings.Contains(titler.works[0], "[voice]") {
		t.Fatalf("work sent: %q", titler.works[0])
	}
	if got, _ := s.Session("demo"); got.Name != "demo" {
		t.Fatalf("name changed to %q: commands address it by name", got.Name)
	}

	// The next two tasks don't ask again; the third does. Same work: same title.
	round("show main.go", "It has a main.")
	round("count lines", "120 lines.")
	time.Sleep(20 * time.Millisecond)
	if n := titler.count(); n != 1 {
		t.Fatalf("asked %d times before %d more tasks", n, TitleEvery)
	}
	round("anything else in there?", "No.")
	waitFor("the second check", func() bool { return titler.count() == 2 })
	if titler.calls[1] != "Listing the project files" {
		t.Fatalf("second check got current %q", titler.calls[1])
	}
	time.Sleep(20 * time.Millisecond)
	if title() != "Listing the project files" {
		t.Fatalf("title %q", title())
	}

	// Three more, on something else: renamed.
	round("the login fails", "Looking.")
	round("fix it", "Fixed the token check.")
	round("run the tests", "All pass.")
	waitFor("the rename", func() bool { return title() == "Fixing the login bug" })
	if titler.count() != 3 {
		t.Fatalf("asked %d times", titler.count())
	}
}

func TestCleanTitle(t *testing.T) {
	for in, want := range map[string]string{
		"  Title: “Fixing CI”.\nmore": "Fixing CI",
		"Fixing   the\tbuild":         "Fixing the build",
		strings.Repeat("abcde ", 12):  "abcde abcde abcde abcde abcde abcde abcd",
		"":                            "",
	} {
		if got := cleanTitle(in); got != want {
			t.Errorf("cleanTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAFailedTitleWaitsForMoreWork(t *testing.T) {
	h := newFakeHost()
	s := newTestServer(t, t.TempDir(), h)
	titler := &fakeTitler{err: errors.New("no key")}
	s.cfg.Titler = titler
	sess, err := s.StartSession("fake", t.TempDir(), "demo", luiz)
	if err != nil {
		t.Fatal(err)
	}
	h.set(sess.Terminal, "> ")
	s.Tick()
	if _, err := s.Send("demo", "list the files"); err != nil {
		t.Fatal(err)
	}
	s.Tick()
	if _, err := s.Speak(sess.ID, "Three files."); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		s.Tick()
		time.Sleep(2 * time.Millisecond)
	}
	if n := titler.count(); n != 1 {
		t.Fatalf("a failed title was asked %d times; it should wait for more tasks", n)
	}
	if got, _ := s.Session("demo"); got.Title != "" {
		t.Fatalf("title %q", got.Title)
	}
}
