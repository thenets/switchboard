package backup

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	neturl "net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"switchboard/internal/fsutil"
	"switchboard/internal/tlsx"
)

var (
	// ErrServerRunning: restore found a server answering on loopback.
	ErrServerRunning = errors.New("the server is running")
	// ErrCorrupt: the archive is damaged or does not match its manifest.
	ErrCorrupt = errors.New("the backup is corrupt")
	// ErrNewerSchema: a state file in the backup is newer than this binary.
	ErrNewerSchema = errors.New("the backup was written by a newer switchboard")
)

// RestoreOptions for Restore.
type RestoreOptions struct {
	Paths
	Archive   string
	DryRun    bool
	Force     bool           // restore state files of a newer schema
	Schemas   map[string]int // this binary's, by state file name
	HealthURL string         // the local server's /health; restore refuses while it answers
	Now       func() time.Time
}

// Change is one thing a restore does.
type Change struct {
	Action string // create, replace, same, remove (moved aside, not in the backup), skip
	Path   string // on disk
	Detail string `json:",omitempty"`
}

// RestoreResult says what a restore did (or, dry, would do).
type RestoreResult struct {
	Manifest Manifest
	Changes  []Change
	Aside    string   // where the replaced files went ("" when none)
	Warnings []string // a forced newer schema, a server answering during a dry run
}

// ServerAnswers reports whether a server answers at url (HTTPS), or
// anything at all listens on its address. It sends
// no token and checks no certificate: it only asks whether a server is up.
func ServerAnswers(url string) bool {
	c := &http.Client{CheckRedirect: tlsx.NoRedirect, Timeout: 2 * time.Second, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, // a liveness probe, nothing is sent
		Proxy:           nil,
	}}
	resp, err := c.Get(url)
	if err == nil {
		resp.Body.Close()
		return true
	}
	// No HTTPS answer: still, anything listening there is taken for a
	// server (an older one, or one mid-start); only a refused connection
	// says none runs.
	u, perr := neturl.Parse(url)
	if perr != nil || u.Host == "" {
		return false
	}
	conn, err := net.DialTimeout("tcp", u.Host, 2*time.Second)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

