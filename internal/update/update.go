// Package update is the server's self-updater (docs/production.md, "Step
// 7"). It checks the release feed on dist.thenets.org (every 6 h, and on
// demand), verifies the signed manifest, downloads and verifies this
// machine's tarball, stages it under versions/<version>/ and checks its
// compat.json against the running server. It applies an update only when
// the owner asks (Apply, from the owner-only route POST /update/apply),
// unless update.json sets the policy to auto.
//
// Applying: a selftest of the staged build, a snapshot of the state
// (internal/backup), an atomic swap of the current symlink, a guard
// process (the old binary, `switchboard update-guard`) and a graceful
// exit, after which launchd (or its watchdog) starts the new build. The
// new build writes a healthy marker once its /health is green; without
// one within HealthWait the guard swaps the old build back, and the old
// build, starting, restores the snapshot if the schema moved. Every step
// is written to <state>/update/apply.json first, so a crash anywhere is
// finished on the next start (Recover).
//
// Builds decide what is newer, never version strings.
package update

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	"switchboard/internal/auth"
	"switchboard/internal/distupdate"
)

// Errors of Apply. The API answers ErrNotOwner with 403 and the others
// with 409.
var (
	ErrNotOwner   = errors.New("only the owner's paired device applies an update")
	ErrNoUpdate   = errors.New("no update to apply: check first")
	ErrBadConfirm = errors.New("the confirmation does not match the update on offer: refresh and try again")
	ErrBusy       = errors.New("an update is already being applied")
	ErrBlocked    = errors.New("this update is blocked")
	ErrAppTooOld  = errors.New("the iPhone app is too old for this update")
	ErrNotManaged = errors.New("this server can't restart itself")
)

// Clock is time, faked in tests.
type Clock interface {
	Now() time.Time
	// Sleep waits d, or until ctx ends (then its error).
	Sleep(ctx context.Context, d time.Duration) error
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }
func (realClock) Sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// RealClock is the wall clock.
func RealClock() Clock { return realClock{} }

// Options configure an Updater. Tests fill every side effect with fakes.
type Options struct {
	DataDir  string // ~/.local/share/switchboard: versions/ and current
	StateDir string // the server's state folder; the updater's files go in update/
	Running  Running
	// Exe is the running binary, symlinks resolved
	// (versions/<v>/bin/switchboard when installed).
	Exe            string
	Platform, Arch string // the manifest's names (distupdate.Platform, Arch)
	Config         Config
	PublicKey      ed25519.PublicKey // default: ReleaseKey
	HTTP           *http.Client
	System         System
	Clock          Clock
	// Selftest runs the staged build before anything changes
	// (default: RealSelftest).
	Selftest func(ctx context.Context, dir string, c Compat) error
	// Exit asks this server to stop gracefully (serve's own stop), for the
	// service manager to start the new build.
	Exit func()
	// HealthWait is how long the new build has to report healthy before
	// the guard rolls back (default 60 s).
	HealthWait time.Duration
	// Diag writes one diagnostics event (the server's diag timeline);
	// optional. Every step also goes to Log.
	Diag func(ev string, fields map[string]any)
	Log  *slog.Logger
	// Busy lists the sessions at work (the server's); policy auto waits
	// while any is. Optional (SetBusy).
	Busy func() []BusySession
}

// Updater checks for, stages and applies updates.
type Updater struct {
	o       Options
	checkMu sync.Mutex // one check at a time

	mu        sync.Mutex
	checking  bool
	lastCheck time.Time
	lastErr   string
	noRelease bool
	avail     *offer
	confirm   string
	applying  bool
	apply     *ApplyState
	// awaitHealthy: this is the new build of an apply in progress
	// (Recover found it); ConfirmHealthy writes the marker.
	awaitHealthy bool
	unguarded    bool // no guard could be started: commit ourselves
	noReleaseLog bool
}

// offer is the newer release the feed has, staged.
type offer struct {
	Available
	dir      string
	compat   Compat
	blocked  string
	warnings []string
}

