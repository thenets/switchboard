// Package node is sb-node, Switchboard's thin layer on a remote machine
// (docs/machines.md §5), and the framed protocol the server speaks to it.
//
// The server never opens a port on a machine. It runs `sb-node attach`
// over SSH, which relays frames between SSH's stdin/stdout and the daemon's
// local unix socket (0600, only the SSH user can open it).
package node

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"time"

	"switchboard/internal/version"
)

// Version is the build version: internal/version's, which `make` stamps
// into the server and sb-node alike, so a server always pairs with the
// sb-node it carries. Stamping node.Version itself (-ldflags "-X
// switchboard/internal/node.Version=...", as test/machines does) still
// wins.
var Version = "dev"

func init() {
	if Version == "dev" {
		Version = version.Version
	}
}

// Proto is the protocol version. The server accepts Proto and Proto-1; an
// older daemon is attached read-only (resync and stop) so its sessions can
// finish (§5.3).
const Proto = version.NodeProto

// MinProto is the oldest protocol the server still drives fully.
const MinProto = version.MinNodeProto

var versionRe = regexp.MustCompile(`^[A-Za-z0-9._+-]{1,64}$`)

// SafeVersion says whether v can name a folder (bin/<version>/).
func SafeVersion(v string) bool { return versionRe.MatchString(v) && v != "." && v != ".." }

// Frame types.
const (
	THello   = "hello"   // server → daemon: open an attach, with the last seq stored per session
	TWelcome = "welcome" // daemon → server: who it is and the sessions it serves
	TRec     = "rec"     // daemon → server: one journal record
	TReq     = "req"     // a request with an id
	TResp    = "resp"    // its answer
	TAck     = "ack"     // server → daemon: records up to Seq are stored
)

// Record kinds.
const (
	KindOut   = "out"   // terminal output
	KindSpeak = "speak" // a `sb-node speak` reply
	KindExit  = "exit"  // the session's program ended (Code, Reason)
	KindLost  = "lost"  // terminal output was dropped under the journal cap (Bytes)
	KindEvent = "event" // a native-session event (reserved, docs/native-sessions.md)
)

// Exit reasons sb-node gives.
const (
	ReasonExited    = ""          // the program ended by itself
	ReasonStopped   = "stopped"   // Stop / Kill
	ReasonRestarted = "restarted" // the machine rebooted: the daemon and its sessions are gone
	ReasonDaemon    = "daemon"    // the daemon that owned it stopped without ending it
)

// Record is one journal entry.
type Record struct {
	Seq    uint64    `json:"seq"`
	Kind   string    `json:"k"`
	Data   []byte    `json:"d,omitempty"`
	Text   string    `json:"x,omitempty"`
	Code   string    `json:"c,omitempty"`
	Reason string    `json:"r,omitempty"`
	Bytes  int64     `json:"b,omitempty"`
	Time   time.Time `json:"t"`
}

// SessionInfo is a session as a daemon reports it.
type SessionInfo struct {
	ID      string `json:"id"`
	Live    bool   `json:"live"`
	Code    string `json:"code,omitempty"`
	Reason  string `json:"reason,omitempty"`
	LastSeq uint64 `json:"last_seq"`
}

// StartSpec starts a session.
type StartSpec struct {
	Argv  []string          `json:"argv"`
	Dir   string            `json:"dir"`
	Env   map[string]string `json:"env,omitempty"`
	Roots []string          `json:"roots"`
	Cols  int               `json:"cols,omitempty"`
	Rows  int               `json:"rows,omitempty"`
}

// Msg is one frame. Only the fields its type needs are set.
type Msg struct {
	T       string `json:"t"`
	ID      int64  `json:"id,omitempty"`
	Op      string `json:"op,omitempty"`
	Session string `json:"s,omitempty"`

	Proto    int               `json:"proto,omitempty"`
	Version  string            `json:"v,omitempty"`
	Instance string            `json:"inst,omitempty"`
	Seqs     map[string]uint64 `json:"seqs,omitempty"`
	Sessions []SessionInfo     `json:"sessions,omitempty"`
	Retired  bool              `json:"retired,omitempty"`

	Rec   *Record    `json:"rec,omitempty"`
	Seq   uint64     `json:"seq,omitempty"`
	Start *StartSpec `json:"start,omitempty"`

	Text    string   `json:"text,omitempty"`
	Keys    []string `json:"keys,omitempty"`
	Cols    int      `json:"cols,omitempty"`
	Rows    int      `json:"rows,omitempty"`
	Lines   int      `json:"lines,omitempty"`
	History int      `json:"history,omitempty"`
	Roots   []string `json:"roots,omitempty"`
	Dir     string   `json:"dir,omitempty"`
	// Once makes a paste happen at most once: a repeat with the same key
	// (the server retrying after a lost answer) is acknowledged and not
	// typed again. Daemons that predate it ignore it.
	Once string `json:"once,omitempty"`

	OK     bool   `json:"ok,omitempty"`
	Error  string `json:"err,omitempty"`
	Screen string `json:"screen,omitempty"`
	Above  string `json:"above,omitempty"`
	Alt    bool   `json:"alt,omitempty"`
	Exists bool   `json:"exists,omitempty"`
	Exited bool   `json:"exited,omitempty"`
	Code   string `json:"code,omitempty"`

	// Optional launch preflight. Old daemons only check the directory.
	Harness *Harness `json:"harness,omitempty"`
	Folders []Folder `json:"folders,omitempty"`
}

// MaxFrame bounds one frame, so a broken peer can't make us allocate
// without limit.
const MaxFrame = 8 << 20

// WriteMsg writes one frame: a 4-byte big-endian length, then JSON.
func WriteMsg(w io.Writer, m *Msg) error {
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if len(data) > MaxFrame {
		return fmt.Errorf("frame too large (%d bytes)", len(data))
	}
	buf := make([]byte, 4+len(data))
	binary.BigEndian.PutUint32(buf, uint32(len(data)))
	copy(buf[4:], data)
	_, err = w.Write(buf)
	return err
}

// ReadMsg reads one frame.
func ReadMsg(r io.Reader) (*Msg, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(hdr[:])
	if n > MaxFrame {
		return nil, errors.New("frame too large")
	}
	data := make([]byte, n)
	if _, err := io.ReadFull(r, data); err != nil {
		return nil, err
	}
	var m Msg
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("bad frame: %w", err)
	}
	return &m, nil
}
