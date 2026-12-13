package node

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Tri-state answers: a check that can't tell says so, never "safe" (§8).
const (
	Yes      = "yes"
	No       = "no"
	CantTell = "can't tell"
)

// Harness is one agent command, found or missing (§4).
type Harness struct {
	Name     string `json:"name"`
	Command  string `json:"command"`
	Found    bool   `json:"found"`
	Path     string `json:"path,omitempty"`
	Version  string `json:"version,omitempty"`
	LoggedIn string `json:"logged_in,omitempty"`  // yes, no, can't tell
	AllowAll string `json:"allows_all,omitempty"` // W9: yes, no, can't tell
}

// RootInfo is one folder root as the machine sees it.
type RootInfo struct {
	Root      string `json:"root"`
	Path      string `json:"path"`
	Exists    bool   `json:"exists"`
	HoldsHome bool   `json:"holds_home"` // W4: ~, /, a drive root, or a parent of home
}

// Probe is the read-only look at a machine (§2.2 step 5, §4, §8). It
// changes nothing and never reads a token.
type Probe struct {
	Version   string     `json:"version"`
	Proto     int        `json:"proto"`
	OS        string     `json:"os"`
	Arch      string     `json:"arch"`
	Hostname  string     `json:"hostname"`
	User      string     `json:"user"`
	UID       string     `json:"uid"`
	Home      string     `json:"home"`
	MemBytes  uint64     `json:"mem_bytes,omitempty"`
	DiskFree  uint64     `json:"disk_free,omitempty"`
	Harnesses []Harness  `json:"harnesses"`
	Git       bool       `json:"git"`
	GitVer    string     `json:"git_version,omitempty"`
	Roots     []RootInfo `json:"roots"`

	Root          bool      `json:"root"`            // W1
	SudoNoPass    string    `json:"sudo_nopass"`     // W2
	Docker        string    `json:"docker"`          // W3
	GitAccess     string    `json:"git_access"`      // W10
	PasswordAuth  string    `json:"password_auth"`   // W12
	KillsAtLogout string    `json:"kills_at_logout"` // W13
	Time          time.Time `json:"time"`
}

func run(timeout time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var out bytes.Buffer
	c := exec.CommandContext(ctx, name, args...)
	c.Stdout, c.Stderr = &out, &out
	c.Stdin = nil
	err := c.Run()
	return strings.TrimSpace(out.String()), err
}

// inLogin runs a shell command in a login shell, where harnesses are on PATH.
func inLogin(timeout time.Duration, script string) (string, error) {
	argv := loginShellArgs()
	return run(timeout, argv[0], append(argv[1:], script)...)
}

func loginShellArgs() []string {
	sh := os.Getenv("SHELL")
	switch filepath.Base(sh) {
	case "bash", "zsh", "sh", "dash", "ksh":
	default:
		sh = "/bin/sh"
	}
	return []string{sh, "-lc"}
}

// RunProbe looks at this machine. harnesses maps a name to its command;
// roots are the machine's folder roots.
func RunProbe(harnesses map[string]string, roots []string) Probe {
	p := Probe{Version: Version, Proto: Proto, OS: runtime.GOOS, Arch: runtime.GOARCH, Time: time.Now()}
	p.Hostname, _ = os.Hostname()
	if u, err := user.Current(); err == nil {
		p.User, p.UID, p.Home = u.Username, u.Uid, u.HomeDir
	}
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		p.Home = h // $HOME, where SSH logins and the harnesses look
	}
	p.MemBytes = memBytes()
	p.DiskFree = diskFree(p.Home)
	win := runtime.GOOS == "windows"

	names := make([]string, 0, len(harnesses))
	for n := range harnesses {
		names = append(names, n)
	}
	sortStrings(names)
	for _, n := range names {
		p.Harnesses = append(p.Harnesses, probeHarness(n, harnesses[n], p.Home, win))
	}
	if win {
		_, err := run(5*time.Second, "where", "git")
		p.Git = err == nil
	} else if path, err := inLogin(10*time.Second, "command -v git"); err == nil && path != "" {
		p.Git = true
	}
	if p.Git {
		p.GitVer, _ = run(5*time.Second, "git", "--version")
	}
	for _, r := range roots {
		ri := RootInfo{Root: r, Path: filepath.Clean(ExpandRoot(r))}
		if st, err := os.Stat(ri.Path); err == nil && st.IsDir() {
			ri.Exists = true
		}
		real, home := resolve(ri.Path), resolve(p.Home)
		rel, err := filepath.Rel(real, home)
		ri.HoldsHome = filepath.Dir(real) == real || (err == nil && (rel == "." || !strings.HasPrefix(rel, "..")))
		p.Roots = append(p.Roots, ri)
	}

	p.SudoNoPass, p.Docker, p.GitAccess, p.PasswordAuth, p.KillsAtLogout = CantTell, CantTell, CantTell, CantTell, No
	if win {
		p.KillsAtLogout = CantTell
		return p
	}
	p.Root = p.UID == "0"
	if _, err := exec.LookPath("sudo"); err != nil {
		p.SudoNoPass = No
	} else if _, err := run(5*time.Second, "sudo", "-n", "true"); err == nil {
		p.SudoNoPass = Yes
	} else {
		p.SudoNoPass = No
	}
	if groups, err := run(5*time.Second, "id", "-Gn"); err == nil {
		p.Docker = No
		for _, g := range strings.Fields(groups) {
			if g == "docker" {
				p.Docker = Yes
			}
		}
	}
	p.GitAccess = gitAccess(p.Home)
	p.PasswordAuth = passwordAuth()
	if runtime.GOOS == "linux" {
		p.KillsAtLogout = killsAtLogout(p.User)
	}
	return p
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

