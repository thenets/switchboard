package host

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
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
// The main session runs on a second network (bridge sbc0, "control") with
// the same rules plus one exception: it may open TCP connections to the
// Switchboard server's port on the Mac (HostGateway:ServerPort), so it can
// drive workers with its main-role token. Nothing else on the LAN or the Mac.
//
// The firewall lives in the Docker VM (Colima here), so VMShell runs a
// command there. Rules are re-applied before every session (a VM restart
// drops them) and a session never starts if that fails.
type Sandbox struct {
	Linux   bool   // local Linux daemon, fixed worker firewall
	Network string // docker network name
	Bridge  string // its bridge interface in the VM
	// The main session's network, and the one address it may reach.
	ControlNetwork string
	ControlBridge  string
	HostGateway    string   // the Mac, as the Docker VM sees it
	ServerPort     int      // the Switchboard server's port there
	VMShell        []string // runs a command as a shell in the Docker VM
	DNS            []string // public resolvers (private ones are firewalled)
	Memory         string
	PIDs           int
	// MinAvailable is the memory (bytes) the VM must have free before a
	// worker starts. Below it the kernel kills agents mid-start (opencode
	// then shows "No provider selected" or dies with ECONNREFUSED).
	MinAvailable int64
	// SharedRoot is the only host folder the Docker VM can see; project
	// folders must be inside it.
	SharedRoot string
	// ProjectsRoot holds the project folders: a worker gets exactly one
	// folder strictly inside it (never ProjectsRoot itself, never a hidden
	// folder but the channels' clones). Nothing else on the Mac.
	ProjectsRoot string
	// Registry is where the release's agent images are published
	// ("ghcr.io/<owner>", ImageRegistry); "" pulls nothing (they are built
	// with make agent-images).
	Registry string
	// Docker is the docker CLI (default "docker"; tests).
	Docker string
}

// SandboxFor configures the native Docker daemon on Linux and Colima on macOS.
func SandboxFor(goos string) (Sandbox, error) {
	s := DefaultSandbox()
	switch goos {
	case "darwin":
		return s, nil
	case "linux":
		s.Linux = true
		s.Network, s.Bridge = linuxWorkerNetwork, linuxWorkerBridge
		s.ControlNetwork, s.ControlBridge, s.HostGateway = "", "", ""
		s.VMShell, s.MinAvailable = nil, 0
		return s, nil
	}
	return Sandbox{}, fmt.Errorf("no container sandbox on %s: the server runs on macOS and Linux", goos)
}

const DistRegistry = "dist.thenets.org/switchboard"

// ImageRegistry maps official builds to the dist registry. Custom release
// builds retain the original publisher namespace and local aliases.
func ImageRegistry(repo string) string {
	if strings.EqualFold(repo, "thenets/switchboard") {
		return DistRegistry
	}
	owner, _, ok := strings.Cut(repo, "/")
	if !ok || owner == "" || owner == "CHANGEME" {
		return ""
	}
	return "ghcr.io/" + strings.ToLower(owner)
}

// RemoteImage preserves the tag and maps the official local alias to its proxy path.
func RemoteImage(registry, image string) string {
	if registry == DistRegistry {
		image = strings.TrimPrefix(image, "switchboard-")
	}
	return registry + "/" + image
}

func (s Sandbox) docker() string {
	if s.Docker == "" {
		return "docker"
	}
	return s.Docker
}

// PullMissing pulls every image that is not here from Registry, and tags
// it with the name the key files use (switchboard-claude:<tag>), so a
// fresh install needs no make agent-images. Images already here are left
// alone. Nothing happens without a Registry. log may be nil.
func (s Sandbox) PullMissing(images []string, log func(msg string, args ...any)) error {
	if s.Registry == "" {
		return nil
	}
	if log == nil {
		log = func(string, ...any) {}
	}
	var failed []string
	for _, img := range images {
		if s.dockerCommand("image", "inspect", img).Run() == nil {
			continue
		}
		remote := RemoteImage(s.Registry, img)
		log("pulling an agent image", "image", remote)
		if out, err := s.dockerCommand("pull", remote).CombinedOutput(); err != nil {
			failed = append(failed, fmt.Sprintf("%s: %v: %s", remote, err, strings.TrimSpace(string(out))))
			continue
		}
		if out, err := s.dockerCommand("tag", remote, img).CombinedOutput(); err != nil {
			failed = append(failed, fmt.Sprintf("tag %s: %v: %s", img, err, strings.TrimSpace(string(out))))
			continue
		}
		log("agent image ready", "image", img)
	}
	if len(failed) > 0 {
		return fmt.Errorf("pulling agent images: %s", strings.Join(failed, "; "))
	}
	return nil
}

