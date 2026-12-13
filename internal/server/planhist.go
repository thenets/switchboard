package server

// A plan's history beyond what the registry keeps (TN-502 decision 3:
// kept forever). Runs past the last runsKept and log lines past logKept
// are appended to plan-history.jsonl in the state folder, one JSON object
// per line: {"plan", "kind": "run"|"log", "time", "data"}. Revisions are
// never moved out: they stay in the registry.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// logKept is how many log lines a plan keeps in the registry.
const logKept = 50

type planHistLine struct {
	Plan string          `json:"plan"`
	Kind string          `json:"kind"`
	Time time.Time       `json:"time"`
	Data json.RawMessage `json:"data"`
}

func (s *Server) planHistPath() string { return filepath.Join(s.cfg.StateDir, "plan-history.jsonl") }

// archivePlanLocked appends one run or log line of a plan to the history
// file. A failure is reported and the item dropped from the registry all
// the same: the registry must not grow without bound.
func (s *Server) archivePlanLocked(p *Plan, kind string, v any) {
	data, err := json.Marshal(v)
	if err == nil {
		var line []byte
		line, err = json.Marshal(planHistLine{Plan: p.ID, Kind: kind, Time: time.Now(), Data: data})
		if err == nil {
			var f *os.File
			f, err = os.OpenFile(s.planHistPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
			if err == nil {
				_, err = f.Write(append(line, '\n'))
				if cerr := f.Close(); err == nil {
					err = cerr
				}
			}
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "switchboard: plan history:", err)
	}
}
