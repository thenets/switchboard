package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"switchboard/internal/backup"
	"switchboard/internal/fsutil"
)

// Journal phases (<state>/update/apply.json). Each is written before the
// step it names is relied on, so whoever starts next can finish the job.
const (
	PhasePrepared = "prepared" // selftest passed, snapshot taken; current not swapped yet
	PhaseSwapped  = "swapped"  // current points at the new build; the guard waits for it to be healthy
	PhaseRollback = "rollback" // the guard gave up on the new build; the old one finishes the rollback
)

// Journal is <state>/update/apply.json: an apply in flight.
type Journal struct {
	Phase      string    `json:"phase"`
	From       Side      `json:"from"`
	To         Side      `json:"to"`
	Snapshot   string    `json:"snapshot"` // backup.Snapshot's folder
	Started    time.Time `json:"started"`
	OldPID     int       `json:"old_pid,omitempty"`
	GuardPID   int       `json:"guard_pid,omitempty"`
	Reason     string    `json:"reason,omitempty"` // why a rollback
	Unguarded  bool      `json:"unguarded,omitempty"`
	HealthWait string    `json:"health_wait,omitempty"`
}

// Side is one build of an apply, and its folder under versions/.
type Side struct {
	Release
	Dir    string `json:"dir"`
	Schema int    `json:"schema"`
}

// Files under <state>/update.
const (
	journalFile = "apply.json"
	resultFile  = "last.json"
	pidFile     = "serve.pid"  // the new build's pid, for the guard
	healthFile  = "health.txt" // the new build's last failing health, for the rollback's reason
	guardLog    = "guard.log"
)

func healthyMarker(build int) string  { return "healthy-" + strconv.Itoa(build) }
func rollbackMarker(build int) string { return "rollback-" + strconv.Itoa(build) }

// ReadJournal reads <dir>/apply.json; nil, nil when there is none.
func ReadJournal(dir string) (*Journal, error) {
	data, err := os.ReadFile(filepath.Join(dir, journalFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var j Journal
	if err := json.Unmarshal(data, &j); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Join(dir, journalFile), err)
	}
	return &j, nil
}

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(path, append(data, '\n'))
}

func writeJournal(dir string, j *Journal) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return writeJSON(filepath.Join(dir, journalFile), j)
}

func readResult(dir string) (*ApplyState, error) {
	data, err := os.ReadFile(filepath.Join(dir, resultFile))
	if err != nil {
		return nil, err
	}
	var r ApplyState
	return &r, json.Unmarshal(data, &r)
}

func writeResult(dir string, r *ApplyState) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return writeJSON(filepath.Join(dir, resultFile), r)
}

// finish ends an apply: the result goes to last.json, the journal and the
// markers go away.
func finish(dir string, j *Journal, state, detail string, now time.Time) error {
	r := &ApplyState{State: state, Detail: detail, From: j.From.Version, FromBuild: j.From.Build,
		To: j.To.Version, ToBuild: j.To.Build, At: now}
	if err := writeResult(dir, r); err != nil {
		return err
	}
	for _, n := range []string{healthyMarker(j.To.Build), rollbackMarker(j.To.Build), pidFile, healthFile} {
		_ = os.Remove(filepath.Join(dir, n))
	}
	return os.Remove(filepath.Join(dir, journalFile))
}

// claim creates a marker file exclusively; false if it was there.
func claim(path string) bool {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return false
	}
	f.Close()
	return true
}

func exists(path string) bool { _, err := os.Lstat(path); return err == nil }

// swapCurrent points the current symlink at versions/<base of dir>,
// atomically (a new link renamed over the old).
func swapCurrent(dataDir, dir string) error {
	link := filepath.Join(dataDir, "current")
	if st, err := os.Lstat(link); err == nil && st.Mode()&os.ModeSymlink == 0 {
		return fmt.Errorf("%s exists and is not a symlink", link)
	}
	rel := filepath.Join("versions", filepath.Base(dir))
	tmp := link + ".new"
	_ = os.Remove(tmp)
	if err := os.Symlink(rel, tmp); err != nil {
		return err
	}
	return os.Rename(tmp, link)
}

