// Package backup takes and restores the server's backups
// (docs/production.md, "Step 2: backup and restore").
//
// A backup is a tar.gz holding what cannot be rebuilt:
//
//	state/registry.json, state/auth.json, state/machines.json
//	state/tls-key.pem                       (the pin every client knows)
//	state/machines/<files>                  (known_hosts; the cm/ sockets are not files)
//	config/agents/...                       (agent key files)
//	config/...                              (only with IncludeSecrets: client.json, the API key)
//	clones/<channel>/...                    (only with IncludeClones: the channels' clones, .git included)
//	manifest.json                           (last: version, build, schemas, created, every file's sha256)
//
// Logs, events, terminals, diagnostics and journals are left out: losing
// them loses history, not the server.
//
// Consistency: every state file is replaced by a rename (fsutil), so a
// read sees one whole version of it, never a torn one. Create reads the
// three JSON files, then reads them again, and retries while any changed
// in between, so the set it keeps is one the server had on disk at one
// moment. It takes no lock and sends the server nothing: a running server
// is never blocked.
package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"switchboard/internal/fsutil"
)

// Format is the archive layout's version, in the manifest.
const Format = 1

// DefaultKeep is how many archives the backups folder keeps.
const DefaultKeep = 10

// StateFiles are the JSON state files, with a schema number each.
var StateFiles = []string{"registry.json", "auth.json", "machines.json"}

// stateExtras are kept as is, without registry schema checks. MCP
// credentials live separately under state/secrets and are excluded.
var stateExtras = []string{"tls-key.pem", "mcp-connections.json"}

// Paths are where the server keeps what a backup holds.
type Paths struct {
	State    string // the state directory (~/.local/state/switchboard)
	Config   string // ~/.config/switchboard
	Channels string // the channels' clones (~/projects/.switchboard-channels)
}

// File is one archived file in the manifest.
type File struct {
	Path   string `json:"path"`           // slash path in the archive
	Type   string `json:"type"`           // "file" or "symlink"
	Size   int64  `json:"size"`           // bytes (a symlink: its target's length)
	Mode   uint32 `json:"mode"`           // permission bits
	SHA256 string `json:"sha256"`         // of the bytes (a symlink: of its target)
	Link   string `json:"link,omitempty"` // a symlink's target
}

// Omission is something a backup left out, and why.
type Omission struct {
	What string `json:"what"`
	Why  string `json:"why"`
}

// Manifest describes an archive; it is its last entry, manifest.json.
type Manifest struct {
	Format         int            `json:"format"`
	Version        string         `json:"version"`
	Build          int            `json:"build"`
	Commit         string         `json:"commit,omitempty"`
	Created        time.Time      `json:"created"`
	Schemas        map[string]int `json:"schemas"`        // each state file's schema, as archived
	BinarySchemas  map[string]int `json:"binary_schemas"` // what the binary that made it reads
	Consistent     bool           `json:"consistent"`     // the JSON files held still across two reads
	IncludeSecrets bool           `json:"include_secrets"`
	IncludeClones  bool           `json:"include_clones"`
	Files          []File         `json:"files"`
	LeftOut        []Omission     `json:"left_out,omitempty"`
	Notes          []string       `json:"notes,omitempty"`
}

// Options for Create.
type Options struct {
	Paths
	Out            string // the archive; "" is a new name in Dir
	Dir            string // the backups folder (default name, retention)
	Keep           int    // archives Dir keeps (0: DefaultKeep)
	IncludeSecrets bool
	IncludeClones  bool
	Version        string
	Build          int
	Commit         string
	Schemas        map[string]int // this binary's, by state file name
	Now            func() time.Time
}

// Result of Create.
type Result struct {
	Path       string
	Manifest   Manifest
	Size       int64    // the archive's bytes
	ClonesSize int64    // the clones' bytes, archived or not
	Pruned     []string // older archives retention removed
}

// NamePrefix and NameSuffix frame a backup's default name; retention only
// ever removes files named so.
const (
	NamePrefix = "switchboard-backup-"
	NameSuffix = ".tar.gz"
	stampFmt   = "20060102T150405.000Z"
)

