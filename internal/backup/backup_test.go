package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"switchboard/internal/fsutil"
)

var schemas = map[string]int{"registry.json": 1, "auth.json": 1, "machines.json": 1}

type scratch struct {
	Paths
	backups string
}

func write(t *testing.T, p, data string, mode fs.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(data), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, mode); err != nil {
		t.Fatal(err)
	}
}

// newScratch builds a state folder, config folder and channels folder
// shaped like the real ones, with fake values.
func newScratch(t *testing.T) scratch {
	root := t.TempDir()
	s := scratch{Paths: Paths{State: filepath.Join(root, "state"), Config: filepath.Join(root, "config"), Channels: filepath.Join(root, "channels")},
		backups: filepath.Join(root, "backups")}
	st, cf, ch := s.State, s.Config, s.Channels
	write(t, filepath.Join(st, "registry.json"), `{"schema":1,"sessions":[{"id":"s1"}]}`, 0o600)
	write(t, filepath.Join(st, "registry.json.prev"), `{"schema":1,"sessions":[]}`, 0o600)
	write(t, filepath.Join(st, "auth.json"), `{"schema":1,"secret":"FAKE","devices":[]}`, 0o600)
	write(t, filepath.Join(st, "machines.json"), `{"schema":1,"machines":[{"name":"m1"}]}`, 0o600)
	write(t, filepath.Join(st, "tls-key.pem"), "FAKE KEY\n", 0o600)
	write(t, filepath.Join(st, "machines", "known_hosts"), "m1 ssh-ed25519 AAAA\n", 0o600)
	write(t, filepath.Join(st, "machines", "cm", "sock"), "x", 0o600) // stands in for the ControlMaster sockets
	write(t, filepath.Join(st, "events.jsonl"), "{}\n", 0o600)
	write(t, filepath.Join(st, "sessions", "s1", "terminal.log"), "log", 0o600)
	write(t, filepath.Join(st, "sessions", "s1", "items.jsonl"), "{}", 0o600)
	write(t, filepath.Join(st, "diag", "2026-12-12.jsonl"), "{}", 0o600)
	write(t, filepath.Join(cf, "agents", "claude.json"), `{"name":"claude"}`, 0o644)
	write(t, filepath.Join(cf, "client.json"), `{"token":"FAKE"}`, 0o600)
	write(t, filepath.Join(cf, "anthropic-api-key"), "FAKE", 0o600)
	write(t, filepath.Join(ch, "repo-a", ".git", "HEAD"), "ref: refs/heads/sb/a\n", 0o644)
	write(t, filepath.Join(ch, "repo-a", "run.sh"), "#!/bin/sh\n", 0o755)
	if err := os.Symlink("run.sh", filepath.Join(ch, "repo-a", "link")); err != nil {
		t.Fatal(err)
	}
	return s
}

