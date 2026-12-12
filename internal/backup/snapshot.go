package backup

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"switchboard/internal/fsutil"
	"switchboard/internal/node"
)

// SnapshotInfo is <snapshot>/snapshot.json.
type SnapshotInfo struct {
	Version string         `json:"version"` // the build being replaced
	Created time.Time      `json:"created"`
	Schemas map[string]int `json:"schemas"` // each file's schema; a file absent here was absent
}

// SnapshotDir is where the snapshot taken before replacing version goes.
func SnapshotDir(stateDir, version string) string {
	return filepath.Join(stateDir, "backups", "pre-"+version)
}

// Snapshot copies registry.json, auth.json and machines.json, and their
// .prev, to <stateDir>/backups/pre-<version>/ (mode 0700, files 0600), for
// the self-updater to take before it swaps binaries; version is the build
// being replaced. A second snapshot for the same version replaces the
// first. It returns the snapshot's folder.
//
// The server may be running: each file is read whole (they are replaced
// by renames), so each copy is one the server wrote.
func Snapshot(stateDir, version string) (string, error) {
	if !node.SafeVersion(version) {
		return "", fmt.Errorf("version %q cannot name a folder", version)
	}
	dir := SnapshotDir(stateDir, version)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	_, _ = fsutil.SecureDir(filepath.Dir(dir))
	_, _ = fsutil.SecureDir(dir)
	info := SnapshotInfo{Version: version, Created: time.Now().UTC(), Schemas: map[string]int{}}
	for _, name := range StateFiles {
		for _, n := range []string{name, name + fsutil.PrevSuffix} {
			data, err := os.ReadFile(filepath.Join(stateDir, n))
			if errors.Is(err, fs.ErrNotExist) {
				_ = os.Remove(filepath.Join(dir, n)) // from an earlier snapshot
				continue
			}
			if err != nil {
				return "", err
			}
			if n == name {
				if s, err := fsutil.SchemaOf(data); err == nil {
					info.Schemas[name] = s
				} else {
					info.Schemas[name] = -1 // there, but unreadable: kept as it was
				}
			}
			if err := fsutil.WriteFileAtomic(filepath.Join(dir, n), data); err != nil {
				return "", err
			}
		}
	}
	data, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return "", err
	}
	return dir, fsutil.WriteFileAtomic(filepath.Join(dir, "snapshot.json"), data)
}

// ReadSnapshot reads a snapshot's snapshot.json.
func ReadSnapshot(snapDir string) (*SnapshotInfo, error) {
	data, err := os.ReadFile(filepath.Join(snapDir, "snapshot.json"))
	if err != nil {
		return nil, err
	}
	var info SnapshotInfo
	if err := json.Unmarshal(data, &info); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Join(snapDir, "snapshot.json"), err)
	}
	return &info, nil
}

// RestoreSnapshot puts a snapshot back over stateDir, for the updater's
// rollback, with the server stopped. Each file and its .prev become the
// snapshot's again (written atomically); a file the snapshot recorded as
// absent, which the newer build created since, is moved aside as
// <name>.rolledback-<UTC stamp>, so the older build starts as it was.
func RestoreSnapshot(stateDir, snapDir string) error {
	info, err := ReadSnapshot(snapDir)
	if err != nil {
		return err
	}
	stamp := time.Now().UTC().Format("20060102T150405Z")
	for _, name := range StateFiles {
		if _, had := info.Schemas[name]; !had {
			p := filepath.Join(stateDir, name)
			if _, err := os.Lstat(p); err == nil {
				if err := os.Rename(p, p+".rolledback-"+stamp); err != nil {
					return err
				}
			}
			continue
		}
		for _, n := range []string{name, name + fsutil.PrevSuffix} {
			data, err := os.ReadFile(filepath.Join(snapDir, n))
			if errors.Is(err, fs.ErrNotExist) {
				if n != name {
					_ = os.Remove(filepath.Join(stateDir, n)) // no last good copy then: none now
					continue
				}
				return fmt.Errorf("the snapshot lists %s but does not hold it", name)
			}
			if err != nil {
				return err
			}
			if err := fsutil.WriteFileAtomic(filepath.Join(stateDir, n), data); err != nil {
				return err
			}
		}
	}
	return nil
}