// New makes an Updater; it does nothing until Run, Check or Apply.
func New(o Options) (*Updater, error) {
	if o.DataDir == "" || o.StateDir == "" {
		return nil, errors.New("update: DataDir and StateDir are required")
	}
	if o.PublicKey == nil {
		k, err := distupdate.ParsePublicKey(ReleaseKey)
		if err != nil {
			return nil, err
		}
		o.PublicKey = k
	}
	o.Config = o.Config.withDefaults()
	if o.Clock == nil {
		o.Clock = RealClock()
	}
	if o.HTTP == nil {
		o.HTTP = &http.Client{Timeout: 10 * time.Minute}
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.HealthWait == 0 {
		o.HealthWait = DefaultHealthWait
	}
	if o.Selftest == nil {
		serve := o.Config.selftestServe()
		state := o.StateDir
		o.Selftest = func(ctx context.Context, dir string, c Compat) error {
			return RealSelftest(ctx, dir, c, state, serve)
		}
	}
	u := &Updater{o: o}
	if r, err := readResult(u.dir()); err == nil {
		u.apply = r
	}
	return u, nil
}

// DefaultHealthWait is how long a new build has to be healthy.
const DefaultHealthWait = 60 * time.Second

// dir is <state>/update.
func (u *Updater) dir() string { return filepath.Join(u.o.StateDir, "update") }

// currentLink is the current symlink.
func (u *Updater) currentLink() string { return filepath.Join(u.o.DataDir, "current") }

// currentDir is where current points now ("" if nowhere).
func (u *Updater) currentDir() string {
	p, err := filepath.EvalSymlinks(u.currentLink())
	if err != nil {
		return ""
	}
	return p
}

// runningDir is the version folder of the running binary.
func (u *Updater) runningDir() string {
	if u.o.Exe == "" {
		return ""
	}
	return filepath.Dir(filepath.Dir(u.o.Exe))
}

// step logs one step to slog and the diag timeline.
func (u *Updater) step(ev string, fields map[string]any) {
	args := make([]any, 0, 2*len(fields))
	for k, v := range fields {
		args = append(args, k, v)
	}
	u.o.Log.Info(ev, args...)
	if u.o.Diag != nil {
		u.o.Diag(ev, fields)
	}
}

// Release names one build.
type Release struct {
	Version string `json:"version"`
	Build   int    `json:"build"`
	Commit  string `json:"commit,omitempty"`
}

// Available is a newer release on the feed.
type Available struct {
	Release
	Published   time.Time `json:"published"`
	Notes       string    `json:"notes,omitempty"`
	MinAppBuild int       `json:"min_app_build"`
	API         int       `json:"api"`
	Schema      int       `json:"schema"`
}

// ApplyState is an apply in progress, or the last one's result.
type ApplyState struct {
	State     string    `json:"state"` // selftest, backup, swapping, restarting, done, rolled_back, failed
	Detail    string    `json:"detail,omitempty"`
	From      string    `json:"from,omitempty"`
	To        string    `json:"to,omitempty"`
	FromBuild int       `json:"from_build,omitempty"`
	ToBuild   int       `json:"to_build,omitempty"`
	At        time.Time `json:"at"`
}

// BusySession is a session at work while an update is on offer.
type BusySession struct {
	ID     string `json:"id"`
	Name   string `json:"name,omitempty"`
	Agent  string `json:"agent"`
	Status string `json:"status"` // starting, busy, waiting
}

// Status is GET /update's answer.
type Status struct {
	Policy      string     `json:"policy"`
	Channel     string     `json:"channel"`
	Source      string     `json:"source"`         // github or dist
	Feed        string     `json:"feed,omitempty"` // the manifest's URL; empty: no feed
	Current     Release    `json:"current"`
	MinAppBuild int        `json:"min_app_build"`
	Checking    bool       `json:"checking"`
	LastCheck   *time.Time `json:"last_check,omitempty"`
	LastError   string     `json:"last_error,omitempty"`
	NoRelease   bool       `json:"no_release"`
	Available   *Available `json:"available,omitempty"`
	Blocked     string     `json:"blocked,omitempty"`
	Warnings    []string   `json:"warnings,omitempty"`
	Staged      string     `json:"staged,omitempty"`
	// BusySessions are the sessions at work now (the owner's copy; the
	// server fills it in): an apply restarts the server, so it asks
	// first while any is listed.
	BusySessions []BusySession `json:"busy_sessions,omitempty"`
	Confirm      string        `json:"confirm,omitempty"` // the owner's only: send it back to apply
	Apply        *ApplyState   `json:"apply,omitempty"`
}

// Status is the updater's state now. The confirm token is only in an
// owner's copy.
func (u *Updater) Status(owner bool) Status {
	u.mu.Lock()
	defer u.mu.Unlock()
	r := u.o.Running
	s := Status{
		Policy: u.o.Config.Policy, Channel: u.o.Config.Channel, Source: u.o.Config.Source,
		Current:     Release{Version: r.Version, Build: r.Build, Commit: r.Commit},
		MinAppBuild: r.MinAppBuild, Checking: u.checking, LastError: u.lastErr, NoRelease: u.noRelease,
	}
	s.Feed, _ = u.o.Config.ManifestURL()
	if !u.lastCheck.IsZero() {
		t := u.lastCheck
		s.LastCheck = &t
	}
	if a := u.avail; a != nil {
		av := a.Available
		s.Available = &av
		s.Blocked, s.Warnings = a.blocked, a.warnings
		if a.dir != "" {
			s.Staged = a.Version
		}
		if owner && a.blocked == "" && a.dir != "" && !u.applying {
			s.Confirm = u.confirm
		}
	}
	if u.apply != nil {
		ap := *u.apply
		s.Apply = &ap
	}
	return s
}

// Run checks shortly after start and then every interval, until ctx ends.
// Policy off checks only on demand.
func (u *Updater) Run(ctx context.Context) {
	if u.o.Config.Policy == PolicyOff {
		return
	}
	if _, err := u.o.Config.ManifestURL(); err != nil {
		u.o.Log.Info("update checks off", "why", err)
		return
	}
	wait := 2 * time.Minute
	for {
		if u.o.Clock.Sleep(ctx, wait) != nil {
			return
		}
		_, _ = u.Check(ctx)
		wait = u.o.Config.interval()
	}
}

// Check asks the feed now: a newer build is downloaded, verified, staged
// and checked against this server. A channel with no release is not an
// error. With policy auto, an update that may be applied is.
func (u *Updater) Check(ctx context.Context) (Status, error) {
	u.checkMu.Lock()
	defer u.checkMu.Unlock()
	u.mu.Lock()
	u.checking = true
	u.mu.Unlock()
	err := u.check(ctx)
	u.mu.Lock()
	u.checking = false
	u.lastCheck = u.o.Clock.Now()
	u.lastErr = ""
	if err != nil {
		u.lastErr = err.Error()
	}
	auto := u.o.Config.Policy == PolicyAuto && u.avail != nil && u.avail.blocked == "" && u.avail.dir != "" &&
		!u.applying && u.avail.MinAppBuild == 0
	busyFn := u.o.Busy
	u.mu.Unlock()
	if auto && busyFn != nil {
		if b := busyFn(); len(b) > 0 {
			u.o.Log.Info("auto update waits: sessions are at work", "busy", len(b))
			auto = false
		}
	}
	if err != nil {
		u.o.Log.Warn("update check failed", "err", err)
		if u.o.Diag != nil {
			u.o.Diag("update.check.failed", map[string]any{"err": err.Error()})
		}
	}
	if auto {
		u.mu.Lock()
		perr := u.beginLocked("policy auto")
		u.mu.Unlock()
		if perr != nil {
			u.o.Log.Warn("auto update not started", "err", perr)
		}
	}
	return u.Status(true), err
}

func (u *Updater) check(ctx context.Context) error {
	c := u.o.Config
	url, err := c.ManifestURL()
	if err != nil {
		return err
	}
	m, err := distupdate.FetchURL(ctx, u.o.HTTP, url, App, c.Channel, u.o.PublicKey)
	if errors.Is(err, distupdate.ErrBadSignature) {
		// A publish replaces the manifest and its signature close together.
		if u.o.Clock.Sleep(ctx, 5*time.Second) != nil {
			return ctx.Err()
		}
		m, err = distupdate.FetchURL(ctx, u.o.HTTP, url, App, c.Channel, u.o.PublicKey)
	}
	if errors.Is(err, distupdate.ErrNoRelease) {
		u.mu.Lock()
		u.noRelease, u.avail = true, nil
		first := !u.noReleaseLog
		u.noReleaseLog = true
		u.mu.Unlock()
		if first {
			u.step("update.check", map[string]any{"channel": c.Channel, "result": "no release yet"})
		} else {
			u.o.Log.Debug("update.check", "channel", c.Channel, "result", "no release yet")
		}
		return nil
	}
	if err != nil {
		return err
	}
	u.mu.Lock()
	u.noRelease = false
	u.mu.Unlock()
	run := u.o.Running
	if int(m.Build) <= run.Build {
		u.mu.Lock()
		u.avail = nil
		u.mu.Unlock()
		u.o.Log.Info("update.check", "channel", c.Channel, "result", "up to date", "feed_build", m.Build, "build", run.Build)
		return nil
	}
	av := Available{Release: Release{Version: m.Version, Build: int(m.Build), Commit: m.Commit},
		Published: m.Published, Notes: m.Notes}
	u.step("update.check", map[string]any{"channel": c.Channel, "result": "newer", "version": m.Version, "build": m.Build})
	of := &offer{Available: av}
	a := distupdate.Pick(m, u.o.Platform, u.o.Arch, "tar.gz")
	if a == nil {
		of.blocked = fmt.Sprintf("%s has no build for %s/%s", m.Version, u.o.Platform, u.o.Arch)
		u.setOffer(of)
		return nil
	}
	u.mu.Lock()
	prev := u.avail
	u.mu.Unlock()
	if prev != nil && prev.Build == av.Build && prev.dir != "" {
		of = prev // staged already
	} else {
		dir, cp, err := u.stage(ctx, m, *a)
		if err != nil {
			u.setOffer(&offer{Available: av, blocked: "not staged: " + err.Error()})
			return err
		}
		of.dir, of.compat = dir, cp
		of.MinAppBuild, of.API, of.Schema = cp.MinAppBuild, cp.API, cp.Schema
		of.blocked, of.warnings = Evaluate(cp, run)
		if of.blocked != "" {
			u.step("update.blocked", map[string]any{"version": av.Version, "build": av.Build, "why": of.blocked})
		}
	}
	u.setOffer(of)
	return nil
}

// setOffer records what the feed offers; a new build gets a new confirm
// token, so a card shown for another build can't apply this one.
func (u *Updater) setOffer(of *offer) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.avail == nil || u.avail.Build != of.Build || u.confirm == "" {
		b := make([]byte, 8)
		_, _ = rand.Read(b)
		u.confirm = fmt.Sprintf("u%d-%s", of.Build, hex.EncodeToString(b))
	}
	u.avail = of
}

