// Package host owns the terminals agent sessions run in.
//
// For now that is tmux on its own socket: the tmux server is the long-lived
// "terminal holder" from TN-476. Sessions are not children of the
// switchboard server, so it can restart without killing them, and pipe-pane
// keeps logging output while it is away. herdr-core can replace this later
// behind the same methods.
package host

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// The size a terminal starts at, and goes back to after a phone's lease.
const (
	DefaultCols = 200
	DefaultRows = 50
)

// Tmux drives a private tmux server (tmux -L <Socket>).
type Tmux struct {
	Socket string
}

func (t Tmux) cmd(args ...string) *exec.Cmd {
	// -f /dev/null: never load the user's tmux.conf into our server.
	return exec.Command("tmux", append([]string{"-L", t.Socket, "-f", "/dev/null"}, args...)...)
}

func (t Tmux) run(args ...string) (string, error) {
	var out, errb bytes.Buffer
	c := t.cmd(args...)
	c.Stdout, c.Stderr = &out, &errb
	if err := c.Run(); err != nil {
		return "", fmt.Errorf("tmux %s: %v: %s", args[0], err, strings.TrimSpace(errb.String()))
	}
	return out.String(), nil
}

// Start creates a detached terminal running argv in dir, and logs everything
// it prints to logPath.
func (t Tmux) Start(name, dir string, env map[string]string, argv []string, logPath string) error {
	return t.StartPiped(name, dir, env, argv, []string{"cat", ">>", logPath})
}

// StartPiped is Start with the terminal's output piped into pipe (a
// command and its arguments, each shell-quoted except a bare ">>"), e.g.
// the size-capped `switchboard pipe-log` (docs/production.md, step 3).
func (t Tmux) StartPiped(name, dir string, env map[string]string, argv []string, pipe []string) error {
	args := []string{
		"set-option", "-g", "remain-on-exit", "on", ";",
		"set-option", "-g", "history-limit", "50000", ";",
		"new-session", "-d", "-s", name, "-x", strconv.Itoa(DefaultCols), "-y", strconv.Itoa(DefaultRows), "-c", dir,
	}
	for k, v := range env {
		args = append(args, "-e", k+"="+v)
	}
	args = append(args, "--")
	// Apply PATH at exec as well as in the tmux session. A long-lived
	// tmux server may start the pane with its own minimal PATH.
	if path := env["PATH"]; path != "" {
		args = append(args, "/usr/bin/env", "PATH="+path)
	}
	args = append(args, argv...)
	if _, err := t.run(args...); err != nil {
		return err
	}
	_, err := t.run("pipe-pane", "-o", "-t", name, pipeCommand(pipe))
	if err != nil && strings.Contains(err.Error(), "target pane has exited") {
		// remain-on-exit preserves diagnostics printed before the log pipe
		// attached. Only report the relay's error, not arbitrary pane output.
		screen, _ := t.run("capture-pane", "-p", "-J", "-t", name)
		for _, line := range strings.Split(screen, "\n") {
			if strings.HasPrefix(line, "sb-relay: ") {
				return fmt.Errorf("%s", strings.TrimSpace(line))
			}
		}
	}
	return err
}

// Repipe replaces a terminal's output pipe with pipe: tmux closes the old
// one and opens the new one in the same command, so no output is lost
// between them.
func (t Tmux) Repipe(name string, pipe []string) error {
	_, err := t.run("pipe-pane", "-t", name, pipeCommand(pipe))
	return err
}

func pipeCommand(pipe []string) string {
	q := make([]string, len(pipe))
	for i, a := range pipe {
		if a == ">>" {
			q[i] = a
		} else {
			q[i] = shellQuote(a)
		}
	}
	return strings.Join(q, " ")
}

// Status reports whether the terminal exists and whether its program exited.
func (t Tmux) Status(name string) (exists, exited bool, exitCode string) {
	out, err := t.run("display-message", "-p", "-t", "="+name+":", "#{pane_dead} #{pane_dead_status}")
	if err != nil {
		return false, false, ""
	}
	f := strings.Fields(out)
	// tmux can exit successfully with an empty expansion for a missing pane.
	if len(f) == 0 {
		return false, false, ""
	}
	if f[0] == "1" {
		code := ""
		if len(f) > 1 {
			code = f[1]
		}
		return true, true, code
	}
	return true, false, ""
}

// Capture returns the visible screen as plain text.
func (t Tmux) Capture(name string) (string, error) {
	return t.run("capture-pane", "-p", "-t", name)
}

// Resize sets the terminal to cols×rows (tmux makes the size manual); the
// agent in it re-renders for that size.
func (t Tmux) Resize(name string, cols, rows int) error {
	_, err := t.run("resize-window", "-t", name, "-x", strconv.Itoa(cols), "-y", strconv.Itoa(rows))
	return err
}

