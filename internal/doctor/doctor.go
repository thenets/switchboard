// Package doctor checks what the server needs on this machine and says how
// to fix what is missing (`switchboard doctor`, docs/production.md step 2).
//
// Fixes follow docs/machines.md §8.1: the consequence in plain words, then
// the exact command on its own line, ready to copy. Doctor never runs a
// fix; it only looks. Every look goes through Env, so tests use fakes.
package doctor

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"switchboard/internal/agent"
	"switchboard/internal/host"
	"switchboard/internal/service"
)

// Level is how a check came out.
type Level int

const (
	OK   Level = iota
	Info       // nothing to fix; worth knowing
	Warn       // works, but something is degraded or will be
	Fail       // broken
)

func (l Level) String() string {
	return [...]string{"ok", "info", "warn", "FAIL"}[l]
}

// Result is one check.
type Result struct {
	Name   string
	Level  Level
	Must   bool   // a must-have: Fail makes doctor exit non-zero
	Detail string // what was found
	Why    string // what happens if nobody acts
	Fix    string // the command to copy (never run)
}

// HealthReport is what GET /health said, reduced to what doctor shows.
type HealthReport struct {
	OK               bool
	Version          string
	Build            int
	Failing          []string // "name: detail" of each failing check
	MainBackend      string
	ContainerWorkers string
	// Listeners is what the server listens on (its "listeners" check);
	// nil from a server too old to say.
	Listeners []NetAddr
}

// NetAddr is an address with its network class (internal/server's
// NetClass: loopback, lan, tailnet, docker-vm, public, any).
type NetAddr struct {
	Addr  string
	Class string
	// Serve: serve --lan listens on it (Addrs only).
	Serve bool
}

// Env is everything doctor looks at.
type Env struct {
	GOOS      string
	User      string
	Version   string // this binary's
	StateDir  string
	ConfigDir string
	CodexHome string
	RepoDir   string // the switchboard checkout this binary was built in, if known
	Layout    service.Layout
	Addr      string    // serve's loopback address
	Addrs     []NetAddr // this machine's addresses on serve's port, classified
	Images    []string  // the container agents' images
	Registry  string    // where the release's images are pulled from (host.ImageRegistry); "" none

	LookPath  func(string) (string, error)
	Run       service.Runner
	Stat      func(string) (os.FileInfo, error)
	Busy      func(addr string) bool
	Health    func() (HealthReport, error)
	FreeBytes func(path string) (uint64, error)
}

// Disk thresholds for the state folder's volume.
const (
	DiskFail = 256 << 20 // the server's own /health fails below this
	DiskWarn = 2 << 30
)

// Run makes every check, in the order they are shown.
func Run(e Env) []Result {
	var rs []Result
	add := func(r Result) { rs = append(rs, r) }
	mac := e.GOOS == "darwin"

	add(Result{Name: "version", Level: Info, Detail: "switchboard " + e.Version + " (" + e.GOOS + ")"})

	add(e.tool("tmux", []string{"-V"}, "Sessions run in tmux: without it no session can start.", true))
	add(e.tool("git", []string{"--version"}, "Channels clone and merge with git: without it no channel works.", true))

	docker := e.tool("docker", []string{"--version"}, "Container agents need the Docker CLI.", mac)
	if !mac && docker.Level == Fail {
		docker.Level = Warn
	}
	add(docker)
	if mac {
		add(e.tool("colima", []string{"version"}, "On this Mac, Docker runs in Colima's VM.", true))
	}
	daemonUp := false
	if docker.Level == OK {
		args := []string{"version", "--format", "{{.Server.Version}}"}
		if !mac {
			args = append([]string{"--host", "unix:///var/run/docker.sock"}, args...)
		}
		out, err := e.Run.Run("docker", args...)
		if err == nil {
			daemonUp = true
			add(Result{Name: "docker-daemon", Level: OK, Detail: "docker server " + strings.TrimSpace(string(out))})
		} else {
			r := Result{Name: "docker-daemon", Level: Warn, Detail: "not answering",
				Why: "Container sessions wait until Docker is up (serve keeps retrying, and /health says docker is down)."}
			if mac {
				r.Fix = "colima start"
			} else {
				r.Fix = "sudo systemctl start docker"
			}
			add(r)
		}
	}
	if mac {
		add(e.colimaAtLogin())
	} else if !daemonUp {
		r := e.tool("bwrap", []string{"--version"}, "Linux Main can use Bubblewrap when Docker is unavailable.", true)
		if r.Level == Fail {
			r.Fix = e.installCmd("bubblewrap")
		}
		add(r)
	}
	add(e.images(daemonUp))

	add(e.apiKey())
	if dir := e.CodexHome; dir != "" {
		r := Result{Name: "codex-login", Level: OK, Detail: "signed in for containers"}
		if !agent.CodexSignedIn(dir) {
			r.Level, r.Detail = Warn, "Codex CLI isn't signed in for containers"
			r.Fix = agent.CodexLoginCommand(dir)
		} else if info, err := e.Stat(dir); err == nil && info.Mode().Perm() != 0700 {
			r.Level, r.Detail = Warn, "Codex home should be private"
			r.Fix = "chmod 700 " + shq(dir)
		}
		add(r)
	}
	add(e.tlsKey())
	add(e.stateDir())
	add(e.disk())

	svc, running := e.service()
	add(svc)
	if mac {
		if r, ok := e.watchdog(); ok {
			add(r)
		}
	}
	if e.GOOS == "linux" {
		add(e.linger())
	}
	add(e.health(running))
	add(e.listen(running))
	if r, ok := e.listeners(); ok {
		add(r)
	}
	add(e.logs())
	return rs
}