// ProbeHarness checks one harness on this machine, as the probe does: found
// on the login shell's PATH, its version, and whether its own status
// command says it is signed in (yes, no or can't tell; nothing else it
// prints is kept). The server uses it for harnesses on its own host.
func ProbeHarness(name, command string) Harness {
	home, _ := os.UserHomeDir()
	return probeHarness(name, command, home, runtime.GOOS == "windows")
}

func probeHarness(name, command, home string, win bool) Harness {
	h := Harness{Name: name, Command: command}
	if win {
		if out, err := run(5*time.Second, "where", command); err == nil && out != "" {
			h.Found, h.Path = true, strings.Split(out, "\n")[0]
		}
	} else if out, err := inLogin(10*time.Second, "command -v "+shQuote(command)); err == nil && out != "" {
		lines := strings.Split(out, "\n")
		h.Found, h.Path = true, strings.TrimSpace(lines[len(lines)-1])
	}
	if !h.Found {
		return h
	}
	if v, err := run(10*time.Second, h.Path, "--version"); err == nil {
		h.Version = firstLine(v)
	}
	h.LoggedIn, h.AllowAll = CantTell, CantTell
	switch name {
	case "codex":
		h.LoggedIn = yesNo(CodexSignedIn(home))
	case "claude":
		// `claude auth status` answers with JSON; only its loggedIn field
		// is kept, never anything else it prints.
		if out, err := run(15*time.Second, h.Path, "auth", "status"); out != "" {
			var st struct {
				LoggedIn *bool `json:"loggedIn"`
			}
			if json.Unmarshal([]byte(out), &st) == nil && st.LoggedIn != nil {
				h.LoggedIn = yesNo(*st.LoggedIn)
			} else if err != nil {
				h.LoggedIn = No
			}
		}
		var s struct {
			Permissions struct {
				DefaultMode string `json:"defaultMode"`
			} `json:"permissions"`
		}
		if readJSON(filepath.Join(home, ".claude", "settings.json"), &s) {
			h.AllowAll = yesNo(s.Permissions.DefaultMode == "bypassPermissions")
		}
	case "opencode":
		// `opencode auth list` names the providers with credentials.
		if out, err := run(15*time.Second, h.Path, "auth", "list"); err == nil {
			low := strings.ToLower(out)
			switch {
			case strings.Contains(low, "0 credentials"):
				h.LoggedIn = No
			case strings.Contains(low, "credentials"):
				h.LoggedIn = Yes
			}
		}
		var c struct {
			Permission json.RawMessage `json:"permission"`
		}
		if readJSON(filepath.Join(home, ".config", "opencode", "opencode.json"), &c) {
			h.AllowAll = No
			var all string
			var each map[string]any
			if json.Unmarshal(c.Permission, &all) == nil && all == "allow" {
				h.AllowAll = Yes
			} else if json.Unmarshal(c.Permission, &each) == nil && each["bash"] == "allow" && each["edit"] == "allow" {
				h.AllowAll = Yes
			}
		}
	}
	return h
}