// Create writes a backup. The archive is written to a temporary file
// beside it, mode 0600, and renamed into place, so a failed backup leaves
// nothing behind.
func Create(o Options) (*Result, error) {
	if o.State == "" {
		return nil, errors.New("no state directory")
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Keep <= 0 {
		o.Keep = DefaultKeep
	}
	now := o.Now().UTC()
	out := o.Out
	inDir := false
	if out == "" {
		if o.Dir == "" {
			return nil, errors.New("no --out and no backups folder")
		}
		out = filepath.Join(o.Dir, NamePrefix+now.Format(stampFmt)+NameSuffix)
		inDir = true
	}
	out, err := filepath.Abs(out)
	if err != nil {
		return nil, err
	}
	if _, err := os.Lstat(out); err == nil {
		return nil, fmt.Errorf("%s exists; not overwriting it", out)
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o700); err != nil {
		return nil, err
	}
	if inDir {
		_, _ = fsutil.SecureDir(filepath.Dir(out))
	}

	m := Manifest{Format: Format, Version: o.Version, Build: o.Build, Commit: o.Commit, Created: now,
		Schemas: map[string]int{}, BinarySchemas: o.Schemas, IncludeSecrets: o.IncludeSecrets, IncludeClones: o.IncludeClones}
	if m.BinarySchemas == nil {
		m.BinarySchemas = map[string]int{}
	}

	snap, consistent, notes, err := readStateSet(o.State)
	if err != nil {
		return nil, err
	}
	m.Consistent = consistent
	m.Notes = append(m.Notes, notes...)
	for _, name := range StateFiles {
		if data, ok := snap[name]; ok {
			s, err := fsutil.SchemaOf(data)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", name, err)
			}
			m.Schemas[name] = s
		}
	}

	tmp, err := os.CreateTemp(filepath.Dir(out), "."+filepath.Base(out)+".tmp-*")
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		return nil, err
	}
	gz := gzip.NewWriter(tmp)
	w := &writer{tw: tar.NewWriter(gz), mtime: now}

	// The state files, from the snapshot.
	for _, name := range append(append([]string{}, StateFiles...), stateExtras...) {
		if data, ok := snap[name]; ok {
			if err := w.addBytes("state/"+name, data, 0o600); err != nil {
				return nil, err
			}
		}
	}
	// state/machines/: regular files (known_hosts); the cm/ sockets are not.
	if err := w.addTree(filepath.Join(o.State, "machines"), "state/machines", func(rel string, d fs.DirEntry) bool {
		return rel != "cm"
	}); err != nil {
		return nil, err
	}
	m.LeftOut = append(m.LeftOut,
		Omission{"events.jsonl, sessions/ (terminal logs, item journals, outboxes), diag/", "history and logs: the server runs without them"},
		Omission{"*.prev, *.corrupt-*, *.schema-*, backups/", "older copies of the state files; the backup holds the current ones"})

	// The config folder: agents always, the rest only with secrets.
	if o.Config != "" {
		if err := w.addTree(filepath.Join(o.Config, "agents"), "config/agents", nil); err != nil {
			return nil, err
		}
		entries, err := os.ReadDir(o.Config)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		for _, e := range entries {
			if e.Name() == "agents" {
				continue
			}
			if o.IncludeSecrets {
				src := filepath.Join(o.Config, e.Name())
				if e.IsDir() {
					err = w.addTree(src, "config/"+e.Name(), nil)
				} else {
					err = w.addFile(src, "config/"+e.Name())
				}
				if err != nil {
					return nil, err
				}
				continue
			}
			// Named only, never opened: these hold credentials.
			m.LeftOut = append(m.LeftOut, Omission{filepath.Join(o.Config, e.Name()), secretWhy(e.Name()) + "; --include-secrets adds it"})
		}
	}

	// The channels' clones.
	var clonesSize int64
	var clones []string
	if o.Channels != "" {
		entries, err := os.ReadDir(o.Channels)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		for _, e := range entries {
			if e.IsDir() {
				clones = append(clones, e.Name())
				n, _ := treeSize(filepath.Join(o.Channels, e.Name()))
				clonesSize += n
			}
		}
	}
	if o.IncludeClones {
		for _, c := range clones {
			if err := w.addTree(filepath.Join(o.Channels, c), "clones/"+c, nil); err != nil {
				return nil, err
			}
		}
	} else if len(clones) > 0 {
		m.LeftOut = append(m.LeftOut, Omission{fmt.Sprintf("%s (%d %s, %s)", o.Channels, len(clones), plural(len(clones), "clone", "clones"), HumanSize(clonesSize)),
			"the channels' git clones; their pushed branches live in the source repos, but uncommitted and unmerged work does not; --include-clones adds them"})
	}

	m.Files = w.files
	mj, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := w.writeRaw("manifest.json", mj, 0o600); err != nil {
		return nil, err
	}
	if err := w.tw.Close(); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	if err := tmp.Sync(); err != nil {
		return nil, err
	}
	fi, err := tmp.Stat()
	if err != nil {
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp.Name(), out); err != nil {
		return nil, err
	}
	ok = true

	res := &Result{Path: out, Manifest: m, Size: fi.Size(), ClonesSize: clonesSize}
	if inDir {
		res.Pruned, err = Prune(filepath.Dir(out), o.Keep)
		if err != nil {
			return res, fmt.Errorf("the backup is written, but retention failed: %w", err)
		}
	}
	return res, nil
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func secretWhy(name string) string {
	switch name {
	case "client.json":
		return "this Mac's CLI token and the server's pin"
	case "anthropic-api-key":
		return "the Anthropic API key"
	}
	return "may hold credentials"
}

