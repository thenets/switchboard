package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/BurntSushi/toml"

	"switchboard/internal/agent"
)

// Add a host CLI here only after TestRestrictedCodexSeatbelt passes with it.
var verifiedChannelCodexVersions = []string{"0.177.4", "0.178.0"}

const channelCodexProfile = "switchboard-channel"

// This is a fresh Codex process with its own home and one ephemeral thread.
// The model's tools run under the named Seatbelt permission profile.
type channelCodex struct {
	version string
	bin     string
	home    string
}

func channelCodexConfig(bin, controlDir string) ([]byte, error) {
	config := map[string]any{
		"approval_policy":            "never",
		"default_permissions":        channelCodexProfile,
		"allow_login_shell":          false,
		"cli_auth_credentials_store": "file",
		"web_search":                 "disabled",
		"mcp_servers":                map[string]any{},
		"agents":                     map[string]bool{"enabled": false},
		// The app server uses its local Code Mode host to run the sandboxed shell.
		"features": map[string]bool{
			"apps": false, "plugins": false, "remote_plugin": false,
			"browser_use": false, "computer_use": false, "hooks": false,
			"multi_agent_v2": false, "goals": false, "shell_snapshot": false,
			"code_mode": false, "shell_tool": true, "skill_mcp_dependency_install": false,
		},
		"shell_environment_policy": map[string]any{
			"inherit": "none",
			"set": map[string]string{
				"PATH": "/usr/bin:/bin:/opt/homebrew/bin:/usr/local/bin",
			},
		},
		"permissions": map[string]any{
			channelCodexProfile: map[string]any{
				"filesystem": map[string]any{
					":root":                               "deny",
					":minimal":                            "read",
					bin:                                   "read", // Codex's own sandboxed filesystem helper.
					controlDir:                            "deny",
					"/opt/homebrew":                       "read",
					"/Library/Developer/CommandLineTools": "read",
					":workspace_roots": map[string]string{
						".": "write", ".git": "read", ".codex": "deny", ".agents": "deny", ".aws": "deny",
						"**/.[gG][iI][tT]":             "deny",
						"**/.[cC][oO][dD][eE][xX]":     "deny",
						"**/.[aA][gG][eE][nN][tT][sS]": "deny",
					},
				},
				"network": map[string]bool{"enabled": false},
			},
		},
	}
	return toml.Marshal(config)
}

func prepareChannelCodex(ctx context.Context, r *relay, bin string) (*channelCodex, error) {
	if runtime.GOOS != "darwin" || !filepath.IsAbs(bin) || r.session != "" {
		return nil, errors.New("restricted channel workers need a fresh local Codex session on macOS")
	}
	project, err := filepath.EvalSymlinks(r.dir)
	if err != nil {
		return nil, fmt.Errorf("resolve restricted workspace: %w", err)
	}
	outbox, err := filepath.EvalSymlinks(r.io)
	if err != nil {
		return nil, fmt.Errorf("resolve restricted outbox: %w", err)
	}
	if rel, err := filepath.Rel(project, outbox); err != nil || rel == "." || filepath.IsLocal(rel) {
		return nil, errors.New("restricted outbox must be outside the workspace")
	}
	if err := verifyChannelCodexWorkspace(project); err != nil {
		return nil, err
	}
	r.dir, r.io = project, outbox
	bin, err = filepath.EvalSymlinks(bin)
	if err != nil {
		return nil, fmt.Errorf("resolve restricted Codex binary: %w", err)
	}
	seatbeltContext, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	probe := exec.CommandContext(seatbeltContext, "/usr/bin/sandbox-exec", "-p", "(version 1) (allow default) (deny network*)", "/usr/bin/true")
	if err := probe.Run(); err != nil {
		return nil, errors.New("macOS Seatbelt is unavailable for restricted channel workers")
	}
	home, err := os.MkdirTemp(filepath.Dir(outbox), "restricted-codex-")
	if err != nil {
		return nil, fmt.Errorf("create private Codex home: %w", err)
	}
	c := &channelCodex{bin: bin, home: home}
	prepared := false
	defer func() {
		if !prepared {
			_ = os.RemoveAll(home)
		}
	}()
	config, err := channelCodexConfig(bin, filepath.Dir(outbox))
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(home, "config.toml"), config, 0600); err != nil {
		return nil, err
	}
	if os.Getenv("OPENAI_API_KEY") == "" {
		source := os.Getenv("CODEX_HOME")
		if source == "" {
			userHome, err := os.UserHomeDir()
			if err != nil {
				return nil, errors.New("restricted Codex needs a local file-based sign-in or OPENAI_API_KEY")
			}
			source = filepath.Join(userHome, ".codex")
		}
		if !filepath.IsAbs(source) || !agent.CodexSignedIn(source) {
			return nil, errors.New("restricted Codex needs a local file-based sign-in or OPENAI_API_KEY")
		}
		auth, err := os.ReadFile(filepath.Join(source, "auth.json"))
		if err != nil {
			return nil, errors.New("could not read the local Codex sign-in")
		}
		if err := os.WriteFile(filepath.Join(home, "auth.json"), auth, 0600); err != nil {
			return nil, errors.New("could not stage the local Codex sign-in")
		}
	}
	versionContext, stopVersion := context.WithTimeout(ctx, 5*time.Second)
	defer stopVersion()
	out, err := c.command(versionContext, home, "--version").Output()
	version, ok := strings.CutPrefix(strings.TrimSpace(string(out)), "codex-cli ")
	if err != nil || !ok || !slices.Contains(verifiedChannelCodexVersions, version) {
		return nil, fmt.Errorf("restricted channel workers require Codex CLI %s", strings.Join(verifiedChannelCodexVersions, " or "))
	}
	c.version = version
	prepared = true
	return c, nil
}