// Restore checks a backup and puts its files back. It refuses while the
// server answers on HealthURL, when the archive does not match its
// manifest, and when a state file's schema is newer than this binary's
// (unless Force). The files it replaces, and those of the backed-up kinds
// that the backup does not hold, are moved to
// <state>/restore-backup-<UTC stamp>/ first; a channel clone that exists
// is never touched (skipped). DryRun checks everything and changes nothing.
func Restore(o RestoreOptions) (*RestoreResult, error) {
	if o.State == "" {
		return nil, errors.New("no state directory")
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	res := &RestoreResult{}
	if o.HealthURL != "" && ServerAnswers(o.HealthURL) {
		if !o.DryRun {
			return nil, fmt.Errorf("%w (%s answers): stop it first, then restore", ErrServerRunning, o.HealthURL)
		}
		res.Warnings = append(res.Warnings, "the server is running ("+o.HealthURL+" answers); stop it before the real restore")
	}

	stageParent := os.TempDir()
	if !o.DryRun {
		if err := os.MkdirAll(o.State, 0o700); err != nil {
			return nil, err
		}
		stageParent = o.State // clones move out of it with a rename
	}
	stage, err := os.MkdirTemp(stageParent, ".restore-staging-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(stage)

	m, err := extract(o.Archive, stage)
	if err != nil {
		return nil, err
	}
	res.Manifest = *m

	// Schemas, read from the files themselves, not the manifest's word.
	var newer []string
	for _, name := range StateFiles {
		data, err := os.ReadFile(filepath.Join(stage, "state", name))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		s, err := fsutil.SchemaOf(data)
		if err != nil {
			return nil, fmt.Errorf("%w: state/%s: %v", ErrCorrupt, name, err)
		}
		if mine, ok := o.Schemas[name]; ok && s > mine {
			newer = append(newer, fmt.Sprintf("%s has schema %d, this switchboard reads up to %d", name, s, mine))
		}
	}
	if len(newer) > 0 {
		if !o.Force {
			return nil, fmt.Errorf("%w: %s; restore it with that switchboard, or pass --force (then serve needs --force-schema)",
				ErrNewerSchema, strings.Join(newer, "; "))
		}
		res.Warnings = append(res.Warnings, "forced: "+strings.Join(newer, "; ")+"; `switchboard serve` will need --force-schema")
	}

	plan, err := planRestore(o, m, stage)
	if err != nil {
		return nil, err
	}
	res.Changes = plan
	if o.DryRun {
		return res, nil
	}
	aside := filepath.Join(o.State, "restore-backup-"+o.Now().UTC().Format("20060102T150405Z"))
	res.Aside, err = applyRestore(plan, m, stage, aside, o)
	return res, err
}

// extract unpacks the archive into stage, hashing every entry, and checks
// it against the manifest: the same files, sizes and sums, nothing more.
func extract(archive, stage string) (*Manifest, error) {
	f, err := os.Open(archive)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrCorrupt, err)
	}
	tr := tar.NewReader(gz)
	got := map[string]File{}
	links := map[string]bool{}
	var mdata []byte
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrCorrupt, err)
		}
		name, err := cleanName(h.Name)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrCorrupt, err)
		}
		if _, dup := got[name]; dup || (name == "manifest.json" && mdata != nil) {
			return nil, fmt.Errorf("%w: %s appears twice", ErrCorrupt, name)
		}
		// Nothing may be written through a symlink the archive made.
		for p := path.Dir(name); p != "." && p != "/"; p = path.Dir(p) {
			if links[p] {
				return nil, fmt.Errorf("%w: %s is under the symlink %s", ErrCorrupt, name, p)
			}
		}
		dst := filepath.Join(stage, filepath.FromSlash(name))
		switch h.Typeflag {
		case tar.TypeReg:
			if name == "manifest.json" {
				if mdata, err = io.ReadAll(io.LimitReader(tr, 64<<20)); err != nil {
					return nil, fmt.Errorf("%w: %v", ErrCorrupt, err)
				}
				continue
			}
			if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
				return nil, err
			}
			out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
			if err != nil {
				return nil, err
			}
			hs := sha256.New()
			n, err := io.Copy(io.MultiWriter(out, hs), tr)
			if cerr := out.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return nil, fmt.Errorf("%w: %s: %v", ErrCorrupt, name, err)
			}
			if strings.HasPrefix(name, "clones/") { // a clone keeps its modes (executable scripts, hooks)
				if err := os.Chmod(dst, fs.FileMode(h.Mode)&0o755|0o600); err != nil {
					return nil, err
				}
			}
			got[name] = File{Path: name, Type: "file", Size: n, Mode: uint32(h.Mode) & 0o777, SHA256: hex.EncodeToString(hs.Sum(nil))}
		case tar.TypeSymlink:
			if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
				return nil, err
			}
			if err := os.Symlink(h.Linkname, dst); err != nil {
				return nil, err
			}
			sum := sha256.Sum256([]byte(h.Linkname))
			got[name] = File{Path: name, Type: "symlink", Size: int64(len(h.Linkname)), SHA256: hex.EncodeToString(sum[:]), Link: h.Linkname}
			links[name] = true
		case tar.TypeDir:
		default:
			return nil, fmt.Errorf("%w: %s is of an unexpected type", ErrCorrupt, name)
		}
	}
	if mdata == nil {
		return nil, fmt.Errorf("%w: no manifest.json", ErrCorrupt)
	}
	var m Manifest
	if err := json.Unmarshal(mdata, &m); err != nil {
		return nil, fmt.Errorf("%w: manifest.json: %v", ErrCorrupt, err)
	}
	if m.Format < 1 || m.Format > Format {
		return nil, fmt.Errorf("%w: archive format %d, this switchboard reads %d", ErrCorrupt, m.Format, Format)
	}
	want := map[string]bool{}
	for _, mf := range m.Files {
		g, ok := got[mf.Path]
		switch {
		case !ok:
			return nil, fmt.Errorf("%w: %s is in the manifest but not in the archive", ErrCorrupt, mf.Path)
		case g.Type != mf.Type || g.Size != mf.Size || g.SHA256 != mf.SHA256:
			return nil, fmt.Errorf("%w: %s does not match its checksum", ErrCorrupt, mf.Path)
		}
		want[mf.Path] = true
	}
	for name := range got {
		if !want[name] {
			return nil, fmt.Errorf("%w: %s is in the archive but not in the manifest", ErrCorrupt, name)
		}
	}
	return &m, nil
}

