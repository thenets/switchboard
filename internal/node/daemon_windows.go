//go:build windows

package node

import (
	"errors"
	"log"
)

// ErrWindows: sessions on Windows (ConPTY, the per-user scheduled task of
// docs/machines.md §9) come in a later phase.
var ErrWindows = errors.New("Windows machines are not supported yet: sb-node sessions on Windows (ConPTY and the scheduled task) come in a later phase")

// Daemon is not available on Windows yet.
type Daemon struct {
	L       Layout
	Version string
	Cap     int64
	Log     *log.Logger
}

// Run fails with ErrWindows.
func (d *Daemon) Run() error { return ErrWindows }
