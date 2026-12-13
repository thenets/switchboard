package machines

import (
	"fmt"
	"net"
	"os"
	"strings"

	"switchboard/internal/node"
)

// Warning is one risk the user should know about (§8). None blocks, but
// W8 until the new key is trusted. Fix, when set, is a command the user
// runs on the machine (§8.1): shown ready to copy, never run by us.
type Warning struct {
	ID       string `json:"id"`
	Text     string `json:"text"`
	Fix      string `json:"fix,omitempty"`
	CantTell bool   `json:"cant_tell,omitempty"`
	Acked    bool   `json:"acked,omitempty"`
}

// HarnessDoc is a supported harness: its display name and official docs
// page, the one place these links live (§4).
type HarnessDoc struct {
	Name, Display, Link string
}

// Harnesses are the supported ones, by agent name.
var Harnesses = []HarnessDoc{
	{"opencode", "opencode", "https://opencode.ai/docs"},
	{"claude", "Claude Code", "https://code.claude.com/docs/en/setup"},
	{"codex", "Codex CLI", "https://developers.openai.com/codex/cli/"},
	{"pi", "Pi", "https://github.com/earendil-works/pi"},
}

func harnessDoc(name string) (HarnessDoc, bool) {
	for _, h := range Harnesses {
		if h.Name == name {
			return h, true
		}
	}
	return HarnessDoc{}, false
}

// HarnessView is a harness as the app and CLI show it.
type HarnessView struct {
	Name     string `json:"name"`
	Display  string `json:"display"`
	Found    bool   `json:"found"`
	Version  string `json:"version,omitempty"`
	LoggedIn string `json:"logged_in,omitempty"`
	// Message and Link: one line and the docs page when it's missing or
	// not logged in, with no install commands.
	Message string `json:"message,omitempty"`
	Link    string `json:"link,omitempty"`
}

func harnessViews(m *Machine) []HarnessView {
	if m.Probe == nil {
		return nil
	}
	var out []HarnessView
	for _, h := range m.Probe.Harnesses {
		v := HarnessView{Name: h.Name, Display: h.Name, Found: h.Found, Version: h.Version, LoggedIn: h.LoggedIn}
		doc, known := harnessDoc(h.Name)
		if known {
			v.Display = doc.Display
		}
		switch {
		case !h.Found:
			v.Message = fmt.Sprintf("%s isn't installed for %s on %s.", v.Display, m.User, m.Name)
		case h.LoggedIn == node.No:
			v.Message = fmt.Sprintf("Log in to %s on %s as %s.", v.Display, m.Name, m.User)
		}
		if v.Message != "" && known {
			v.Link = doc.Link
		}
		out = append(out, v)
	}
	return out
}

// env is what the warnings need to know about the server's side.
type env struct {
	inContainer bool
	lookup      func(string) ([]string, error)
}

func defaultEnv() env {
	_, e1 := os.Stat("/.dockerenv")
	_, e2 := os.Stat("/run/.containerenv")
	return env{inContainer: e1 == nil || e2 == nil, lookup: net.LookupHost}
}