// Restore puts the terminal back at the default size, and lets an attached
// client size it again as usual.
func (t Tmux) Restore(name string) error {
	if err := t.Resize(name, DefaultCols, DefaultRows); err != nil {
		return err
	}
	_, err := t.run("set-option", "-w", "-u", "-t", name, "window-size")
	return err
}

// CaptureAll returns the lines above the screen (up to history of them)
// and the screen itself, and whether a full-screen app has the alternate
// screen up (then tmux keeps no history: the app scrolls itself).
func (t Tmux) CaptureAll(name string, history int) (above, screen string, alt bool, err error) {
	mode, err := t.run("display-message", "-p", "-t", name, "#{alternate_on}")
	if err != nil {
		return "", "", false, err
	}
	alt = strings.TrimSpace(mode) == "1"
	if screen, err = t.Capture(name); err != nil {
		return "", "", alt, err
	}
	if history > 0 && !alt {
		above, err = t.run("capture-pane", "-p", "-t", name, "-S", "-"+strconv.Itoa(history), "-E", "-1")
	}
	return above, screen, alt, err
}

// Type sends text as typed keys (literally: no key names, no Enter).
func (t Tmux) Type(name, text string) error {
	_, err := t.run("send-keys", "-t", name, "-l", text)
	return err
}

// Scroll turns the mouse wheel over the middle of the screen: lines < 0
// up (older), > 0 down. Only for an app that asked for the mouse.
func (t Tmux) Scroll(name string, lines int) error {
	info, err := t.run("display-message", "-p", "-t", name,
		"#{mouse_any_flag} #{mouse_sgr_flag} #{pane_width} #{pane_height}")
	if err != nil {
		return err
	}
	var anyMouse, sgr, w, h int
	if _, err := fmt.Sscan(info, &anyMouse, &sgr, &w, &h); err != nil {
		return fmt.Errorf("tmux mouse state %q: %v", info, err)
	}
	if anyMouse == 0 {
		return fmt.Errorf("the program in this terminal does not take the mouse")
	}
	button, n := 64, -lines // wheel up
	if lines > 0 {
		button, n = 65, lines
	}
	x, y := w/2+1, h/3+1
	var seq strings.Builder
	for range min(n, 50) {
		if sgr == 1 {
			fmt.Fprintf(&seq, "\x1b[<%d;%d;%dM", button, x, y)
		} else {
			seq.WriteString("\x1b[M" + string(rune(32+button)) + string(rune(32+min(x, 223))) + string(rune(32+min(y, 223))))
		}
	}
	return t.Type(name, seq.String())
}

// Paste types text into the terminal as one bracketed paste, so newlines do
// not submit early. It does not press Enter.
func (t Tmux) Paste(name, text string) error {
	buf := "sb-" + name
	c := t.cmd("load-buffer", "-b", buf, "-")
	c.Stdin = strings.NewReader(text)
	if out, err := c.CombinedOutput(); err != nil {
		return fmt.Errorf("tmux load-buffer: %v: %s", err, out)
	}
	_, err := t.run("paste-buffer", "-p", "-d", "-b", buf, "-t", name)
	return err
}

// Keys sends named keys (Enter, Escape, Down, C-c, ...).
func (t Tmux) Keys(name string, keys ...string) error {
	if len(keys) == 0 {
		return nil
	}
	_, err := t.run(append([]string{"send-keys", "-t", name}, keys...)...)
	return err
}

// Kill ends the terminal and its program.
func (t Tmux) Kill(name string) error {
	_, err := t.run("kill-session", "-t", name)
	return err
}

// AttachCommand is what a human runs to watch or take over a terminal.
func (t Tmux) AttachCommand(name string) []string {
	return []string{"tmux", "-L", t.Socket, "attach", "-t", name}
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// Ping says whether the tmux server answers, and how many terminals it
// holds, within timeout (the health check, docs/production.md, step 1a). No
// server running is not a failure: it starts with the first session.
func (t Tmux) Ping(timeout time.Duration) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var out, errb bytes.Buffer
	c := exec.CommandContext(ctx, "tmux", "-L", t.Socket, "-f", "/dev/null", "list-sessions", "-F", "#{session_name}")
	c.Stdout, c.Stderr = &out, &errb
	if err := c.Run(); err != nil {
		if ctx.Err() != nil {
			return 0, fmt.Errorf("tmux did not answer in %s", timeout)
		}
		if m := errb.String(); strings.Contains(m, "no server running") || strings.Contains(m, "error connecting") {
			return 0, nil
		}
		return 0, fmt.Errorf("tmux list-sessions: %v: %s", err, strings.TrimSpace(errb.String()))
	}
	return len(strings.Fields(out.String())), nil
}
