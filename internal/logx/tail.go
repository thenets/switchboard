package logx

import (
	"bytes"
	"context"
	"io"
	"os"
	"time"
)

// Tail returns the last n lines of the file at path (fewer if it has
// fewer), reading backwards in blocks so a large log costs little.
func Tail(path string, n int) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if n <= 0 {
		return nil, nil
	}
	const block = 64 << 10
	end := st.Size()
	var buf []byte
	for pos := end; pos > 0; {
		step := int64(block)
		if pos < step {
			step = pos
		}
		pos -= step
		chunk := make([]byte, step)
		if _, err := f.ReadAt(chunk, pos); err != nil && err != io.EOF {
			return nil, err
		}
		buf = append(chunk, buf...)
		// n lines need n newlines before the last line's start (the
		// file's final newline does not count).
		if bytes.Count(bytes.TrimSuffix(buf, []byte("\n")), []byte("\n")) >= n {
			break
		}
	}
	if len(buf) == 0 {
		return nil, nil
	}
	lines := bytes.Split(bytes.TrimSuffix(buf, []byte("\n")), []byte("\n"))
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = string(l)
	}
	return out, nil
}

// Follow copies what is appended to path to w from offset from, until ctx
// ends. When the file is rotated (a new file at path) or truncated, it
// finishes the old one and carries on at the start of the new one. A
// missing file is waited for.
func Follow(ctx context.Context, path string, from int64, w io.Writer, poll time.Duration) error {
	var f *os.File
	defer func() {
		if f != nil {
			f.Close()
		}
	}()
	off := from
	buf := make([]byte, 32<<10)
	for {
		if f == nil {
			if nf, err := os.Open(path); err == nil {
				f = nf
				if st, err := f.Stat(); err == nil && st.Size() < off {
					off = 0
				}
			}
		}
		drain := func() error {
			for {
				n, err := f.ReadAt(buf, off)
				if n > 0 {
					if _, werr := w.Write(buf[:n]); werr != nil {
						return werr
					}
					off += int64(n)
				}
				if err != nil || n == 0 {
					return nil
				}
			}
		}
		if f != nil {
			if err := drain(); err != nil {
				return err
			}
			// Rotated or truncated? Then the next pass opens path afresh.
			cur, err1 := f.Stat()
			now, err2 := os.Stat(path)
			switch {
			case err2 != nil: // between rename and create: wait
			case err1 != nil || !os.SameFile(cur, now):
				if err := drain(); err != nil { // the old file's last lines
					return err
				}
				f.Close()
				f, off = nil, 0
				continue
			case now.Size() < off:
				off = 0
				continue
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(poll):
		}
	}
}