// ChannelsDirName is the hidden folder under ProjectsRoot that holds the
// channels' clones; it is the one hidden folder a worker may get.
const ChannelsDirName = ".switchboard-channels"

// DefaultSandbox fits Colima's defaults (home shared into the VM).
func DefaultSandbox() Sandbox {
	home, _ := os.UserHomeDir()
	return Sandbox{
		Network: "switchboard", Bridge: "sb0",
		ControlNetwork: "switchboard-control", ControlBridge: "sbc0",
		HostGateway: "192.168.5.2", // Colima's host.docker.internal
		VMShell:     []string{"colima", "ssh", "--", "sudo", "sh", "-c"},
		DNS:         []string{"1.1.1.1", "9.9.9.9"},
		Memory:      "1g", PIDs: 512,
		MinAvailable: 640 << 20, // an opencode start peaks near 600 MiB
		SharedRoot:   home,
		ProjectsRoot: filepath.Join(home, "projects"),
	}
}

// blockedNets are dropped from the sandbox network: LAN, the VM's host
// gateway (the Mac), Tailscale, link-local and other Docker networks.
var blockedNets = []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10", "169.254.0.0/16"}

// firewallScript is idempotent: chains of its own, hooked once.
func (s Sandbox) firewallScript() string {
	var b strings.Builder
	b.WriteString("set -e; ")
	chain := func(name, bridge, allow string) {
		fmt.Fprintf(&b, "iptables -N %[1]s 2>/dev/null || true; iptables -F %[1]s; ", name)
		if allow != "" {
			fmt.Fprintf(&b, "iptables -A %s %s -j RETURN; ", name, allow)
		}
		for _, n := range blockedNets {
			fmt.Fprintf(&b, "iptables -A %s -d %s -j DROP; ", name, n)
		}
		fmt.Fprintf(&b, "iptables -C DOCKER-USER -i %[1]s -j %[2]s 2>/dev/null || iptables -I DOCKER-USER -i %[1]s -j %[2]s; ", bridge, name)
		fmt.Fprintf(&b, "iptables -C INPUT -i %[1]s -j DROP 2>/dev/null || iptables -I INPUT -i %[1]s -j DROP; ", bridge)
	}
	chain("SWITCHBOARD", s.Bridge, "")
	if s.ControlNetwork != "" {
		chain("SWITCHBOARD-CTL", s.ControlBridge, fmt.Sprintf("-d %s/32 -p tcp --dport %d", s.HostGateway, s.ServerPort))
	}
	b.WriteString("true")
	return b.String()
}

// ServerURL is how a container on the control network reaches the server.
func (s Sandbox) ServerURL() string {
	return fmt.Sprintf("https://%s:%d", s.HostGateway, s.ServerPort)
}

// Prepare makes sure the networks exist and the firewall is in place.
func (s Sandbox) Prepare() error {
	if s.Linux {
		return s.prepareLinux()
	}
	nets := [][2]string{{s.Network, s.Bridge}}
	if s.ControlNetwork != "" {
		if s.ServerPort == 0 || s.HostGateway == "" {
			return fmt.Errorf("control network: no server port or host address set")
		}
		nets = append(nets, [2]string{s.ControlNetwork, s.ControlBridge})
	}
	for _, n := range nets {
		if err := s.dockerCommand("network", "inspect", n[0]).Run(); err == nil {
			continue
		}
		out, err := s.dockerCommand("network", "create", "--driver", "bridge",
			"-o", "com.docker.network.bridge.name="+n[1],
			"-o", "com.docker.network.bridge.enable_icc=false", n[0]).CombinedOutput()
		if err != nil {
			return fmt.Errorf("creating docker network %s: %v: %s", n[0], err, out)
		}
	}
	args := append(append([]string{}, s.VMShell[1:]...), s.firewallScript())
	if out, err := exec.Command(s.VMShell[0], args...).CombinedOutput(); err != nil {
		return fmt.Errorf("applying the sandbox firewall in the Docker VM: %v: %s", err, out)
	}
	return nil
}