// runApply does the apply, after Apply checked who asked: selftest,
// snapshot, journal, swap, guard, exit. Up to the swap a failure changes
// nothing; after it, the swap is undone before saying so.
func (u *Updater) runApply(ctx context.Context, of *offer) {
	run := u.o.Running
	if err := u.o.Selftest(ctx, of.dir, of.compat); err != nil {
		u.failApply("the new build failed its selftest, so nothing was changed: " + err.Error())
		return
	}
	u.progress("backup", "saving a snapshot of the state")
	snap, err := backup.Snapshot(u.o.StateDir, run.Version)
	if err != nil {
		u.failApply("the snapshot failed, so nothing was changed: " + err.Error())
		return
	}
	from := u.runningDir()
	j := &Journal{
		Phase:      PhasePrepared,
		From:       Side{Release: Release{run.Version, run.Build, run.Commit}, Dir: from, Schema: run.Schema},
		To:         Side{Release: of.Release, Dir: of.dir, Schema: of.compat.Schema},
		Snapshot:   snap,
		Started:    u.o.Clock.Now(),
		OldPID:     os.Getpid(),
		HealthWait: u.o.HealthWait.String(),
	}
	for _, n := range []string{healthyMarker(j.To.Build), rollbackMarker(j.To.Build), pidFile, healthFile} {
		_ = os.Remove(filepath.Join(u.dir(), n))
	}
	if err := writeJournal(u.dir(), j); err != nil {
		u.failApply("could not write the update journal, so nothing was changed: " + err.Error())
		return
	}
	u.progress("swapping", "switching to "+of.Version)
	if err := swapCurrent(u.o.DataDir, of.dir); err != nil {
		_ = os.Remove(filepath.Join(u.dir(), journalFile))
		u.failApply("could not switch the current version, so nothing was changed: " + err.Error())
		return
	}
	j.Phase = PhaseSwapped
	if err := writeJournal(u.dir(), j); err != nil {
		u.undoSwap(j, "could not write the update journal: "+err.Error())
		return
	}
	pid, err := u.o.System.SpawnGuard(u.o.Exe, GuardArgs(u.o.StateDir, u.o.DataDir), filepath.Join(u.dir(), guardLog))
	if err != nil {
		u.undoSwap(j, "could not start the update guard: "+err.Error())
		return
	}
	j.GuardPID = pid
	_ = writeJournal(u.dir(), j)
	u.progress("restarting", "restarting into "+of.Version)
	// Let the 202 and a last GET /update out, then stop gracefully; the
	// service manager (or its watchdog) starts current, the new build.
	_ = u.o.Clock.Sleep(ctx, time.Second)
	if u.o.Exit != nil {
		u.o.Exit()
	}
}

// undoSwap puts current back after a failure past the swap.
func (u *Updater) undoSwap(j *Journal, why string) {
	err := swapCurrent(u.o.DataDir, j.From.Dir)
	_ = os.Remove(filepath.Join(u.dir(), journalFile))
	if err != nil {
		why += "; and putting the old version back failed too: " + err.Error()
	}
	u.failApply(why + "; the old version stays")
}

// GuardArgs are the arguments of `switchboard update-guard`.
func GuardArgs(stateDir, dataDir string) []string {
	return []string{"update-guard", "--state", stateDir, "--data", dataDir}
}

// ---- the guard ----

// GuardOptions are what the guard process needs. It is the old build,
// started by the apply; it never relies on the new build being healthy.
type GuardOptions struct {
	StateDir, DataDir string
	System            System
	Clock             Clock
	HealthWait        time.Duration // default: the journal's, else DefaultHealthWait
	Poll              time.Duration // default 1 s
	Log               func(msg string)
}