func (e Env) installCmd(pkg string) string {
	if e.GOOS == "darwin" {
		return "brew install " + pkg
	}
	return "sudo apt-get install -y " + pkg
}

func (e Env) tool(name string, versionArgs []string, why string, must bool) Result {
	r := Result{Name: name, Must: must}
	path, err := e.LookPath(name)
	if err != nil {
		r.Level, r.Detail, r.Why, r.Fix = Fail, "not found in PATH", why, e.installCmd(name)
		return r
	}
	out, err := e.Run.Run(path, versionArgs...)
	if err != nil {
		r.Level, r.Detail, r.Why = Fail, fmt.Sprintf("%s does not run: %v", path, err), why
		r.Fix = e.installCmd(name)
		if e.GOOS == "darwin" {
			r.Fix = "brew reinstall " + name
		}
		return r
	}
	v := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
	r.Level, r.Detail = OK, v+" ("+path+")"
	return r
}

func (e Env) colimaAtLogin() Result {
	agent := filepath.Join(e.Layout.Home, "Library", "LaunchAgents", "homebrew.mxcl.colima.plist")
	if _, err := e.Stat(agent); err == nil {
		return Result{Name: "colima-login", Level: OK, Detail: "Colima starts at login (brew services)"}
	}
	return Result{Name: "colima-login", Level: Warn, Detail: "Colima does not start at login",
		Why: "After a reboot Docker stays down until someone starts Colima, and container sessions wait for it.",
		Fix: "brew services start colima"}
}

func (e Env) images(daemonUp bool) Result {
	r := Result{Name: "images"}
	if len(e.Images) == 0 {
		r.Level, r.Detail = Info, "no container agents are defined"
		return r
	}
	if !daemonUp {
		r.Level, r.Detail = Info, "can't tell: Docker is not answering"
		return r
	}
	var missing []string
	for _, img := range e.Images {
		if _, err := e.Run.Run("docker", "image", "inspect", "--format", "{{.Id}}", img); err != nil {
			missing = append(missing, img)
		}
	}
	if len(missing) == 0 {
		r.Level, r.Detail = OK, strings.Join(e.Images, ", ")
		return r
	}
	r.Level, r.Detail = Warn, "not built: "+strings.Join(missing, ", ")
	r.Why = "Agents in those images can't start until they are built."
	r.Fix = "make agent-images"
	switch {
	case e.RepoDir != "":
		r.Fix = "make -C " + shq(e.RepoDir) + " agent-images"
	case e.Registry != "":
		r.Why = "Agents in those images can't start until they are here. The server pulls them from " + e.Registry +
			" once Docker answers (switchboard logs); to pull them now:"
		var cmds []string
		for _, img := range missing {
			remote := host.RemoteImage(e.Registry, img)
			cmds = append(cmds, "docker pull "+shq(remote)+" && docker tag "+shq(remote)+" "+shq(img))
		}
		r.Fix = strings.Join(cmds, " && ")
	}
	return r
}

