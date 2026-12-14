package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	MainDocker     = "docker"
	MainBubblewrap = "bubblewrap"
	mainControl    = "127.0.0.1:17317"
	mainProvider   = "127.0.0.1:17318"
	MainControlURL = "https://" + mainControl
	jailSockets    = "/run/sb-main"
	mainStartLimit = 20 * time.Second
)

// MainJail launches Linux Main. It is separate from the worker sandbox:
// both Linux backends put Main in a network namespace with only loopback.
type MainJail struct {
	Exe, Runtime, LocalAddr string
	Docker                  Sandbox
}

// mainLaunch contains host paths and a public pin. Credentials are files
// mounted separately after the network probe passes.
type mainLaunch struct {
	Backend, Runtime, LocalAddr, Pin        string
	Image, Name, Session, Model, ServerHome string
	Outbox, Client, Key                     string
	Probe                                   bool
}

func (j MainJail) Select(image, pin string) (string, error) {
	plan := mainLaunch{Runtime: j.Runtime, LocalAddr: j.LocalAddr, Pin: pin, Image: image, Probe: true}
	plan.Backend = MainDocker
	ctx, cancel := context.WithTimeout(context.Background(), mainStartLimit)
	defer cancel()
	dockerErr := j.check(ctx, plan)
	if dockerErr == nil {
		return MainDocker, nil
	}
	plan.Backend = MainBubblewrap
	if err := j.check(ctx, plan); err != nil {
		return "", fmt.Errorf("Linux Main is held: Docker: %v; Bubblewrap: %v", dockerErr, err)
	}
	return MainBubblewrap, nil
}

func (j MainJail) check(ctx context.Context, plan mainLaunch) error {
	ctx, cancel := context.WithTimeout(ctx, 9*time.Second)
	defer cancel()
	if plan.Backend == MainDocker {
		if err := j.Docker.linuxDockerReady(ctx, false); err != nil {
			return err
		}
		cmd := exec.CommandContext(ctx, j.Docker.docker(), append(j.Docker.dockerArgs(), "image", "inspect", plan.Image)...)
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("Main image %s is unavailable; see switchboard doctor and logs: %w", plan.Image, err)
		}
	}
	return runMainSandbox(ctx, j.Exe, plan, j.Docker)
}

func (j MainJail) Command(backend, pin string, spec RunSpec) []string {
	plan := mainLaunch{
		Backend: backend, Runtime: j.Runtime, LocalAddr: j.LocalAddr, Pin: pin, Image: spec.Image,
		Name: spec.Name, Session: spec.Env["SWITCHBOARD_SESSION"], Model: spec.Env["SWITCHBOARD_MAIN_MODEL"],
		Outbox: spec.OutboxDir, ServerHome: spec.Env["SWITCHBOARD_MAC_HOME"],
	}
	for _, m := range spec.Mounts {
		switch m.Container {
		case "/run/switchboard":
			plan.Client = m.Host
		case "/run/anthropic/api-key":
			plan.Key = m.Host
		}
	}
	data, _ := json.Marshal(plan)
	return []string{j.Exe, "_main-jail", string(data)}
}

// RunMainJail supervises one sandbox under its tmux pane. The local
// transport survives restarts of serve the same way the pane does.
func RunMainJail(data string) error {
	if runtime.GOOS != "linux" || os.Getuid() == 0 {
		return errors.New("Linux Main isolation needs an unprivileged Linux server user")
	}
	var plan mainLaunch
	if err := json.Unmarshal([]byte(data), &plan); err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	sb, err := SandboxFor("linux")
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGHUP, syscall.SIGTERM)
	defer stop()
	return runMainSandbox(ctx, exe, plan, sb)
}

