package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"switchboard/internal/node"
)

// Runner runs a command and returns its combined output. ExecRunner runs
// it for real; tests give a fake.
type Runner interface {
	Run(name string, args ...string) ([]byte, error)
}

// ExecRunner runs commands with os/exec.
type ExecRunner struct{}

func (ExecRunner) Run(name string, args ...string) ([]byte, error) {
	return exec.Command(name, args...).CombinedOutput()
}

// System is every side effect install and uninstall have beyond files in
// the Layout's folders.
type System struct {
	Run    Runner
	Busy   func(addr string) bool // something accepts connections there
	Signal func(pid int, sig syscall.Signal) error
	Sleep  func(time.Duration)
}

// RealSystem is the System of this machine.
func RealSystem() System {
	return System{
		Run: ExecRunner{},
		Busy: func(addr string) bool {
			c, err := net.DialTimeout("tcp", addr, time.Second)
			if err != nil {
				return false
			}
			c.Close()
			return true
		},
		Signal: func(pid int, sig syscall.Signal) error { return syscall.Kill(pid, sig) },
		Sleep:  time.Sleep,
	}
}

// Step is one thing a plan does.
type Step struct {
	Desc string
	Do   func() error
}

// Plan is what install or uninstall will do, in order, and what to tell
// the user afterwards.
type Plan struct {
	Steps []Step
	Notes []string
}

func (p *Plan) add(desc string, do func() error) { p.Steps = append(p.Steps, Step{desc, do}) }

// Print writes the plan as --dry-run shows it.
func (p *Plan) Print(w io.Writer) {
	fmt.Fprintln(w, "switchboard would:")
	for i, s := range p.Steps {
		fmt.Fprintf(w, "  %d. %s\n", i+1, s.Desc)
	}
	for _, n := range p.Notes {
		fmt.Fprintf(w, "\n%s\n", n)
	}
	fmt.Fprintln(w, "\n(dry run: nothing was changed)")
}

// Execute carries the plan out, saying each step as it starts.
func (p *Plan) Execute(w io.Writer) error {
	for _, s := range p.Steps {
		fmt.Fprintf(w, "- %s\n", s.Desc)
		if err := s.Do(); err != nil {
			return fmt.Errorf("%s: %w", s.Desc, err)
		}
	}
	for _, n := range p.Notes {
		fmt.Fprintf(w, "\n%s\n", n)
	}
	return nil
}

// InstallOptions are switchboard install's choices.
type InstallOptions struct {
	Layout    Layout
	Binary    string   // the binary to install (default: this one)
	NoCopy    bool     // run Binary where it is, not a copy under versions/
	ServeArgs []string // after "serve": --lan, --addr …, --log …
	Addr      string   // the loopback address serve listens on (busy check)
	Env       map[string]string
	Takeover  bool   // stop a server started by hand (SIGTERM) instead of refusing
	User      string // the login name, for Linux's linger command
}

// StopWait is how long install waits for a stopped server to let go of
// its port (its graceful stop takes up to 15 s).
const StopWait = 30 * time.Second

// Loaded says whether the service is loaded (launchd) or active (systemd).
func Loaded(l Layout, sys System) bool {
	if l.GOOS == "darwin" {
		_, err := sys.Run.Run("launchctl", "print", l.Target())
		return err == nil
	}
	_, err := sys.Run.Run("systemctl", "--user", "is-active", "--quiet", UnitName)
	return err == nil
}

// WatchdogLoaded says whether the macOS watchdog job is loaded.
func WatchdogLoaded(l Layout, sys System) bool {
	_, err := sys.Run.Run("launchctl", "print", l.WatchdogTarget())
	return err == nil
}

// BinaryVersion asks a switchboard binary for its version.
func BinaryVersion(sys System, bin string) (string, error) {
	out, err := sys.Run.Run(bin, "version", "--json")
	if err != nil {
		return "", fmt.Errorf("%s version --json: %v: %s", bin, err, strings.TrimSpace(string(out)))
	}
	var v struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(out, &v); err != nil || v.Version == "" {
		return "", fmt.Errorf("%s version --json: no version in %q", bin, out)
	}
	if !node.SafeVersion(v.Version) {
		return "", fmt.Errorf("%s reports version %q, which can't name a folder", bin, v.Version)
	}
	return v.Version, nil
}

