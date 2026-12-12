package node

import (
	"os"
	"path/filepath"
	"runtime"
)

// BaseDir is everything Switchboard writes on a machine (§5.4):
// ~/.switchboard on Linux and macOS, %LOCALAPPDATA%\Switchboard on Windows.
// SB_NODE_HOME overrides it (tests).
func BaseDir() string {
	if d := os.Getenv("SB_NODE_HOME"); d != "" {
		return d
	}
	if runtime.GOOS == "windows" {
		if d := os.Getenv("LOCALAPPDATA"); d != "" {
			return filepath.Join(d, "Switchboard")
		}
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".switchboard")
}

// Layout names the files under a base dir.
type Layout struct{ Base string }

func (l Layout) BinDir() string              { return filepath.Join(l.Base, "bin") }
func (l Layout) Bin(version string) string   { return filepath.Join(l.Base, "bin", version, exeName()) }
func (l Layout) RunDir() string              { return filepath.Join(l.Base, "run") }
func (l Layout) SessionsDir() string         { return filepath.Join(l.Base, "sessions") }
func (l Layout) SessionDir(id string) string { return filepath.Join(l.Base, "sessions", id) }
func (l Layout) LogDir() string              { return filepath.Join(l.Base, "log") }
func (l Layout) Socket(version string) string {
	return filepath.Join(l.Base, "run", "sb-node-"+version+".sock")
}

func exeName() string {
	if runtime.GOOS == "windows" {
		return "sb-node.exe"
	}
	return "sb-node"
}