func (s scratch) create(t *testing.T, mod func(*Options)) *Result {
	t.Helper()
	o := Options{Paths: s.Paths, Dir: s.backups, Version: "dev", Build: 7, Schemas: schemas}
	if mod != nil {
		mod(&o)
	}
	r, err := Create(o)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (s scratch) restore(archive string, mod func(*RestoreOptions)) (*RestoreResult, error) {
	o := RestoreOptions{Paths: s.Paths, Archive: archive, Schemas: schemas}
	if mod != nil {
		mod(&o)
	}
	return Restore(o)
}

// tree reads every file under the folders a backup restores, minus the
// ones it does not keep, as path -> contents (a symlink: "-> target").
func (s scratch) tree(t *testing.T) map[string]string {
	t.Helper()
	got := map[string]string{}
	for _, base := range []string{s.State, s.Config, s.Channels} {
		_ = filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(filepath.Dir(base), p)
			if d.IsDir() {
				if strings.HasPrefix(d.Name(), "restore-backup-") || d.Name() == "backups" {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasSuffix(p, ".prev") {
				return nil
			}
			if d.Type()&fs.ModeSymlink != 0 {
				l, _ := os.Readlink(p)
				got[rel] = "-> " + l
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			got[rel] = string(b)
			return nil
		})
	}
	return got
}

func entries(t *testing.T, archive string) map[string]*tar.Header {
	t.Helper()
	f, err := os.Open(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	out := map[string]*tar.Header{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		out[h.Name] = h
	}
}

func equalMaps(t *testing.T, got, want map[string]string) {
	t.Helper()
	var diff []string
	for k, v := range want {
		if got[k] != v {
			diff = append(diff, k+": got "+got[k]+", want "+v)
		}
	}
	for k := range got {
		if _, ok := want[k]; !ok {
			diff = append(diff, k+": unexpected")
		}
	}
	sort.Strings(diff)
	if len(diff) > 0 {
		t.Fatalf("trees differ:\n%s", strings.Join(diff, "\n"))
	}
}

// Backup, change things, restore: the files a backup keeps are as they were.
func TestRoundTrip(t *testing.T) {
	s := newScratch(t)
	before := s.tree(t)
	r := s.create(t, func(o *Options) { o.IncludeSecrets, o.IncludeClones = true, true })
	if !r.Manifest.Consistent || r.Manifest.Schemas["registry.json"] != 1 || r.Manifest.Build != 7 {
		t.Fatalf("manifest: %+v", r.Manifest)
	}

	// Change things.
	write(t, filepath.Join(s.State, "registry.json"), `{"schema":1,"sessions":[{"id":"s2"}]}`, 0o600)
	os.Remove(filepath.Join(s.State, "auth.json"))
	write(t, filepath.Join(s.State, "machines", "known_hosts"), "other\n", 0o600)
	write(t, filepath.Join(s.Config, "agents", "new.json"), "{}", 0o644)
	write(t, filepath.Join(s.Config, "anthropic-api-key"), "CHANGED", 0o600)
	if err := os.RemoveAll(filepath.Join(s.Channels, "repo-a")); err != nil {
		t.Fatal(err)
	}
	// Logs come and go; a restore leaves them be.
	write(t, filepath.Join(s.State, "events.jsonl"), "{}\n{}\n", 0o600)

	res, err := s.restore(r.Path, nil)
	if err != nil {
		t.Fatal(err)
	}
	after := s.tree(t)
	want := before
	want["state/events.jsonl"] = "{}\n{}\n"
	equalMaps(t, after, want)

	// The replaced files are aside, the old .prev with them.
	if res.Aside == "" {
		t.Fatal("no aside folder")
	}
	for _, p := range []string{"state/registry.json", "state/registry.json.prev", "state/machines/known_hosts", "config/agents/new.json", "config/anthropic-api-key"} {
		if _, err := os.Stat(filepath.Join(res.Aside, p)); err != nil {
			t.Errorf("aside: %v", err)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(res.Aside, "state", "registry.json")); !strings.Contains(string(b), "s2") {
		t.Errorf("aside registry.json: %s", b)
	}
	if _, err := os.Stat(filepath.Join(s.State, "registry.json.prev")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the replaced state's .prev must not stay beside the restored file: %v", err)
	}
	// The clone keeps its modes.
	fi, err := os.Stat(filepath.Join(s.Channels, "repo-a", "run.sh"))
	if err != nil || fi.Mode().Perm()&0o100 == 0 {
		t.Errorf("run.sh: %v %v", fi.Mode(), err)
	}
	// A second restore changes nothing.
	res2, err := s.restore(r.Path, func(o *RestoreOptions) { o.DryRun = true })
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range res2.Changes {
		if c.Action != "same" && c.Action != "skip" {
			t.Errorf("after a restore: %+v", c)
		}
	}
}

// By default: the state files and the agents; no secrets, logs or clones,
// and the output says what was left out.
func TestDefaultContents(t *testing.T) {
	s := newScratch(t)
	r := s.create(t, nil)
	got := entries(t, r.Path)
	for _, want := range []string{"manifest.json", "state/registry.json", "state/auth.json", "state/machines.json", "state/tls-key.pem", "state/machines/known_hosts", "config/agents/claude.json"} {
		if got[want] == nil {
			t.Errorf("missing %s", want)
		}
	}
	for name := range got {
		for _, bad := range []string{"client.json", "anthropic-api-key", "events.jsonl", "sessions/", "diag/", "clones/", "/cm/", ".prev"} {
			if strings.Contains(name, bad) {
				t.Errorf("%s is in a default backup", name)
			}
		}
	}
	left := ""
	for _, o := range r.Manifest.LeftOut {
		left += o.What + ": " + o.Why + "\n"
	}
	for _, want := range []string{"client.json", "anthropic-api-key", "--include-secrets", "--include-clones", "events.jsonl"} {
		if !strings.Contains(left, want) {
			t.Errorf("left-out list lacks %q:\n%s", want, left)
		}
	}
	// Secrets are named, never read: no value appears in the list.
	if strings.Contains(left, "FAKE") {
		t.Error("a secret value leaked into the output")
	}
	// The manifest's sums match.
	if len(r.Manifest.Files) != len(got)-1 {
		t.Errorf("manifest lists %d files, archive has %d", len(r.Manifest.Files), len(got)-1)
	}
}

func TestIncludeSecrets(t *testing.T) {
	s := newScratch(t)
	got := entries(t, s.create(t, func(o *Options) { o.IncludeSecrets = true }).Path)
	if got["config/client.json"] == nil || got["config/anthropic-api-key"] == nil {
		t.Fatalf("secrets missing: %v", got)
	}
}

// rewrite copies an archive, changing entries with edit (nil drops one).
func rewrite(t *testing.T, src, dst string, edit func(name string, data []byte) []byte) {
	t.Helper()
	f, _ := os.Open(src)
	defer f.Close()
	gz, _ := gzip.NewReader(f)
	tr := tar.NewReader(gz)
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		data, _ := io.ReadAll(tr)
		data = edit(h.Name, data)
		if data == nil {
			continue
		}
		h.Size = int64(len(data))
		if h.Typeflag == tar.TypeSymlink {
			h.Size = 0
		}
		tw.WriteHeader(h)
		tw.Write(data)
	}
	tw.Close()
	zw.Close()
	if err := os.WriteFile(dst, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestCorruptRefused(t *testing.T) {
	s := newScratch(t)
	r := s.create(t, nil)
	before := s.tree(t)
	dir := t.TempDir()
	raw, _ := os.ReadFile(r.Path)

	cases := map[string]func(p string){
		"truncated": func(p string) { os.WriteFile(p, raw[:len(raw)/2], 0o600) },
		"not gzip":  func(p string) { os.WriteFile(p, []byte("hello"), 0o600) },
		"changed file": func(p string) {
			rewrite(t, r.Path, p, func(n string, d []byte) []byte {
				if n == "state/auth.json" {
					return []byte(`{"schema":1,"secret":"OTHER"}`)
				}
				return d
			})
		},
		"missing file": func(p string) {
			rewrite(t, r.Path, p, func(n string, d []byte) []byte {
				if n == "state/registry.json" {
					return nil
				}
				return d
			})
		},
		"no manifest": func(p string) {
			rewrite(t, r.Path, p, func(n string, d []byte) []byte {
				if n == "manifest.json" {
					return nil
				}
				return d
			})
		},
		"extra file":  func(p string) { rewriteAdd(t, r.Path, p, "state/evil.json", []byte("{}")) },
		"path escape": func(p string) { rewriteAdd(t, r.Path, p, "state/../../escape", []byte("x")) },
	}
	for name, mk := range cases {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(dir, strings.ReplaceAll(name, " ", "-")+".tar.gz")
			mk(p)
			_, err := s.restore(p, nil)
			if !errors.Is(err, ErrCorrupt) {
				t.Fatalf("got %v, want ErrCorrupt", err)
			}
			equalMaps(t, s.tree(t), before)
		})
	}
}

// rewriteAdd copies an archive to dst with one more entry.
func rewriteAdd(t *testing.T, src, dst, name string, data []byte) {
	t.Helper()
	f, _ := os.Open(src)
	defer f.Close()
	gz, _ := gzip.NewReader(f)
	tr := tar.NewReader(gz)
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o600, Size: int64(len(data))})
	tw.Write(data)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		d, _ := io.ReadAll(tr)
		tw.WriteHeader(h)
		tw.Write(d)
	}
	tw.Close()
	zw.Close()
	if err := os.WriteFile(dst, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestNewerSchemaRefusedUnlessForced(t *testing.T) {
	s := newScratch(t)
	write(t, filepath.Join(s.State, "registry.json"), `{"schema":2,"sessions":[]}`, 0o600)
	r := s.create(t, func(o *Options) { o.Schemas = map[string]int{"registry.json": 2, "auth.json": 1, "machines.json": 1} })
	write(t, filepath.Join(s.State, "registry.json"), `{"schema":1,"sessions":[{"id":"mine"}]}`, 0o600)

	_, err := s.restore(r.Path, nil) // this binary reads schema 1
	if !errors.Is(err, ErrNewerSchema) || !strings.Contains(err.Error(), "registry.json has schema 2") {
		t.Fatalf("got %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(s.State, "registry.json")); !strings.Contains(string(b), "mine") {
		t.Fatal("a refused restore changed registry.json")
	}
	res, err := s.restore(r.Path, func(o *RestoreOptions) { o.Force = true })
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) == 0 || !strings.Contains(res.Warnings[0], "--force-schema") {
		t.Errorf("warnings: %v", res.Warnings)
	}
	if b, _ := os.ReadFile(filepath.Join(s.State, "registry.json")); !strings.Contains(string(b), `"schema":2`) {
		t.Fatalf("forced restore: %s", b)
	}
}

func TestRefusesWhileServerRuns(t *testing.T) {
	s := newScratch(t)
	r := s.create(t, nil)
	write(t, filepath.Join(s.State, "registry.json"), `{"schema":1,"sessions":[{"id":"live"}]}`, 0o600)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable) // even an unwell server is a running one
	}))
	url := srv.URL + "/health"

	_, err := s.restore(r.Path, func(o *RestoreOptions) { o.HealthURL = url })
	if !errors.Is(err, ErrServerRunning) {
		t.Fatalf("got %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(s.State, "registry.json")); !strings.Contains(string(b), "live") {
		t.Fatal("restore touched a running server's state")
	}
	// A dry run may look, and says so.
	res, err := s.restore(r.Path, func(o *RestoreOptions) { o.HealthURL, o.DryRun = url, true })
	if err != nil || len(res.Warnings) == 0 {
		t.Fatalf("dry run: %v %v", res, err)
	}
	srv.Close()
	if _, err := s.restore(r.Path, func(o *RestoreOptions) { o.HealthURL = url }); err != nil {
		t.Fatalf("after the server stopped: %v", err)
	}
}

