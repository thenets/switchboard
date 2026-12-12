package server

import (
	"fmt"
	"os"

	"switchboard/internal/fsutil"
)

// Recovered lists the state files (registry.json, auth.json,
// machines.json) this process loaded from their last good copy because the
// main file was missing or corrupt, one line each; empty when none was.
// The health route reports it.
func Recovered() []string {
	var out []string
	for _, r := range fsutil.Recoveries() {
		out = append(out, r.String())
	}
	return out
}

// announceRecoveriesLocked puts every state-file recovery so far in the
// event log, loudly: a file came back from its last good copy, so the
// last change or so to it may be gone.
func (s *Server) announceRecoveriesLocked() {
	for _, r := range fsutil.Recoveries() {
		s.emit(Event{Type: "state.recovered", Text: r.String(),
			Data: map[string]any{"file": r.Path, "from": r.From, "corrupt": r.Corrupt, "reason": r.Reason}})
	}
}

// secureStateDir makes the state directory 0700 when it is looser: it
// holds the pairing secret and every session's log.
func secureStateDir(dir string) {
	changed, err := fsutil.SecureDir(dir)
	switch {
	case err != nil:
		fmt.Fprintf(os.Stderr, "switchboard: tightening %s to 0700: %v\n", dir, err)
	case changed:
		fmt.Fprintf(os.Stderr, "switchboard: %s was readable by others; now 0700\n", dir)
	}
}