// warnings lists what applies to m, in order.
func warnings(m *Machine, state string, e env) []Warning {
	var out []Warning
	add := func(id, text string) {
		out = append(out, Warning{ID: id, Text: text, Acked: m.acked(id)})
	}
	cant := func(id, what string) {
		out = append(out, Warning{ID: id, Text: what + ": can't tell.", CantTell: true, Acked: m.acked(id)})
	}
	p := m.Probe
	if p != nil && p.Root {
		add("W1", "Agents here run as root: they can change or delete anything on this machine. A normal user is safer.")
	}
	if p != nil {
		switch p.SudoNoPass {
		case node.Yes:
			add("W2", "This user has sudo without a password, so its agents do too.")
		case node.CantTell:
			cant("W2", "Whether this user has sudo without a password")
		}
		switch p.Docker {
		case node.Yes:
			add("W3", "This user can run Docker, which is as good as root on this machine.")
		case node.CantTell:
			cant("W3", "Whether this user can run Docker")
		}
	}
	if rootsHoldHome(m) {
		add("W4", "Sessions could reach every file in this user's home.")
	}
	switch addressPublic(m.Host, e) {
	case node.Yes:
		add("W5", "This machine is on the public internet. Prefer a LAN or Tailscale address.")
	case node.CantTell:
		cant("W5", "Whether this address is on the public internet")
	}
	if e.inContainer && sameAsContainerHost(m.Host, e) {
		add("W6", "This is the host the server's container runs on: sessions here work outside the container, on your real files.")
	}
	if m.HostKey == "" && m.PendingKey != "" {
		add("W7", "Check that this fingerprint is the machine's before you trust it.")
	}
	if state == StateHostKeyChanged {
		add("W8", "The machine's identity changed: a reinstall, or someone in the middle. Connection stopped.")
	}
	if p != nil {
		for _, h := range p.Harnesses {
			if h.Found && h.AllowAll == node.Yes {
				add("W9", "Agents here won't ask before running commands or editing files.")
				break
			}
		}
		switch p.GitAccess {
		case node.Yes:
			add("W10", "Agents here can push with this user's git access.")
		case node.CantTell:
			cant("W10", "Whether this user has git credentials")
		}
	}
	if m.KeyDefault {
		add("W11", "This is the key you use yourself: any machine you add can be reached with it by the server. A key made for Switchboard is easier to revoke.")
	}
	if p != nil {
		switch p.PasswordAuth {
		case node.Yes:
			add("W12", "This machine also accepts passwords over SSH. Keys only is safer.")
		case node.CantTell:
			cant("W12", "Whether this machine also accepts passwords over SSH")
		}
		switch p.KillsAtLogout {
		case node.Yes:
			w := Warning{ID: "W13", Acked: m.acked("W13"),
				Text: fmt.Sprintf("If you don't run this command, sessions on %s will stop whenever the connection drops.", m.Name),
				Fix:  "sudo loginctl enable-linger " + m.User}
			out = append(out, w)
		case node.CantTell:
			cant("W13", "Whether this machine stops a user's processes at logout")
		}
	}
	return out
}

func rootsHoldHome(m *Machine) bool {
	for _, r := range m.Roots {
		if r == "~" || r == "~/" || r == "/" {
			return true
		}
	}
	if m.Probe != nil {
		for _, r := range m.Probe.Roots {
			if r.HoldsHome {
				return true
			}
		}
	}
	return false
}

var privateSuffixes = []string{".local", ".lan", ".internal", ".home.arpa", ".ts.net", ".localdomain"}

// addressPublic (W5): yes if any address the host resolves to is public.
func addressPublic(host string, e env) string {
	h := strings.ToLower(strings.Trim(host, "[]"))
	for _, s := range privateSuffixes {
		if strings.HasSuffix(h, s) {
			return node.No
		}
	}
	if !strings.Contains(h, ".") && net.ParseIP(h) == nil {
		return node.No // a bare name only resolves on the local network
	}
	ips := []string{h}
	if net.ParseIP(h) == nil {
		var err error
		if ips, err = e.lookup(h); err != nil || len(ips) == 0 {
			return node.CantTell
		}
	}
	_, cgnat, _ := net.ParseCIDR("100.64.0.0/10")
	for _, s := range ips {
		ip := net.ParseIP(s)
		if ip == nil {
			return node.CantTell
		}
		if !(ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || cgnat.Contains(ip)) {
			return node.Yes
		}
	}
	return node.No
}

// sameAsContainerHost (W6): the address is the container host's.
func sameAsContainerHost(host string, e env) bool {
	h := strings.ToLower(host)
	if h == "host.docker.internal" || h == "host.containers.internal" {
		return true
	}
	gw, err := e.lookup("host.docker.internal")
	if err != nil {
		return false
	}
	ips := []string{h}
	if net.ParseIP(h) == nil {
		if ips, err = e.lookup(h); err != nil {
			return false
		}
	}
	for _, a := range ips {
		for _, b := range gw {
			if a == b {
				return true
			}
		}
	}
	return false
}