// CheckRoom refuses a new worker when the Docker VM is short of memory.
func (s Sandbox) CheckRoom() error {
	if s.MinAvailable <= 0 {
		return nil
	}
	args := append(append([]string{}, s.VMShell[1:]...), "cat /proc/meminfo")
	out, err := exec.Command(s.VMShell[0], args...).Output()
	if err != nil {
		return fmt.Errorf("reading the Docker VM's free memory: %v", err)
	}
	avail, ok := memAvailable(string(out))
	if !ok {
		return fmt.Errorf("reading the Docker VM's free memory: no MemAvailable line")
	}
	if avail < s.MinAvailable {
		return fmt.Errorf("the Docker VM has only %d MiB of memory free and a worker needs %d MiB: stop a worker, or give the VM more memory (colima start --memory <GiB>)",
			avail>>20, s.MinAvailable>>20)
	}
	return nil
}

// memAvailable reads MemAvailable (in bytes) from /proc/meminfo text.
func memAvailable(meminfo string) (int64, bool) {
	for _, line := range strings.Split(meminfo, "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 && f[0] == "MemAvailable:" {
			var kb int64
			if _, err := fmt.Sscan(f[1], &kb); err != nil {
				return 0, false
			}
			return kb << 10, true
		}
	}
	return 0, false
}

// CheckImage says whether the image is here.
func (s Sandbox) CheckImage(image string) error {
	if err := s.dockerCommand("image", "inspect", image).Run(); err != nil {
		if s.Registry != "" {
			return fmt.Errorf("image %s is not here yet: the server pulls it from %s when Docker is up (switchboard logs says how far), or build it from source with `make agent-images`", image, s.Registry)
		}
		return fmt.Errorf("image %s is not built: run `make agent-images`", image)
	}
	return nil
}

// CheckProjectDir refuses any folder but one project: a folder strictly
// inside ProjectsRoot (symlinks resolved), not ProjectsRoot itself, not a
// hidden folder (except a channel's clone under .switchboard-channels), and
// inside the folder the Docker VM can see.
func (s Sandbox) CheckProjectDir(dir string) error {
	dir = resolve(filepath.Clean(dir))
	root := resolve(filepath.Clean(s.SharedRoot))
	rel, err := filepath.Rel(root, dir)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return fmt.Errorf("a sandboxed project folder must be inside %s, and not %s itself", root, root)
	}
	first := strings.Split(rel, string(filepath.Separator))[0]
	if strings.HasPrefix(first, ".") || first == "Library" {
		return fmt.Errorf("refusing to mount %s into a sandbox: it is under ~/%s", dir, first)
	}
	if s.ProjectsRoot == "" {
		return errors.New("no projects folder is set, so no folder may be mounted")
	}
	proj := resolve(filepath.Clean(s.ProjectsRoot))
	rel, err = filepath.Rel(proj, dir)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return fmt.Errorf("a worker's folder must be one project inside %s (not %s itself, nothing else on this Mac): %s", proj, proj, dir)
	}
	parts := strings.Split(rel, string(filepath.Separator))
	for i, p := range parts {
		if strings.HasPrefix(p, ".") && !(i == 0 && p == ChannelsDirName && len(parts) > 1) {
			return fmt.Errorf("refusing hidden folder %s in %s", p, dir)
		}
	}
	return nil
}

// resolve follows symlinks as far as the path exists, so a link inside the
// projects folder can't point a worker elsewhere.
func resolve(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	parent, base := filepath.Split(p)
	if parent == "" || parent == p || filepath.Clean(parent) == p {
		return p
	}
	return filepath.Join(resolve(filepath.Clean(parent)), base)
}

// RunSpec says what one sandboxed session gets.
type RunSpec struct {
	Name, Image string
	ProjectDir  string // mounted read-write at /work; empty for none
	OutboxDir   string // mounted at /switchboard
	Control     bool   // the main session's network instead of the workers'
	Mounts      []Mount
	Env         map[string]string // not secret: it shows in `ps`
	Cmd         []string
}