// Guard waits for the old server to exit, starts the service, and waits
// for the new build's healthy marker. Healthy: the apply is done. Not
// within HealthWait: current is swapped back, the new server stopped and
// the service started, and the old build, starting, finishes the rollback
// (Recover: the snapshot is restored if the schema moved).
func Guard(ctx context.Context, g GuardOptions) error {
	if g.Clock == nil {
		g.Clock = RealClock()
	}
	if g.Poll == 0 {
		g.Poll = time.Second
	}
	logf := func(f string, a ...any) {
		if g.Log != nil {
			g.Log(fmt.Sprintf(f, a...))
		}
	}
	dir := filepath.Join(g.StateDir, "update")
	j, err := ReadJournal(dir)
	if err != nil || j == nil {
		return err
	}
	if j.Phase != PhaseSwapped {
		logf("journal phase %q: nothing to guard", j.Phase)
		return nil
	}
	wait := g.HealthWait
	if wait == 0 {
		if d, err := time.ParseDuration(j.HealthWait); err == nil && d > 0 {
			wait = d
		} else {
			wait = DefaultHealthWait
		}
	}
	// The old server stops gracefully within 15 s.
	if j.OldPID > 0 && j.OldPID != os.Getpid() {
		if !waitGone(ctx, g, j.OldPID, 30*time.Second) {
			logf("the old server (pid %d) has not stopped: SIGTERM", j.OldPID)
			_ = g.System.Signal(j.OldPID, syscall.SIGTERM)
			if !waitGone(ctx, g, j.OldPID, 20*time.Second) {
				_ = g.System.Signal(j.OldPID, syscall.SIGKILL)
			}
		}
	}
	if err := g.System.StartService(); err != nil {
		logf("start the service: %v", err)
	}
	logf("waiting up to %s for %s (build %d) to be healthy", wait, j.To.Version, j.To.Build)
	deadline := g.Clock.Now().Add(wait)
	kick := g.Clock.Now()
	for g.Clock.Now().Before(deadline) {
		if exists(filepath.Join(dir, healthyMarker(j.To.Build))) {
			logf("healthy: the update to %s is done", j.To.Version)
			return finish(dir, j, "done", fmt.Sprintf("updated from %s (build %d) to %s (build %d)", j.From.Version, j.From.Build, j.To.Version, j.To.Build), g.Clock.Now())
		}
		if g.Clock.Now().Sub(kick) >= 10*time.Second {
			_ = g.System.StartService() // a demand, if launchd held it back
			kick = g.Clock.Now()
		}
		if err := g.Clock.Sleep(ctx, g.Poll); err != nil {
			return err
		}
	}
	// Time is up. Claim the rollback; a healthy marker written in the
	// same instant wins.
	claim(filepath.Join(dir, rollbackMarker(j.To.Build)))
	if exists(filepath.Join(dir, healthyMarker(j.To.Build))) {
		_ = os.Remove(filepath.Join(dir, rollbackMarker(j.To.Build)))
		return finish(dir, j, "done", fmt.Sprintf("updated from %s to %s", j.From.Version, j.To.Version), g.Clock.Now())
	}
	reason := fmt.Sprintf("%s (build %d) was not healthy within %s", j.To.Version, j.To.Build, wait)
	if b, err := os.ReadFile(filepath.Join(dir, healthFile)); err == nil && len(strings.TrimSpace(string(b))) > 0 {
		reason += ": " + strings.TrimSpace(string(b))
	} else if !exists(filepath.Join(dir, pidFile)) {
		reason += ": it never started"
	}
	logf("rolling back: %s", reason)
	j.Phase, j.Reason = PhaseRollback, reason
	if err := writeJournal(dir, j); err != nil {
		return err
	}
	if err := swapCurrent(g.DataDir, j.From.Dir); err != nil {
		return fmt.Errorf("swap back to %s: %w", j.From.Dir, err)
	}
	if pid := readPID(dir); pid > 0 && pid != os.Getpid() && g.System.Alive(pid) {
		logf("stopping the new server, pid %d", pid)
		_ = g.System.Signal(pid, syscall.SIGTERM)
		if !waitGone(ctx, g, pid, 20*time.Second) {
			_ = g.System.Signal(pid, syscall.SIGKILL)
			waitGone(ctx, g, pid, 5*time.Second)
		}
	}
	if err := g.System.StartService(); err != nil {
		logf("start the service: %v", err)
	}
	return nil
}

func waitGone(ctx context.Context, g GuardOptions, pid int, d time.Duration) bool {
	end := g.Clock.Now().Add(d)
	for g.System.Alive(pid) {
		if !g.Clock.Now().Before(end) || g.Clock.Sleep(ctx, 250*time.Millisecond) != nil {
			return !g.System.Alive(pid)
		}
	}
	return true
}

