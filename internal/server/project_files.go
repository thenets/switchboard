package server

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"switchboard/internal/redact"
)

const maxProjectFile = 256 << 10

type fileVersion struct {
	root, info os.FileInfo
	digest     [sha256.Size]byte
}

func (v fileVersion) same(other fileVersion) bool {
	return os.SameFile(v.root, other.root) && v.sameFile(other)
}

func (v fileVersion) sameFile(other fileVersion) bool {
	return os.SameFile(v.info, other.info) && v.info.ModTime().Equal(other.info.ModTime()) && v.digest == other.digest
}

// exportableProjectFile is also used for the private test/build snapshot. A
// project file is never a credential source, even when an exact rule exists.
func exportableProjectFile(data []byte) bool {
	return utf8.Valid(data) && !bytes.Contains(data, []byte{0}) &&
		!projectCredential.Match(data) && redact.String(string(data)) == string(data)
}

var projectCredential = regexp.MustCompile(`(?mi)(?:\b(?:AKIA|ASIA)[A-Z0-9]{16}\b|\b(?:gh[pousr]_|github_pat_|sk_live_|xox[baprs]-)[A-Za-z0-9_-]{12,}|(?:^|[\s{,])["']?(?:[A-Za-z0-9_-]+[_-])?(?:password|token|secret|credential|api[_-]?key)["']?[ \t]*[:=][ \t]*["']?[^ \t\r\n"']{3,})`)

func openProjectFile(root *os.Root, path string) (*os.File, os.FileInfo, error) {
	st, err := root.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || !projectSingleLink(st) {
		return nil, nil, errors.New("the target must be a regular project file without links")
	}
	f, err := root.OpenFile(path, projectReadFlags, 0)
	if err != nil {
		return nil, nil, errors.New("the project file could not be opened safely")
	}
	info, err := f.Stat()
	rootInfo, rootErr := root.Stat(".")
	if err != nil || rootErr != nil || !os.SameFile(st, info) || !projectSameDevice(rootInfo, info) ||
		!info.Mode().IsRegular() || !projectSingleLink(info) || info.Size() > maxProjectFile {
		_ = f.Close()
		return nil, nil, errors.New("the project file changed or exceeds the size limit")
	}
	return f, info, nil
}

func readProjectFile(root *os.Root, path string) ([]byte, fileVersion, error) {
	rootInfo, err := root.Stat(".")
	if err != nil {
		return nil, fileVersion{}, errors.New("the workspace could not be verified")
	}
	f, st, err := openProjectFile(root, path)
	if err != nil {
		return nil, fileVersion{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxProjectFile+1))
	if err != nil || len(data) > maxProjectFile {
		return nil, fileVersion{}, errors.New("the project file could not be read within the size limit")
	}
	return data, fileVersion{rootInfo, st, sha256.Sum256(data)}, nil
}

func openProjectParent(root *os.Root, target string) (*os.Root, string, error) {
	parent, base := filepath.Split(filepath.FromSlash(target))
	p, err := root.OpenRoot(".")
	if err != nil {
		return nil, "", errors.New("the project directory could not be opened")
	}
	for _, part := range strings.Split(strings.TrimSuffix(parent, string(filepath.Separator)), string(filepath.Separator)) {
		if part == "" {
			continue
		}
		st, err := p.Lstat(part)
		former, rootErr := p.Stat(".")
		if err != nil || rootErr != nil || !st.IsDir() || !projectSameDevice(former, st) {
			p.Close()
			return nil, "", errors.New("the target must use real directories inside the project")
		}
		child, err := p.OpenRoot(part)
		p.Close()
		if err != nil {
			return nil, "", errors.New("the target directory could not be opened")
		}
		p = child
		now, err := p.Stat(".")
		if err != nil || !os.SameFile(st, now) {
			p.Close()
			return nil, "", errors.New("the target directory changed")
		}
	}
	return p, base, nil
}

func verifyProjectParent(workspace, target string, prior *os.Root) error {
	root, err := openVerifiedProject(workspace)
	if err != nil {
		return err
	}
	defer root.Close()
	parent, _, err := openProjectParent(root, target)
	if err != nil {
		return err
	}
	defer parent.Close()
	before, bErr := prior.Stat(".")
	now, nErr := parent.Stat(".")
	if bErr != nil || nErr != nil || !os.SameFile(before, now) {
		return errors.New("the project target directory changed before execution")
	}
	return nil
}

