package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"switchboard/internal/auth"
	"switchboard/internal/distupdate"
	"switchboard/internal/version"
)

// Every test here runs on temp folders, a local feed signed with a
// throwaway key, and fakes for launchd, processes and the clock.

const (
	oldVer, oldBuild = "0.1.0", 155
	newVer, newBuild = "0.2.0", 170
	commit           = "0123456789abcdef0123456789abcdef01234567"
)

var owner = auth.Caller{Role: auth.Owner, Device: "d1", Name: "iPhone"}

// ---- fakes ----

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newClock() *fakeClock { return &fakeClock{now: time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)} }

func (c *fakeClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now }
func (c *fakeClock) Sleep(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
	return nil
}

type fakeSystem struct {
	mu       sync.Mutex
	managed  error
	alive    map[int]bool
	signals  []string
	starts   int
	spawned  [][]string
	nextPID  int
	spawnErr error
}

func newSystem() *fakeSystem { return &fakeSystem{alive: map[int]bool{}, nextPID: 9000} }

func (f *fakeSystem) Managed() error { return f.managed }
func (f *fakeSystem) StartService() error {
	f.mu.Lock()
	f.starts++
	f.mu.Unlock()
	return nil
}
func (f *fakeSystem) Alive(pid int) bool { f.mu.Lock(); defer f.mu.Unlock(); return f.alive[pid] }
func (f *fakeSystem) Signal(pid int, sig syscall.Signal) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.signals = append(f.signals, sig.String())
	delete(f.alive, pid) // it obeys
	return nil
}
func (f *fakeSystem) SpawnGuard(bin string, args []string, logFile string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.spawnErr != nil {
		return 0, f.spawnErr
	}
	f.spawned = append(f.spawned, append([]string{bin}, args...))
	f.nextPID++
	f.alive[f.nextPID] = true
	return f.nextPID, nil
}

// ---- the feed ----

type feed struct {
	priv  ed25519.PrivateKey
	pub   ed25519.PublicKey
	mu    sync.Mutex
	files map[string][]byte
}

func newFeed() *feed {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	return &feed{priv: priv, pub: pub, files: map[string][]byte{}}
}

// Serve both origins in memory. Match the full URL so a download from
// the wrong host fails even if the path is correct.
func (f *feed) RoundTrip(r *http.Request) (*http.Response, error) {
	f.mu.Lock()
	b, ok := f.files[r.URL.String()]
	f.mu.Unlock()
	w := httptest.NewRecorder()
	if !ok {
		http.NotFound(w, r)
	} else {
		w.Write(b)
	}
	return w.Result(), nil
}

const stableManifest = "https://dist.thenets.org/switchboard/stable/manifest.json"

func (f *feed) sign(b []byte) string {
	return base64.StdEncoding.EncodeToString(ed25519.Sign(f.priv, b))
}

func compatFor(ver string, build int) Compat {
	return Compat{Format: 1, Version: ver, Build: build, Commit: commit, API: 1, NodeProto: 1, MinNodeProto: 0,
		RelayProto: 1, Schema: 1, MinFromVersion: "0.0.0"}
}

func tarball(t *testing.T, files map[string]string) []byte {
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		mode := int64(0o644)
		if strings.HasPrefix(name, "bin/") {
			mode = 0o755
		}
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: mode, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		tw.Write([]byte(body))
	}
	tw.Close()
	gz.Close()
	return b.Bytes()
}

// publish puts a release on stable: one tarball per platform/arch given.
func (f *feed) publish(t *testing.T, c Compat, plats [][2]string, edit func(name string, body []byte) []byte) {
	f.publishAt(t, stableManifest, c, plats, edit)
}

// GitHub serves the signed manifest, while its artifacts live on dist.
func (f *feed) publishGitHub(t *testing.T, repo string, c Compat, plats [][2]string) {
	f.publishAt(t, "https://github.com/"+repo+"/releases/latest/download/manifest.json", c, plats, nil)
}