// apiKey: whether the key file exists, its size and mode. It is never
// opened.
func (e Env) apiKey() Result {
	path := filepath.Join(e.ConfigDir, "anthropic-api-key")
	r := Result{Name: "api-key"}
	st, err := e.Stat(path)
	if err != nil || st.Size() == 0 {
		r.Level = Warn
		r.Detail = path + " is missing"
		if err == nil {
			r.Detail = path + " is empty"
		}
		r.Why = "The main session, titles, voice cleanup and spoken goodbyes need an Anthropic API key. Copy the key, then:"
		if e.GOOS == "darwin" {
			r.Fix = "(umask 077; mkdir -p " + shq(e.ConfigDir) + " && pbpaste > " + shq(path) + ")"
		} else {
			r.Fix = "(umask 077; mkdir -p " + shq(e.ConfigDir) + " && cat > " + shq(path) + ")"
		}
		return r
	}
	r.Detail = fmt.Sprintf("present, %d bytes, mode %04o", st.Size(), st.Mode().Perm())
	if st.Mode().Perm()&0o077 != 0 {
		r.Level, r.Why, r.Fix = Warn, "Other users of this machine can read the key.", "chmod 600 "+shq(path)
		return r
	}
	r.Level = OK
	return r
}

func (e Env) tlsKey() Result {
	path := filepath.Join(e.StateDir, "tls-key.pem")
	st, err := e.Stat(path)
	if err != nil {
		return Result{Name: "tls-key", Level: Info, Detail: "none yet: serve makes it at its first start (pairing happens after)"}
	}
	if st.Mode().Perm()&0o077 != 0 {
		return Result{Name: "tls-key", Level: Fail, Must: true, Detail: fmt.Sprintf("%s is mode %04o", path, st.Mode().Perm()),
			Why: "Whoever reads the server's TLS key can pose as the server to paired devices.", Fix: "chmod 600 " + shq(path)}
	}
	return Result{Name: "tls-key", Level: OK, Detail: fmt.Sprintf("present, mode %04o", st.Mode().Perm())}
}

func (e Env) stateDir() Result {
	st, err := e.Stat(e.StateDir)
	if err != nil {
		return Result{Name: "state-dir", Level: Info, Detail: e.StateDir + " does not exist yet (made at the first start)"}
	}
	if !st.IsDir() {
		return Result{Name: "state-dir", Level: Fail, Must: true, Detail: e.StateDir + " is not a folder",
			Why: "The server can't keep its sessions, pairings or machines."}
	}
	if st.Mode().Perm()&0o077 != 0 {
		return Result{Name: "state-dir", Level: Warn, Detail: fmt.Sprintf("%s is mode %04o", e.StateDir, st.Mode().Perm()),
			Why: "Other users can read paired devices and session logs (serve tightens it at its next start).",
			Fix: "chmod 700 " + shq(e.StateDir)}
	}
	return Result{Name: "state-dir", Level: OK, Detail: fmt.Sprintf("%s, mode %04o", e.StateDir, st.Mode().Perm())}
}

func (e Env) disk() Result {
	dir := e.StateDir
	if _, err := e.Stat(dir); err != nil {
		dir = e.Layout.Home
	}
	free, err := e.FreeBytes(dir)
	if err != nil {
		return Result{Name: "disk", Level: Info, Detail: "can't tell: " + err.Error()}
	}
	d := fmt.Sprintf("%s free on %s's volume", human(free), dir)
	switch {
	case free < DiskFail:
		return Result{Name: "disk", Level: Fail, Must: true, Detail: d,
			Why: "Saving state starts failing below 256 MiB: free some space."}
	case free < DiskWarn:
		return Result{Name: "disk", Level: Warn, Detail: d, Why: "Under 2 GiB: session logs and images will fill it."}
	}
	return Result{Name: "disk", Level: OK, Detail: d}
}

// service: installed? running? The second value says whether it runs.
func (e Env) service() (Result, bool) {
	l := e.Layout
	file := l.ServiceFile()
	if _, err := e.Stat(file); err != nil {
		return Result{Name: "service", Level: Warn, Detail: "not installed",
			Why: "The server runs only while it is started by hand: nothing restarts it after a crash or a reboot. See what install would do:",
			Fix: "switchboard install --lan --dry-run"}, false
	}
	if l.GOOS == "darwin" {
		out, err := e.Run.Run("launchctl", "print", l.Target())
		if err != nil {
			return Result{Name: "service", Level: Fail, Detail: file + " is installed but not loaded",
				Why: "Nothing starts the server.", Fix: "launchctl bootstrap " + l.Domain() + " " + shq(file)}, false
		}
		state, pid := launchdField(string(out), "state"), launchdField(string(out), "pid")
		if state == "running" {
			return Result{Name: "service", Level: OK, Detail: "running (launchd, pid " + pid + ")"}, true
		}
		r := Result{Name: "service", Level: Fail, Detail: "loaded, but " + orDash(state),
			Why: "launchd restarts it after " + strconv.Itoa(10) + " s; if it keeps stopping, read the logs (switchboard logs).",
			Fix: "launchctl kickstart -k " + l.Target()}
		if code := launchdField(string(out), "last exit code"); code != "" {
			r.Detail += ", last exit code " + code
		}
		return r, false
	}
	if _, err := e.Run.Run("systemctl", "--user", "is-active", "--quiet", service.UnitName); err != nil {
		return Result{Name: "service", Level: Fail, Detail: "installed, not running",
			Why: "Nothing serves the iPhone. Start it, then read the logs if it stops again:",
			Fix: "systemctl --user enable --now " + service.UnitName}, false
	}
	return Result{Name: "service", Level: OK, Detail: "running (systemd user unit)"}, true
}

