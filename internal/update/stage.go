package update

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"switchboard/internal/distupdate"
	"switchboard/internal/node"
)

// maxUnpacked caps what one tarball may unpack to.
const maxUnpacked = 1 << 30

// stage downloads a release's artifact for this machine, checks it (size,
// sha256, signature: distupdate.Download), unpacks it into
// versions/<version>/ and reads its compat.json, which must name the same
// version, build and commit as the manifest. A folder already there with
// that build is reused. On any failure nothing is left in versions/ but
// what was there.
func (u *Updater) stage(ctx context.Context, m *distupdate.Manifest, a distupdate.Artifact) (string, Compat, error) {
	if !node.SafeVersion(m.Version) {
		return "", Compat{}, fmt.Errorf("version %q can't name a folder", m.Version)
	}
	versions := filepath.Join(u.o.DataDir, "versions")
	target := filepath.Join(versions, m.Version)
	if c, err := readCompat(target); err == nil && c.Build == int(m.Build) && c.Commit == m.Commit {
		if st, err := os.Stat(filepath.Join(target, "bin", "switchboard")); err == nil && st.Mode().IsRegular() {
			return target, c, nil // staged before
		}
	}
	if err := os.MkdirAll(versions, 0o755); err != nil {
		return "", Compat{}, err
	}
	dl, err := os.MkdirTemp(versions, ".download-")
	if err != nil {
		return "", Compat{}, err
	}
	defer os.RemoveAll(dl)
	u.step("update.download", map[string]any{"version": m.Version, "build": m.Build, "url": a.URL, "size": a.Size})
	file, err := distupdate.Download(ctx, u.o.HTTP, a, u.o.PublicKey, dl)
	if err != nil {
		return "", Compat{}, fmt.Errorf("download: %w", err)
	}
	staging, err := os.MkdirTemp(versions, ".staging-")
	if err != nil {
		return "", Compat{}, err
	}
	ok := false
	defer func() {
		if !ok {
			os.RemoveAll(staging)
		}
	}()
	if err := os.Chmod(staging, 0o755); err != nil {
		return "", Compat{}, err
	}
	if err := extract(file, staging); err != nil {
		return "", Compat{}, fmt.Errorf("unpack %s: %w", a.Name, err)
	}
	c, err := readCompat(staging)
	if err != nil {
		return "", Compat{}, fmt.Errorf("%s: %w", a.Name, err)
	}
	if c.Version != m.Version || c.Build != int(m.Build) || (m.Commit != "" && c.Commit != m.Commit) {
		return "", Compat{}, fmt.Errorf("refused: its compat.json says %s build %d commit %s, the manifest %s build %d commit %s",
			c.Version, c.Build, short(c.Commit), m.Version, m.Build, short(m.Commit))
	}
	bin := filepath.Join(staging, "bin", "switchboard")
	if st, err := os.Stat(bin); err != nil || !st.Mode().IsRegular() || st.Mode()&0o111 == 0 {
		return "", Compat{}, fmt.Errorf("%s holds no executable bin/switchboard", a.Name)
	}
	// Make room: a folder of the same version that is not this release
	// (a dev install, an older publish) is moved aside, unless it runs.
	if _, err := os.Lstat(target); err == nil {
		if same(target, u.currentDir()) || same(target, u.runningDir()) {
			return "", Compat{}, fmt.Errorf("%s is the running version's folder, with another build in it", target)
		}
		aside := fmt.Sprintf("%s.replaced-%s", target, u.o.Clock.Now().UTC().Format("20060102T150405Z"))
		if err := os.Rename(target, aside); err != nil {
			return "", Compat{}, err
		}
	}
	if err := os.Rename(staging, target); err != nil {
		return "", Compat{}, err
	}
	ok = true
	u.step("update.staged", map[string]any{"version": c.Version, "build": c.Build, "dir": target})
	return target, c, nil
}

func short(c string) string {
	if len(c) > 12 {
		return c[:12]
	}
	return c
}

// same says whether two paths are the same folder.
func same(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	sa, err1 := os.Stat(a)
	sb, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(sa, sb)
}

// extract unpacks a .tar.gz into dir, defensively: regular files and
// folders only, no absolute paths, nothing outside dir, modes 0755/0644,
// at most maxUnpacked bytes.
func extract(file, dir string) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	var total int64
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		name := h.Name
		clean := path.Clean(strings.TrimPrefix(name, "./"))
		if clean == "." && h.Typeflag == tar.TypeDir {
			continue
		}
		if name == "" || path.IsAbs(name) || clean == ".." || strings.HasPrefix(clean, "../") || strings.Contains(name, "\\") {
			return fmt.Errorf("unsafe path %q", name)
		}
		dst := filepath.Join(dir, filepath.FromSlash(clean))
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(dst, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			total += h.Size
			if total > maxUnpacked {
				return fmt.Errorf("unpacks to over %d bytes", maxUnpacked)
			}
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return err
			}
			mode := fs.FileMode(0o644)
			if h.Mode&0o111 != 0 {
				mode = 0o755
			}
			out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
			if err != nil {
				return err
			}
			_, cerr := io.Copy(out, io.LimitReader(tr, h.Size))
			if err := out.Close(); cerr == nil {
				cerr = err
			}
			if cerr != nil {
				return cerr
			}
		default:
			return fmt.Errorf("%q is not a regular file or a folder (type %c)", name, h.Typeflag)
		}
	}
}

// dirStamp is a short UTC time for folder names.
func dirStamp(t time.Time) string { return t.UTC().Format("20060102T150405Z") }