// readStateSet reads the state files twice and retries while a JSON file
// changed between the reads, so the set is one the server had on disk at
// one moment. A JSON file that does not parse is taken from its .prev,
// read only: recovering it is the server's job, not the backup's.
func readStateSet(dir string) (map[string][]byte, bool, []string, error) {
	read := func() (map[string][]byte, []string, error) {
		got := map[string][]byte{}
		var notes []string
		for _, name := range StateFiles {
			p := filepath.Join(dir, name)
			data, err := os.ReadFile(p)
			if err == nil && fsutil.ParseObject(data) != nil && !isArray(data) {
				prev, perr := os.ReadFile(p + fsutil.PrevSuffix)
				if perr != nil || !json.Valid(prev) {
					return nil, nil, fmt.Errorf("%s does not parse and has no good %s; fix it before backing up", p, fsutil.PrevSuffix)
				}
				notes = append(notes, name+" did not parse; its last good copy (.prev) was archived")
				data = prev
			}
			switch {
			case err == nil:
				got[name] = data
			case errors.Is(err, fs.ErrNotExist):
			default:
				return nil, nil, err
			}
		}
		for _, name := range stateExtras {
			data, err := os.ReadFile(filepath.Join(dir, name))
			switch {
			case err == nil:
				got[name] = data
			case errors.Is(err, fs.ErrNotExist):
			default:
				return nil, nil, err
			}
		}
		return got, notes, nil
	}
	if fi, err := os.Stat(dir); err != nil {
		return nil, false, nil, fmt.Errorf("state directory: %w", err)
	} else if !fi.IsDir() {
		return nil, false, nil, fmt.Errorf("state directory %s is not a directory", dir)
	}
	a, notes, err := read()
	if err != nil {
		return nil, false, nil, err
	}
	for try := 0; try < 10; try++ {
		b, notesB, err := read()
		if err != nil {
			return nil, false, nil, err
		}
		if sameSet(a, b) {
			return b, true, notesB, nil
		}
		a, notes = b, notesB
		time.Sleep(50 * time.Millisecond)
	}
	return a, false, append(notes, "the state files kept changing while being read; each is whole, but they may be a moment apart"), nil
}

// isArray: machines.json at schema 0 was a bare array.
func isArray(data []byte) bool {
	var v []json.RawMessage
	return json.Unmarshal(data, &v) == nil
}

func sameSet(a, b map[string][]byte) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || !bytes.Equal(v, w) {
			return false
		}
	}
	return true
}

type writer struct {
	tw    *tar.Writer
	mtime time.Time
	files []File
}

func (w *writer) writeRaw(name string, data []byte, mode uint32) error {
	if err := w.tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: int64(mode), Size: int64(len(data)), ModTime: w.mtime, Format: tar.FormatPAX}); err != nil {
		return err
	}
	_, err := w.tw.Write(data)
	return err
}

func (w *writer) addBytes(name string, data []byte, mode uint32) error {
	if err := w.writeRaw(name, data, mode); err != nil {
		return err
	}
	sum := sha256.Sum256(data)
	w.files = append(w.files, File{Path: name, Type: "file", Size: int64(len(data)), Mode: mode, SHA256: hex.EncodeToString(sum[:])})
	return nil
}