func (f *feed) publishAt(t *testing.T, manifestPath string, c Compat, plats [][2]string, edit func(name string, body []byte) []byte) {
	cj, _ := json.Marshal(c)
	m := distupdate.Manifest{Schema: 1, App: App, Name: "Switchboard", Channel: "stable", Version: c.Version,
		Build: int64(c.Build), Commit: commit, Published: time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range plats {
		name := "switchboard-" + c.Version + "-" + p[0] + "-" + p[1] + ".tar.gz"
		body := tarball(t, map[string]string{"compat.json": string(cj), "bin/switchboard": "#!/bin/sh\necho new\n",
			"share/switchboard/sb-node/VERSION": c.Version + "\n"})
		sum := sha256.Sum256(body)
		url := "https://dist.thenets.org/switchboard/releases/" + c.Version + "/" + name
		served := body
		if edit != nil {
			served = edit(name, body)
		}
		f.files[url] = served
		m.Artifacts = append(m.Artifacts, distupdate.Artifact{Platform: distupdate.Platform(p[0]), Arch: distupdate.Arch(p[1]),
			Kind: "tar.gz", Name: name, URL: url, Size: int64(len(body)), SHA256: hex.EncodeToString(sum[:]), Signature: f.sign(body)})
	}
	b, _ := json.Marshal(m)
	f.files[manifestPath] = b
	f.files[manifestPath+".sig"] = []byte(f.sign(b) + "\n")
}

var allPlats = [][2]string{{"darwin", "arm64"}, {"darwin", "amd64"}, {"linux", "amd64"}, {"linux", "arm64"}}

// ---- an installed server ----

type env struct {
	t        *testing.T
	data     string
	state    string
	feed     *feed
	sys      *fakeSystem
	clock    *fakeClock
	selftest func(ctx context.Context, dir string, c Compat) error
	exits    int
	mu       sync.Mutex
}

// newEnv is a server installed as switchboard install leaves it:
// versions/0.1.0/bin/switchboard, current -> versions/0.1.0, and a state
// folder with a registry at schema 1.
func newEnv(t *testing.T) *env {
	root := t.TempDir()
	e := &env{t: t, data: filepath.Join(root, "data"), state: filepath.Join(root, "state"), feed: newFeed(),
		sys: newSystem(), clock: newClock()}
	bin := filepath.Join(e.data, "versions", oldVer, "bin", "switchboard")
	os.MkdirAll(filepath.Dir(bin), 0o755)
	os.WriteFile(bin, []byte("#!/bin/sh\necho old\n"), 0o755)
	if err := swapCurrent(e.data, filepath.Join(e.data, "versions", oldVer)); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(e.state, 0o700)
	os.WriteFile(filepath.Join(e.state, "registry.json"), []byte(`{"schema":1,"sessions":[]}`), 0o600)
	os.WriteFile(filepath.Join(e.state, "auth.json"), []byte(`{"schema":1}`), 0o600)
	e.selftest = func(context.Context, string, Compat) error { return nil }
	return e
}

func (e *env) running(ver string, build int) Running {
	return Running{Version: ver, Build: build, Commit: commit, API: 1, NodeProto: 1, MinNodeProto: 0, RelayProto: 1, Schema: 1}
}

func (e *env) updater(ver string, build int, policy string) *Updater {
	e.t.Helper()
	return e.configuredUpdater(ver, build, Config{Source: SourceDist, Policy: policy})
}

func (e *env) configuredUpdater(ver string, build int, config Config) *Updater {
	e.t.Helper()
	u, err := New(Options{
		DataDir: e.data, StateDir: e.state, Running: e.running(ver, build),
		Exe:      filepath.Join(e.data, "versions", ver, "bin", "switchboard"),
		Platform: "macos", Arch: "arm64",
		Config:    config,
		PublicKey: e.feed.pub, HTTP: &http.Client{Transport: e.feed}, System: e.sys, Clock: e.clock,
		Selftest: func(ctx context.Context, dir string, c Compat) error { return e.selftest(ctx, dir, c) },
		Exit: func() {
			e.mu.Lock()
			e.exits++
			e.mu.Unlock()
		},
		HealthWait: 60 * time.Second,
		Log:        slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return u
}

func (e *env) current() string {
	p, _ := os.Readlink(filepath.Join(e.data, "current"))
	return p
}

func (e *env) exitCount() int { e.mu.Lock(); defer e.mu.Unlock(); return e.exits }

// waitApply waits for the background apply to settle.
func waitApply(t *testing.T, u *Updater, e *env) Status {
	t.Helper()
	for i := 0; i < 500; i++ {
		st := u.Status(true)
		if st.Apply != nil && (st.Apply.State == "failed" || (st.Apply.State == "restarting" && e.exitCount() > 0)) {
			return st
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("apply did not settle: %+v", u.Status(true).Apply)
	return Status{}
}

func leftovers(t *testing.T, dir string) []string {
	ents, _ := os.ReadDir(filepath.Join(dir, "versions"))
	var out []string
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".") {
			out = append(out, e.Name())
		}
	}
	return out
}

// ---- checking ----

func TestNoReleaseIsNotAnError(t *testing.T) {
	e := newEnv(t)
	u := e.updater(oldVer, oldBuild, PolicyNotify)
	for i := 0; i < 3; i++ {
		st, err := u.Check(context.Background())
		if err != nil || !st.NoRelease || st.LastError != "" || st.Available != nil || st.LastCheck == nil {
			t.Fatalf("404 feed: %v %+v", err, st)
		}
	}
}

func TestStagesANewerBuild(t *testing.T) {
	e := newEnv(t)
	e.feed.publish(t, compatFor(newVer, newBuild), allPlats, nil)
	u := e.updater(oldVer, oldBuild, PolicyNotify)
	st, err := u.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if st.Available == nil || st.Available.Build != newBuild || st.Staged != newVer || st.Blocked != "" || st.Confirm == "" {
		t.Fatalf("%+v", st)
	}
	if u.Status(false).Confirm != "" {
		t.Fatal("a non-owner's status carries the confirm token")
	}
	if b, err := os.ReadFile(filepath.Join(e.data, "versions", newVer, "bin", "switchboard")); err != nil || !strings.Contains(string(b), "new") {
		t.Fatalf("staged binary: %v", err)
	}
	if fi, _ := os.Stat(filepath.Join(e.data, "versions", newVer, "bin", "switchboard")); fi.Mode()&0o111 == 0 {
		t.Fatal("staged binary is not executable")
	}
	if l := leftovers(t, e.data); len(l) != 0 {
		t.Fatalf("left %v", l)
	}
	if e.current() != filepath.Join("versions", oldVer) {
		t.Fatal("a check swapped current")
	}
	// A second check keeps the token: the card stays valid.
	st2, _ := u.Check(context.Background())
	if st2.Confirm != st.Confirm {
		t.Fatal("the token changed for the same build")
	}
	// Builds decide: a "newer" version string with an older build is not an update.
	e2 := newEnv(t)
	e2.feed.publish(t, compatFor("9.9.9", oldBuild-1), allPlats, nil)
	if st, _ := e2.updater(oldVer, oldBuild, PolicyNotify).Check(context.Background()); st.Available != nil {
		t.Fatalf("an older build was offered: %+v", st.Available)
	}
}

func TestSignatureFailure(t *testing.T) {
	e := newEnv(t)
	e.feed.publish(t, compatFor(newVer, newBuild), allPlats, nil)
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	b := e.feed.files[stableManifest]
	e.feed.files[stableManifest+".sig"] = []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(other, b)))
	u := e.updater(oldVer, oldBuild, PolicyNotify)
	st, err := u.Check(context.Background())
	if !errors.Is(err, distupdate.ErrBadSignature) || st.Available != nil || !strings.Contains(st.LastError, "bad signature") {
		t.Fatalf("%v %+v", err, st)
	}
	if _, err := os.Stat(filepath.Join(e.data, "versions", newVer)); err == nil {
		t.Fatal("staged from an unsigned manifest")
	}
}

func TestHashMismatch(t *testing.T) {
	e := newEnv(t)
	e.feed.publish(t, compatFor(newVer, newBuild), allPlats, func(name string, b []byte) []byte {
		c := append([]byte(nil), b...)
		c[len(c)/2] ^= 0xff
		return c
	})
	u := e.updater(oldVer, oldBuild, PolicyNotify)
	st, err := u.Check(context.Background())
	if err == nil || !strings.Contains(err.Error(), "sha256") || st.Confirm != "" {
		t.Fatalf("%v %+v", err, st)
	}
	if _, err := os.Stat(filepath.Join(e.data, "versions", newVer)); err == nil {
		t.Fatal("staged a tampered file")
	}
	if l := leftovers(t, e.data); len(l) != 0 {
		t.Fatalf("left %v", l)
	}
}

func TestWrongArch(t *testing.T) {
	e := newEnv(t)
	e.feed.publish(t, compatFor(newVer, newBuild), [][2]string{{"linux", "amd64"}, {"darwin", "amd64"}}, nil)
	st, err := e.updater(oldVer, oldBuild, PolicyNotify).Check(context.Background())
	if err != nil || st.Available == nil || !strings.Contains(st.Blocked, "no build for macos/arm64") || st.Confirm != "" || st.Staged != "" {
		t.Fatalf("%v %+v", err, st)
	}
}

func TestCompatMismatchRefused(t *testing.T) {
	e := newEnv(t)
	c := compatFor(newVer, newBuild+1) // the tarball says another build than the manifest
	cj, _ := json.Marshal(c)
	e.feed.publish(t, compatFor(newVer, newBuild), allPlats, nil)
	// Re-sign a tarball whose compat.json lies, as a compromised build might.
	body := tarball(t, map[string]string{"compat.json": string(cj), "bin/switchboard": "x"})
	var m distupdate.Manifest
	json.Unmarshal(e.feed.files[stableManifest], &m)
	sum := sha256.Sum256(body)
	for i := range m.Artifacts {
		a := &m.Artifacts[i]
		e.feed.files[a.URL] = body
		a.Size, a.SHA256, a.Signature = int64(len(body)), hex.EncodeToString(sum[:]), e.feed.sign(body)
	}
	b, _ := json.Marshal(m)
	e.feed.files[stableManifest] = b
	e.feed.files[stableManifest+".sig"] = []byte(e.feed.sign(b))
	st, err := e.updater(oldVer, oldBuild, PolicyNotify).Check(context.Background())
	if err == nil || !strings.Contains(err.Error(), "compat.json says") || st.Confirm != "" {
		t.Fatalf("%v %+v", err, st)
	}
}

func TestCompatBlocks(t *testing.T) {
	run := Running{Version: oldVer, Build: oldBuild, API: 1, NodeProto: 2, MinNodeProto: 1, RelayProto: 1, Schema: 2}
	base := Compat{Format: 1, Version: newVer, Build: newBuild, API: 1, NodeProto: 2, MinNodeProto: 1, RelayProto: 1, Schema: 2}
	for _, c := range []struct {
		name  string
		edit  func(*Compat)
		block string
		warn  string
	}{
		{"fine", func(*Compat) {}, "", ""},
		{"min_from_build", func(c *Compat) { c.MinFromBuild, c.MinFromVersion = 160, "0.1.5" }, "needs build 160 (0.1.5) or newer to update from, and this server is build 155", ""},
		{"schema lower", func(c *Compat) { c.Schema = 1 }, "state schema 1, older than this server's 2", ""},
		{"schema higher", func(c *Compat) { c.Schema = 3 }, "", "migrates the state from schema 2 to 3"},
		{"node proto older", func(c *Compat) { c.NodeProto, c.MinNodeProto = 1, 0 }, "sb-node protocol up to 1, and the remote machines run 2", ""},
		{"node proto too new", func(c *Compat) { c.NodeProto, c.MinNodeProto = 4, 3 }, "needs sb-node protocol 3 or newer", ""},
		{"api", func(c *Compat) { c.API = 2 }, "", "HTTP API changes from 1 to 2"},
		{"relay", func(c *Compat) { c.RelayProto = 2 }, "", "make agent-images"},
		{"format", func(c *Compat) { c.Format = 2 }, "format 2", ""},
	} {
		cp := base
		c.edit(&cp)
		blocked, warns := Evaluate(cp, run)
		if (c.block == "") != (blocked == "") || !strings.Contains(blocked, c.block) {
			t.Errorf("%s: blocked %q", c.name, blocked)
		}
		if c.warn != "" && !strings.Contains(strings.Join(warns, "|"), c.warn) {
			t.Errorf("%s: warnings %q", c.name, warns)
		}
	}
	// Blocked end to end: no confirm token, Apply refused.
	e := newEnv(t)
	c := compatFor(newVer, newBuild)
	c.MinFromBuild = 160
	e.feed.publish(t, c, allPlats, nil)
	u := e.updater(oldVer, oldBuild, PolicyNotify)
	st, _ := u.Check(context.Background())
	if !strings.Contains(st.Blocked, "build 160") || st.Confirm != "" {
		t.Fatalf("%+v", st)
	}
	if _, err := u.Apply(owner, "anything", 0); err == nil {
		t.Fatal("a blocked update applied")
	}
}

func TestUnsafeTarballRefused(t *testing.T) {
	dir := t.TempDir()
	for name, hdr := range map[string]*tar.Header{
		"escape":   {Name: "../evil", Mode: 0o644, Typeflag: tar.TypeReg},
		"absolute": {Name: "/etc/evil", Mode: 0o644, Typeflag: tar.TypeReg},
		"symlink":  {Name: "bin/link", Linkname: "/bin/sh", Typeflag: tar.TypeSymlink},
	} {
		var b bytes.Buffer
		gz := gzip.NewWriter(&b)
		tw := tar.NewWriter(gz)
		tw.WriteHeader(hdr)
		tw.Close()
		gz.Close()
		f := filepath.Join(dir, name+".tar.gz")
		os.WriteFile(f, b.Bytes(), 0o600)
		out := filepath.Join(dir, name)
		os.Mkdir(out, 0o755)
		if err := extract(f, out); err == nil {
			t.Errorf("%s: extracted", name)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "evil")); err == nil {
		t.Fatal("wrote outside")
	}
}

// ---- applying ----

func TestOnlyTheOwnerApplies(t *testing.T) {
	e := newEnv(t)
	e.feed.publish(t, compatFor(newVer, newBuild), allPlats, nil)
	u := e.updater(oldVer, oldBuild, PolicyNotify)
	st, _ := u.Check(context.Background())
	for _, by := range []auth.Caller{
		{Role: auth.Main, Name: "main session", Device: "d2"},
		{Role: auth.Agent, Name: "agent s1", Session: "s1"},
		{Role: auth.Owner, Name: "no device"},
		{},
	} {
		if _, err := u.Apply(by, st.Confirm, 0); !errors.Is(err, ErrNotOwner) {
			t.Fatalf("%+v: %v", by, err)
		}
	}
	if _, err := u.Apply(owner, "u170-wrong", 0); !errors.Is(err, ErrBadConfirm) {
		t.Fatalf("bad confirm: %v", err)
	}
	e.sys.managed = errors.New("started by hand")
	if _, err := u.Apply(owner, st.Confirm, 0); !errors.Is(err, ErrNotManaged) {
		t.Fatalf("not managed: %v", err)
	}
	if u.Applying() || e.current() != filepath.Join("versions", oldVer) {
		t.Fatal("something was applied")
	}
}

func TestAppTooOld(t *testing.T) {
	e := newEnv(t)
	c := compatFor(newVer, newBuild)
	c.MinAppBuild = 40
	e.feed.publish(t, c, allPlats, nil)
	u := e.updater(oldVer, oldBuild, PolicyNotify)
	st, _ := u.Check(context.Background())
	if st.Available.MinAppBuild != 40 {
		t.Fatalf("%+v", st.Available)
	}
	for _, b := range []int{0, 39} {
		if _, err := u.Apply(owner, st.Confirm, b); !errors.Is(err, ErrAppTooOld) {
			t.Fatalf("app build %d: %v", b, err)
		}
	}
	if _, err := u.Apply(owner, st.Confirm, 40); err != nil {
		t.Fatal(err)
	}
	waitApply(t, u, e)
}

func TestSelftestFailureDoesNotSwap(t *testing.T) {
	e := newEnv(t)
	e.feed.publish(t, compatFor(newVer, newBuild), allPlats, nil)
	e.selftest = func(context.Context, string, Compat) error { return errors.New("serve exited: boom") }
	u := e.updater(oldVer, oldBuild, PolicyNotify)
	st, _ := u.Check(context.Background())
	if _, err := u.Apply(owner, st.Confirm, 0); err != nil {
		t.Fatal(err)
	}
	st = waitApply(t, u, e)
	if st.Apply.State != "failed" || !strings.Contains(st.Apply.Detail, "selftest") || !strings.Contains(st.Apply.Detail, "boom") {
		t.Fatalf("%+v", st.Apply)
	}
	if e.current() != filepath.Join("versions", oldVer) || e.exitCount() != 0 || len(e.sys.spawned) != 0 {
		t.Fatal("swapped, exited or guarded after a failed selftest")
	}
	if j, _ := ReadJournal(filepath.Join(e.state, "update")); j != nil {
		t.Fatalf("journal left: %+v", j)
	}
	if r, _ := readResult(filepath.Join(e.state, "update")); r == nil || r.State != "failed" {
		t.Fatalf("result: %+v", r)
	}
	// It can be tried again.
	if st := u.Status(true); st.Confirm == "" {
		t.Fatal("no confirm after a failed apply")
	}
}

// apply runs a successful apply up to the old server's exit.
func applyToExit(t *testing.T, e *env) *Journal {
	t.Helper()
	e.feed.publish(t, compatFor(newVer, newBuild), allPlats, nil)
	u := e.updater(oldVer, oldBuild, PolicyNotify)
	st, _ := u.Check(context.Background())
	if _, err := u.Apply(owner, st.Confirm, 0); err != nil {
		t.Fatal(err)
	}
	if st := waitApply(t, u, e); st.Apply.State != "restarting" {
		t.Fatalf("%+v", st.Apply)
	}
	j, err := ReadJournal(filepath.Join(e.state, "update"))
	if err != nil || j == nil || j.Phase != PhaseSwapped {
		t.Fatalf("journal: %v %+v", err, j)
	}
	return j
}

func TestSuccessfulApply(t *testing.T) {
	e := newEnv(t)
	j := applyToExit(t, e)
	if e.current() != filepath.Join("versions", newVer) || e.exitCount() != 1 {
		t.Fatalf("current %s, exits %d", e.current(), e.exitCount())
	}
	// The guard is the old binary.
	if len(e.sys.spawned) != 1 || e.sys.spawned[0][0] != filepath.Join(e.data, "versions", oldVer, "bin", "switchboard") || e.sys.spawned[0][1] != "update-guard" {
		t.Fatalf("guard: %v", e.sys.spawned)
	}
	if _, err := os.Stat(filepath.Join(j.Snapshot, "registry.json")); err != nil {
		t.Fatalf("no snapshot: %v", err)
	}
	// The new build starts: Recover, then healthy.
	nu := e.updater(newVer, newBuild, PolicyNotify)
	if err := nu.Recover(); err != nil {
		t.Fatal(err)
	}
	if len(e.sys.spawned) != 1 {
		t.Fatal("a second guard while the first lives")
	}
	nu.ConfirmHealthy(context.Background(), func(context.Context) (bool, string) { return true, "" })
	// The guard sees the marker and commits.
	if err := Guard(context.Background(), GuardOptions{StateDir: e.state, DataDir: e.data, System: e.sys, Clock: e.clock}); err != nil {
		t.Fatal(err)
	}
	r, _ := readResult(filepath.Join(e.state, "update"))
	if r == nil || r.State != "done" || r.ToBuild != newBuild {
		t.Fatalf("result: %+v", r)
	}
	if j, _ := ReadJournal(filepath.Join(e.state, "update")); j != nil || e.current() != filepath.Join("versions", newVer) {
		t.Fatal("not committed")
	}
	if e.sys.starts == 0 {
		t.Fatal("the guard never asked launchd to start the server")
	}
}

func TestFailedHealthRollsBack(t *testing.T) {
	e := newEnv(t)
	orig, _ := os.ReadFile(filepath.Join(e.state, "registry.json"))
	applyToExit(t, e)
	// The new build starts and migrates the state to schema 2, but never
	// gets healthy.
	nu := e.updater(newVer, newBuild, PolicyNotify)
	if err := nu.Recover(); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(e.state, "registry.json"), []byte(`{"schema":2,"sessions":[],"new":true}`), 0o600)
	newPID := 4242
	e.sys.alive[newPID] = true
	os.WriteFile(filepath.Join(e.state, "update", pidFile), []byte("4242\n"), 0o600)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	nu.ConfirmHealthy(ctx, func(context.Context) (bool, string) { return false, "tick: the watcher loop is not running" })

	if err := Guard(ctx, GuardOptions{StateDir: e.state, DataDir: e.data, System: e.sys, Clock: e.clock}); err != nil {
		t.Fatal(err)
	}
	if e.current() != filepath.Join("versions", oldVer) {
		t.Fatalf("current %s after the rollback", e.current())
	}
	if e.sys.alive[newPID] || !strings.Contains(strings.Join(e.sys.signals, ","), "terminated") {
		t.Fatalf("the new server was not stopped: %v", e.sys.signals)
	}
	j, _ := ReadJournal(filepath.Join(e.state, "update"))
	if j == nil || j.Phase != PhaseRollback || !strings.Contains(j.Reason, "not healthy within 1m0s") || !strings.Contains(j.Reason, "tick") {
		t.Fatalf("journal: %+v", j)
	}
	// The old build starts: it restores the snapshot (the schema moved)
	// and records the result.
	ou := e.updater(oldVer, oldBuild, PolicyNotify)
	if err := ou.Recover(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(e.state, "registry.json")); !bytes.Equal(b, orig) {
		t.Fatalf("registry not restored: %s", b)
	}
	st := ou.Status(true)
	if st.Apply == nil || st.Apply.State != "rolled_back" || !strings.Contains(st.Apply.Detail, "restored from the snapshot") {
		t.Fatalf("%+v", st.Apply)
	}
	if j, _ := ReadJournal(filepath.Join(e.state, "update")); j != nil {
		t.Fatal("journal left")
	}
}

