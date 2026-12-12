package fsutil

import (
	"fmt"
	"os"
)

// CappedFile appends to a log file that is rotated by size
// (docs/production.md, step 3): once a write would take it past Max bytes,
// the file becomes <path>.1 (the older .1 becomes .2, and so on, up to
// Keep files; the oldest is dropped) and writing goes on in a new file.
// Max 0 never rotates. A write larger than Max on its own goes into a
// fresh file whole: lines are never split across files.
//
// Not safe for concurrent use; one writer a file.
type CappedFile struct {
	Path string
	Max  int64
	Keep int // rotated files kept (at least 1)
	Mode os.FileMode

	f    *os.File
	size int64
}

// Write appends p, rotating first when it would pass Max.
func (c *CappedFile) Write(p []byte) (int, error) {
	if c.f == nil {
		if err := c.open(); err != nil {
			return 0, err
		}
	}
	if c.Max > 0 && c.size > 0 && c.size+int64(len(p)) > c.Max {
		if err := c.rotate(); err != nil {
			return 0, err
		}
	}
	n, err := c.f.Write(p)
	c.size += int64(n)
	if err != nil {
		// Reopen on the next write: the file may have been removed.
		_ = c.f.Close()
		c.f = nil
	}
	return n, err
}

// Size is the current file's size, as this writer knows it.
func (c *CappedFile) Size() int64 { return c.size }

// Close closes the current file; the next Write opens it again.
func (c *CappedFile) Close() error {
	if c.f == nil {
		return nil
	}
	err := c.f.Close()
	c.f = nil
	return err
}

func (c *CappedFile) open() error {
	mode := c.Mode
	if mode == 0 {
		mode = 0o600
	}
	f, err := os.OpenFile(c.Path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return err
	}
	c.f, c.size = f, st.Size()
	return nil
}

func (c *CappedFile) rotate() error {
	_ = c.f.Close()
	c.f = nil
	if err := Rotate(c.Path, c.Keep); err != nil {
		return err
	}
	return c.open()
}

// Rotate shifts path to path.1, path.1 to path.2, ..., keeping keep
// rotated files (at least 1): path.<keep> is overwritten. path itself is
// gone afterwards; the next writer creates it.
func Rotate(path string, keep int) error {
	if keep < 1 {
		keep = 1
	}
	for i := keep - 1; i >= 1; i-- {
		from := fmt.Sprintf("%s.%d", path, i)
		if _, err := os.Lstat(from); err == nil {
			if err := os.Rename(from, fmt.Sprintf("%s.%d", path, i+1)); err != nil {
				return err
			}
		}
	}
	if err := os.Rename(path, path+".1"); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// RotatedFiles lists path's files that exist, oldest first: path.<keep>,
// ..., path.1, then path. Readers go through them in this order.
func RotatedFiles(path string, keep int) []string {
	var out []string
	for i := keep; i >= 1; i-- {
		p := fmt.Sprintf("%s.%d", path, i)
		if _, err := os.Stat(p); err == nil {
			out = append(out, p)
		}
	}
	if _, err := os.Stat(path); err == nil {
		out = append(out, path)
	}
	return out
}
