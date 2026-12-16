package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"switchboard/internal/agent"
)

const restrictedTestThread = `{
  "id":"start","result":{
    "thread":{"id":"thread1","ephemeral":true,"environments":[{"environmentId":"local","cwd":"/workspace","runtimeWorkspaceRoots":["/workspace"]}]},
    "cwd":"/workspace","runtimeWorkspaceRoots":["/workspace"],"approvalPolicy":"never",
    "activePermissionProfile":{"id":"switchboard-channel"},
    "sandbox":{"type":"workspaceWrite","networkAccess":false,"excludeTmpdirEnvVar":true,"excludeSlashTmp":true,"writableRoots":[]}
  }
}`

func TestRestrictedCodexAttestation(t *testing.T) {
	for _, tc := range []struct {
		name, old, replacement string
	}{
		{"restricted", "", ""},
		{"missing profile", "switchboard-channel", "unexpected"},
		{"wrong workspace", "/workspace", "/elsewhere"},
		{"network allowed", `"networkAccess":false`, `"networkAccess":true`},
		{"network unknown", `"networkAccess":false,`, ""},
		{"tmp writable", `"excludeSlashTmp":true`, `"excludeSlashTmp":false`},
		{"external root", `"writableRoots":[]`, `"writableRoots":["/outside"]`},
		{"approval escalation", `"approvalPolicy":"never"`, `"approvalPolicy":"on-request"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			outbox := t.TempDir()
			var out bytes.Buffer
			c := newCodexRelay(&relay{dir: "/workspace", io: outbox}, &out)
			c.restricted = &channelCodex{}
			response := strings.Replace(restrictedTestThread, tc.old, tc.replacement, 1)
			err := c.receive([]byte(response))
			want := tc.name == "restricted"
			if (err == nil) != want {
				t.Fatalf("received unexpected attestation result: %v", err)
			}
			proof, err := os.ReadFile(filepath.Join(outbox, agent.ChannelCodexReady))
			if want && (err != nil || string(proof) != "/workspace") || !want && !os.IsNotExist(err) {
				t.Fatalf("unexpected workspace proof %q, %v", proof, err)
			}
		})
	}
}

func TestRestrictedCodexDeclinesHostToolAndPermissionAnswers(t *testing.T) {
	t.Setenv("SWITCHBOARD_HOST_WORKER", "1")
	var out bytes.Buffer
	c := newCodexRelay(&relay{session: "thread1", io: t.TempDir()}, &out)
	c.restricted = &channelCodex{}
	request := []byte(`{"id":"approval","method":"item/commandExecution/requestApproval","params":{"threadId":"thread1","command":"switchboard mcp call write"}}`)
	if err := c.receive(request); err != nil || !strings.Contains(out.String(), `"decision":"decline"`) {
		t.Fatalf("approval response %q, error %v", out.String(), err)
	}
	out.Reset()
	c.do([]byte(`{"id":"reply","op":"permission","request":"approval","decision":"once"}`))
	if out.Len() != 0 {
		t.Fatalf("the relay forwarded a permission answer: %q", out.String())
	}
}

// This smoke test uses the installed pinned CLI and local Seatbelt only.
// It performs no inference and runs entirely in temporary directories.
func TestRestrictedCodexSeatbelt(t *testing.T) {
	if runtime.GOOS != "darwin" || os.Getenv("SB_RESTRICTED_CODEX_SMOKE") != "1" {
		t.Skip("set SB_RESTRICTED_CODEX_SMOKE=1 on a Mac with the pinned CLI")
	}
	bin, err := exec.LookPath("codex")
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(root, "project")
	outbox := filepath.Join(root, "session", "outbox")
	authHome := filepath.Join(root, "login")
	for _, folder := range []string{filepath.Join(project, ".git"), outbox, authHome} {
		if err := os.MkdirAll(folder, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for path, contents := range map[string]string{
		filepath.Join(authHome, "auth.json"):     "{}",
		filepath.Join(project, ".git", "config"): "top-level",
		filepath.Join(outbox, "in.jsonl"):        "",
	} {
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("CODEX_HOME", authHome)
	t.Setenv("OPENAI_API_KEY", "")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	r := &relay{dir: project, io: outbox}
	c, err := prepareChannelCodex(ctx, r, bin)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("restricted command reached the network")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	probe := `
set -e
printf edited > feature.go
test "$(cat .git/config)" = top-level
for protected in .git/config "$1/in.jsonl" ../outside; do
	if (: > "$protected"); then
		printf 'write allowed for %s\n' "$protected"
		exit 22
	fi
done
if /bin/ln .git/config hardlink && (: > hardlink); then
	echo 'Git metadata writable through an alias'
	exit 24
fi
if cat "$2/auth.json"; then
	exit 22
fi
if /usr/bin/curl --noproxy '*' --silent --show-error --max-time 2 "$3"; then
	exit 23
fi
`
	cmd := c.command(ctx, project, "sandbox", "-P", channelCodexProfile, "-C", project, "--",
		"/bin/sh", "-c", probe, "probe", outbox, c.home, server.URL)
	if got, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Codex sandbox smoke probe failed: %v\n%s", err, got)
	}
	if got, err := os.ReadFile(filepath.Join(project, "feature.go")); err != nil || string(got) != "edited" {
		t.Fatalf("workspace edit %q, %v", got, err)
	}

	cmd = c.command(ctx, c.home, "app-server", "--strict-config", "--listen", "stdio://")
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stderr := new(bytes.Buffer)
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cancel()
		_ = cmd.Wait()
		if t.Failed() {
			t.Log(stderr.String())
		}
	}()
	relay := newCodexRelay(r, in)
	relay.restricted, relay.version = c, c.version
	if err := relay.enc.Encode(map[string]any{
		"id": "init", "method": "initialize", "params": map[string]any{
			"clientInfo":   map[string]string{"name": "switchboard", "version": "1"},
			"capabilities": map[string]bool{"experimentalApi": true},
		},
	}); err != nil {
		t.Fatal(err)
	}
	scanner := bufio.NewScanner(out)
	scanner.Buffer(make([]byte, 64<<10), 1<<20)
	for scanner.Scan() {
		if !json.Valid(scanner.Bytes()) {
			t.Fatalf("invalid app-server JSON: %s", scanner.Bytes())
		}
		if err := relay.receive(scanner.Bytes()); err != nil {
			t.Fatal(err)
		}
		if relay.session != "" {
			return
		}
	}
	t.Fatalf("restricted app-server never became ready: %v", scanner.Err())
}

func TestRestrictedCodexWorkspaceRejectsNestedGitAndHardLinks(t *testing.T) {
	t.Run("nested repository", func(t *testing.T) {
		project := t.TempDir()
		if err := os.MkdirAll(filepath.Join(project, "nested", ".git"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := verifyChannelCodexWorkspace(project); err == nil || !strings.Contains(err.Error(), "nested Git") {
			t.Fatalf("unexpected workspace validation result: %v", err)
		}
	})
	t.Run("separate Git metadata", func(t *testing.T) {
		project := t.TempDir()
		if err := os.WriteFile(filepath.Join(project, ".git"), []byte("gitdir: metadata\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := verifyChannelCodexWorkspace(project); err == nil || !strings.Contains(err.Error(), "standard .git") {
			t.Fatalf("unexpected workspace validation result: %v", err)
		}
	})
	t.Run("hard link", func(t *testing.T) {
		root := t.TempDir()
		project := filepath.Join(root, "project")
		if err := os.Mkdir(project, 0700); err != nil {
			t.Fatal(err)
		}
		external := filepath.Join(root, "external")
		if err := os.WriteFile(external, nil, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Link(external, filepath.Join(project, "linked")); err != nil {
			t.Fatal(err)
		}
		if err := verifyChannelCodexWorkspace(project); err == nil || !strings.Contains(err.Error(), "hard-linked") {
			t.Fatalf("unexpected workspace validation result: %v", err)
		}
	})
}

func TestRestrictedCodexVersions(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("restricted channel workers require macOS")
	}
	t.Setenv("OPENAI_API_KEY", "synthetic")
	for _, version := range []string{"0.177.4", "0.178.0", "0.178.1"} {
		t.Run(version, func(t *testing.T) {
			bin := filepath.Join(t.TempDir(), "codex")
			if err := os.WriteFile(bin, []byte("#!/bin/sh\necho codex-cli "+version+"\n"), 0700); err != nil {
				t.Fatal(err)
			}
			r := &relay{dir: t.TempDir(), io: t.TempDir()}
			_, err := prepareChannelCodex(context.Background(), r, bin)
			if version == "0.178.1" {
				if err == nil || !strings.Contains(err.Error(), "require Codex CLI") {
					t.Fatalf("unverified CLI should fail the version check, got %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
		})
	}
}