// CodexSignedIn checks only for a regular file. Codex alone reads it.
func CodexSignedIn(home string) bool {
	if home == "" {
		return false
	}
	info, err := os.Stat(filepath.Join(home, ".codex", "auth.json"))
	return err == nil && info.Mode().IsRegular()
}

func yesNo(b bool) string {
	if b {
		return Yes
	}
	return No
}

func readJSON(path string, v any) bool {
	b, err := os.ReadFile(path)
	return err == nil && json.Unmarshal(b, v) == nil
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 120 {
		s = s[:120]
	}
	return strings.TrimSpace(s)
}

func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// gitAccess (W10): an SSH key of the user's own, or a git credential helper.
func gitAccess(home string) string {
	if keys, _ := filepath.Glob(filepath.Join(home, ".ssh", "id_*")); len(keys) > 0 {
		return Yes
	}
	if _, err := os.Stat(filepath.Join(home, ".git-credentials")); err == nil {
		return Yes
	}
	if out, _ := run(5*time.Second, "git", "config", "--global", "--get", "credential.helper"); out != "" {
		return Yes
	}
	return No
}

// passwordAuth (W12): sshd's effective setting if readable, else its config
// files. OpenSSH takes passwords unless told not to.
func passwordAuth() string {
	if out, err := run(5*time.Second, "sshd", "-T"); err == nil {
		pw, kbd := "", ""
		for _, l := range strings.Split(out, "\n") {
			f := strings.Fields(l)
			if len(f) == 2 && f[0] == "passwordauthentication" {
				pw = f[1]
			}
			if len(f) == 2 && (f[0] == "kbdinteractiveauthentication" || f[0] == "challengeresponseauthentication") {
				kbd = f[1]
			}
		}
		if pw != "" {
			return yesNo(pw == "yes" || kbd == "yes")
		}
	}
	files, _ := filepath.Glob("/etc/ssh/sshd_config.d/*.conf")
	files = append(files, "/etc/ssh/sshd_config")
	pw, kbd, read := "", "", false
	for _, path := range files {
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		read = true
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			fl := strings.Fields(strings.ToLower(sc.Text()))
			if len(fl) < 2 || strings.HasPrefix(fl[0], "#") {
				continue
			}
			if fl[0] == "match" {
				break // the first value wins; Match blocks only narrow it
			}
			if fl[0] == "passwordauthentication" && pw == "" {
				pw = fl[1]
			}
			if (fl[0] == "kbdinteractiveauthentication" || fl[0] == "challengeresponseauthentication") && kbd == "" {
				kbd = fl[1]
			}
		}
		f.Close()
	}
	if !read {
		return CantTell
	}
	if pw == "" {
		pw = "yes"
	}
	return yesNo(pw == "yes" || kbd == "yes")
}

// killsAtLogout (W13): systemd-logind kills a user's processes when their
// last session ends if KillUserProcesses=yes and the user doesn't linger.
func killsAtLogout(userName string) string {
	if _, err := os.Stat("/run/systemd/system"); err != nil {
		return No // no systemd: nothing kills them at logout
	}
	if out, err := run(5*time.Second, "loginctl", "show-user", userName, "-p", "Linger", "--value"); err == nil && strings.TrimSpace(out) == "yes" {
		return No
	}
	// logind's effective setting, readable by any user.
	if out, err := run(5*time.Second, "busctl", "get-property", "org.freedesktop.login1", "/org/freedesktop/login1",
		"org.freedesktop.login1.Manager", "KillUserProcesses"); err == nil {
		switch strings.TrimSpace(out) {
		case "b true":
			return Yes
		case "b false":
			return No
		}
	}
	files, _ := filepath.Glob("/etc/systemd/logind.conf.d/*.conf")
	files = append([]string{"/etc/systemd/logind.conf", "/usr/lib/systemd/logind.conf"}, files...)
	val := ""
	for _, path := range files {
		b, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		for _, l := range strings.Split(string(b), "\n") {
			l = strings.TrimSpace(l)
			if v, ok := strings.CutPrefix(l, "KillUserProcesses="); ok {
				val = strings.ToLower(strings.TrimSpace(v))
			}
		}
	}
	if val == "" {
		return CantTell
	}
	if b, err := strconv.ParseBool(val); err == nil {
		return yesNo(b)
	}
	return yesNo(val == "yes")
}
