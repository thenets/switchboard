// Package fsutil writes and reads the server's state files durably.
//
// Every state file (registry.json, auth.json, machines.json) is written the
// same way: a temporary file in the same directory, fsynced, renamed over
// the target, then the directory fsynced, so a crash or power loss leaves
// either the old file or the new one, never a torn one. Before replacing,
// the current file is kept as <name>.prev, but only when it parses: a
// corrupt file never overwrites the last good copy.
//
// Reading falls back to <name>.prev when the main file is missing or does
// not parse; the bad file is moved aside as <name>.corrupt-<timestamp>, and
// the recovery is recorded (Recoveries) for the health route and the event
// log. When neither parses, the load fails naming both files: starting
// empty would lose every pairing.
package fsutil

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

// PrevSuffix names the last good copy of a state file.
const PrevSuffix = ".prev"

// writeData writes the temporary file's bytes; tests replace it to fail
// part way through.
var writeData = func(f *os.File, data []byte) (int, error) { return f.Write(data) }

// WriteFileAtomic replaces path with data durably, mode 0600: a temporary
// file in the same directory, fsynced, renamed over path, and the
// directory fsynced. On any error path is left as it was.
func WriteFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	ok := false
	defer func() {
		if !ok {
			_ = f.Close()
			_ = os.Remove(tmp)
		}
	}()
	if err := f.Chmod(0o600); err != nil {
		return err
	}
	if _, err := writeData(f, data); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	ok = true
	return syncDir(dir)
}

