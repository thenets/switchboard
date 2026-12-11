package host

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Sandbox runs agents in Docker containers that cannot touch the Mac:
//
//   - only the project folder is mounted (at /work), plus a per-session
//     outbox folder (at /switchboard) where `switchboard speak` writes;
//   - no home folder, keychain, SSH keys, credentials or Docker socket;
//   - not root, all capabilities dropped, no-new-privileges, memory and
//     process limits;
//   - its own network (bridge sb0, containers cannot see each other) whose
//     traffic to private ranges is dropped in the VM's firewall: the
//     internet works (the models), the LAN, the Mac and the Switchboard
//     server do not. The agent replies through the outbox, not the network.
//
// The firewall lives in the Docker VM (Colima here), so VMShell runs a
// command there. Rules are re-applied before every session (a VM restart
// drops them) and a session never starts if that fails.
type Sandbox struct {
	Network string   // docker network name
	Bridge  string   // its bridge interface in the VM
	VMShell []string // runs a command as a shell in the Docker VM
	DNS     []string // public resolvers (private ones are firewalled)
	Memory  string
	PIDs    int
	// SharedRoot is the only host folder the Docker VM can see; project
	// folders must be inside it.
	SharedRoot string
}

// DefaultSandbox fits Colima's defaults (home shared into the VM).
func DefaultSandbox() Sandbox {
	home, _ := os.UserHomeDir()
	return Sandbox{
		Network: "switchboard", Bridge: "sb0",
		VMShell: []string{"colima", "ssh", "--", "sudo", "sh", "-c"},
		DNS:     []string{"1.1.1.1", "9.9.9.9"},
		Memory:  "1g", PIDs: 512,
		SharedRoot: home,
	}
}

// blockedNets are dropped from the sandbox network: LAN, the VM's host
// gateway (the Mac), Tailscale, link-local and other Docker networks.
var blockedNets = []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10", "169.254.0.0/16"}

// firewallScript is idempotent: a chain of its own, hooked once.
func (s Sandbox) firewallScript() string {
	var b strings.Builder
	b.WriteString("set -e; iptables -N SWITCHBOARD 2>/dev/null || true; iptables -F SWITCHBOARD; ")
	for _, n := range blockedNets {
		fmt.Fprintf(&b, "iptables -A SWITCHBOARD -d %s -j DROP; ", n)
	}
	fmt.Fprintf(&b, "iptables -C DOCKER-USER -i %[1]s -j SWITCHBOARD 2>/dev/null || iptables -I DOCKER-USER -i %[1]s -j SWITCHBOARD; ", s.Bridge)
	fmt.Fprintf(&b, "iptables -C INPUT -i %[1]s -j DROP 2>/dev/null || iptables -I INPUT -i %[1]s -j DROP", s.Bridge)
	return b.String()
}

// Prepare makes sure the network exists and the firewall is in place.
func (s Sandbox) Prepare() error {
	if err := exec.Command("docker", "network", "inspect", s.Network).Run(); err != nil {
		out, err := exec.Command("docker", "network", "create", "--driver", "bridge",
			"-o", "com.docker.network.bridge.name="+s.Bridge,
			"-o", "com.docker.network.bridge.enable_icc=false", s.Network).CombinedOutput()
		if err != nil {
			return fmt.Errorf("creating docker network %s: %v: %s", s.Network, err, out)
		}
	}
	args := append(append([]string{}, s.VMShell[1:]...), s.firewallScript())
	if out, err := exec.Command(s.VMShell[0], args...).CombinedOutput(); err != nil {
		return fmt.Errorf("applying the sandbox firewall in the Docker VM: %v: %s", err, out)
	}
	return nil
}

// CheckImage says whether the image is built.
func (s Sandbox) CheckImage(image string) error {
	if err := exec.Command("docker", "image", "inspect", image).Run(); err != nil {
		return fmt.Errorf("image %s is not built: run `make agent-images`", image)
	}
	return nil
}

// CheckProjectDir refuses folders the VM cannot see, and folders that would
// expose the home folder or its secrets.
func (s Sandbox) CheckProjectDir(dir string) error {
	dir = filepath.Clean(dir)
	root := filepath.Clean(s.SharedRoot)
	rel, err := filepath.Rel(root, dir)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return fmt.Errorf("a sandboxed project folder must be inside %s, and not %s itself", root, root)
	}
	first := strings.Split(rel, string(filepath.Separator))[0]
	if strings.HasPrefix(first, ".") || first == "Library" {
		return fmt.Errorf("refusing to mount %s into a sandbox: it is under ~/%s", dir, first)
	}
	return nil
}

// Command is the argv that runs one sandboxed session in a terminal.
func (s Sandbox) Command(name, image, projectDir, outboxDir string, env map[string]string, cmd []string) []string {
	argv := []string{"docker", "run", "--rm", "-it", "--name", name, "--hostname", name,
		"--network", s.Network,
		"--cap-drop", "ALL", "--security-opt", "no-new-privileges",
		"--memory", s.Memory, "--pids-limit", fmt.Sprint(s.PIDs),
		"-v", projectDir + ":/work", "-v", outboxDir + ":/switchboard", "-w", "/work"}
	for _, d := range s.DNS {
		argv = append(argv, "--dns", d)
	}
	for k, v := range env {
		argv = append(argv, "-e", k+"="+v)
	}
	argv = append(argv, image)
	return append(argv, cmd...)
}

// Remove stops and deletes a session's container (it is --rm, so this only
// matters when its terminal went away first).
func (s Sandbox) Remove(name string) error {
	return exec.Command("docker", "rm", "-f", name).Run()
}
