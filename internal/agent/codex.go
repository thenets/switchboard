package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// CodexDir resolves the server-side container home. Remote machines use
// their own CLI login and never need this path.
func (d *Def) CodexDir(configDir string) string {
	if d == nil || d.Container == nil {
		return ""
	}
	dir := d.Container.CodexHome
	if dir == "" {
		dir = "codex"
	}
	if filepath.IsAbs(dir) {
		return dir
	}
	home, _ := os.UserHomeDir()
	if strings.HasPrefix(dir, "~/") {
		return filepath.Join(home, dir[2:])
	}
	if configDir == "" {
		configDir = filepath.Join(home, ".config", "switchboard")
	}
	return filepath.Join(configDir, dir)
}

// CodexSignedIn checks the directory entry without opening the login.
func CodexSignedIn(dir string) bool {
	info, err := os.Lstat(filepath.Join(dir, "auth.json"))
	return err == nil && info.Mode().IsRegular()
}

// CodexLoginCommand is displayed for manual setup only.
func CodexLoginCommand(dir string) string {
	home, _ := os.UserHomeDir()
	if dir == filepath.Join(home, ".config", "switchboard", "codex") {
		dir = "~/.config/switchboard/codex"
	} else {
		dir = "'" + strings.ReplaceAll(dir, "'", `'\''`) + "'"
	}
	return fmt.Sprintf("mkdir -m 700 -p %[1]s && CODEX_HOME=%[1]s codex login --device-auth", dir)
}
