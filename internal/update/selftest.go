package update

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// RealSelftest runs the staged build before anything is swapped:
//
//  1. `<dir>/bin/switchboard version --json` must name the release's
//     version, build and commit, and its registry schema.
//  2. With serve true: `serve` on a throwaway loopback port, over a copy of
//     registry.json only (no auth.json, no machines.json, no TLS key), with
//     its own tmux socket, no sandbox (Docker is never touched), no agents,
//     and XDG_CONFIG_HOME/XDG_STATE_HOME/XDG_DATA_HOME in a temporary
//     folder (so no API key, no client.json). Its /health must answer with
//     the release's build and serving, registry, state_files and tick
//     green within 30 s. It is then stopped (SIGTERM) and everything
//     removed. This proves the binary starts on this machine and reads
//     (and migrates) the real registry.
func RealSelftest(ctx context.Context, dir string, c Compat, stateDir string, serve bool) error {
	bin := filepath.Join(dir, "bin", "switchboard")
	vctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(vctx, bin, "version", "--json").Output()
	if err != nil {
		return fmt.Errorf("%s version --json: %v", bin, err)
	}
	var v struct {
		Version        string `json:"version"`
		Build          int    `json:"build"`
		Commit         string `json:"commit"`
		RegistrySchema int    `json:"registry_schema"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return fmt.Errorf("version --json: %v", err)
	}
	if v.Version != c.Version || v.Build != c.Build || v.Commit != c.Commit || v.RegistrySchema != c.Schema {
		return fmt.Errorf("the binary says %s build %d commit %s schema %d; compat.json %s build %d commit %s schema %d",
			v.Version, v.Build, short(v.Commit), v.RegistrySchema, c.Version, c.Build, short(c.Commit), c.Schema)
	}
	if !serve {
		return nil
	}
	return serveSelftest(ctx, bin, c, stateDir)
}

func serveSelftest(ctx context.Context, bin string, c Compat, stateDir string) error {
	tmp, err := os.MkdirTemp("", "switchboard-selftest-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	st := filepath.Join(tmp, "state")
	if err := os.MkdirAll(st, 0o700); err != nil {
		return err
	}
	if data, err := os.ReadFile(filepath.Join(stateDir, "registry.json")); err == nil {
		if err := os.WriteFile(filepath.Join(st, "registry.json"), data, 0o600); err != nil {
			return err
		}
	}
	for _, d := range []string{"agents", "channels", "config", "xstate", "xdata"} {
		if err := os.MkdirAll(filepath.Join(tmp, d), 0o700); err != nil {
			return err
		}
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	addr := l.Addr().String()
	l.Close()
	rb := make([]byte, 4)
	_, _ = rand.Read(rb)
	socket := "sb-selftest-" + hex.EncodeToString(rb)
	var logBuf bytes.Buffer
	cmd := exec.Command(bin, "serve", "--addr", addr, "--state", st, "--no-sandbox", "--tmux-socket", socket,
		"--client-config", filepath.Join(tmp, "client.json"), "--channels-dir", filepath.Join(tmp, "channels"),
		"--agents", filepath.Join(tmp, "agents"), "--log", "-")
	cmd.Env = append(filteredEnv(), "XDG_CONFIG_HOME="+filepath.Join(tmp, "config"),
		"XDG_STATE_HOME="+filepath.Join(tmp, "xstate"), "XDG_DATA_HOME="+filepath.Join(tmp, "xdata"))
	cmd.Stdout, cmd.Stderr = &logBuf, &logBuf
	cmd.Dir = tmp
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	defer func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-done:
		case <-time.After(20 * time.Second):
			_ = cmd.Process.Kill()
			<-done
		}
		_ = exec.Command("tmux", "-L", socket, "kill-server").Run()
	}()
	hc := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, // a throwaway server on loopback
	}}
	deadline := time.Now().Add(30 * time.Second)
	last := "no answer"
	for time.Now().Before(deadline) {
		select {
		case err := <-done:
			done <- err
			return fmt.Errorf("serve exited: %v: %s", err, tail(logBuf.String()))
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
		resp, err := hc.Get("https://" + addr + "/health")
		if err != nil {
			last = err.Error()
			continue
		}
		var h HealthReport
		err = json.NewDecoder(resp.Body).Decode(&h)
		resp.Body.Close()
		if err != nil {
			last = err.Error()
			continue
		}
		if h.Build != c.Build {
			return fmt.Errorf("serve answers as build %d, not %d", h.Build, c.Build)
		}
		ok, why := h.Essential("serving", "registry", "state_files", "tick")
		if ok {
			return nil
		}
		last = why
	}
	return fmt.Errorf("serve was not healthy within 30 s: %s; %s", last, tail(logBuf.String()))
}

// filteredEnv is this environment without what would point the throwaway
// server at the real one's things.
func filteredEnv() []string {
	var out []string
	for _, e := range os.Environ() {
		k, _, _ := strings.Cut(e, "=")
		switch {
		case strings.HasPrefix(k, "XDG_"), strings.HasPrefix(k, "SWITCHBOARD_"), k == "TMUX", k == "ANTHROPIC_API_KEY":
			continue
		}
		out = append(out, e)
	}
	return out
}

func tail(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 600 {
		s = "…" + s[len(s)-600:]
	}
	return s
}

// HealthReport is the part of GET /health the updater reads.
type HealthReport struct {
	OK     bool `json:"ok"`
	Build  int  `json:"build"`
	Checks []struct {
		Name   string `json:"name"`
		OK     bool   `json:"ok"`
		Detail string `json:"detail"`
	} `json:"checks"`
}

// Essential says whether the named checks are all there and green.
func (h HealthReport) Essential(names ...string) (bool, string) {
	for _, n := range names {
		found := false
		for _, c := range h.Checks {
			if c.Name == n {
				found = true
				if !c.OK {
					return false, n + ": " + c.Detail
				}
			}
		}
		if !found {
			return false, n + ": not reported yet"
		}
	}
	return true, ""
}

// Healthy is the commit rule for a new build: every check green except
// docker, which is the VM's (Colima may still be starting), not the
// build's.
func (h HealthReport) Healthy() (bool, string) {
	var bad []string
	for _, c := range h.Checks {
		if !c.OK && c.Name != "docker" {
			bad = append(bad, c.Name+": "+c.Detail)
		}
	}
	if len(bad) > 0 {
		return false, strings.Join(bad, "; ")
	}
	if len(h.Checks) == 0 {
		return false, "no checks reported"
	}
	return true, ""
}
