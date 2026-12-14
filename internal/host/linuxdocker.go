package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
)

const (
	linuxWorkerNetwork = "switchboard-workers"
	linuxWorkerBridge  = "sb-workers"
	linuxWorkerChain   = "SWITCHBOARD-WORKERS"
	linuxWorkerLabel   = "org.thenets.switchboard.linux-worker"
	linuxDockerSocket  = "unix:///var/run/docker.sock"
	linuxIPTables      = "/usr/sbin/iptables"
)

func (s Sandbox) dockerArgs() []string {
	if s.Linux {
		return []string{"--host", linuxDockerSocket}
	}
	return nil
}

func (s Sandbox) dockerCommand(args ...string) *exec.Cmd {
	return exec.Command(s.docker(), append(s.dockerArgs(), args...)...)
}

func (s Sandbox) linuxDockerReady(ctx context.Context, workers bool) error {
	cmd := exec.CommandContext(ctx, s.docker(), append(s.dockerArgs(), "info", "--format", "{{json .}}")...)
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("local Docker Engine at %s is unavailable: %w", linuxDockerSocket, err)
	}
	var info struct {
		SecurityOptions    []string
		LiveRestoreEnabled bool
	}
	if err := json.Unmarshal(out, &info); err != nil {
		return fmt.Errorf("reading Docker security options: %w", err)
	}
	if workers && info.LiveRestoreEnabled {
		return errors.New("Linux container workers need Docker live restore disabled so a daemon shutdown stops the workers")
	}
	for _, o := range info.SecurityOptions {
		if strings.HasPrefix(o, "name=rootless") || strings.HasPrefix(o, "name=userns") {
			return errors.New("Switchboard needs rootful local Docker Engine without user namespace remapping")
		}
	}
	return nil
}

// RemoveLinuxWorker checks Switchboard's isolation label and removes by ID
// so a reused name cannot target an unrelated container.
func (s Sandbox) RemoveLinuxWorker(name string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	format := "{{.Id}} {{index .Config.Labels " + fmt.Sprintf("%q", linuxWorkerLabel) + "}}"
	cmd := exec.CommandContext(ctx, s.docker(), append(s.dockerArgs(), "container", "inspect", "--format", format, name)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if strings.Contains(string(out), "No such container") {
			return nil
		}
		return fmt.Errorf("checking worker %s for containment: %w", name, err)
	}
	fields := strings.Fields(string(out))
	if len(fields) != 2 || fields[1] != "1" {
		return fmt.Errorf("container %s lacks the Switchboard Linux worker label", name)
	}
	return s.removeDocker(ctx, fields[0])
}

type linuxWorkerNet struct {
	Driver     string
	Scope      string
	Internal   bool
	EnableIPv6 bool
	Options    map[string]string
}

func (s Sandbox) prepareLinux() error {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := s.linuxDockerReady(ctx, true); err != nil {
		return err
	}
	if os.Getuid() == 0 {
		return errors.New("Linux container workers need an unprivileged server user")
	}
	cmd := exec.CommandContext(ctx, s.docker(), append(s.dockerArgs(), "network", "inspect", s.Network)...)
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("Linux worker bridge %s is unavailable; run the documented Linux worker firewall setup: %w", s.Network, err)
	}
	if err := validateLinuxWorkerNet(out); err != nil {
		return err
	}
	return checkLinuxWorkerFirewall(ctx)
}

func validateLinuxWorkerNet(out []byte) error {
	var nets []linuxWorkerNet
	if json.Unmarshal(out, &nets) != nil || len(nets) != 1 {
		return errors.New("Docker did not describe the Switchboard worker network")
	}
	n := nets[0]
	if n.Driver != "bridge" || n.Scope != "local" || n.Internal || n.EnableIPv6 ||
		n.Options["com.docker.network.bridge.name"] != linuxWorkerBridge ||
		n.Options["com.docker.network.bridge.enable_icc"] != "false" {
		return errors.New("the Docker worker network must be a local IPv4 bridge with inter-container traffic disabled")
	}
	return nil
}

var linuxBlocked = []string{
	"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16",
	"172.16.0.0/12", "192.0.0.0/24", "192.168.0.0/16", "198.18.0.0/15", "224.0.0.0/4", "240.0.0.0/4",
}

// With these rules, workers can use the public internet. Every non-default
// route also gets a drop so directly connected or VPN networks using public
// address space are covered.
func linuxWorkerDestinations(ctx context.Context) ([]string, error) {
	out, err := exec.CommandContext(ctx, "ip", "-json", "-4", "route", "show", "table", "all").Output()
	if err != nil {
		return nil, fmt.Errorf("reading IPv4 routes (install iproute2): %w", err)
	}
	return linuxRouteDestinations(out)
}

func linuxRouteDestinations(out []byte) ([]string, error) {
	var routes []struct{ Dst, Dev string }
	if err := json.Unmarshal(out, &routes); err != nil {
		return nil, err
	}
	prefixes := slices.Clone(linuxBlocked)
	for _, r := range routes {
		if r.Dst == "default" || r.Dev == linuxWorkerBridge {
			continue
		}
		p, err := netip.ParsePrefix(r.Dst)
		if err != nil {
			if ip, err := netip.ParseAddr(r.Dst); err == nil && ip.Is4() {
				p = netip.PrefixFrom(ip, 32)
			} else {
				return nil, fmt.Errorf("unrecognized IPv4 route: %q", r.Dst)
			}
		}
		if p.Bits() == 0 {
			continue
		}
		if !slices.ContainsFunc(prefixes, func(s string) bool {
			blocked := netip.MustParsePrefix(s)
			return blocked.Bits() <= p.Bits() && blocked.Contains(p.Addr())
		}) {
			prefixes = append(prefixes, p.Masked().String())
		}
	}
	slices.Sort(prefixes)
	return prefixes, nil
}