// Listener finds the process listening on addr's port: its pid and
// command line (lsof and ps). pid 0 when it can't tell.
func Listener(sys System, addr string) (int, string) {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return 0, ""
	}
	out, err := sys.Run.Run("lsof", "-nP", "-iTCP:"+port, "-sTCP:LISTEN", "-t")
	if err != nil {
		return 0, ""
	}
	pid, err := strconv.Atoi(strings.Fields(string(out) + " 0")[0])
	if err != nil || pid <= 0 {
		return 0, ""
	}
	cmd, _ := sys.Run.Run("ps", "-o", "command=", "-p", strconv.Itoa(pid))
	return pid, strings.TrimSpace(string(cmd))
}

// ErrBusy is returned when another server holds the port and --takeover
// was not given.
var ErrBusy = errors.New("port busy")

// PlanInstall works out what install will do. It only looks (the service's
// state, the port, the binary's version); nothing changes until the plan
// is executed.
func PlanInstall(o InstallOptions, sys System) (*Plan, error) {
	l := o.Layout
	if err := l.Supported(); err != nil {
		return nil, err
	}
	if o.Binary == "" {
		return nil, errors.New("no binary to install")
	}
	src, err := filepath.Abs(o.Binary)
	if err != nil {
		return nil, err
	}
	if st, err := os.Stat(src); err != nil {
		return nil, err
	} else if st.IsDir() || st.Mode()&0o111 == 0 {
		return nil, fmt.Errorf("%s is not an executable", src)
	}
	p := &Plan{}

	bin := src
	if !o.NoCopy {
		v, err := BinaryVersion(sys, src)
		if err != nil {
			return nil, err
		}
		vdir := filepath.Join(l.VersionsDir(), v)
		bin = l.CurrentBinary()
		dst := filepath.Join(vdir, "bin", "switchboard")
		p.add(fmt.Sprintf("copy %s to %s", src, dst), func() error { return copyFile(src, dst, 0o755) })
		relay := filepath.Join(filepath.Dir(src), "sb-relay")
		if st, err := os.Stat(relay); err == nil && st.Mode().IsRegular() && st.Mode().Perm()&0111 != 0 {
			target := filepath.Join(vdir, "bin", "sb-relay")
			p.add("copy host relay to "+target, func() error { return copyFile(relay, target, 0755) })
		}
		if nodes := NodeDirFor(src); nodes != "" {
			ndst := filepath.Join(vdir, "share", "switchboard", "sb-node")
			p.add(fmt.Sprintf("copy the sb-node builds %s to %s", nodes, ndst), func() error { return copyTree(nodes, ndst) })
		} else {
			p.Notes = append(p.Notes, "Note: no sb-node builds were found beside "+src+" (make build makes them); remote machines need them.")
		}
		if runtime := MainRuntimeFor(src); l.GOOS == "linux" && runtime != "" {
			target := filepath.Join(vdir, "share", "switchboard", "main-runtime")
			p.add("copy Linux Main runtime to "+target, func() error { return copyTree(runtime, target) })
		}
		rel := filepath.Join("versions", v)
		p.add(fmt.Sprintf("point %s at %s", l.Current(), rel), func() error { return swapSymlink(rel, l.Current()) })
	}

	spec := Spec{
		Label:       Label,
		Argv:        append([]string{bin, "serve"}, o.ServeArgs...),
		Home:        l.Home,
		Env:         EnvList(o.Env),
		LogFile:     filepath.Join(l.LogDir, "server.log"),
		CrashLog:    filepath.Join(l.LogDir, "crash.log"),
		Throttle:    10,
		StopTimeout: 30,
	}
	for i, a := range o.ServeArgs { // --log FILE is named in the comment too
		if v, ok := strings.CutPrefix(a, "--log="); ok {
			spec.LogFile = v
		} else if a == "--log" && i+1 < len(o.ServeArgs) {
			spec.LogFile = o.ServeArgs[i+1]
		}
	}
	var data, wdData []byte
	if l.GOOS == "darwin" {
		data, err = RenderLaunchd(spec)
		if err == nil {
			wdData, err = RenderWatchdog(WatchdogSpec{Label: WatchdogLabel, Target: l.Target(),
				Interval: WatchdogInterval, LogFile: filepath.Join(l.LogDir, "watchdog.log")})
		}
	} else {
		data, err = RenderSystemd(spec)
	}
	if err != nil {
		return nil, err
	}
	p.add("make the log folder "+l.LogDir, func() error { return os.MkdirAll(l.LogDir, 0o700) })
	file := l.ServiceFile()
	p.add("write "+file, func() error {
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return err
		}
		return writeAtomic(file, data, 0o644)
	})
	wdFile := l.WatchdogFile()
	if l.GOOS == "darwin" {
		p.add("write "+wdFile, func() error { return writeAtomic(wdFile, wdData, 0o644) })
		// It is reloaded below, to read the new file.
		if WatchdogLoaded(l, sys) {
			p.add("unload the watchdog: launchctl bootout "+l.WatchdogTarget(), func() error {
				if out, err := sys.Run.Run("launchctl", "bootout", l.WatchdogTarget()); err != nil {
					return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
				}
				return nil
			})
		}
	}

	// Whoever holds the port has to go first: the installed service (a
	// reinstall or an upgrade) or a server started by hand.
	addr := o.Addr
	if addr == "" {
		addr = "127.0.0.1:7317"
	}
	loaded := Loaded(l, sys)
	if loaded {
		p.add("stop the installed service (graceful; sessions keep running): "+stopCmd(l), func() error {
			if out, err := stopService(l, sys); err != nil {
				return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
			}
			return nil
		})
	} else if sys.Busy(addr) {
		pid, cmd := Listener(sys, addr)
		who := "another process"
		if pid > 0 {
			who = fmt.Sprintf("pid %d (%s)", pid, cmd)
		}
		if !o.Takeover {
			msg := fmt.Sprintf("%s is already taken by %s, likely a server started by hand.\n"+
				"Stop it first (it stops gracefully; sessions keep running), then install again:\n\n", addr, who)
			if pid > 0 {
				msg += fmt.Sprintf("kill -TERM %d\n", pid)
			} else {
				msg += "lsof -nP -iTCP:" + portOf(addr) + " -sTCP:LISTEN\n"
			}
			msg += "\nor let install do it: add --takeover"
			return nil, fmt.Errorf("%w: %s", ErrBusy, msg)
		}
		if pid == 0 {
			return nil, fmt.Errorf("%s is taken and install can't tell by whom (lsof found nothing): stop it yourself", addr)
		}
		if !strings.Contains(cmd, "switchboard") {
			return nil, fmt.Errorf("%s is taken by %s, which is not switchboard: install won't stop it", addr, who)
		}
		p.add(fmt.Sprintf("stop the server started by hand, %s, with SIGTERM (graceful; sessions keep running)", who), func() error {
			return sys.Signal(pid, syscall.SIGTERM)
		})
	}
	if loaded || sys.Busy(addr) {
		p.add(fmt.Sprintf("wait up to %s for %s to be free", StopWait, addr), func() error {
			const tick = 250 * time.Millisecond
			for waited := time.Duration(0); sys.Busy(addr); waited += tick {
				if waited >= StopWait {
					return fmt.Errorf("%s is still taken after %s", addr, StopWait)
				}
				sys.Sleep(tick)
			}
			return nil
		})
	}

	if l.GOOS == "darwin" {
		p.add(fmt.Sprintf("load it: launchctl bootstrap %s %s", l.Domain(), file), func() error {
			if out, err := sys.Run.Run("launchctl", "bootstrap", l.Domain(), file); err != nil {
				return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
			}
			return nil
		})
		// bootstrap can load the job without starting it (seen live: runs = 0
		// despite RunAtLoad), which left the server down. Start it explicitly
		// and wait until it listens.
		p.add(fmt.Sprintf("start it: launchctl kickstart %s/%s, and wait up to %s for %s", l.Domain(), Label, StopWait, addr), func() error {
			if out, err := sys.Run.Run("launchctl", "kickstart", l.Domain()+"/"+Label); err != nil {
				return fmt.Errorf("launchctl kickstart: %v: %s", err, strings.TrimSpace(string(out)))
			}
			const tick = 250 * time.Millisecond
			for waited := time.Duration(0); !sys.Busy(addr); waited += tick {
				if waited >= StopWait {
					return fmt.Errorf("the service did not start listening on %s within %s: see %s", addr, StopWait, spec.LogFile)
				}
				sys.Sleep(tick)
			}
			return nil
		})
		// launchd skips KeepAlive restarts (and RunAtLoad) while the GUI
		// domain is in on-demand-only mode; the watchdog kickstarts it then.
		p.add(fmt.Sprintf("load the watchdog (restarts it within %d s if launchd doesn't): launchctl bootstrap %s %s", WatchdogInterval, l.UserDomain(), wdFile), func() error {
			if out, err := sys.Run.Run("launchctl", "bootstrap", l.UserDomain(), wdFile); err != nil {
				return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
			}
			return nil
		})
		p.Notes = append(p.Notes, "It starts at login (a LaunchAgent), not at boot: after a reboot it waits until you log in.\n"+
			"Colima must come up too; serve waits for Docker, and switchboard doctor says if Colima won't start at login.")
	} else {
		p.add("load it: systemctl --user daemon-reload && systemctl --user enable --now "+UnitName, func() error {
			for _, args := range [][]string{{"--user", "daemon-reload"}, {"--user", "enable", "--now", UnitName}} {
				if out, err := sys.Run.Run("systemctl", args...); err != nil {
					return fmt.Errorf("systemctl %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
				}
			}
			return nil
		})
		p.Notes = append(p.Notes, LingerNote(o.User))
	}
	p.Notes = append(p.Notes, fmt.Sprintf("Check it with: switchboard health   (logs: switchboard logs -f, %s)", spec.LogFile))
	return p, nil
}

