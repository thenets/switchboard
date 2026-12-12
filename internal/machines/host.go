package machines

import (
	"errors"
	"time"

	"switchboard/internal/node"
)

// Host drives the sessions of one machine through its sb-node, with the
// same methods as the server's tmux host. A session's name is its
// terminal name on the server. Calls fail while the machine is offline.
type Host struct {
	m    *Manager
	name string
}

// Host returns the host for a machine.
func (m *Manager) Host(name string) Host { return Host{m: m, name: name} }

const reqTimeout = 15 * time.Second

func (h Host) do(session string, msg *node.Msg) (*node.Msg, error) {
	l, err := h.m.link(h.name, session)
	if err != nil {
		return nil, err
	}
	msg.Session = session
	return l.request(msg, reqTimeout)
}

// Start starts a session; logPath is unused: output comes back through
// the journal.
func (h Host) Start(name, dir string, env map[string]string, argv []string, logPath string) error {
	_, err := h.do(name, &node.Msg{Op: "start", Start: &node.StartSpec{Argv: argv, Dir: dir, Env: env,
		Roots: h.m.Roots(h.name), Cols: node.DefaultCols, Rows: node.DefaultRows}})
	return err
}

// Status: a session on an unreachable machine still exists (it's stale).
func (h Host) Status(name string) (exists, exited bool, code string) {
	r, err := h.do(name, &node.Msg{Op: "status"})
	if err != nil {
		return true, false, ""
	}
	return r.Exists, r.Exited, r.Code
}

func (h Host) Capture(name string) (string, error) {
	r, err := h.do(name, &node.Msg{Op: "capture"})
	if err != nil {
		return "", err
	}
	return r.Screen, nil
}

func (h Host) CaptureAll(name string, history int) (string, string, bool, error) {
	r, err := h.do(name, &node.Msg{Op: "capture_all", History: history})
	if err != nil {
		return "", "", false, err
	}
	return r.Above, r.Screen, r.Alt, nil
}

func (h Host) Paste(name, text string) error {
	_, err := h.do(name, &node.Msg{Op: "paste", Text: text})
	return err
}

// PasteOnce pastes text unless a paste with the same key already reached
// the session: a retry after a lost answer types nothing twice.
func (h Host) PasteOnce(name, key, text string) error {
	_, err := h.do(name, &node.Msg{Op: "paste", Text: text, Once: key})
	return err
}

func (h Host) Type(name, text string) error {
	_, err := h.do(name, &node.Msg{Op: "type", Text: text})
	return err
}

func (h Host) Keys(name string, keys ...string) error {
	if len(keys) == 0 {
		return nil
	}
	_, err := h.do(name, &node.Msg{Op: "keys", Keys: keys})
	return err
}

// Kill asks sb-node to stop the session and doesn't wait: the server may
// call it holding its lock, and the exit comes back as a journal record.
func (h Host) Kill(name string) error {
	l, err := h.m.link(h.name, name)
	if err != nil {
		return err
	}
	go func() { _, _ = l.request(&node.Msg{Op: "kill", Session: name}, 30*time.Second) }()
	return nil
}

func (h Host) Resize(name string, cols, rows int) error {
	_, err := h.do(name, &node.Msg{Op: "resize", Cols: cols, Rows: rows})
	return err
}

func (h Host) Restore(name string) error {
	_, err := h.do(name, &node.Msg{Op: "restore"})
	return err
}

func (h Host) Scroll(name string, lines int) error {
	_, err := h.do(name, &node.Msg{Op: "scroll", Lines: lines})
	return err
}

// AttachCommand: taking over a machine's terminal isn't built yet.
func (h Host) AttachCommand(name string) []string { return nil }

// ErrNoAttach explains why.
var ErrNoAttach = errors.New("taking over a terminal on a remote machine isn't available yet: use the screen and input instead")