func runMainSandbox(ctx context.Context, exe string, p mainLaunch, docker Sandbox) error {
	host, port, err := net.SplitHostPort(p.LocalAddr)
	if err != nil {
		return fmt.Errorf("Main control listener: %w", err)
	}
	if host == "localhost" {
		host = "127.0.0.1"
	}
	ip, err := netip.ParseAddr(host)
	if err != nil || !ip.IsLoopback() || port == "0" || p.Pin == "" {
		return errors.New("Main control bridge needs a loopback listener and a TLS pin")
	}
	if os.Getuid() == 0 {
		return errors.New("Linux Main isolation needs an unprivileged Linux server user")
	}
	sockets, err := os.MkdirTemp("/tmp", "sb-main-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(sockets)
	launchCtx, stop := context.WithCancel(ctx)
	defer stop()
	var ready func()
	if !p.Probe {
		timer := time.AfterFunc(mainStartLimit, stop)
		defer timer.Stop()
		ready = func() { timer.Stop() }
	}
	if err := serveMainBridges(launchCtx, sockets, net.JoinHostPort(ip.String(), port), ready); err != nil {
		return err
	}
	var argv []string
	switch p.Backend {
	case MainDocker:
		if p.Probe {
			p.Name = filepath.Base(sockets) + "-probe"
		}
		defer docker.Remove(p.Name)
		argv = mainDockerCommand(docker, exe, sockets, p)
	case MainBubblewrap:
		if _, err := exec.LookPath("bwrap"); err != nil {
			return errors.New("install bubblewrap with unprivileged user and network namespace support")
		}
		if st, err := os.Stat(filepath.Join(p.Runtime, "usr/local/bin/node")); err != nil || !st.Mode().IsRegular() {
			return fmt.Errorf("packaged Linux Main runtime is missing from %s; install the signed release", p.Runtime)
		}
		argv = bubblewrapCommand(exe, sockets, p)
	default:
		return fmt.Errorf("unknown Linux Main backend %q", p.Backend)
	}
	cmd := exec.CommandContext(launchCtx, argv[0], argv[1:]...)
	if p.Probe {
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("%s readiness: %w: %s", p.Backend, err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err = cmd.Run()
	if launchCtx.Err() != nil && ctx.Err() == nil {
		return fmt.Errorf("%s Main launch did not reach the pinned control listener and provider within %s", p.Backend, mainStartLimit)
	}
	return err
}

type mainInside struct {
	Pin, Session, Model, ServerHome string
	Probe                           bool
}

func (p mainLaunch) insideArgs() []string {
	data, _ := json.Marshal(mainInside{Pin: p.Pin, Session: p.Session, Model: p.Model, ServerHome: p.ServerHome, Probe: p.Probe})
	return []string{"_main-inside", string(data)}
}

func mainDockerCommand(docker Sandbox, exe, sockets string, p mainLaunch) []string {
	uid, gid := strconv.Itoa(os.Getuid()), strconv.Itoa(os.Getgid())
	args := append([]string{docker.docker()}, docker.dockerArgs()...)
	args = append(args, "run", "--rm", "--pull", "never", "--network", "none", "--read-only",
		"--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--user", uid+":"+gid,
		"--pids-limit", "256", "--memory", "1g",
		"--tmpfs", "/tmp:rw,nosuid,nodev,mode=1777,size=128m",
		"--tmpfs", "/home/node:rw,nosuid,nodev,mode=0700,size=128m,uid="+uid+",gid="+gid,
		"--mount", "type=bind,src="+exe+",dst=/usr/local/bin/switchboard,readonly",
		"--mount", "type=bind,src="+sockets+",dst="+jailSockets+",readonly",
		"--entrypoint", "/usr/local/bin/switchboard", "--workdir", "/home/node", "--name", p.Name)
	if !p.Probe {
		args = append(args, "-it",
			"--mount", "type=bind,src="+p.Outbox+",dst=/switchboard",
			"--mount", "type=bind,src="+p.Client+",dst=/run/switchboard,readonly",
			"--mount", "type=bind,src="+p.Key+",dst=/run/anthropic/api-key,readonly")
	}
	return append(append(args, p.Image), p.insideArgs()...)
}

func bubblewrapCommand(exe, sockets string, p mainLaunch) []string {
	args := []string{"bwrap", "--unshare-user", "--disable-userns", "--unshare-pid", "--unshare-net",
		"--unshare-uts", "--unshare-ipc", "--new-session", "--die-with-parent", "--clearenv", "--cap-drop", "ALL",
		"--ro-bind", p.Runtime, "/", "--proc", "/proc", "--dev", "/dev",
		"--perms", "0700", "--size", "134217728", "--tmpfs", "/home/node",
		"--perms", "1777", "--size", "134217728", "--tmpfs", "/tmp", "--chdir", "/home/node",
		"--ro-bind", exe, "/usr/local/bin/switchboard", "--ro-bind", sockets, jailSockets,
	}
	if !p.Probe {
		args = append(args, "--bind", p.Outbox, "/switchboard",
			"--ro-bind", p.Client, "/run/switchboard",
			"--ro-bind", p.Key, "/run/anthropic/api-key")
	}
	return append(append(args, "--", "/usr/local/bin/switchboard"), p.insideArgs()...)
}