func readPID(dir string) int {
	b, err := os.ReadFile(filepath.Join(dir, pidFile))
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.Fields(string(b) + " 0")[0])
	return n
}

// ---- at start ----

// ErrRestartNeeded is Recover's answer when this process must exit for
// the service manager to start the other build (a rollback this build
// was started in the middle of).
var ErrRestartNeeded = errors.New("update rollback: restart into the old build")

// Recover finishes an apply that was in flight when the server last
// stopped. serve calls it first, before it reads any state:
//
//   - prepared, current not swapped: the apply stopped before the swap;
//     it is recorded as failed, nothing changed.
//   - swapped (or prepared and swapped), and this is the new build: it
//     writes its pid for the guard, starts a guard if none is alive, and
//     ConfirmHealthy writes the healthy marker once /health is green.
//   - rollback, and this is the old build: the snapshot is restored if
//     the schema moved, and the result recorded.
//   - rollback, and this is the new build: current is swapped back and
//     ErrRestartNeeded returned, for serve to exit.
func (u *Updater) Recover() error {
	dir := u.dir()
	j, err := ReadJournal(dir)
	if err != nil || j == nil {
		return err
	}
	me := u.o.Running.Build
	cur := u.currentDir()
	onTo, onFrom := same(cur, j.To.Dir), same(cur, j.From.Dir)
	u.step("update.recover", map[string]any{"phase": j.Phase, "build": me, "from": j.From.Build, "to": j.To.Build})
	switch j.Phase {
	case PhasePrepared:
		if onTo && me == j.To.Build {
			j.Phase = PhaseSwapped
			if err := writeJournal(dir, j); err != nil {
				return err
			}
			return u.recoverNew(j)
		}
		if onTo { // swapped, but the old build runs: put it back
			if err := swapCurrent(u.o.DataDir, j.From.Dir); err != nil {
				return err
			}
		}
		return u.finishLocal(j, "failed", "the update was interrupted before the switch; nothing changed")
	case PhaseSwapped:
		if me == j.To.Build {
			return u.recoverNew(j)
		}
		if me == j.From.Build && onFrom {
			// The guard swapped back and was cut off before it said so.
			return u.finishRollback(j, "the update was interrupted and rolled back")
		}
		return nil // a server started by hand from elsewhere: leave it
	case PhaseRollback:
		if me == j.From.Build {
			if !onFrom {
				if err := swapCurrent(u.o.DataDir, j.From.Dir); err != nil {
					return err
				}
			}
			return u.finishRollback(j, j.Reason)
		}
		if me == j.To.Build {
			if err := swapCurrent(u.o.DataDir, j.From.Dir); err != nil {
				return err
			}
			return ErrRestartNeeded
		}
	}
	return nil
}

// recoverNew is the new build's start during an apply.
func (u *Updater) recoverNew(j *Journal) error {
	dir := u.dir()
	if err := fsutil.WriteFileAtomic(filepath.Join(dir, pidFile), []byte(strconv.Itoa(os.Getpid())+"\n")); err != nil {
		return err
	}
	u.mu.Lock()
	u.awaitHealthy = true
	u.apply = &ApplyState{State: "restarting", Detail: "checking the new build's health", From: j.From.Version, FromBuild: j.From.Build,
		To: j.To.Version, ToBuild: j.To.Build, At: u.o.Clock.Now()}
	u.mu.Unlock()
	if j.GuardPID > 0 && u.o.System != nil && u.o.System.Alive(j.GuardPID) {
		return nil
	}
	// No guard (the old server crashed before starting one, or the Mac
	// restarted): start one from the old build's binary.
	old := filepath.Join(j.From.Dir, "bin", "switchboard")
	if st, err := os.Stat(old); err == nil && st.Mode().IsRegular() && u.o.System != nil {
		j.OldPID = 0
		if pid, err := u.o.System.SpawnGuard(old, GuardArgs(u.o.StateDir, u.o.DataDir), filepath.Join(dir, guardLog)); err == nil {
			j.GuardPID = pid
			u.step("update.guard.started", map[string]any{"pid": pid, "bin": old})
			return writeJournal(dir, j)
		} else {
			u.o.Log.Warn("update guard not started", "err", err)
		}
	}
	// Nobody can roll back: this build commits itself once healthy.
	j.Unguarded = true
	u.mu.Lock()
	u.unguarded = true
	u.mu.Unlock()
	return writeJournal(dir, j)
}

