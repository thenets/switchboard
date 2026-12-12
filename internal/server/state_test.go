package server

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"switchboard/internal/fsutil"
)

const schema0 = `{"sessions":[{"id":"s1","agent":"fake","status":"exited","updated":"2026-01-02T03:04:05Z"}],"tasks":[],"seq":7,"settings":{"main_starts_workers":"ask","session_policy":""}}`

func TestRegistryMigratesOnceWithSnapshot(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "registry.json")
	os.WriteFile(path, []byte(schema0), 0o600)

	r, err := loadRegistry(path)
	if err != nil {
		t.Fatal(err)
	}
	if r.Schema != RegistrySchema || !r.Sessions[0].ActiveAt.Equal(r.Sessions[0].Updated) {
		t.Fatalf("not migrated: schema %d %+v", r.Schema, r.Sessions[0])
	}
	if snap, _ := os.ReadFile(path + ".schema-0"); string(snap) != schema0 {
		t.Fatalf("snapshot %q", snap)
	}
	if n, _ := fsutil.SchemaOf(readFile(t, path)); n != RegistrySchema {
		t.Fatalf("written schema %d", n)
	}

	// Migrations run in order, each once: a later load runs none and
	// writes no snapshot.
	var ran []int
	orig := registryMigrations
	t.Cleanup(func() { registryMigrations = orig })
	registryMigrations = []func(*registry, []byte) error{
		func(*registry, []byte) error { ran = append(ran, 0); return nil },
	}
	os.Remove(path + ".schema-0")
	if _, err := loadRegistry(path); err != nil {
		t.Fatal(err)
	}
	if len(ran) != 0 {
		t.Fatalf("migrations ran again: %v", ran)
	}
	if _, err := os.Stat(path + ".schema-0"); !os.IsNotExist(err) {
		t.Fatal("snapshot written for a current file")
	}
}

func TestRegistryMigrationsRunInOrder(t *testing.T) {
	var ran []int
	orig := registryMigrations
	t.Cleanup(func() { registryMigrations = orig })
	registryMigrations = []func(*registry, []byte) error{
		func(*registry, []byte) error { ran = append(ran, 0); return nil },
		func(*registry, []byte) error { ran = append(ran, 1); return nil },
		func(*registry, []byte) error { ran = append(ran, 2); return nil },
	}
	// RegistrySchema is a constant: drive the loop the way loadRegistry does
	// for a file at schema 1 of a pretend schema-3 binary.
	r := &registry{Schema: 1}
	for v := r.Schema; v < len(registryMigrations); v++ {
		if err := registryMigrations[v](r, nil); err != nil {
			t.Fatal(err)
		}
		r.Schema = v + 1
	}
	if len(ran) != 2 || ran[0] != 1 || ran[1] != 2 || r.Schema != 3 {
		t.Fatalf("ran %v schema %d", ran, r.Schema)
	}
	if len(orig) != RegistrySchema {
		t.Fatalf("%d migrations for schema %d", len(orig), RegistrySchema)
	}
}

func TestRegistryNewerSchemaRefusedUnlessForced(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "registry.json")
	newer := `{"schema":99,"sessions":[{"id":"s1","agent":"fake","status":"exited","hat":"red"}],"tasks":[],"seq":3,"settings":{},"galaxy":{"far":true}}`
	os.WriteFile(path, []byte(newer), 0o600)

	if _, err := loadRegistry(path); err == nil || !strings.Contains(err.Error(), "--force-schema") {
		t.Fatalf("newer schema accepted: %v", err)
	}
	if string(readFile(t, path)) != newer {
		t.Fatal("refused file was changed")
	}
	if _, err := New(Config{StateDir: dir, Host: newFakeHost()}); err == nil {
		t.Fatal("server started on a newer registry")
	}

	r, err := loadRegistryForce(path, true)
	if err != nil {
		t.Fatal(err)
	}
	r.Seq++
	if err := r.save(path); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	json.Unmarshal(readFile(t, path), &got)
	sess := got["sessions"].([]any)[0].(map[string]any)
	if got["schema"] != float64(99) || got["galaxy"] == nil || sess["hat"] != "red" || got["seq"] != float64(4) {
		t.Fatalf("forced save lost data: %s", readFile(t, path))
	}
}

