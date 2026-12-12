package machines

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"switchboard/internal/node"
)

// Machine is one remote machine's configuration, kept in machines.json.
// It holds no secret: the key is a path to a file on the server.
type Machine struct {
	Name  string   `json:"name"`
	Host  string   `json:"host"`
	Port  int      `json:"port"`
	User  string   `json:"user"`
	Key   string   `json:"key"`
	Roots []string `json:"roots"`
	// KeyDefault: the key is the server user's default key (W11).
	KeyDefault bool `json:"key_default,omitempty"`
	// Pinned host key (also written to the server's own known_hosts).
	HostKey     string `json:"host_key,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
	// A scanned key waiting for Trust (W7, or W8's new key).
	PendingKey         string `json:"pending_key,omitempty"`
	PendingFingerprint string `json:"pending_fingerprint,omitempty"`
	// Acked warnings, by id (W1...).
	Acked []string `json:"acked,omitempty"`
	// JournalCap is sb-node's journal cap on the machine, bytes (0: 500 MiB).
	JournalCap int64       `json:"journal_cap,omitempty"`
	Probe      *node.Probe `json:"probe,omitempty"`
	OS         string      `json:"os,omitempty"`
	Arch       string      `json:"arch,omitempty"`
	Added      time.Time   `json:"added"`
}

var nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
var userRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,63}$`)
var hostRe = regexp.MustCompile(`^[A-Za-z0-9_.:%\[\]-]{1,253}$`)

func validate(m *Machine) error {
	if !nameRe.MatchString(m.Name) || m.Name == "this" || m.Name == "local" || m.Name == "suggestions" {
		return fmt.Errorf("a machine name is 1 to 32 of a-z, 0-9 and -, starting with a letter or digit: %q", m.Name)
	}
	if !hostRe.MatchString(m.Host) || strings.HasPrefix(m.Host, "-") {
		return fmt.Errorf("bad host %q", m.Host)
	}
	if !userRe.MatchString(m.User) {
		return fmt.Errorf("bad user %q", m.User)
	}
	if m.Port == 0 {
		m.Port = 22
	}
	if m.Port < 1 || m.Port > 65535 {
		return fmt.Errorf("bad port %d", m.Port)
	}
	var roots []string
	for _, r := range m.Roots {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		if !(strings.HasPrefix(r, "/") || r == "~" || strings.HasPrefix(r, "~/")) || strings.ContainsAny(r, "\n\x00") {
			return fmt.Errorf("a root is an absolute path or starts with ~/: %q", r)
		}
		roots = append(roots, r)
	}
	m.Roots = roots
	return nil
}

func (m *Machine) acked(id string) bool {
	for _, a := range m.Acked {
		if a == id {
			return true
		}
	}
	return false
}

type store struct {
	path, knownHosts string
}

func (s store) load() (map[string]*Machine, error) {
	out := map[string]*Machine{}
	b, err := os.ReadFile(s.path)
	if os.IsNotExist(err) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	var list []*Machine
	if err := json.Unmarshal(b, &list); err != nil {
		return nil, fmt.Errorf("%s: %w", s.path, err)
	}
	for _, m := range list {
		out[m.Name] = m
	}
	return out, nil
}

// save writes machines.json and the known_hosts file of pinned keys.
func (s store) save(all map[string]*Machine) error {
	names := make([]string, 0, len(all))
	for n := range all {
		names = append(names, n)
	}
	sort.Strings(names)
	list := make([]*Machine, 0, len(names))
	var kh strings.Builder
	for _, n := range names {
		m := all[n]
		list = append(list, m)
		if m.HostKey != "" {
			fmt.Fprintf(&kh, "%s %s\n", Alias(m.Name), m.HostKey)
		}
	}
	b, _ := json.MarshalIndent(list, "", "  ")
	if err := writeAtomic(s.path, b); err != nil {
		return err
	}
	return writeAtomic(s.knownHosts, []byte(kh.String()))
}

func writeAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