// Apply starts applying the offered update, for the owner: by must be an
// owner's paired device (the route POST /update/apply is owner-only too),
// confirm the token from that owner's GET /update, and appBuild the
// iPhone app's build (0 from the CLI) when the release needs a minimum.
// It returns once the apply has started; it goes on in the background
// (Status says how far), and ends with this server stopping for the new
// build to start.
//
// Nothing else in the server calls it: action requests and spoken
// approvals have no way to it (internal/server, update_test.go).
func (u *Updater) Apply(by auth.Caller, confirm string, appBuild int) (Status, error) {
	if by.Role != auth.Owner || by.Device == "" {
		return u.Status(false), ErrNotOwner
	}
	u.mu.Lock()
	defer func() { u.mu.Unlock() }()
	a := u.avail
	switch {
	case u.applying:
		return u.statusLocked(), ErrBusy
	case a == nil || a.dir == "":
		return u.statusLocked(), ErrNoUpdate
	case subtle.ConstantTimeCompare([]byte(confirm), []byte(u.confirm)) != 1:
		return u.statusLocked(), ErrBadConfirm
	case a.blocked != "":
		return u.statusLocked(), fmt.Errorf("%w: %s", ErrBlocked, a.blocked)
	case a.MinAppBuild > 0 && appBuild < a.MinAppBuild:
		if appBuild == 0 {
			return u.statusLocked(), fmt.Errorf("%w: %s needs iPhone app build %d or newer; apply it from the app once it is (or pass --app-build)", ErrAppTooOld, a.Version, a.MinAppBuild)
		}
		return u.statusLocked(), fmt.Errorf("%w: %s needs app build %d or newer, and this app is build %d: update the app first", ErrAppTooOld, a.Version, a.MinAppBuild, appBuild)
	}
	if err := u.beginLocked("owner " + by.Name); err != nil {
		return u.statusLocked(), err
	}
	return u.statusLocked(), nil
}

