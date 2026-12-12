package logx

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// realStderr is the process's stderr as it was at start: serve points
// os.Stderr into the log, which must not write back into itself.
var realStderr = os.Stderr

// Rotating is a log file that rotates by size: when a write would take it
// past MaxBytes, path.(Keep-1) becomes path.Keep (the oldest is dropped),
// …, path becomes path.1, and a new path is started. Safe for concurrent
// writers. Files are 0600, their folder 0700.
type Rotating struct {
	path     string
	maxBytes int64
	keep     int

	mu   sync.Mutex
	f    *os.File
	size int64
}

// OpenRotating opens (appending to) path.
func OpenRotating(path string, maxBytes int64, keep int) (*Rotating, error) {
	if maxBytes <= 0 || keep < 1 {
		return nil, fmt.Errorf("log rotation: max bytes and copies must be positive")
	}
	r := &Rotating{path: path, maxBytes: maxBytes, keep: keep}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if err := r.open(); err != nil {
		return nil, err
	}
	return r, nil
}

// Path is the live file.
func (r *Rotating) Path() string { return r.path }

func (r *Rotating) open() error {
	f, err := os.OpenFile(r.path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	r.f, r.size = f, st.Size()
	return nil
}

// Write writes p whole to the live file, rotating first when p would not
// fit (a single write larger than MaxBytes still goes in whole).
func (r *Rotating) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.f == nil {
		return 0, os.ErrClosed
	}
	if r.size > 0 && r.size+int64(len(p)) > r.maxBytes {
		if err := r.rotate(); err != nil {
			// Keep logging into the old file rather than lose lines.
			fmt.Fprintf(realStderr, "switchboard: rotating %s: %v\n", r.path, err)
		}
		if r.f == nil {
			if err := r.open(); err != nil {
				return 0, err
			}
		}
	}
	n, err := r.f.Write(p)
	r.size += int64(n)
	return n, err
}

func (r *Rotating) rotate() error {
	if err := r.f.Close(); err != nil {
		return err
	}
	r.f = nil
	_ = os.Remove(fmt.Sprintf("%s.%d", r.path, r.keep))
	for i := r.keep - 1; i >= 1; i-- {
		from := fmt.Sprintf("%s.%d", r.path, i)
		if _, err := os.Lstat(from); err == nil {
			if err := os.Rename(from, fmt.Sprintf("%s.%d", r.path, i+1)); err != nil {
				_ = r.open()
				return err
			}
		}
	}
	if err := os.Rename(r.path, r.path+".1"); err != nil {
		_ = r.open()
		return err
	}
	return r.open()
}

// Close closes the live file.
func (r *Rotating) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.f == nil {
		return nil
	}
	err := r.f.Close()
	r.f = nil
	return err
}