func writeProjectTemp(parent *os.Root, content []byte, mode os.FileMode) (string, error) {
	tmp := newProjectID(".sb-edit")
	f, err := parent.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_EXCL, mode)
	if err != nil {
		return "", errors.New("the new project contents could not be prepared")
	}
	_, err = f.Write(content)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		_ = parent.Remove(tmp)
		return "", errors.New("the new project contents could not be saved")
	}
	return tmp, nil
}

// The roots were verified by the broker. The syscall accepts just the
// final name in each open directory, so neither parent is resolved again.
func moveProjectNoReplace(from *os.Root, source string, to *os.Root, target string) error {
	src, err := from.Open(".")
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := to.Open(".")
	if err != nil {
		return err
	}
	defer dst.Close()
	return projectRenameAt(int(src.Fd()), source, int(dst.Fd()), target)
}

func createProjectFile(parent *os.Root, base string, content []byte) error {
	tmp, err := writeProjectTemp(parent, content, 0o644)
	if err != nil {
		return err
	}
	defer parent.Remove(tmp)
	if err := moveProjectNoReplace(parent, tmp, parent, base); err != nil {
		return errors.New("the new project file could not be published without replacing an existing file")
	}
	return nil
}

// projectFileClaim temporarily holds the exact entry removed from a target
// path, in a unique directory barred from all project tools. Restoring it
// uses a no-replace rename, including for a directory swapped in by a race.
type projectFileClaim struct {
	parent *os.Root
	stage  *os.Root
	dir    string
	base   string
}

func claimProjectFile(parent *os.Root, base string, prior fileVersion) (*projectFileClaim, error) {
	now, err := parent.Stat(".")
	if err != nil || !os.SameFile(now, prior.root) {
		return nil, errors.New("the target directory changed")
	}
	dir := newProjectID(".sb-claim")
	if err := parent.Mkdir(dir, 0o700); err != nil {
		return nil, errors.New("the project file could not be claimed")
	}
	stage, _, err := openProjectParent(parent, filepath.Join(dir, "original"))
	if err != nil {
		_ = parent.Remove(dir)
		return nil, err
	}
	c := &projectFileClaim{parent: parent, stage: stage, dir: dir, base: base}
	// Check support on the initial move, before changing the target.
	if err := moveProjectNoReplace(parent, base, stage, "original"); err != nil {
		c.closeStage()
		return nil, errors.New("the project file could not be safely claimed without replacement")
	}
	_, actual, err := readProjectFile(stage, "original")
	if err != nil || !prior.sameFile(actual) {
		return nil, c.restore("the project file changed before execution")
	}
	return c, nil
}

func (c *projectFileClaim) original() string { return filepath.Join(c.dir, "original") }

func (c *projectFileClaim) kept(reason string) error {
	_ = c.stage.Close()
	return errors.New(reason + "; the original is recoverable in the target directory at " + c.original())
}

func (c *projectFileClaim) closeStage() {
	_ = c.stage.Close()
	_ = c.parent.Remove(c.dir)
}

func (c *projectFileClaim) restore(reason string) error {
	if err := moveProjectNoReplace(c.stage, "original", c.parent, c.base); err != nil {
		return c.kept(reason)
	}
	c.closeStage()
	return errors.New(reason)
}

func (c *projectFileClaim) discard() error {
	if err := c.stage.Remove("original"); err != nil {
		return c.kept("the captured file could not be removed")
	}
	c.closeStage()
	return nil
}

func replaceProjectFile(parent *os.Root, base string, data []byte, prior fileVersion) error {
	tmp, err := writeProjectTemp(parent, data, prior.info.Mode().Perm())
	if err != nil {
		return err
	}
	defer parent.Remove(tmp)
	claim, err := claimProjectFile(parent, base, prior)
	if err != nil {
		return err
	}
	if err := moveProjectNoReplace(parent, tmp, parent, base); err != nil {
		return claim.restore("the edited file could not be published without overwriting another change")
	}
	return claim.discard()
}

func removeProjectFile(parent *os.Root, base string, prior fileVersion) error {
	claim, err := claimProjectFile(parent, base, prior)
	if err != nil {
		return err
	}
	return claim.discard()
}
