package node

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

// The terminal size a session starts at and goes back to (as on the server).
const (
	DefaultCols = 200
	DefaultRows = 50
)

// DefaultCap is the journal cap per machine (§5.2).
const DefaultCap = 500 << 20

// Meta is a session's meta.json: agent, folder, start time, and which
// daemon owns it.
type Meta struct {
	ID       string    `json:"id"`
	Argv     []string  `json:"argv"`
	Dir      string    `json:"dir"`
	Started  time.Time `json:"started"`
	Version  string    `json:"version"`
	Instance string    `json:"instance"`
	Boot     string    `json:"boot"`
	PID      int       `json:"pid,omitempty"`
	Ended    bool      `json:"ended,omitempty"`
	Code     string    `json:"code,omitempty"`
	Reason   string    `json:"reason,omitempty"`
}

var sessionIDRe = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)

func readMeta(path string) (Meta, error) {
	var m Meta
	b, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(b, &m)
	}
	return m, err
}

func writeMeta(dir string, m Meta) error {
	b, _ := json.MarshalIndent(m, "", "  ")
	tmp := filepath.Join(dir, "meta.json.tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, "meta.json"))
}

func newInstance() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Request sends one request to the daemon at socket and returns its answer.
func Request(socket string, m *Msg, timeout time.Duration) (*Msg, error) {
	c, err := net.DialTimeout("unix", socket, timeout)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(timeout))
	m.T = TReq
	if err := WriteMsg(c, m); err != nil {
		return nil, err
	}
	return ReadMsg(c)
}

// DaemonInfo is one running daemon (sb-node daemons).
type DaemonInfo struct {
	Version  string `json:"version"`
	Proto    int    `json:"proto"`
	Instance string `json:"instance"`
	Retired  bool   `json:"retired"`
	Live     int    `json:"live"`
}

// Daemons lists the daemons answering under l.
func Daemons(l Layout) []DaemonInfo {
	var out []DaemonInfo
	paths, _ := filepath.Glob(filepath.Join(l.RunDir(), "sb-node-*.sock"))
	for _, p := range paths {
		r, err := Request(p, &Msg{Op: "ping"}, 2*time.Second)
		if err != nil || !r.OK {
			continue
		}
		out = append(out, DaemonInfo{Version: r.Version, Proto: r.Proto, Instance: r.Instance, Retired: r.Retired, Live: r.Lines})
	}
	return out
}