func TestRegistryUnknownFieldsSurviveSaves(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "registry.json")
	same := `{"schema":1,"sessions":[{"id":"s1","agent":"fake","status":"exited","future_field":[1,2]}],"tasks":[{"id":"t1","session":"s1","text":"hi","status":"done","eta":5}],"seq":3,"settings":{"later":"x"},"profile":{"name":"L","pronoun":"he"},"new_top":1}`
	os.WriteFile(path, []byte(same), 0o600)
	h := newFakeHost()
	s, err := New(Config{StateDir: dir, Host: h})
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.saveLocked()
	s.mu.Unlock()
	var got map[string]any
	json.Unmarshal(readFile(t, path), &got)
	sess := got["sessions"].([]any)[0].(map[string]any)
	task := got["tasks"].([]any)[0].(map[string]any)
	if got["new_top"] == nil || sess["future_field"] == nil || task["eta"] == nil ||
		got["settings"].(map[string]any)["later"] != "x" || got["profile"].(map[string]any)["pronoun"] != "he" {
		t.Fatalf("unknown fields dropped: %s", readFile(t, path))
	}
}

func TestServerRecoversCorruptRegistry(t *testing.T) {
	fsutil.ResetRecoveries()
	t.Cleanup(fsutil.ResetRecoveries)
	dir := t.TempDir()
	path := filepath.Join(dir, "registry.json")
	h := newFakeHost()
	s := newTestServer(t, dir, h)
	if _, err := s.SetSettings(Settings{MainStartsWorkers: StartFree}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetSettings(Settings{MainStartsWorkers: StartAsk}); err != nil { // .prev holds Free
		t.Fatal(err)
	}
	os.WriteFile(path, []byte(`{"sessions":[{"id":`), 0o600)

	s2 := newTestServer(t, dir, h)
	if got := Recovered(); len(got) != 1 || !strings.Contains(got[0], "registry.json: recovered from last-good registry.json.prev") {
		t.Fatalf("Recovered() %q", got)
	}
	if s2.Settings().MainStartsWorkers != StartFree {
		t.Fatalf("not loaded from .prev: %+v", s2.Settings())
	}
	m, _ := filepath.Glob(path + ".corrupt-*")
	if len(m) != 1 || string(readFile(t, m[0])) != `{"sessions":[{"id":` {
		t.Fatalf("corrupt file not kept aside: %v", m)
	}
	if !strings.Contains(string(readFile(t, filepath.Join(dir, "events.jsonl"))), `"type":"state.recovered"`) {
		t.Fatal("no state.recovered event")
	}
}

func TestServerRefusesWhenRegistryAndPrevBad(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "registry.json")
	os.WriteFile(path, []byte(`{"sessions":`), 0o600)
	os.WriteFile(path+".prev", []byte(`garbage`), 0o600)
	_, err := New(Config{StateDir: dir, Host: newFakeHost()})
	if !errors.Is(err, fsutil.ErrBothBad) || !strings.Contains(err.Error(), "registry.json.prev") {
		t.Fatalf("started anyway or unclear error: %v", err)
	}
	if string(readFile(t, path)) != `{"sessions":` || string(readFile(t, path+".prev")) != `garbage` {
		t.Fatal("files touched")
	}
	if m, _ := filepath.Glob(path + ".corrupt-*"); len(m) != 0 {
		t.Fatalf("moved aside: %v", m)
	}
}

func TestServerTightensStateDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	os.Mkdir(dir, 0o755)
	os.Chmod(dir, 0o755)
	newTestServer(t, dir, newFakeHost())
	if fi, _ := os.Stat(dir); fi.Mode().Perm() != 0o700 {
		t.Fatalf("state dir %v", fi.Mode().Perm())
	}
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