// Mount is one extra bind mount.
type Mount struct {
	Host, Container string
	ReadOnly        bool
}

// Command is the argv that runs one sandboxed session in a terminal.
func (s Sandbox) Command(r RunSpec) []string {
	network := s.Network
	if r.Control {
		network = s.ControlNetwork
	}
	argv := append([]string{s.docker()}, s.dockerArgs()...)
	argv = append(argv, "run", "--rm", "-it", "--name", r.Name, "--hostname", r.Name,
		"--network", network,
		"--cap-drop", "ALL", "--security-opt", "no-new-privileges",
		"--memory", s.Memory, "--pids-limit", fmt.Sprint(s.PIDs),
		"-v", r.OutboxDir+":/switchboard")
	if s.Linux {
		uid, gid := strconv.Itoa(os.Getuid()), strconv.Itoa(os.Getgid())
		argv = append(argv, "--sysctl", "net.ipv6.conf.all.disable_ipv6=1", "--user", uid+":"+gid)
		argv = append(argv, "--label", linuxWorkerLabel+"=1")
		if uid != "1000" || gid != "1000" {
			const workerHome = "/run/sb-worker-home"
			tmpfs := ":mode=0700,uid=" + uid + ",gid=" + gid
			argv = append(argv, "--tmpfs", workerHome+tmpfs, "-e", "HOME="+workerHome, "--entrypoint", "/bin/sh")
			r.Mounts = append([]Mount(nil), r.Mounts...)
			for i, m := range r.Mounts {
				switch m.Container {
				case "/home/node/.claude/projects":
					argv = append(argv, "--tmpfs", workerHome+"/.claude"+tmpfs)
				case "/home/node/.local/share/opencode":
					argv = append(argv, "--tmpfs", workerHome+"/.local"+tmpfs)
				default:
					continue
				}
				// Docker creates parent directories of bind mounts as root.
				// The harness also needs to write beside its mounted history.
				r.Mounts[i].Container = workerHome + strings.TrimPrefix(m.Container, "/home/node")
			}
			r.Cmd = append([]string{"-c", `
if [ -r /home/node/.claude.json ]; then cp /home/node/.claude.json "$HOME/" || exit; fi
if [ -d /home/node/.config ]; then cp -R /home/node/.config "$HOME/" || exit; fi
exec "$@"
`, "switchboard-worker"}, r.Cmd...)
		}
	}
	if r.ProjectDir != "" {
		argv = append(argv, "-v", r.ProjectDir+":/work", "-w", "/work")
	}
	for _, m := range r.Mounts {
		v := m.Host + ":" + m.Container
		if m.ReadOnly {
			v += ":ro"
		}
		argv = append(argv, "-v", v)
	}
	for _, d := range s.DNS {
		argv = append(argv, "--dns", d)
	}
	keys := make([]string, 0, len(r.Env))
	for k := range r.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		argv = append(argv, "-e", k+"="+r.Env[k])
	}
	argv = append(argv, r.Image)
	return append(argv, r.Cmd...)
}

// Remove stops and deletes a session's container (it is --rm, so this only
// matters when its terminal went away first).
func (s Sandbox) Remove(name string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return s.removeDocker(ctx, name)
}

func (s Sandbox) removeDocker(ctx context.Context, name string) error {
	out, err := exec.CommandContext(ctx, s.docker(), append(s.dockerArgs(), "rm", "-f", name)...).CombinedOutput()
	if err != nil && !strings.Contains(string(out), "No such container") {
		return fmt.Errorf("removing container %s: %w: %s", name, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Ping says whether the Docker daemon answers within timeout, and its
// version (the health check, docs/production.md, step 1a).
func (s Sandbox) Ping(timeout time.Duration) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, s.docker(), append(s.dockerArgs(), "version", "--format", "{{.Server.Version}}")...).Output()
	if ctx.Err() != nil {
		return "", fmt.Errorf("docker did not answer in %s", timeout)
	}
	if err != nil {
		return "", fmt.Errorf("docker version: %v", err)
	}
	return strings.TrimSpace(string(out)), nil
}