func verifyChannelCodexWorkspace(project string) error {
	if !filepath.IsAbs(project) {
		return errors.New("restricted workspace must be an absolute path")
	}
	// Codex protects the root Git metadata by exact path. Its read-deny
	// globs do not protect existing nested Git repositories from writes.
	return filepath.WalkDir(project, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if strings.EqualFold(entry.Name(), ".git") {
			if filepath.Dir(path) != project {
				return errors.New("restricted workspaces with nested Git repositories are unsupported")
			}
			if entry.Name() != ".git" || !entry.IsDir() {
				return errors.New("restricted workspaces need a standard .git directory")
			}
			return filepath.SkipDir
		}
		if entry.Type().IsRegular() {
			info, err := entry.Info()
			if err != nil {
				return err
			}
			if st, ok := info.Sys().(*syscall.Stat_t); !ok || st.Nlink > 1 {
				return errors.New("restricted workspaces with hard-linked files are unsupported")
			}
		}
		return nil
	})
}

func (c *channelCodex) command(ctx context.Context, dir string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, c.bin, args...)
	cmd.Dir = dir
	cmd.Env = []string{
		"CODEX_HOME=" + c.home, "HOME=" + c.home,
		"PATH=/usr/bin:/bin:/opt/homebrew/bin:/usr/local/bin",
		"SHELL=/bin/sh",
	}
	if key := os.Getenv("OPENAI_API_KEY"); key != "" {
		cmd.Env = append(cmd.Env, "OPENAI_API_KEY="+key)
	}
	return cmd
}

func (c *channelCodex) verifyConfig(result json.RawMessage) bool {
	var read struct {
		Layers []struct {
			Name struct {
				Type string
				File string
			}
			Config map[string]json.RawMessage
		}
	}
	if json.Unmarshal(result, &read) != nil {
		return false
	}
	userLayer := false
	for _, layer := range read.Layers {
		switch {
		case layer.Name.Type == "user" && layer.Name.File == filepath.Join(c.home, "config.toml") && !userLayer:
			userLayer = true
		case layer.Name.Type == "system" && len(layer.Config) == 0:
		default:
			return false
		}
	}
	return userLayer
}

func verifyChannelCodexThread(raw json.RawMessage, project string) bool {
	var result struct {
		ApprovalPolicy          string
		Cwd                     string
		RuntimeWorkspaceRoots   []string
		ActivePermissionProfile struct{ ID string }
		Thread                  struct {
			Ephemeral    bool
			Environments []struct {
				EnvironmentID         string
				Cwd                   string
				RuntimeWorkspaceRoots []string
			}
		}
		Sandbox struct {
			Type                string
			WritableRoots       []string
			NetworkAccess       *bool
			ExcludeTmpdirEnvVar bool
			ExcludeSlashTmp     bool
		}
	}
	if json.Unmarshal(raw, &result) != nil || result.ApprovalPolicy != "never" ||
		result.Cwd != project || len(result.RuntimeWorkspaceRoots) != 1 || result.RuntimeWorkspaceRoots[0] != project ||
		result.ActivePermissionProfile.ID != channelCodexProfile ||
		!result.Thread.Ephemeral || len(result.Thread.Environments) != 1 {
		return false
	}
	env := result.Thread.Environments[0]
	sandbox := result.Sandbox
	return env.EnvironmentID == "local" && env.Cwd == project &&
		len(env.RuntimeWorkspaceRoots) == 1 && env.RuntimeWorkspaceRoots[0] == project &&
		sandbox.Type == "workspaceWrite" && sandbox.WritableRoots != nil && len(sandbox.WritableRoots) == 0 &&
		sandbox.NetworkAccess != nil && !*sandbox.NetworkAccess && sandbox.ExcludeTmpdirEnvVar && sandbox.ExcludeSlashTmp
}

func writeChannelCodexReady(outbox, project string) error {
	f, err := os.OpenFile(filepath.Join(outbox, agent.ChannelCodexReady), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(project)
	return errors.Join(err, f.Close())
}