// dest maps an archive name to its place on disk ("" when it has none).
func dest(o RestoreOptions, name string) string {
	top, rest, _ := strings.Cut(name, "/")
	var base string
	switch top {
	case "state":
		base = o.State
	case "config":
		base = o.Config
	case "clones":
		base = o.Channels
	}
	if base == "" {
		return ""
	}
	return filepath.Join(base, filepath.FromSlash(rest))
}

func planRestore(o RestoreOptions, m *Manifest, stage string) ([]Change, error) {
	var plan []Change
	inBackup := map[string]bool{}
	clones := map[string]bool{}
	for _, f := range m.Files {
		top, rest, _ := strings.Cut(f.Path, "/")
		if top == "clones" {
			c, _, _ := strings.Cut(rest, "/")
			clones[c] = true
			continue
		}
		d := dest(o, f.Path)
		if d == "" {
			return nil, fmt.Errorf("the backup holds %s but there is no %s folder to restore it to", f.Path, top)
		}
		inBackup[d] = true
		cur, err := os.Lstat(d)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			plan = append(plan, Change{Action: "create", Path: d})
		case err != nil:
			return nil, err
		case f.Type == "file" && cur.Mode().IsRegular() && sameFile(d, f.SHA256):
			plan = append(plan, Change{Action: "same", Path: d})
		default:
			plan = append(plan, Change{Action: "replace", Path: d})
		}
	}
	// Files of the kinds a backup holds that this one does not: moved
	// aside, so the result equals the backup.
	var managed []string
	for _, n := range append(append([]string{}, StateFiles...), stateExtras...) {
		managed = append(managed, filepath.Join(o.State, n))
	}
	collect := func(dir string, skip func(rel string) bool) error {
		return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					return nil
				}
				return err
			}
			rel, _ := filepath.Rel(dir, p)
			if p != dir && skip != nil && skip(filepath.ToSlash(rel)) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if !d.IsDir() && (d.Type().IsRegular() || d.Type()&fs.ModeSymlink != 0) {
				managed = append(managed, p)
			}
			return nil
		})
	}
	if err := collect(filepath.Join(o.State, "machines"), func(rel string) bool { return rel == "cm" }); err != nil {
		return nil, err
	}
	if o.Config != "" {
		if err := collect(filepath.Join(o.Config, "agents"), nil); err != nil {
			return nil, err
		}
		if m.IncludeSecrets {
			if err := collect(o.Config, func(rel string) bool { return rel == "agents" }); err != nil {
				return nil, err
			}
		}
	}
	for _, p := range managed {
		if inBackup[p] {
			continue
		}
		if _, err := os.Lstat(p); err == nil {
			plan = append(plan, Change{Action: "remove", Path: p, Detail: "not in the backup; moved aside"})
		}
	}
	var names []string
	for c := range clones {
		names = append(names, c)
	}
	sort.Strings(names)
	for _, c := range names {
		if o.Channels == "" {
			return nil, errors.New("the backup holds channel clones but there is no channels folder to restore them to")
		}
		d := filepath.Join(o.Channels, c)
		if _, err := os.Lstat(d); err == nil {
			plan = append(plan, Change{Action: "skip", Path: d, Detail: "the clone exists; move it away to restore the backup's"})
		} else {
			plan = append(plan, Change{Action: "create", Path: d, Detail: "channel clone"})
		}
	}
	sort.SliceStable(plan, func(i, j int) bool { return plan[i].Path < plan[j].Path })
	return plan, nil
}

