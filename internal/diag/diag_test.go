package diag

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func raw(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSafeName(t *testing.T) {
	for in, want := range map[string]string{
		"Luiz's iPhone": "Luiz-s-iPhone",
		"../../etc":     "etc",
		"server":        "device-server",
		"":              "device",
		"  ":            "device",
		"a/b":           "a-b",
	} {
		if got := SafeName(in); got != want {
			t.Errorf("SafeName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAppendStoresPerClientAndDay(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)
	now := time.Date(2026, 12, 12, 23, 59, 0, 0, time.UTC)
	s.Now = func() time.Time { return now }
	n, err := s.Append("iPhone 16", []json.RawMessage{
		raw(t, map[string]any{"t": "2026-12-12T23:58:59.123Z", "ev": "call.phase", "to": "listening"}),
		json.RawMessage(`"not an object"`),
		json.RawMessage(`[1,2]`),
		json.RawMessage(`{"t":"2026-12-12T23:59:00.000Z","ev":"x","big":"` + strings.Repeat("a", MaxEvent) + `"}`),
	})
	if err != nil || n != 1 {
		t.Fatalf("Append = %d, %v; want 1 kept", n, err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "iPhone-16", "2026-12-12.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(data))), &got); err != nil {
		t.Fatal(err)
	}
	if got["ev"] != "call.phase" || got["recv"] != "2026-12-12T23:59:00.000Z" {
		t.Errorf("stored %v", got)
	}
	if _, err := s.Append("x", make([]json.RawMessage, MaxEvents+1)); err != ErrTooMany {
		t.Errorf("over the cap: %v", err)
	}
}

func TestRetention(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return now }
	for _, day := range []string{"2026-12-01", "2026-12-04", "2026-12-05", "2026-12-12"} {
		for _, c := range []string{"server", "phone"} {
			_ = os.MkdirAll(filepath.Join(dir, c), 0o700)
			_ = os.WriteFile(filepath.Join(dir, c, day+".jsonl"), []byte("{}\n"), 0o600)
		}
	}
	_ = os.WriteFile(filepath.Join(dir, "phone", "notes.txt"), []byte("keep"), 0o600)
	s.Prune()
	for _, c := range []string{"server", "phone"} {
		for day, kept := range map[string]bool{"2026-12-01": false, "2026-12-04": false, "2026-12-05": true, "2026-12-12": true} {
			_, err := os.Stat(filepath.Join(dir, c, day+".jsonl"))
			if (err == nil) != kept {
				t.Errorf("%s/%s kept=%v, want %v", c, day, err == nil, kept)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "phone", "notes.txt")); err != nil {
		t.Error("a file that isn't a day file was removed")
	}
	// Writing prunes too (at most once an hour).
	_ = os.WriteFile(filepath.Join(dir, "phone", "2026-11-01.jsonl"), []byte("{}\n"), 0o600)
	s.Log("x", nil)
	if _, err := os.Stat(filepath.Join(dir, "phone", "2026-11-01.jsonl")); err == nil {
		t.Error("an old file survived a write")
	}
}

func TestLogAndText(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)
	s.Log("srv.speak", With(map[string]any{"task": "t1", "ev": "overwritten"}, "text", strings.Repeat("é", 50)))
	r := NewReader(dir)
	evs, err := r.Poll(time.Time{})
	if err != nil || len(evs) != 1 {
		t.Fatalf("Poll = %v, %v", evs, err)
	}
	e := evs[0]
	if e.Client != ServerClient || e.Fields["ev"] != "srv.speak" || e.Fields["text_len"] != float64(50) ||
		e.Fields["text_head"] != strings.Repeat("é", HeadLen) || e.Fields["task"] != "t1" {
		t.Errorf("logged %+v", e)
	}
	if _, ok := e.Fields["mono"].(float64); !ok {
		t.Error("no mono")
	}
}

func write(t *testing.T, dir, client, day string, events ...map[string]any) {
	t.Helper()
	_ = os.MkdirAll(filepath.Join(dir, client), 0o700)
	f, err := os.OpenFile(filepath.Join(dir, client, day+".jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, e := range events {
		b, _ := json.Marshal(e)
		_, _ = f.Write(append(b, '\n'))
	}
}

func evNames(evs []Event) string {
	var out []string
	for _, e := range evs {
		out = append(out, e.Client+":"+str(e.Fields, "ev"))
	}
	return strings.Join(out, " ")
}

func TestMergeSortsAndFilters(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "phone", "2026-12-12",
		map[string]any{"t": "2026-12-12T10:00:01.000Z", "ev": "conv.start", "conv": "c1"},
		map[string]any{"t": "2026-12-12T10:00:03.000Z", "ev": "turn.sent", "conv": "c1", "task": "t1"},
		map[string]any{"t": "2026-12-12T10:00:09.000Z", "ev": "conv.end", "conv": "c1"},
		map[string]any{"t": "2026-12-12T10:05:00.000Z", "ev": "conv.start", "conv": "c2"},
	)
	write(t, dir, "ipad", "2026-12-12",
		map[string]any{"t": "2026-12-12T10:00:02.000Z", "ev": "app.foreground"},
	)
	write(t, dir, "server", "2026-12-12",
		map[string]any{"t": "2026-12-12T10:00:03.500Z", "ev": "srv.msg.in", "task": "t1"},
		map[string]any{"t": "2026-12-12T10:00:30.000Z", "ev": "srv.speak", "task": "t1"}, // late, but its task
		map[string]any{"t": "2026-12-12T10:00:02.500Z", "ev": "srv.sse.connect"},         // in the span
		map[string]any{"t": "2026-12-12T09:00:00.000Z", "ev": "srv.old"},
		map[string]any{"t": "2026-12-12T10:05:01.000Z", "ev": "srv.other"},
	)
	write(t, dir, "server", "2026-12-11", map[string]any{"t": "2026-12-11T10:00:00.000Z", "ev": "srv.yesterday"})
	r := NewReader(dir)
	all, err := r.Poll(time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	got := evNames(Merge(all, Filter{}))
	want := "server:srv.yesterday server:srv.old phone:conv.start ipad:app.foreground server:srv.sse.connect phone:turn.sent " +
		"server:srv.msg.in phone:conv.end server:srv.speak phone:conv.start server:srv.other"
	if got != want {
		t.Errorf("merged:\n got %s\nwant %s", got, want)
	}
	got = evNames(Merge(all, Filter{Client: "phone", Since: time.Date(2026, 12, 12, 9, 30, 0, 0, time.UTC)}))
	want = "phone:conv.start server:srv.sse.connect phone:turn.sent server:srv.msg.in phone:conv.end server:srv.speak phone:conv.start server:srv.other"
	if got != want {
		t.Errorf("client phone since 9:30:\n got %s\nwant %s", got, want)
	}
	got = evNames(Merge(all, Filter{Conv: "c1"}))
	want = "phone:conv.start server:srv.sse.connect phone:turn.sent server:srv.msg.in phone:conv.end server:srv.speak"
	if got != want {
		t.Errorf("conv c1:\n got %s\nwant %s", got, want)
	}
	got = evNames(Merge(all, Filter{Client: "server", Since: time.Date(2026, 12, 12, 10, 4, 0, 0, time.UTC)}))
	if got != "server:srv.other" {
		t.Errorf("server only: %s", got)
	}

	// Follow: only what was added since.
	write(t, dir, "phone", "2026-12-12", map[string]any{"t": "2026-12-12T10:06:00.000Z", "ev": "later"})
	more, err := r.Poll(time.Time{})
	if err != nil || evNames(more) != "phone:later" {
		t.Errorf("second poll: %s, %v", evNames(more), err)
	}
	// A half-written line waits for its end.
	f, _ := os.OpenFile(filepath.Join(dir, "phone", "2026-12-12.jsonl"), os.O_APPEND|os.O_WRONLY, 0o600)
	_, _ = f.WriteString(`{"t":"2026-12-12T10:07:00.000Z","ev":"half`)
	if more, _ := r.Poll(time.Time{}); len(more) != 0 {
		t.Errorf("read a half line: %s", evNames(more))
	}
	_, _ = f.WriteString(`"}` + "\n")
	f.Close()
	if more, _ := r.Poll(time.Time{}); evNames(more) != "phone:half" {
		t.Errorf("after the line ended: %s", evNames(more))
	}
}

func TestFormat(t *testing.T) {
	e := Event{T: time.Date(2026, 12, 12, 10, 42, 7, 312e6, time.UTC), Client: "iPhone",
		Fields: map[string]any{"t": "x", "mono": 1.5, "recv": "y", "conv": "c3f9ab", "ev": "call.phase",
			"to": "listening", "from": "sending", "ms": float64(412), "avg": 0.12345, "head": "hello there", "ok": true}}
	got := Format(e, time.UTC)
	want := `10:42:07.312 iPhone     c3f9 call.phase             avg=0.123 from=sending head="hello there" ms=412 ok=true to=listening`
	if got != want {
		t.Errorf("Format:\n got %q\nwant %q", got, want)
	}
}

// The server writes no secret to diagnostics, whatever a client sends or
// a server event carries (TN-494; the app redacts too, Diag.swift).
func TestStoreRedactsSecrets(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)
	if _, err := s.Append("iPhone-sbt_hidepath", []json.RawMessage{
		raw(t, map[string]any{"ev": "a", "sba_hidden.field": "x", "token": "tok-named", "head": "say sbt_AAAAbbbbCCCCdddd", "nested": map[string]any{"pair_code": "ABCD2345"}}),
	}); err != nil {
		t.Fatal(err)
	}
	s.Log("b", map[string]any{"note": "-----BEGIN PRIVATE KEY-----\nprivatebody\n-----END PRIVATE KEY-----", "api_key": "named-key", "err": "Authorization: Bearer sk-ant-api03-zzz"})
	s.Log("sbt_hideevent", map[string]any{"sbt_hidefield": "value"})
	var all strings.Builder
	_ = filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			all.WriteString(filepath.Base(filepath.Dir(p)))
			b, _ := os.ReadFile(p)
			all.Write(b)
		}
		return nil
	})
	out := all.String()
	for _, secret := range []string{"sba_hidden.field", "sbt_hidepath", "sbt_hidefield", "sbt_hideevent", "privatebody", "tok-named", "sbt_AAAAbbbbCCCCdddd", "ABCD2345", "named-key", "sk-ant-api03-zzz"} {
		if strings.Contains(out, secret) {
			t.Errorf("diag has %q:\n%s", secret, out)
		}
	}
	if !strings.Contains(out, `"ev":"a"`) || !strings.Contains(out, `"ev":"b"`) {
		t.Fatalf("events lost:\n%s", out)
	}
}