// CheckLinuxWorkerFirewall reports the worker boundary without modifying it.
func (s Sandbox) CheckLinuxWorkerFirewall() error {
	return s.prepareLinux()
}

func checkLinuxWorkerFirewall(ctx context.Context) error {
	hint := "Linux worker firewall is unavailable; see Linux Docker setup in docs/install.md"
	data, err := os.ReadFile("/proc/sys/net/bridge/bridge-nf-call-iptables")
	if err != nil || strings.TrimSpace(string(data)) != "1" {
		return fmt.Errorf("%s: bridge-nf-call-iptables must be 1", hint)
	}
	required, err := linuxWorkerDestinations(ctx)
	if err != nil {
		return err
	}
	// The service may inspect the filter table. Only the administrator installs rules.
	out, err := exec.CommandContext(ctx, "sudo", "-n", linuxIPTables, "-w", "5", "-S").Output()
	if err != nil {
		return fmt.Errorf("%s: cannot read the IPv4 filter table with the documented sudo rule: %w", hint, err)
	}
	if err := validateLinuxWorkerFirewall(string(out), required); err != nil {
		return fmt.Errorf("%s: %w", hint, err)
	}
	return nil
}

func validateLinuxWorkerFirewall(rules string, required []string) error {
	first := make(map[string]string)
	var drops []netip.Prefix
	for line := range strings.SplitSeq(rules, "\n") {
		f := strings.Fields(line)
		if len(f) < 3 || f[0] != "-A" {
			continue
		}
		if first[f[1]] == "" {
			first[f[1]] = line
		}
		if f[1] != linuxWorkerChain || line == "-A "+linuxWorkerChain+" -o "+linuxWorkerBridge+" -j DROP" {
			continue
		}
		if len(f) != 6 || f[2] != "-d" || f[4] != "-j" || f[5] != "DROP" {
			return errors.New("unexpected rule in the worker filter chain")
		}
		p, err := netip.ParsePrefix(f[3])
		if err != nil {
			return err
		}
		drops = append(drops, p)
	}
	if first["INPUT"] != "-A INPUT -i "+linuxWorkerBridge+" -j DROP" ||
		first["FORWARD"] != "-A FORWARD -i "+linuxWorkerBridge+" -j "+linuxWorkerChain ||
		first[linuxWorkerChain] != "-A "+linuxWorkerChain+" -o "+linuxWorkerBridge+" -j DROP" {
		return errors.New("the worker bridge filter hooks must come first in INPUT and FORWARD")
	}
	for _, dest := range required {
		p := netip.MustParsePrefix(dest)
		if !slices.ContainsFunc(drops, func(blocked netip.Prefix) bool {
			return blocked.Bits() <= p.Bits() && blocked.Contains(p.Addr())
		}) {
			return fmt.Errorf("missing a worker firewall drop for %s", dest)
		}
	}
	return nil
}

// LinuxWorkerFirewall prints the current host's rule installation script.
// The temporary drop stays in place if installing the new rules fails.
func LinuxWorkerFirewall() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	dests, err := linuxWorkerDestinations(ctx)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("#!/bin/sh\nset -eu\n")
	fmt.Fprintf(&b, "docker() { /usr/bin/docker --host %s \"$@\"; }\n", linuxDockerSocket)
	fmt.Fprintf(&b, "docker network inspect %s >/dev/null 2>&1 || docker network create --driver bridge --ipv6=false -o com.docker.network.bridge.name=%s -o com.docker.network.bridge.enable_icc=false %s\n", linuxWorkerNetwork, linuxWorkerBridge, linuxWorkerNetwork)
	fmt.Fprintf(&b, "ipt() { %s -w 5 \"$@\"; }\n", linuxIPTables)
	fmt.Fprintf(&b, "ipt -I FORWARD 1 -i %s -j DROP\n", linuxWorkerBridge)
	fmt.Fprintf(&b, "test \"$(ipt -S INPUT | awk '$1 == \"-A\" { print; exit }')\" = '-A INPUT -i %[1]s -j DROP' || ipt -I INPUT 1 -i %[1]s -j DROP\n", linuxWorkerBridge)
	fmt.Fprintf(&b, "while ipt -C FORWARD -i %[1]s -j %[2]s 2>/dev/null; do ipt -D FORWARD -i %[1]s -j %[2]s; done\n", linuxWorkerBridge, linuxWorkerChain)
	fmt.Fprintf(&b, "ipt -N %[1]s 2>/dev/null || ipt -F %[1]s\n", linuxWorkerChain)
	fmt.Fprintf(&b, "ipt -A %s -o %s -j DROP\n", linuxWorkerChain, linuxWorkerBridge)
	for _, dest := range dests {
		fmt.Fprintf(&b, "ipt -A %s -d %s -j DROP\n", linuxWorkerChain, dest)
	}
	fmt.Fprintf(&b, "ipt -I FORWARD 1 -i %s -j %s\n", linuxWorkerBridge, linuxWorkerChain)
	fmt.Fprintf(&b, "ipt -D FORWARD -i %s -j DROP\n", linuxWorkerBridge)
	return b.String(), nil
}