func sameFile(p, sum string) bool {
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return false
	}
	return hex.EncodeToString(h.Sum(nil)) == sum
}

// asideName is where a file on disk goes in the aside folder.
func asideName(o RestoreOptions, aside, p string) string {
	for _, b := range []struct{ base, top string }{{o.State, "state"}, {o.Config, "config"}} {
		if b.base == "" {
			continue
		}
		if rel, err := filepath.Rel(b.base, p); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
			return filepath.Join(aside, b.top, rel)
		}
	}
	return filepath.Join(aside, "other", filepath.Base(p))
}

func applyRestore(plan []Change, m *Manifest, stage, aside string, o RestoreOptions) (string, error) {
	used := ""
	move := func(p string) error {
		dst := asideName(o, aside, p)
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return err
		}
		used = aside
		if err := os.Rename(p, dst); err == nil {
			return nil
		}
		data, err := os.ReadFile(p) // another volume: copy, then remove
		if err != nil {
			return err
		}
		if err := fsutil.WriteFileAtomic(dst, data); err != nil {
			return err
		}
		return os.Remove(p)
	}
	byDest := map[string]File{}
	for _, f := range m.Files {
		if d := dest(o, f.Path); d != "" {
			byDest[d] = f
		}
	}
	isState := func(p string) bool {
		for _, n := range StateFiles {
			if p == filepath.Join(o.State, n) {
				return true
			}
		}
		return false
	}
	// First everything aside, so a failure part way leaves the old files
	// in one place.
	for _, c := range plan {
		if c.Action != "replace" && c.Action != "remove" {
			continue
		}
		if err := move(c.Path); err != nil {
			return used, fmt.Errorf("moving %s aside: %w", c.Path, err)
		}
		// A state file's last good copy goes with it: it belongs to the
		// replaced state, and must never be "recovered" over the backup's.
		if isState(c.Path) {
			if _, err := os.Lstat(c.Path + fsutil.PrevSuffix); err == nil {
				if err := move(c.Path + fsutil.PrevSuffix); err != nil {
					return used, err
				}
			}
		}
	}
	for _, c := range plan {
		if c.Action != "create" && c.Action != "replace" {
			continue
		}
		if c.Detail == "channel clone" {
			src := filepath.Join(stage, "clones", filepath.Base(c.Path))
			if err := os.MkdirAll(filepath.Dir(c.Path), 0o755); err != nil {
				return used, err
			}
			if err := os.Rename(src, c.Path); err != nil {
				if err := copyTree(src, c.Path); err != nil {
					return used, fmt.Errorf("restoring the clone %s: %w", c.Path, err)
				}
			}
			continue
		}
		f := byDest[c.Path]
		src := filepath.Join(stage, filepath.FromSlash(f.Path))
		if f.Type == "symlink" {
			if err := os.MkdirAll(filepath.Dir(c.Path), 0o700); err != nil {
				return used, err
			}
			if err := os.Symlink(f.Link, c.Path); err != nil {
				return used, err
			}
			continue
		}
		data, err := os.ReadFile(src)
		if err != nil {
			return used, err
		}
		if isState(c.Path) {
			err = fsutil.WriteStateFile(c.Path, data)
		} else {
			err = fsutil.WriteFileAtomic(c.Path, data)
			if err == nil && strings.HasPrefix(f.Path, "config/") && f.Mode&0o777 != 0o600 {
				err = os.Chmod(c.Path, fs.FileMode(f.Mode&0o755)) // agent files keep their mode, never group/other write
			}
		}
		if err != nil {
			return used, fmt.Errorf("writing %s: %w", c.Path, err)
		}
	}
	if used != "" {
		_, _ = fsutil.SecureDir(aside)
	}
	return used, nil
}

// copyTree copies a staged clone across volumes, keeping modes and links.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		t := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			return os.MkdirAll(t, 0o755)
		case d.Type()&fs.ModeSymlink != 0:
			l, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(l, t)
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(t, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	})
}
