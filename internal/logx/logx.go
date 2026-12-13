// Package logx is the server's own log (docs/production.md, step 2): where
// it lives, a size-rotated file, a log/slog text handler over it, and
// tailing it for `switchboard logs`.
//
// The log is kept outside the state directory: on macOS in
// ~/Library/Logs/Switchboard (Console.app shows it there), elsewhere in
// $XDG_STATE_HOME/switchboard/log.
package logx

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"switchboard/internal/redact"
)

// Rotation defaults: server.log plus server.log.1 … server.log.5, 10 MiB each.
const (
	DefaultMaxBytes = 10 << 20
	DefaultKeep     = 5
)

// Dir is the folder for the server log and the crash log, for this OS.
func Dir() string { return dirFor(runtime.GOOS, os.Getenv("HOME"), os.Getenv("XDG_STATE_HOME")) }

func dirFor(goos, home, xdgState string) string {
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	if goos == "darwin" {
		return filepath.Join(home, "Library", "Logs", "Switchboard")
	}
	if xdgState == "" {
		xdgState = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(xdgState, "switchboard", "log")
}

// DefaultPath is serve's log file when --log is not given.
func DefaultPath() string { return filepath.Join(Dir(), "server.log") }

// CrashPath is where a service manager sends serve's stdout and stderr:
// only what bypasses the logger (a Go panic, a fatal runtime error).
func CrashPath() string { return filepath.Join(Dir(), "crash.log") }

// Open returns the writer for path: "-" is stderr, anything else a
// rotating file (DefaultMaxBytes × DefaultKeep).
func Open(path string) (io.WriteCloser, error) {
	if path == "-" || path == "" {
		return nopCloser{os.Stderr}, nil
	}
	return OpenRotating(path, DefaultMaxBytes, DefaultKeep)
}

type nopCloser struct{ io.Writer }

func (nopCloser) Close() error { return nil }

// New returns a slog logger writing readable text lines to w:
//
//	time=2026-12-12T10:00:00.000+01:00 level=INFO msg="listening" addr=https://127.0.0.1:7317
//
// A leading "switchboard: " is dropped from messages (the older log lines
// all start with it; the file says whose log it is).
func New(w io.Writer) *slog.Logger {
	return slog.New(Handler(w))
}

// Handler is New's handler, for wrapping (slog.NewLogLogger and friends).
func Handler(w io.Writer) slog.Handler {
	return trimHandler{slog.NewTextHandler(w, &slog.HandlerOptions{
		Level: slog.LevelDebug - 4, // everything that is logged is written
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			if a.Key == slog.TimeKey && len(groups) == 0 {
				if t, ok := a.Value.Any().(time.Time); ok {
					return slog.String(slog.TimeKey, t.Format("2006-01-02T15:04:05.000Z07:00"))
				}
			}
			return redactAttr(a)
		},
	})}
}

// redactAttr keeps secrets out of the log (TN-494): an attribute named
// like one is replaced whole; any other text has its tokens, keys and
// pairing links replaced (the message too: slog hands it here as "msg").
func redactAttr(a slog.Attr) slog.Attr {
	if a.Key != slog.MessageKey && redact.Key(a.Key) {
		return slog.String(redact.String(a.Key), redact.Mark)
	}
	a.Key = redact.String(a.Key)
	switch a.Value.Kind() {
	case slog.KindString:
		if s := a.Value.String(); redact.String(s) != s {
			return slog.String(a.Key, redact.String(s))
		}
	case slog.KindAny:
		var s string
		switch v := a.Value.Any().(type) {
		case error:
			s = v.Error()
		case fmt.Stringer:
			s = v.String()
		default:
			s = fmt.Sprint(redact.Value(v))
			return slog.String(a.Key, redact.String(s))
		}
		if r := redact.String(s); r != s {
			return slog.String(a.Key, r)
		}
	}
	return a
}

// trimHandler drops the "switchboard: " prefix from a record's message.
type trimHandler struct{ slog.Handler }

func (h trimHandler) Handle(ctx context.Context, r slog.Record) error {
	if m := strings.TrimPrefix(r.Message, "switchboard: "); m != r.Message {
		r2 := slog.NewRecord(r.Time, r.Level, m, r.PC)
		r.Attrs(func(a slog.Attr) bool { r2.AddAttrs(a); return true })
		r = r2
	}
	return h.Handler.Handle(ctx, r)
}

func (h trimHandler) WithAttrs(as []slog.Attr) slog.Handler {
	return trimHandler{h.Handler.WithAttrs(as)}
}

func (h trimHandler) WithGroup(name string) slog.Handler {
	return trimHandler{h.Handler.WithGroup(name)}
}

// LineWriter turns whatever is written to it into log records, one per
// line, at level. Serve points os.Stderr at one (through a pipe), so the
// older fmt.Fprintln(os.Stderr, …) lines land in the log too.
type LineWriter struct {
	Log    *slog.Logger
	Level  slog.Level
	buf    []byte
	filter redact.Stream
}

func (w *LineWriter) Write(p []byte) (int, error) {
	w.buf = append(w.buf, p...)
	for {
		i := strings.IndexByte(string(w.buf), '\n')
		if i < 0 {
			break
		}
		w.emit(string(w.buf[:i]))
		w.buf = w.buf[i+1:]
	}
	return len(p), nil
}

// Flush logs a last line that had no newline.
func (w *LineWriter) Flush() {
	if len(w.buf) > 0 {
		w.emit(string(w.buf))
		w.buf = nil
	}
}

func (w *LineWriter) emit(line string) {
	line = strings.TrimRight(w.filter.Filter(line+"\n"), "\r\n")
	if strings.TrimSpace(line) == "" {
		return
	}
	level := w.Level
	low := strings.ToLower(line)
	if strings.Contains(low, "warning") || strings.Contains(low, "recovered") {
		level = max(level, slog.LevelWarn)
	}
	w.Log.Log(context.Background(), level, line)
}