// LingerNote tells a Linux user how to keep the unit running after logout
// (docs/machines.md §8.1: the command, ready to copy, never run).
func LingerNote(user string) string {
	if user == "" {
		user = "$USER"
	}
	return "A user unit stops when you log out and starts only when you log in. To keep it running\n" +
		"and start it at boot, turn lingering on (needs sudo; switchboard never runs it):\n\n" +
		"sudo loginctl enable-linger " + user
}

func portOf(addr string) string {
	_, p, _ := net.SplitHostPort(addr)
	return p
}

func stopCmd(l Layout) string {
	if l.GOOS == "darwin" {
		return "launchctl bootout " + l.Target()
	}
	return "systemctl --user stop " + UnitName
}

func stopService(l Layout, sys System) ([]byte, error) {
	if l.GOOS == "darwin" {
		return sys.Run.Run("launchctl", "bootout", l.Target())
	}
	return sys.Run.Run("systemctl", "--user", "stop", UnitName)
}

// PlanUninstall unloads and removes the service. The state directory, the
// logs and the installed versions are left alone; the notes say where they
// are.
func PlanUninstall(l Layout, sys System) (*Plan, error) {
	if err := l.Supported(); err != nil {
		return nil, err
	}
	p := &Plan{}
	file := l.ServiceFile()
	if l.GOOS == "darwin" {
		// The watchdog goes first, or it would start the server again.
		if WatchdogLoaded(l, sys) {
			p.add("unload the watchdog: launchctl bootout "+l.WatchdogTarget(), func() error {
				if out, err := sys.Run.Run("launchctl", "bootout", l.WatchdogTarget()); err != nil {
					return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
				}
				return nil
			})
		}
		if Loaded(l, sys) {
			p.add("stop and unload it (graceful; sessions keep running): launchctl bootout "+l.Target(), func() error {
				if out, err := sys.Run.Run("launchctl", "bootout", l.Target()); err != nil {
					return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
				}
				return nil
			})
		}
	} else if _, err := os.Stat(file); err == nil || Loaded(l, sys) {
		p.add("stop and disable it (graceful; sessions keep running): systemctl --user disable --now "+UnitName, func() error {
			if out, err := sys.Run.Run("systemctl", "--user", "disable", "--now", UnitName); err != nil {
				return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
			}
			return nil
		})
	}
	if wd := l.WatchdogFile(); l.GOOS == "darwin" {
		if _, err := os.Stat(wd); err == nil {
			p.add("remove "+wd, func() error { return os.Remove(wd) })
		}
	}
	if _, err := os.Stat(file); err == nil {
		p.add("remove "+file, func() error { return os.Remove(file) })
		if l.GOOS != "darwin" {
			p.add("systemctl --user daemon-reload", func() error {
				_, err := sys.Run.Run("systemctl", "--user", "daemon-reload")
				return err
			})
		}
	}
	if len(p.Steps) == 0 {
		p.Notes = append(p.Notes, "The service is not installed; nothing to do.")
	}
	p.Notes = append(p.Notes, "Kept: the state directory, the logs ("+l.LogDir+") and the installed versions.\n"+
		"Sessions in tmux and Docker keep running. To delete the installed versions too:\n\n"+
		"rm -rf "+shellQuote(l.DataDir))
	return p, nil
}

