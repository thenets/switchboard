package fsutil

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCappedFileRotates(t *testing.T) {
	p := filepath.Join(t.TempDir(), "events.jsonl")
	c := &CappedFile{Path: p, Max: 100, Keep: 3}
	var all []string
	for i := 0; i < 40; i++ {
		line := fmt.Sprintf("line %02d........\n", i) // 16 bytes
		all = append(all, line)
		if _, err := c.Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	_ = c.Close()
	files := RotatedFiles(p, 3)
	want := []string{p + ".3", p + ".2", p + ".1", p}
	if strings.Join(files, ",") != strings.Join(want, ",") {
		t.Fatalf("files %v, want %v", files, want)
	}
	var got strings.Builder
	for _, f := range files {
		b, _ := os.ReadFile(f)
		if len(b) > 100 {
			t.Fatalf("%s is %d bytes, over the cap", f, len(b))
		}
		if len(b)%16 != 0 {
			t.Fatalf("%s split a line: %d bytes", f, len(b))
		}
		got.Write(b)
	}
	// Oldest first, the files are the tail of what was written, unbroken.
	if !strings.HasSuffix(strings.Join(all, ""), got.String()) || got.Len() < 300 {
		t.Fatalf("rotated files are not the written tail (%d bytes):\n%s", got.Len(), got.String())
	}
	if _, err := os.Stat(p + ".4"); err == nil {
		t.Fatal("kept more than 3 rotated files")
	}
}

func TestCappedFileReopensExisting(t *testing.T) {
	p := filepath.Join(t.TempDir(), "terminal.log")
	if err := os.WriteFile(p, bytes.Repeat([]byte("x"), 90), 0o600); err != nil {
		t.Fatal(err)
	}
	c := &CappedFile{Path: p, Max: 100, Keep: 1}
	if _, err := c.Write([]byte("0123456789ab")); err != nil { // 90+12 > 100
		t.Fatal(err)
	}
	_ = c.Close()
	if b, _ := os.ReadFile(p + ".1"); len(b) != 90 {
		t.Fatalf(".1 has %d bytes, want the 90 already there", len(b))
	}
	if b, _ := os.ReadFile(p); string(b) != "0123456789ab" {
		t.Fatalf("new file %q", b)
	}
	// A write bigger than the cap still goes in whole, in a fresh file.
	c = &CappedFile{Path: p, Max: 10, Keep: 1}
	big := strings.Repeat("y", 25)
	if _, err := c.Write([]byte(big)); err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
	if b, _ := os.ReadFile(p); string(b) != big {
		t.Fatalf("big write: %q", b)
	}
}

func TestCappedFileZeroMaxNeverRotates(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.log")
	c := &CappedFile{Path: p, Keep: 1}
	for i := 0; i < 100; i++ {
		_, _ = c.Write([]byte("0123456789"))
	}
	_ = c.Close()
	if st, _ := os.Stat(p); st.Size() != 1000 {
		t.Fatalf("size %d", st.Size())
	}
	if _, err := os.Stat(p + ".1"); err == nil {
		t.Fatal("rotated with no cap")
	}
}

func TestCappedFileSurvivesRemovedFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sessions", "s1")
	_ = os.MkdirAll(dir, 0o700)
	c := &CappedFile{Path: filepath.Join(dir, "terminal.log"), Max: 100, Keep: 1}
	if _, err := c.Write([]byte("a")); err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
	_ = os.RemoveAll(dir)
	if _, err := c.Write([]byte("b")); err == nil {
		t.Fatal("wrote into a removed folder")
	}
	if _, err := c.Write([]byte("c")); err == nil { // tried again, fails again, no panic
		t.Fatal("wrote into a removed folder")
	}
}