func TestRollbackKeepsStateWhenSchemaDidNotMove(t *testing.T) {
	e := newEnv(t)
	applyToExit(t, e)
	// The new build wrote a newer registry, same schema: it is kept.
	os.WriteFile(filepath.Join(e.state, "registry.json"), []byte(`{"schema":1,"sessions":[1]}`), 0o600)
	if err := Guard(context.Background(), GuardOptions{StateDir: e.state, DataDir: e.data, System: e.sys, Clock: e.clock}); err != nil {
		t.Fatal(err)
	}
	ou := e.updater(oldVer, oldBuild, PolicyNotify)
	if err := ou.Recover(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(e.state, "registry.json")); !strings.Contains(string(b), "[1]") {
		t.Fatalf("registry replaced: %s", b)
	}
	if st := ou.Status(true); st.Apply.State != "rolled_back" || !strings.Contains(st.Apply.Detail, "it never started") {
		t.Fatalf("%+v", st.Apply)
	}
}

func TestCrashMidApplyRecovers(t *testing.T) {
	// The old server swapped current and died before it wrote "swapped"
	// or started a guard: the new build, starting, takes it from there.
	e := newEnv(t)
	applyToExit(t, e)
	dir := filepath.Join(e.state, "update")
	j, _ := ReadJournal(dir)
	j.Phase, j.GuardPID = PhasePrepared, 0
	writeJournal(dir, j)
	e.sys.spawned = nil
	nu := e.updater(newVer, newBuild, PolicyNotify)
	if err := nu.Recover(); err != nil {
		t.Fatal(err)
	}
	j, _ = ReadJournal(dir)
	if j.Phase != PhaseSwapped || j.GuardPID == 0 || len(e.sys.spawned) != 1 ||
		e.sys.spawned[0][0] != filepath.Join(e.data, "versions", oldVer, "bin", "switchboard") {
		t.Fatalf("journal %+v, spawned %v", j, e.sys.spawned)
	}
	if readPID(dir) != os.Getpid() {
		t.Fatal("no pid for the guard")
	}

	// The old server died before the swap: its next start records a
	// failure and nothing changed.
	e2 := newEnv(t)
	applyToExit(t, e2)
	dir2 := filepath.Join(e2.state, "update")
	j2, _ := ReadJournal(dir2)
	j2.Phase = PhasePrepared
	writeJournal(dir2, j2)
	swapCurrent(e2.data, j2.From.Dir)
	ou := e2.updater(oldVer, oldBuild, PolicyNotify)
	if err := ou.Recover(); err != nil {
		t.Fatal(err)
	}
	if st := ou.Status(true); st.Apply.State != "failed" || !strings.Contains(st.Apply.Detail, "interrupted before the switch") {
		t.Fatalf("%+v", st.Apply)
	}
	if j, _ := ReadJournal(dir2); j != nil || e2.current() != filepath.Join("versions", oldVer) {
		t.Fatal("not recovered")
	}

	// The guard decided to roll back and died before swapping: the new
	// build, starting, swaps back and asks to be restarted.
	e3 := newEnv(t)
	applyToExit(t, e3)
	dir3 := filepath.Join(e3.state, "update")
	j3, _ := ReadJournal(dir3)
	j3.Phase, j3.Reason = PhaseRollback, "not healthy"
	writeJournal(dir3, j3)
	if err := e3.updater(newVer, newBuild, PolicyNotify).Recover(); !errors.Is(err, ErrRestartNeeded) {
		t.Fatalf("new build in a rollback: %v", err)
	}
	if e3.current() != filepath.Join("versions", oldVer) {
		t.Fatal("not swapped back")
	}
	if err := e3.updater(oldVer, oldBuild, PolicyNotify).Recover(); err != nil {
		t.Fatal(err)
	}
	if r, _ := readResult(dir3); r.State != "rolled_back" {
		t.Fatalf("%+v", r)
	}
}