// finishRollback is the old build's start after a rollback: the snapshot
// goes back only when the schema moved (docs/production.md, step 1).
func (u *Updater) finishRollback(j *Journal, reason string) error {
	restored := ""
	if moved, err := schemaMoved(u.o.StateDir, j.Snapshot); err != nil {
		u.o.Log.Warn("update rollback: snapshot unreadable", "err", err)
	} else if moved {
		if err := backup.RestoreSnapshot(u.o.StateDir, j.Snapshot); err != nil {
			return fmt.Errorf("update rollback: restore the snapshot: %w", err)
		}
		restored = "; the state was restored from the snapshot taken before it"
	}
	return u.finishLocal(j, "rolled_back", fmt.Sprintf("rolled back to %s: %s%s", j.From.Version, reason, restored))
}

func (u *Updater) finishLocal(j *Journal, state, detail string) error {
	if err := finish(u.dir(), j, state, detail, u.o.Clock.Now()); err != nil {
		return err
	}
	r, _ := readResult(u.dir())
	u.mu.Lock()
	u.apply = r
	u.mu.Unlock()
	u.step("update.apply."+state, map[string]any{"detail": detail})
	return nil
}

// schemaMoved compares each state file's schema now with the snapshot's.
func schemaMoved(stateDir, snap string) (bool, error) {
	info, err := backup.ReadSnapshot(snap)
	if err != nil {
		return false, err
	}
	for _, name := range backup.StateFiles {
		was, had := info.Schemas[name]
		data, err := os.ReadFile(filepath.Join(stateDir, name))
		if errors.Is(err, fs.ErrNotExist) {
			if had {
				return true, nil
			}
			continue
		}
		if err != nil {
			return false, err
		}
		if !had {
			return true, nil
		}
		now, err := fsutil.SchemaOf(data)
		if err != nil || now != was {
			return true, nil
		}
	}
	return false, nil
}

// ConfirmHealthy runs in the new build during an apply (Recover set it
// up): it asks probe (serve's own GET /health) every second, and once it
// is healthy writes the healthy marker the guard waits for. A failing
// answer is kept for the rollback's reason. It returns at once when no
// apply waits on this build.
func (u *Updater) ConfirmHealthy(ctx context.Context, probe func(context.Context) (bool, string)) {
	u.mu.Lock()
	wait := u.awaitHealthy
	u.mu.Unlock()
	if !wait {
		return
	}
	dir := u.dir()
	build := u.o.Running.Build
	end := u.o.Clock.Now().Add(u.o.HealthWait + 30*time.Second)
	for u.o.Clock.Now().Before(end) {
		if exists(filepath.Join(dir, rollbackMarker(build))) {
			return // the guard gave up on us
		}
		ok, detail := probe(ctx)
		if ok {
			claim(filepath.Join(dir, healthyMarker(build)))
			u.step("update.healthy", map[string]any{"build": build})
			u.mu.Lock()
			u.awaitHealthy = false
			unguarded := u.unguarded
			u.mu.Unlock()
			if unguarded {
				if j, err := ReadJournal(dir); err == nil && j != nil {
					_ = u.finishLocal(j, "done", fmt.Sprintf("updated from %s to %s (no guard was running)", j.From.Version, j.To.Version))
				}
			} else {
				u.watchCommit(ctx)
			}
			return
		}
		_ = fsutil.WriteFileAtomic(filepath.Join(dir, healthFile), []byte(detail+"\n"))
		if u.o.Clock.Sleep(ctx, time.Second) != nil {
			return
		}
	}
}

// watchCommit picks up the guard's result for Status.
func (u *Updater) watchCommit(ctx context.Context) {
	for i := 0; i < 30; i++ {
		if r, err := readResult(u.dir()); err == nil && r.ToBuild == u.o.Running.Build && r.State == "done" {
			u.mu.Lock()
			u.apply = r
			u.mu.Unlock()
			return
		}
		if u.o.Clock.Sleep(ctx, time.Second) != nil {
			return
		}
	}
}
