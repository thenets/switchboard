//go:build windows

package main

import "switchboard/internal/node"

// spawnDetached: on Windows the daemon is meant to start through a per-user
// scheduled task (docs/machines.md §9). Not built yet.
func spawnDetached(exe string, args []string, logPath string) error { return node.ErrWindows }

// removeTask would delete the "Switchboard sb-node" scheduled task.
func removeTask() {}