func TestGuardSpawnFailureUndoesTheSwap(t *testing.T) {
	e := newEnv(t)
	e.feed.publish(t, compatFor(newVer, newBuild), allPlats, nil)
	e.sys.spawnErr = errors.New("no fork")
	u := e.updater(oldVer, oldBuild, PolicyNotify)
	st, _ := u.Check(context.Background())
	u.Apply(owner, st.Confirm, 0)
	st = waitApply(t, u, e)
	if st.Apply.State != "failed" || !strings.Contains(st.Apply.Detail, "guard") || e.current() != filepath.Join("versions", oldVer) || e.exitCount() != 0 {
		t.Fatalf("%+v current %s", st.Apply, e.current())
	}
}

// ---- policy ----

func TestNotifyNeverAppliesByItself(t *testing.T) {
	e := newEnv(t)
	e.feed.publish(t, compatFor(newVer, newBuild), allPlats, nil)
	u := e.updater(oldVer, oldBuild, PolicyNotify)
	ctx, cancel := context.WithCancel(context.Background())
	// Run checks on the fake clock; let it go round many times (days).
	done := make(chan struct{})
	go func() { u.Run(ctx); close(done) }()
	for e.clock.Now().Before(newClock().Now().Add(30 * 24 * time.Hour)) {
		time.Sleep(time.Millisecond)
	}
	cancel()
	<-done
	st := u.Status(true)
	if st.Available == nil || st.Confirm == "" {
		t.Fatalf("not offered: %+v", st)
	}
	if u.Applying() || st.Apply != nil || e.exitCount() != 0 || e.current() != filepath.Join("versions", oldVer) || len(e.sys.spawned) != 0 {
		t.Fatalf("notify applied: %+v", st.Apply)
	}
	if j, _ := ReadJournal(filepath.Join(e.state, "update")); j != nil {
		t.Fatal("journal written")
	}
}

