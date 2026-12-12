package update

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"switchboard/internal/service"
)

// System is every side effect beyond files: the service manager and
// processes. Tests give a fake.
type System interface {
	// Managed is nil when the service manager runs this server (so a
	// clean exit brings the new build up), else why not.
	Managed() error
	// StartService asks the service manager to start the server if it is
	// not running: `launchctl kickstart` (a demand, which launchd's
	// on-demand-only mode lets through) or `systemctl --user start`.
	StartService() error
	Alive(pid int) bool
	Signal(pid int, sig syscall.Signal) error
	// SpawnGuard starts `bin args...` detached (its own session, so it
	// outlives the server and is not in its process group), its output
	// appended to logFile, and returns its pid.
	SpawnGuard(bin string, args []string, logFile string) (int, error)
}

// RealSystem is this machine's System, for the service install made
// (service.Label in gui/<uid>, or the systemd user unit).
func RealSystem(goos string) System { return realSystem{goos: goos} }

type realSystem struct{ goos string }

func (s realSystem) Managed() error {
	switch s.goos {
	case "darwin":
		if os.Getenv("XPC_SERVICE_NAME") == service.Label {
			return nil
		}
		return errors.New("not started by launchd as " + service.Label + " (switchboard install)")
	case "linux":
		if os.Getenv("INVOCATION_ID") != "" {
			return nil
		}
		return errors.New("not started by systemd (switchboard install)")
	}
	return fmt.Errorf("no service manager on %s", s.goos)
}

func (s realSystem) StartService() error {
	var cmd *exec.Cmd
	switch s.goos {
	case "darwin":
		cmd = exec.Command("/bin/launchctl", "kickstart", fmt.Sprintf("gui/%d/%s", os.Getuid(), service.Label))
	case "linux":
		cmd = exec.Command("systemctl", "--user", "start", service.UnitName)
	default:
		return fmt.Errorf("no service manager on %s", s.goos)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %v: %s", strings.Join(cmd.Args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (realSystem) Alive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func (realSystem) Signal(pid int, sig syscall.Signal) error { return syscall.Kill(pid, sig) }

func (realSystem) SpawnGuard(bin string, args []string, logFile string) (int, error) {
	if err := os.MkdirAll(filepath.Dir(logFile), 0o700); err != nil {
		return 0, err
	}
	lf, err := os.OpenFile(logFile, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return 0, err
	}
	defer lf.Close()
	cmd := exec.Command(bin, args...)
	cmd.Stdout, cmd.Stderr = lf, lf
	cmd.Dir = "/"
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	pid := cmd.Process.Pid
	go func() { _ = cmd.Wait() }() // reaped if it ends while we live
	return pid, nil
}