// statusLocked is Status with u.mu held.
func (u *Updater) statusLocked() Status {
	u.mu.Unlock()
	defer u.mu.Lock()
	return u.Status(true)
}

// beginLocked checks this server can be restarted, then starts the apply
// in the background. u.mu held.
func (u *Updater) beginLocked(by string) error {
	if u.o.System == nil {
		return fmt.Errorf("%w: no service manager", ErrNotManaged)
	}
	if err := u.o.System.Managed(); err != nil {
		return fmt.Errorf("%w: %v", ErrNotManaged, err)
	}
	cur, run := u.currentDir(), u.runningDir()
	if cur == "" || !same(cur, run) {
		return fmt.Errorf("%w: it does not run from %s (it runs %s): install it with `switchboard install`", ErrNotManaged, u.currentLink(), u.o.Exe)
	}
	a := u.avail
	u.applying = true
	u.apply = &ApplyState{State: "selftest", Detail: "testing the new build", From: u.o.Running.Version, FromBuild: u.o.Running.Build,
		To: a.Version, ToBuild: a.Build, At: u.o.Clock.Now()}
	u.step("update.apply.start", map[string]any{"by": by, "from": u.o.Running.Version, "to": a.Version, "to_build": a.Build})
	of := *a
	go u.runApply(context.Background(), &of)
	return nil
}

