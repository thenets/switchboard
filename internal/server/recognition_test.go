package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"switchboard/internal/asr"
	"switchboard/internal/vocab"
)

func TestNameContext(t *testing.T) {
	s, _, m, _ := withMain(t)
	s.cfg.Auth = nil
	repo := projectDir(t, "DedOTP")
	ch, err := s.CreateChannel("dedotp", repo, "", "fake", luiz)
	if err != nil {
		t.Fatal(err)
	}
	const phrase = "Yeah, so yeah, just ask it to take a look into that OTP and give me a summary."
	const reply = "I'd start with the DedOTP app lock, Luiz. Want me to send it to the DedOTP channel?"
	now := s.now()
	s.mu.Lock()
	s.reg.Tasks = append(s.reg.Tasks,
		&Task{Session: m.ID, Reply: reply, Created: now.Add(-11 * time.Minute)},
		&Task{Channel: ch.ID, Text: "DedOTP", Created: now},
		&Task{Session: m.ID, Plan: "different", Text: "DedOTP", Created: now})
	s.mu.Unlock()
	if got := s.recognitionNames(m.ID, "", "").Resolve(phrase); got != phrase {
		t.Fatal("unrelated context", got)
	}
	s.mu.Lock()
	s.reg.Tasks = append(s.reg.Tasks, &Task{Session: m.ID, Reply: reply, Created: now})
	s.mu.Unlock()
	names := s.recognitionNames(m.ID, "", "")
	if got := names.Resolve(phrase); got != strings.Replace(phrase, "that OTP", "DedOTP", 1) {
		t.Fatal(got, names)
	}
	if got := s.recognitionNames("", ch.ID, "").Resolve("dead OTP"); got != "DedOTP" {
		t.Fatal(got)
	}
	if got := s.recognitionNames(m.ID, "", "other").Resolve(phrase); got != phrase {
		t.Fatal("wrong plan", got)
	}
	path := filepath.Join(t.TempDir(), "worker")
	if err := os.WriteFile(path, []byte(`#!/bin/sh
while read -r line; do
 case "$line" in
 *'"hints":["DedOTP"'*) echo '{"text":"Give me a summary of that OTP."}' ;;
 *) echo '{"text":"wrong hints"}' ;;
 esac
done
`), 0700); err != nil {
		t.Fatal(err)
	}
	s.asr.Close()
	s.asr = asr.New(path)
	t.Cleanup(s.asr.Close)
	var out struct{ Text string }
	if status := owned(t, s, "POST", "/asr?session="+m.ID, map[string]any{"locale": "en-US", "pcm": "AAE=", "hints": []string{"Other"}}, &out); status != 200 || out.Text != "Give me a summary of DedOTP." {
		t.Fatal(status, out)
	}
}

func TestLearnedNamesAcrossRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vocab.json")
	store, err := vocab.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range vocab.EditFixes("check for jail", "check Forgejo") {
		if err := store.Fix("one", f[0], f[1], vocab.SourceEdit); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Save(); err != nil {
		t.Fatal(err)
	}
	store, err = vocab.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{"one": "check Forgejo", "two": "check for jail"} {
		n := vocab.Names{Learned: store.Pairs(key, false)}
		if got := n.Resolve("check for jail"); got != want {
			t.Fatal(key, got)
		}
	}
}