// UninstallOptions say what `switchboard uninstall` removes besides the
// service.
type UninstallOptions struct {
	// Binaries: the installed versions and the current link (DataDir),
	// and BinLink when it points into DataDir.
	Binaries bool
	BinLink  string // ~/.local/bin/switchboard, which install.sh makes
	// Purge: also the state (sessions, tasks, pairings), the config
	// (the API key, the CLI's credentials) and the logs.
	Purge     bool
	StateDir  string
	ConfigDir string
}

// PlanUninstallWith is PlanUninstall, then what o names.
func PlanUninstallWith(l Layout, sys System, o UninstallOptions) (*Plan, error) {
	p, err := PlanUninstall(l, sys)
	if err != nil {
		return nil, err
	}
	notes := p.Notes[:0]
	for _, n := range p.Notes {
		if !strings.HasPrefix(n, "Kept:") && !strings.HasPrefix(n, "The service is not installed") {
			notes = append(notes, n)
		}
	}
	p.Notes = notes
	removeAll := func(what, dir string) {
		if dir == "" {
			return
		}
		if _, err := os.Lstat(dir); err != nil {
			return
		}
		p.add("remove "+what+" "+dir, func() error { return os.RemoveAll(dir) })
	}
	if o.Binaries {
		if o.BinLink != "" {
			if t, err := os.Readlink(o.BinLink); err == nil && within(t, l.DataDir) {
				p.add("remove the link "+o.BinLink, func() error { return os.Remove(o.BinLink) })
			}
		}
		removeAll("the installed versions", l.DataDir)
	}
	if o.Purge {
		removeAll("the state (sessions, tasks, pairings)", o.StateDir)
		removeAll("the config (the API key, this machine's CLI credentials)", o.ConfigDir)
		removeAll("the logs", l.LogDir)
	}
	var kept []string
	if !o.Binaries {
		kept = append(kept, "the installed versions ("+l.DataDir+")")
	}
	if !o.Purge {
		kept = append(kept, "the state ("+o.StateDir+")", "the config ("+o.ConfigDir+")", "the logs ("+l.LogDir+")")
	}
	if len(kept) > 0 {
		p.Notes = append(p.Notes, "Kept: "+strings.Join(kept, ", ")+".\nTo delete those too: switchboard uninstall --purge")
	}
	p.Notes = append(p.Notes, "Sessions in tmux and Docker keep running; the agent images stay in Docker (docker image ls 'switchboard-*').")
	return p, nil
}

