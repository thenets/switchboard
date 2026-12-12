// Package service runs the server as a per-user service (docs/production.md,
// step 2): a launchd LaunchAgent on macOS, a systemd user unit on Linux,
// rendered from the templates in templates/ and installed by `switchboard
// install`.
//
// Nothing here runs a command or touches a file by itself: Install and
// Uninstall build a Plan, which is printed (--dry-run) or carried out with
// a Runner. Tests use a fake Runner and a temporary home.
package service

import (
	"bytes"
	"embed"
	"encoding/xml"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"text/template"
)

// Label is the launchd job's label; UnitName the systemd unit's name.
// WatchdogLabel is the macOS watchdog job that restarts the server when
// launchd's own KeepAlive does not (docs/production.md, step 2).
const (
	Label         = "org.thenets.switchboard"
	WatchdogLabel = "org.thenets.switchboard.watchdog"
	UnitName      = "switchboard.service"
)

// WatchdogInterval is how often, in seconds, the watchdog looks: a crashed
// server is back within about this long.
const WatchdogInterval = 10

// DefaultPATH reaches Homebrew's tmux, docker and colima (Apple silicon
// and Intel) before the system's tools. launchd starts jobs with a bare
// /usr/bin:/bin:/usr/sbin:/sbin.
const DefaultPATH = "/opt/homebrew/bin:/opt/homebrew/sbin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"

// LinuxPATH is the unit's PATH on Linux (Linuxbrew included).
const LinuxPATH = "/home/linuxbrew/.linuxbrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/local/sbin:/usr/sbin:/sbin"

//go:embed templates/*.tmpl
var templates embed.FS

// Spec is what a service file says.
type Spec struct {
	Label       string
	Argv        []string // the program and its arguments: BIN serve [flags]
	Home        string   // working directory
	Env         []EnvVar // sorted by name
	LogFile     string   // the server log (only named in a comment)
	CrashLog    string   // launchd: stdout and stderr
	Throttle    int      // seconds between restarts
	StopTimeout int      // seconds before SIGKILL
}

// WatchdogSpec is what the watchdog's plist says.
type WatchdogSpec struct {
	Label    string
	Target   string // the server's launchd target: gui/UID/Label
	Interval int    // seconds between looks
	LogFile  string // a line per restart it makes
}

// EnvVar is one environment variable of the service.
type EnvVar struct{ Name, Value string }

// EnvList turns a map into a sorted list.
func EnvList(m map[string]string) []EnvVar {
	var out []EnvVar
	for k, v := range m {
		out = append(out, EnvVar{k, v})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

var funcs = template.FuncMap{
	"xml": func(s string) (string, error) {
		var b bytes.Buffer
		err := xml.EscapeText(&b, []byte(s))
		return b.String(), err
	},
	"systemdArgs": func(argv []string) string {
		q := make([]string, len(argv))
		for i, a := range argv {
			q[i] = systemdQuote(a)
		}
		return strings.Join(q, " ")
	},
	// comment: text safe inside an XML comment (no "--").
	"comment": func(s string) (string, error) {
		var b bytes.Buffer
		err := xml.EscapeText(&b, []byte(strings.ReplaceAll(s, "--", "-\u2010")))
		return b.String(), err
	},
	"oneline":     func(s string) string { return strings.NewReplacer("\n", " ", "\r", " ").Replace(s) },
	"systemdPath": func(s string) string { return systemdEscape(s) },
	"systemdEnv":  func(k, v string) string { return systemdQuote(k + "=" + v) },
}

// systemdEscape escapes systemd's specifiers (%) and variables ($).
func systemdEscape(s string) string {
	return strings.NewReplacer("%", "%%", "$", "$$").Replace(s)
}

// systemdQuote makes s one word of a unit's command line or Environment=.
func systemdQuote(s string) string {
	s = systemdEscape(s)
	if s != "" && !strings.ContainsAny(s, " \t\n\"'\\;") {
		return s
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(s) + `"`
}

func render(name string, s any) ([]byte, error) {
	t, err := template.New(name).Funcs(funcs).Option("missingkey=error").ParseFS(templates, "templates/"+name)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	if err := t.ExecuteTemplate(&b, name, s); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// RenderLaunchd is the LaunchAgent plist for s.
func RenderLaunchd(s Spec) ([]byte, error) { return render("launchd.plist.tmpl", s) }

// RenderWatchdog is the watchdog LaunchAgent's plist for s.
func RenderWatchdog(s WatchdogSpec) ([]byte, error) {
	if strings.ContainsAny(s.Target, "'\"$`\\ \n") {
		return nil, fmt.Errorf("launchd target %q can't go in the watchdog's script", s.Target)
	}
	return render("launchd-watchdog.plist.tmpl", s)
}

// RenderSystemd is the systemd user unit for s.
func RenderSystemd(s Spec) ([]byte, error) { return render("systemd.service.tmpl", s) }

// Layout is where the installed pieces go for one user.
type Layout struct {
	GOOS       string
	Home       string
	UID        int
	DataDir    string // ~/.local/share/switchboard: versions/ and current
	ConfigHome string // ~/.config (systemd user units live under it)
	LogDir     string
}

// VersionsDir holds one folder per installed version.
func (l Layout) VersionsDir() string { return filepath.Join(l.DataDir, "versions") }

// Current is the symlink to the version the service runs.
func (l Layout) Current() string { return filepath.Join(l.DataDir, "current") }

// CurrentBinary is the path the service file names: it goes through the
// current symlink, so an update swaps the symlink and restarts the job.
func (l Layout) CurrentBinary() string { return filepath.Join(l.Current(), "bin", "switchboard") }

// ServiceFile is the plist or unit this OS uses.
func (l Layout) ServiceFile() string {
	if l.GOOS == "darwin" {
		return filepath.Join(l.Home, "Library", "LaunchAgents", Label+".plist")
	}
	return filepath.Join(l.ConfigHome, "systemd", "user", UnitName)
}

// WatchdogFile is the watchdog's plist (macOS).
func (l Layout) WatchdogFile() string {
	return filepath.Join(l.Home, "Library", "LaunchAgents", WatchdogLabel+".plist")
}

// Domain is launchd's target for the user's GUI session.
func (l Layout) Domain() string { return fmt.Sprintf("gui/%d", l.UID) }

// Target is the launchd service target.
func (l Layout) Target() string { return l.Domain() + "/" + Label }

// UserDomain is launchd's per-user background domain, where the watchdog
// runs: unlike the GUI domain it is not put in on-demand-only mode.
func (l Layout) UserDomain() string { return fmt.Sprintf("user/%d", l.UID) }

// WatchdogTarget is the watchdog's launchd target.
func (l Layout) WatchdogTarget() string { return l.UserDomain() + "/" + WatchdogLabel }

// Supported says whether install knows this OS.
func (l Layout) Supported() error {
	if l.GOOS != "darwin" && l.GOOS != "linux" {
		return fmt.Errorf("switchboard install supports macOS (launchd) and Linux (systemd), not %s", l.GOOS)
	}
	return nil
}