func syncDir(dir string) error {
	if runtime.GOOS == "windows" { // a directory handle cannot be synced there
		return nil
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	if err := d.Sync(); err != nil && !errors.Is(err, os.ErrInvalid) {
		return err
	}
	return nil
}

// WriteStateFile is WriteFileAtomic for a JSON state file: before path is
// replaced, its current contents become <path>.prev, but only when they
// parse as JSON, so a corrupt file never replaces the last good copy.
func WriteStateFile(path string, data []byte) error {
	if cur, err := os.ReadFile(path); err == nil && json.Valid(cur) {
		if err := keepPrev(path); err != nil {
			return fmt.Errorf("keeping %s: %w", filepath.Base(path)+PrevSuffix, err)
		}
	}
	return WriteFileAtomic(path, data)
}

// keepPrev makes <path>.prev a hard link to path's current file (the
// rename that follows gives path a new inode, so the link keeps the old
// bytes), or a durable copy where links are not supported.
func keepPrev(path string) error {
	prev := path + PrevSuffix
	tmp := prev + ".tmp"
	_ = os.Remove(tmp)
	if err := os.Link(path, tmp); err == nil {
		if err := os.Rename(tmp, prev); err != nil {
			_ = os.Remove(tmp)
			return err
		}
		return nil
	}
	cur, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return WriteFileAtomic(prev, cur)
}

// Recovery is one state file loaded from its last good copy.
type Recovery struct {
	Path    string    `json:"path"`    // the state file
	From    string    `json:"from"`    // the copy it was loaded from (<path>.prev)
	Corrupt string    `json:"corrupt"` // where the bad file went ("" when it was missing)
	Reason  string    `json:"reason"`  // why the main file was not used
	At      time.Time `json:"at"`
}

func (r Recovery) String() string {
	s := fmt.Sprintf("%s: recovered from last-good %s (%s)", filepath.Base(r.Path), filepath.Base(r.From), r.Reason)
	if r.Corrupt != "" {
		s += "; the bad file is kept as " + filepath.Base(r.Corrupt)
	}
	return s
}

var (
	recMu      sync.Mutex
	recoveries []Recovery
)

// Recoveries lists the state files this process loaded from their last
// good copy.
func Recoveries() []Recovery {
	recMu.Lock()
	defer recMu.Unlock()
	return append([]Recovery(nil), recoveries...)
}

// ResetRecoveries forgets them (tests).
func ResetRecoveries() {
	recMu.Lock()
	recoveries = nil
	recMu.Unlock()
}

// ErrBothBad is wrapped by ReadStateFile when neither the file nor its
// last good copy can be used.
var ErrBothBad = errors.New("state file and its last good copy are both unusable")

// ReadStateFile reads the state file at path, checking it with parse.
//
//   - Neither path nor <path>.prev exists: it returns an error wrapping
//     fs.ErrNotExist (a fresh start).
//   - path parses: its bytes.
//   - path is missing or does not parse, and <path>.prev parses: path (if
//     there) is moved aside as <path>.corrupt-<timestamp>, path is
//     restored from <path>.prev, the recovery is logged and recorded, and
//     the good bytes are returned.
//   - Neither parses: an error wrapping ErrBothBad, naming both files, and
//     nothing on disk is touched.
//
// An error reading path other than its absence (permissions, I/O) is
// returned as is: that is not a corrupt file, and moving it would hide it.
func ReadStateFile(path string, parse func([]byte) error) ([]byte, error) {
	data, err := os.ReadFile(path)
	var why error
	switch {
	case err == nil:
		if why = parse(data); why == nil {
			return data, nil
		}
	case errors.Is(err, fs.ErrNotExist):
		why = errors.New("missing")
	default:
		return nil, err
	}
	mainExists := err == nil
	prev := path + PrevSuffix
	pdata, perr := os.ReadFile(prev)
	if errors.Is(perr, fs.ErrNotExist) {
		if !mainExists {
			return nil, err // a fresh start
		}
		return nil, fmt.Errorf("%w: %s does not parse (%v) and there is no %s; fix or move it, the server will not start empty over it",
			ErrBothBad, path, why, filepath.Base(prev))
	}
	if perr == nil {
		perr = parse(pdata)
	}
	if perr != nil {
		return nil, fmt.Errorf("%w: %s (%v) and %s (%v); fix or move them, the server will not start empty over them",
			ErrBothBad, path, why, prev, perr)
	}
	rec := Recovery{Path: path, From: prev, Reason: why.Error(), At: time.Now()}
	if mainExists {
		rec.Corrupt = fmt.Sprintf("%s.corrupt-%s", path, rec.At.UTC().Format("20060102T150405.000Z"))
		if err := os.Rename(path, rec.Corrupt); err != nil {
			return nil, fmt.Errorf("moving the corrupt %s aside: %w", path, err)
		}
	}
	if err := WriteFileAtomic(path, pdata); err != nil {
		return nil, fmt.Errorf("restoring %s from %s: %w", path, prev, err)
	}
	log.Printf("switchboard: STATE RECOVERED: %s", rec)
	recMu.Lock()
	recoveries = append(recoveries, rec)
	recMu.Unlock()
	return pdata, nil
}

// SecureDir makes dir mode 0700 when it is looser (group or other bits
// set). It reports whether it changed anything.
func SecureDir(dir string) (bool, error) {
	fi, err := os.Stat(dir)
	if err != nil {
		return false, err
	}
	if fi.Mode().Perm()&0o077 == 0 {
		return false, nil
	}
	return true, os.Chmod(dir, 0o700)
}

// ParseObject checks that data is one JSON object: what a state file must
// be to count as good, whatever its schema.
func ParseObject(data []byte) error {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err != nil {
		return err
	}
	if m == nil {
		return errors.New("not a JSON object")
	}
	return nil
}

// SchemaOf reads the "schema" number of a JSON object; 0 when absent.
func SchemaOf(data []byte) (int, error) {
	var v struct {
		Schema *int `json:"schema"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return 0, fmt.Errorf("reading its schema: %w", err)
	}
	if v.Schema == nil {
		return 0, nil
	}
	if *v.Schema < 0 {
		return 0, fmt.Errorf("bad schema %d", *v.Schema)
	}
	return *v.Schema, nil
}