func TestAutoPolicyApplies(t *testing.T) {
	e := newEnv(t)
	e.feed.publish(t, compatFor(newVer, newBuild), allPlats, nil)
	u := e.updater(oldVer, oldBuild, PolicyAuto)
	if _, err := u.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	waitApply(t, u, e)
	if e.current() != filepath.Join("versions", newVer) {
		t.Fatal("auto did not apply")
	}
}

func TestConfig(t *testing.T) {
	dir := t.TempDir()
	c, err := LoadConfig(filepath.Join(dir, "none.json"))
	if err != nil || c.Policy != PolicyNotify || c.Channel != "stable" || c.Source != SourceDist || c.Feed != DefaultFeed ||
		c.GitHub != DefaultGitHub || c.interval() != 6*time.Hour || !c.selftestServe() {
		t.Fatalf("%v %+v", err, c)
	}
	if u, err := c.ManifestURL(); err != nil || u != stableManifest {
		t.Fatalf("default manifest: %q %v", u, err)
	}
	// Explicit legacy GitHub settings survive the default change.
	c.Source, c.Repo = SourceGitHub, "thenets/switchboard"
	if u, err := c.ManifestURL(); err != nil || u != "https://github.com/thenets/switchboard/releases/latest/download/manifest.json" {
		t.Fatalf("github manifest: %q %v", u, err)
	}
	c.Repo = "CHANGEME/switchboard"
	if _, err := c.ManifestURL(); !errors.Is(err, ErrNoFeed) {
		t.Fatalf("placeholder repo: %v", err)
	}
	// dist stays a feed: naming one picks it, and it alone has beta.
	p := filepath.Join(dir, "u.json")
	os.WriteFile(p, []byte(`{"feed":"https://dist.example","channel":"beta"}`), 0o600)
	if c, err := LoadConfig(p); err != nil || c.Source != SourceDist {
		t.Fatalf("feed alone: %v %+v", err, c)
	} else if u, _ := c.ManifestURL(); u != "https://dist.example/switchboard/beta/manifest.json" {
		t.Fatalf("dist manifest: %q", u)
	}
	os.WriteFile(p, []byte(`{"source":"dist"}`), 0o600)
	if c, err := LoadConfig(p); err != nil || c.Feed != DefaultFeed {
		t.Fatalf("source dist: %v %+v", err, c)
	}
	for _, explicit := range []string{`{"source":"github","repo":"thenets/switchboard"}`, `{"repo":"thenets/switchboard"}`, `{"github":"https://github.example","repo":"thenets/switchboard"}`} {
		os.WriteFile(p, []byte(explicit), 0o600)
		if c, err := LoadConfig(p); err != nil || c.Source != SourceGitHub {
			t.Fatalf("legacy explicit feed %s: %v %+v", explicit, err, c)
		}
	}
	if err := os.WriteFile(p, []byte(`{"channel":"beta","policy":"auto"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if c, err := LoadConfig(p); err != nil || c.Source != SourceDist || c.Channel != "beta" || c.Policy != PolicyAuto {
		t.Fatalf("preserving channel and policy: %v %+v", err, c)
	}
	for _, bad := range []string{`{"source":"github","channel":"beta"}`, `{"source":"ftp"}`, `{"repo":"no-slash"}`} {
		os.WriteFile(p, []byte(bad), 0o600)
		if _, err := LoadConfig(p); err == nil {
			t.Fatalf("%s accepted", bad)
		}
	}
	// Checks off: the setting the install docs name.
	os.WriteFile(p, []byte(`{"policy":"off"}`), 0o600)
	if c, err := LoadConfig(p); err != nil || c.Policy != PolicyOff {
		t.Fatalf("policy off: %v %+v", err, c)
	}
	os.WriteFile(p, []byte(`{"policy":"yolo"}`), 0o600)
	if c, err := LoadConfig(p); err == nil || c.Policy != PolicyNotify {
		t.Fatalf("bad policy: %v %+v", err, c)
	}
	os.WriteFile(p, []byte(`{"channel":"beta","interval":"1m"}`), 0o600)
	if _, err := LoadConfig(p); err == nil {
		t.Fatal("1m interval accepted")
	}
}

func TestHealthRule(t *testing.T) {
	var h HealthReport
	json.Unmarshal([]byte(`{"ok":false,"build":170,"checks":[{"name":"serving","ok":true},{"name":"docker","ok":false,"detail":"colima"}]}`), &h)
	if ok, why := h.Healthy(); !ok {
		t.Fatalf("docker down blocked the commit: %s", why)
	}
	json.Unmarshal([]byte(`{"ok":false,"build":170,"checks":[{"name":"tick","ok":false,"detail":"stuck"}]}`), &h)
	if ok, why := h.Healthy(); ok || !strings.Contains(why, "stuck") {
		t.Fatal("a stuck tick passed")
	}
}

// ---- the GitHub Releases feed ----

func (e *env) githubUpdater(repo string) *Updater {
	e.t.Helper()
	return e.configuredUpdater(oldVer, oldBuild, Config{Source: SourceGitHub, Repo: repo, Policy: PolicyNotify})
}

// A release on GitHub: the signed manifest is the latest release's asset,
// checked with the pinned key, and the tarball is downloaded and staged.
func TestGitHubFeedInstallsFromDist(t *testing.T) {
	e := newEnv(t)
	u := e.githubUpdater("thenets/switchboard")
	if st, err := u.Check(context.Background()); err != nil || !st.NoRelease || st.Source != SourceGitHub ||
		st.Feed != "https://github.com/thenets/switchboard/releases/latest/download/manifest.json" {
		t.Fatalf("no release yet: %v %+v", err, st)
	}
	e.feed.publishGitHub(t, "thenets/switchboard", compatFor(newVer, newBuild), allPlats)
	st, err := u.Check(context.Background())
	if err != nil || st.Available == nil || st.Staged != newVer || st.Confirm == "" || st.NoRelease {
		t.Fatalf("%v %+v", err, st)
	}
	if _, err := u.Apply(owner, st.Confirm, 0); err != nil {
		t.Fatal(err)
	}
	if st := waitApply(t, u, e); st.Apply.State != "restarting" || e.current() != filepath.Join("versions", newVer) {
		t.Fatalf("current %s, apply %+v", e.current(), st.Apply)
	}
	// Signed by another key: refused, nothing staged.
	e2 := newEnv(t)
	e2.feed.publishGitHub(t, "thenets/switchboard", compatFor(newVer, newBuild), allPlats)
	other, _, _ := ed25519.GenerateKey(rand.Reader)
	e2.feed.pub = other
	if st, err := e2.githubUpdater("thenets/switchboard").Check(context.Background()); !errors.Is(err, distupdate.ErrBadSignature) || st.Available != nil {
		t.Fatalf("another key: %v %+v", err, st)
	}
}

// A build that names no repository (the placeholder) has no feed: a check
// says so and touches nothing, and Run does not poll.
func TestNoFeedWithoutRepo(t *testing.T) {
	e := newEnv(t)
	u := e.githubUpdater(version.ReleaseRepoPlaceholder)
	st, err := u.Check(context.Background())
	if !errors.Is(err, ErrNoFeed) || !strings.Contains(st.LastError, "RELEASE_REPO") || st.Available != nil {
		t.Fatalf("%v %+v", err, st)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { u.Run(ctx); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		cancel()
		t.Fatal("Run polls a feed that does not exist")
	}
	cancel()
}

// Policy auto never restarts the server under busy sessions: it waits for
// a check when none is busy (TN-493).
func TestAutoPolicyWaitsForBusySessions(t *testing.T) {
	e := newEnv(t)
	e.feed.publish(t, compatFor(newVer, newBuild), allPlats, nil)
	u := e.updater(oldVer, oldBuild, PolicyAuto)
	busy := []BusySession{{ID: "s1", Agent: "claude", Status: "busy"}}
	var mu sync.Mutex
	u.SetBusy(func() []BusySession { mu.Lock(); defer mu.Unlock(); return busy })
	if _, err := u.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if u.Applying() || e.current() != filepath.Join("versions", oldVer) {
		t.Fatal("auto applied under a busy session")
	}
	mu.Lock()
	busy = nil
	mu.Unlock()
	if _, err := u.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	waitApply(t, u, e)
	if e.current() != filepath.Join("versions", newVer) {
		t.Fatal("auto did not apply once idle")
	}
}