func TestDryRunChangesNothing(t *testing.T) {
	s := newScratch(t)
	r := s.create(t, nil)
	write(t, filepath.Join(s.State, "auth.json"), `{"schema":1,"secret":"NEW"}`, 0o600)
	write(t, filepath.Join(s.Config, "agents", "extra.json"), "{}", 0o644)
	os.Remove(filepath.Join(s.State, "machines.json"))
	before := s.tree(t)
	res, err := s.restore(r.Path, func(o *RestoreOptions) { o.DryRun = true })
	if err != nil {
		t.Fatal(err)
	}
	equalMaps(t, s.tree(t), before)
	acts := map[string]string{}
	for _, c := range res.Changes {
		rel, _ := filepath.Rel(filepath.Dir(s.State), c.Path)
		acts[rel] = c.Action
	}
	for p, want := range map[string]string{"state/auth.json": "replace", "state/machines.json": "create", "state/registry.json": "same", "config/agents/extra.json": "remove"} {
		if acts[p] != want {
			t.Errorf("%s: %q, want %q (all: %v)", p, acts[p], want, acts)
		}
	}
	if res.Aside != "" {
		t.Error("a dry run made an aside folder")
	}
}

func TestRetention(t *testing.T) {
	s := newScratch(t)
	write(t, filepath.Join(s.backups, "keep-me.txt"), "mine", 0o600)
	t0 := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	var last *Result
	for i := 0; i < 12; i++ {
		at := t0.Add(time.Duration(i) * time.Minute)
		last = s.create(t, func(o *Options) { o.Now = func() time.Time { return at } })
	}
	if len(last.Pruned) != 1 {
		t.Errorf("last run pruned %v", last.Pruned)
	}
	ents, _ := os.ReadDir(s.backups)
	var names []string
	for _, e := range ents {
		names = append(names, e.Name())
	}
	if len(names) != 11 { // 10 archives and the foreign file
		t.Fatalf("%d entries: %v", len(names), names)
	}
	if names[0] != "keep-me.txt" || names[1] != NamePrefix+"20261212T100200.000Z"+NameSuffix {
		t.Fatalf("kept the wrong ones: %v", names)
	}
	// --out elsewhere: no retention there.
	out := filepath.Join(t.TempDir(), "x.tar.gz")
	if r := s.create(t, func(o *Options) { o.Out = out }); r.Path != out || len(r.Pruned) != 0 {
		t.Fatalf("--out: %+v", r)
	}
	if _, err := Create(Options{Paths: s.Paths, Out: out, Schemas: schemas}); err == nil {
		t.Fatal("overwrote an existing archive")
	}
}