// addFile streams one file into the archive without holding it; its
// bytes are hashed, never looked at.
func (w *writer) addFile(src, name string) error {
	fi, err := os.Lstat(src)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	switch {
	case fi.Mode()&fs.ModeSymlink != 0:
		target, err := os.Readlink(src)
		if err != nil {
			return err
		}
		if err := w.tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeSymlink, Linkname: target, Mode: 0o777, ModTime: fi.ModTime(), Format: tar.FormatPAX}); err != nil {
			return err
		}
		sum := sha256.Sum256([]byte(target))
		w.files = append(w.files, File{Path: name, Type: "symlink", Size: int64(len(target)), Mode: 0o777, SHA256: hex.EncodeToString(sum[:]), Link: target})
		return nil
	case !fi.Mode().IsRegular():
		return nil // sockets, pipes: nothing to keep
	}
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	fi, err = f.Stat()
	if err != nil {
		return err
	}
	mode := uint32(fi.Mode().Perm())
	if err := w.tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: int64(mode), Size: fi.Size(), ModTime: fi.ModTime(), Format: tar.FormatPAX}); err != nil {
		return err
	}
	h := sha256.New()
	if _, err := io.CopyN(io.MultiWriter(w.tw, h), f, fi.Size()); err != nil {
		return fmt.Errorf("%s changed while being archived (%v); run the backup again", src, err)
	}
	w.files = append(w.files, File{Path: name, Type: "file", Size: fi.Size(), Mode: mode, SHA256: hex.EncodeToString(h.Sum(nil))})
	return nil
}

// addTree archives the files under src as prefix/..., in name order.
// keep, when set, is asked about each entry (rel is slash-separated).
func (w *writer) addTree(src, prefix string, keep func(rel string, d fs.DirEntry) bool) error {
	if _, err := os.Lstat(src); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == src {
			if !d.IsDir() {
				return fmt.Errorf("%s is not a directory", src)
			}
			return nil
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if keep != nil && !keep(rel, d) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		return w.addFile(p, prefix+"/"+rel)
	})
}

func treeSize(dir string) (int64, error) {
	var n int64
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type().IsRegular() {
			if fi, err := d.Info(); err == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return n, err
}

// HumanSize prints bytes as KiB, MiB or GiB.
func HumanSize(n int64) string {
	const k = 1024
	switch {
	case n >= k*k*k:
		return fmt.Sprintf("%.1f GiB", float64(n)/(k*k*k))
	case n >= k*k:
		return fmt.Sprintf("%.1f MiB", float64(n)/(k*k))
	case n >= k:
		return fmt.Sprintf("%.1f KiB", float64(n)/k)
	}
	return fmt.Sprintf("%d B", n)
}

// Prune removes all but the newest keep archives in dir named
// NamePrefix<stamp>NameSuffix (the stamp sorts by time). Anything else in
// dir is left alone.
func Prune(dir string, keep int) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		n := e.Name()
		if e.Type().IsRegular() && strings.HasPrefix(n, NamePrefix) && strings.HasSuffix(n, NameSuffix) {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	var gone []string
	for len(names) > keep {
		p := filepath.Join(dir, names[0])
		if err := os.Remove(p); err != nil {
			return gone, err
		}
		gone = append(gone, p)
		names = names[1:]
	}
	return gone, nil
}

// cleanName checks an archive entry's name: relative, slash-separated,
// no "..", under one of the known tops.
func cleanName(name string) (string, error) {
	if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, "\\") {
		return "", fmt.Errorf("bad entry name %q", name)
	}
	c := path.Clean(name)
	if c != name || c == "." || strings.HasPrefix(c, "../") || c == ".." {
		return "", fmt.Errorf("bad entry name %q", name)
	}
	for _, part := range strings.Split(c, "/") {
		if part == ".." {
			return "", fmt.Errorf("bad entry name %q", name)
		}
	}
	if c == "manifest.json" {
		return c, nil
	}
	top, _, _ := strings.Cut(c, "/")
	switch top {
	case "state", "config", "clones":
		if !strings.Contains(c, "/") {
			return "", fmt.Errorf("bad entry name %q", name)
		}
		return c, nil
	}
	return "", fmt.Errorf("unexpected entry %q", name)
}
