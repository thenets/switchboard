package machines

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"switchboard/internal/fsutil"
	"switchboard/internal/node"
)

// Machine is one remote machine's configuration, kept in machines.json.
// It holds no secret: the key is a path to a file on the server.
type Machine struct {
	EnrollmentID string   `json:"enrollment_id,omitempty"`
	OwnRule      bool     `json:"own_rule,omitempty"`
	Name         string   `json:"name"`
	Host         string   `json:"host"`
	Port         int      `json:"port"`
	User         string   `json:"user"`
	Key          string   `json:"key"` // legacy setup only
	SSHServer    string   `json:"ssh_server,omitempty"`
	SSHCA        string   `json:"ssh_ca,omitempty"`
	Roots        []string `json:"roots"`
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
	JournalCap int64 `json:"journal_cap,omitempty"`
	// DefaultHarness: the agent a new session here runs when none is
	// named (docs/harnesses.md); empty: the server's fallback (opencode).
	DefaultHarness string      `json:"default_harness,omitempty"`
	Probe          *node.Probe `json:"probe,omitempty"`
	OS             string      `json:"os,omitempty"`
	Arch           string      `json:"arch,omitempty"`
	Added          time.Time   `json:"added"`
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
	force            bool           // take a machines.json newer than this binary
	schema           int            // written in machines.json (0: Schema)
	extras           *fsutil.Extras // fields a newer binary wrote, kept on save
}

// Schema is the schema of machines.json this binary writes:
//
//	0: a bare JSON array of machines (before schema numbers)
//	1: {"schema": 1, "machines": [...]}
//
// A schema-0 file is kept as machines.json.schema-0 and rewritten as 1 on
// load. A binary from before schema numbers cannot read schema 1: rolling
// back to one needs that snapshot restored (the updater's rollback does).
const Schema = 1

type fileV1 struct {
	Schema   int        `json:"schema"`
	Machines []*Machine `json:"machines"`
}

// load reads machines.json, falling back to its last good copy
// (fsutil.ReadStateFile), and migrates it to Schema.
func (s *store) load() (map[string]*Machine, error) {
	out := map[string]*Machine{}
	b, err := fsutil.ReadStateFile(s.path, func(b []byte) error {
		var v any
		if err := json.Unmarshal(b, &v); err != nil {
			return err
		}
		switch v.(type) {
		case []any, map[string]any:
			return nil
		}
		return errors.New("neither a JSON array nor an object")
	})
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	var f fileV1
	if t := bytes.TrimSpace(b); len(t) > 0 && t[0] == '[' { // schema 0
		if err := json.Unmarshal(b, &f.Machines); err != nil {
			return nil, fmt.Errorf("%s: %w", s.path, err)
		}
		snap := s.path + ".schema-0"
		if err := fsutil.WriteFileAtomic(snap, b); err != nil {
			return nil, fmt.Errorf("keeping %s before migrating it: %w", snap, err)
		}
		fmt.Fprintf(os.Stderr, "switchboard: %s migrated from schema 0 to %d (the old file is kept as %s)\n",
			s.path, Schema, filepath.Base(snap))
	} else {
		if f.Schema, err = fsutil.SchemaOf(b); err != nil {
			return nil, fmt.Errorf("%s: %w", s.path, err)
		}
		if f.Schema > Schema && !s.force {
			return nil, fmt.Errorf("%s has schema %d, newer than this binary's %d: it was written by a newer switchboard. Run that one, or start with --force-schema to use it anyway",
				s.path, f.Schema, Schema)
		}
		if err := json.Unmarshal(b, &f); err != nil {
			return nil, fmt.Errorf("%s: %w", s.path, err)
		}
		s.extras = fsutil.CollectExtras(b, &f)
	}
	s.schema = max(f.Schema, Schema) // a forced newer file keeps its number
	for _, m := range f.Machines {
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
	schema := s.schema
	if schema == 0 {
		schema = Schema
	}
	b, _ := json.MarshalIndent(fileV1{Schema: schema, Machines: list}, "", "  ")
	b, err := s.extras.Merge(b)
	if err != nil {
		return err
	}
	// Publish the derived file first. machines.json is the commit point.
	old, readErr := os.ReadFile(s.knownHosts)
	if readErr != nil && !os.IsNotExist(readErr) {
		return readErr
	}
	if err := fsutil.WriteFileAtomic(s.knownHosts, []byte(kh.String())); err != nil {
		return err
	}
	if err := fsutil.WriteStateFile(s.path, b); err != nil {
		return errors.Join(err, fsutil.WriteFileAtomic(s.knownHosts, old))
	}
	return nil
}