// watchdog: the macOS job that kickstarts the server when launchd's own
// KeepAlive doesn't. Only checked once the service is installed.
func (e Env) watchdog() (Result, bool) {
	l := e.Layout
	if _, err := e.Stat(l.ServiceFile()); err != nil {
		return Result{}, false
	}
	file := l.WatchdogFile()
	if _, err := e.Stat(file); err != nil {
		return Result{Name: "watchdog", Level: Warn, Detail: "not installed",
			Why: "launchd may not restart the server after a crash (the GUI domain's on-demand-only mode); the watchdog does. Install again to add it:",
			Fix: "switchboard install --lan"}, true
	}
	if _, err := e.Run.Run("launchctl", "print", l.WatchdogTarget()); err != nil {
		return Result{Name: "watchdog", Level: Warn, Detail: file + " is installed but not loaded",
			Why: "Nothing restarts the server if launchd doesn't.", Fix: "launchctl bootstrap " + l.UserDomain() + " " + shq(file)}, true
	}
	return Result{Name: "watchdog", Level: OK, Detail: fmt.Sprintf("loaded (%s, every %d s)", l.UserDomain(), service.WatchdogInterval)}, true
}

// launchdField reads "key = value" from launchctl print.
func launchdField(out, key string) string {
	for _, line := range strings.Split(out, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), " = ")
		if ok && k == key {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func (e Env) linger() Result {
	user := e.User
	if user == "" {
		user = "$USER"
	}
	out, err := e.Run.Run("loginctl", "show-user", e.User, "--property=Linger")
	if err != nil {
		return Result{Name: "linger", Level: Info, Detail: "can't tell (loginctl show-user failed)"}
	}
	if strings.TrimSpace(string(out)) == "Linger=yes" {
		return Result{Name: "linger", Level: OK, Detail: "on: the unit runs without a login"}
	}
	return Result{Name: "linger", Level: Warn, Detail: "off",
		Why: "If you don't run this command, the server stops when you log out and starts only when you log in.",
		Fix: "sudo loginctl enable-linger " + user}
}

func (e Env) health(running bool) Result {
	h, err := e.Health()
	if err != nil {
		if e.Busy(e.Addr) {
			return Result{Name: "health", Level: Fail, Must: true, Detail: e.Addr + " is taken but GET /health fails: " + err.Error(),
				Why: "Something holds the server's port and isn't a working server."}
		}
		r := Result{Name: "health", Level: Warn, Detail: "no server answers at " + e.Addr}
		if running {
			r.Level, r.Must = Fail, true
			r.Why = "The service runs but doesn't listen: read why in the log."
			r.Fix = "switchboard logs -n 100"
		}
		return r
	}
	if !h.OK {
		return Result{Name: "health", Level: Fail, Must: true, Detail: "not ok: " + strings.Join(h.Failing, "; "),
			Why: "See every check with switchboard health; the log says more.", Fix: "switchboard health"}
	}
	r := Result{Name: "health", Level: OK, Detail: fmt.Sprintf("ok, server %s (build %d)", h.Version, h.Build)}
	if h.MainBackend != "" {
		r.Detail += "; Main " + h.MainBackend
	}
	if h.ContainerWorkers != "" {
		r.Detail += "; container workers: " + h.ContainerWorkers
	}
	if h.Version != e.Version {
		r.Level = Warn
		r.Why = "The running server is " + h.Version + " and this binary is " + e.Version + ": it was not restarted after the last build or install."
	}
	return r
}

func (e Env) listen(running bool) Result {
	if !running && e.Busy(e.Addr) {
		return Result{Name: "listen", Level: Warn, Detail: e.Addr + " is held by a server that the service didn't start",
			Why: "A server started by hand is not restarted after a crash or a reboot. Let install stop it and take over:",
			Fix: "switchboard install --lan --takeover"}
	}
	served := []string{e.Addr + " (loopback)"}
	var skipped []string
	for _, a := range e.Addrs {
		switch {
		case a.Serve:
			served = append(served, a.Addr+" ("+a.Class+")")
		case a.Class != "loopback":
			skipped = append(skipped, a.Addr+" ("+a.Class+")")
		}
	}
	d := "with --lan: " + strings.Join(served, ", ")
	if len(served) == 1 {
		d = "loopback " + e.Addr + "; no private LAN or Tailscale address for --lan"
	}
	if len(skipped) > 0 {
		d += "; never served: " + strings.Join(skipped, ", ")
	}
	return Result{Name: "listen", Level: Info, Detail: d}
}

// listeners is what the running server listens on, each with its class:
// a warning if one is on a public address (or, from an older build, on
// the Docker VM's network).
func (e Env) listeners() (Result, bool) {
	h, err := e.Health()
	if err != nil || h.Listeners == nil {
		return Result{}, false
	}
	var parts, public, vm, every []string
	for _, l := range h.Listeners {
		parts = append(parts, l.Addr+" ("+l.Class+")")
		switch l.Class {
		case "any":
			every = append(every, l.Addr)
		case "public":
			public = append(public, l.Addr)
		case "docker-vm":
			vm = append(vm, l.Addr)
		}
	}
	r := Result{Name: "listeners", Level: OK, Detail: strings.Join(parts, ", ")}
	switch {
	case len(every) > 0:
		r.Level = Warn
		r.Why = "The server listens on every address (" + strings.Join(every, ", ") + ", serve --any-address): any network that reaches this machine, the internet too, can try to connect. TLS and pairing still guard it, but this is risky (docs/security.md). To listen on private addresses only again:"
		r.Fix = "switchboard install --lan"
	case len(public) > 0:
		r.Level = Warn
		r.Why = "The server listens on a public address (" + strings.Join(public, ", ") + "): the internet may reach it. Its filter refuses those requests (403), but it should not listen there at all. Drop that --addr and reinstall:"
		r.Fix = "switchboard install --lan"
	case len(vm) > 0:
		r.Level = Warn
		r.Why = "The server listens on the Docker VM's network (" + strings.Join(vm, ", ") + "): it is an older build. Install this one:"
		r.Fix = "switchboard install --lan"
	}
	return r, true
}

func (e Env) logs() Result {
	path := filepath.Join(e.Layout.LogDir, "server.log")
	st, err := e.Stat(path)
	if err != nil {
		return Result{Name: "logs", Level: Info, Detail: path + " (not written yet)"}
	}
	return Result{Name: "logs", Level: Info, Detail: fmt.Sprintf("%s, %s (switchboard logs -f)", path, human(uint64(st.Size())))}
}

// Print writes the results; each fix is a line of its own with no
// prompt, so it pastes cleanly.
func Print(w io.Writer, rs []Result) {
	for _, r := range rs {
		fmt.Fprintf(w, "%-4s  %-13s %s\n", r.Level, r.Name, r.Detail)
		if r.Level >= Warn && (r.Why != "" || r.Fix != "") {
			if r.Why != "" {
				fmt.Fprintf(w, "      %s\n", r.Why)
			}
			if r.Fix != "" {
				fmt.Fprintf(w, "\n%s\n\n", r.Fix)
			}
		}
	}
	fails, warns := Count(rs)
	switch {
	case fails > 0:
		fmt.Fprintf(w, "\n%d must-have(s) missing, %d warning(s).\n", fails, warns)
	case warns > 0:
		fmt.Fprintf(w, "\nThe must-haves are there; %d warning(s).\n", warns)
	default:
		fmt.Fprintln(w, "\nAll good.")
	}
}

// Count returns the failing must-haves and the other problems.
func Count(rs []Result) (fails, warns int) {
	for _, r := range rs {
		switch {
		case r.Level == Fail && r.Must:
			fails++
		case r.Level >= Warn:
			warns++
		}
	}
	return
}

// Names lists the problems' names, sorted (tests).
func Names(rs []Result, min Level) []string {
	var out []string
	for _, r := range rs {
		if r.Level >= min {
			out = append(out, r.Name)
		}
	}
	sort.Strings(out)
	return out
}

func human(n uint64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GiB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func shq(s string) string {
	if !strings.ContainsAny(s, " '\"\\$`!*?&;|<>(){}[]#~") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