func TestModes(t *testing.T) {
	s := newScratch(t)
	os.MkdirAll(s.backups, 0o755)
	r := s.create(t, nil)
	mode := func(p string) fs.FileMode {
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		return fi.Mode().Perm()
	}
	if m := mode(r.Path); m != 0o600 {
		t.Errorf("archive mode %o", m)
	}
	if m := mode(s.backups); m != 0o700 {
		t.Errorf("backups folder mode %o", m)
	}
	write(t, filepath.Join(s.State, "auth.json"), `{"schema":1}`, 0o644)
	res, err := s.restore(r.Path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if m := mode(filepath.Join(s.State, "auth.json")); m != 0o600 {
		t.Errorf("restored auth.json mode %o", m)
	}
	if m := mode(res.Aside); m != 0o700 {
		t.Errorf("aside folder mode %o", m)
	}
	if m := mode(filepath.Join(s.Config, "agents", "claude.json")); m != 0o644 {
		t.Errorf("agent file mode %o", m)
	}
	// No staging folder is left behind.
	ents, _ := os.ReadDir(s.State)
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".restore-staging-") {
			t.Errorf("left %s", e.Name())
		}
	}
}

// A JSON state file that does not parse is archived from its .prev, and
// the disk is left as it was (recovery is the server's job).
func TestCorruptStateFileUsesPrev(t *testing.T) {
	s := newScratch(t)
	write(t, filepath.Join(s.State, "registry.json"), `{"schema":1,"sess`, 0o600)
	r := s.create(t, nil)
	if len(r.Manifest.Notes) == 0 {
		t.Error("no note about the corrupt file")
	}
	if b, _ := os.ReadFile(filepath.Join(s.State, "registry.json")); string(b) != `{"schema":1,"sess` {
		t.Error("backup touched the state folder")
	}
}