// progress records how far the apply got.
func (u *Updater) progress(state, detail string) {
	u.mu.Lock()
	if u.apply != nil {
		u.apply.State, u.apply.Detail, u.apply.At = state, detail, u.o.Clock.Now()
	}
	u.mu.Unlock()
	u.step("update.apply."+state, map[string]any{"detail": detail})
}

// failApply ends an apply that changed nothing.
func (u *Updater) failApply(detail string) {
	u.mu.Lock()
	u.applying = false
	if u.apply != nil {
		u.apply.State, u.apply.Detail, u.apply.At = "failed", detail, u.o.Clock.Now()
		_ = writeResult(u.dir(), u.apply)
	}
	u.mu.Unlock()
	u.o.Log.Warn("update.apply.failed", "detail", detail)
	if u.o.Diag != nil {
		u.o.Diag("update.apply.failed", map[string]any{"detail": detail})
	}
}

// Applying says whether an apply is in progress (for tests and the CLI).
func (u *Updater) Applying() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.applying
}

// SetBusy sets how the updater learns which sessions are at work (policy
// auto waits for none).
func (u *Updater) SetBusy(f func() []BusySession) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.o.Busy = f
}

// SetHooks sets what serve only has once the server exists: its
// diagnostics log and its graceful stop. Call it before Run and Apply.
func (u *Updater) SetHooks(diag func(string, map[string]any), exit func()) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.o.Diag, u.o.Exit = diag, exit
}