// within says whether path is dir or inside it.
func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func shellQuote(s string) string {
	if !strings.ContainsAny(s, " '\"\\$`!*?&;|<>(){}[]#~") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// NodeDirFor finds the sb-node builds that ship with a binary:
// share/switchboard/sb-node beside its bin/ folder or beside it (serve's
// defaultNodeDir looks in the same places). "" when there are none.
func NodeDirFor(bin string) string {
	if r, err := filepath.EvalSymlinks(bin); err == nil {
		bin = r
	}
	for _, d := range []string{
		filepath.Join(filepath.Dir(filepath.Dir(bin)), "share", "switchboard", "sb-node"),
		filepath.Join(filepath.Dir(bin), "share", "switchboard", "sb-node"),
	} {
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			return d
		}
	}
	return ""
}

// MainRuntimeFor finds the packaged Linux runtime beside the server binary.
func MainRuntimeFor(bin string) string {
	if r, err := filepath.EvalSymlinks(bin); err == nil {
		bin = r
	}
	dir := filepath.Join(filepath.Dir(filepath.Dir(bin)), "share", "switchboard", "main-runtime")
	if st, err := os.Stat(dir); err == nil && st.IsDir() {
		return dir
	}
	return ""
}

// writeAtomic writes data to path through a temporary file and a rename,
// so a reader (or a running binary) never sees half a file.
func writeAtomic(path string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// copyFile copies src to dst (a new inode: a running copy of dst is left
// alone).
func copyFile(src, dst string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return writeAtomic(dst, data, mode)
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		return copyFile(path, target, info.Mode().Perm())
	})
}

// swapSymlink points link at target atomically (a new link, renamed over).
func swapSymlink(target, link string) error {
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		return err
	}
	if st, err := os.Lstat(link); err == nil && st.Mode()&os.ModeSymlink == 0 {
		return fmt.Errorf("%s exists and is not a symlink", link)
	}
	tmp := link + ".new"
	_ = os.Remove(tmp)
	if err := os.Symlink(target, tmp); err != nil {
		return err
	}
	return os.Rename(tmp, link)
}