func TestSnapshotAndRestore(t *testing.T) {
	s := newScratch(t)
	os.Remove(filepath.Join(s.State, "machines.json"))
	dir, err := Snapshot(s.State, "1.4.0")
	if err != nil {
		t.Fatal(err)
	}
	if dir != filepath.Join(s.State, "backups", "pre-1.4.0") {
		t.Fatalf("dir %s", dir)
	}
	for _, n := range []string{"registry.json", "registry.json.prev", "auth.json", "snapshot.json"} {
		fi, err := os.Stat(filepath.Join(dir, n))
		if err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %v", n, fi, err)
		}
	}
	if fi, _ := os.Stat(dir); fi.Mode().Perm() != 0o700 {
		t.Errorf("snapshot dir mode %o", fi.Mode().Perm())
	}
	info, err := ReadSnapshot(dir)
	if err != nil || info.Version != "1.4.0" || info.Schemas["registry.json"] != 1 {
		t.Fatalf("info %+v %v", info, err)
	}
	if _, had := info.Schemas["machines.json"]; had {
		t.Error("machines.json was absent")
	}
	before := map[string]string{}
	for _, n := range []string{"registry.json", "registry.json.prev", "auth.json"} {
		b, _ := os.ReadFile(filepath.Join(s.State, n))
		before[n] = string(b)
	}

	// The new build migrates and creates.
	fsutil.WriteStateFile(filepath.Join(s.State, "registry.json"), []byte(`{"schema":2}`))
	fsutil.WriteStateFile(filepath.Join(s.State, "auth.json"), []byte(`{"schema":2}`))
	fsutil.WriteStateFile(filepath.Join(s.State, "machines.json"), []byte(`{"schema":2,"machines":[]}`))

	if err := RestoreSnapshot(s.State, dir); err != nil {
		t.Fatal(err)
	}
	for n, want := range before {
		if b, _ := os.ReadFile(filepath.Join(s.State, n)); string(b) != want {
			t.Errorf("%s: %s, want %s", n, b, want)
		}
	}
	if _, err := os.Stat(filepath.Join(s.State, "machines.json")); !errors.Is(err, fs.ErrNotExist) {
		t.Error("machines.json the new build made is still there")
	}
	m, _ := filepath.Glob(filepath.Join(s.State, "machines.json.rolledback-*"))
	if len(m) != 1 {
		t.Errorf("rolledback: %v", m)
	}
	if _, err := Snapshot(s.State, "../x"); err == nil {
		t.Error("a bad version named a folder")
	}
}

// Anything listening on the address counts, TLS or not.
func TestServerAnswersPlainListener(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler()) // plain HTTP
	if !ServerAnswers("https://" + srv.Listener.Addr().String() + "/health") {
		t.Error("a plain listener was not noticed")
	}
	addr := srv.Listener.Addr().String()
	srv.Close()
	if ServerAnswers("https://" + addr + "/health") {
		t.Error("a closed port answered")
	}
}

func TestSSHGenerationExcluded(t *testing.T) {
	s := newScratch(t)
	write(t, filepath.Join(s.State, "ssh", "generation", "id_ed25519"), "synthetic", 0600)
	for _, include := range []bool{false, true} {
		r := s.create(t, func(o *Options) { o.IncludeSecrets = include })
		for name := range entries(t, r.Path) {
			if strings.Contains(name, "/ssh/") {
				t.Fatal(name)
			}
		}
	}
}
