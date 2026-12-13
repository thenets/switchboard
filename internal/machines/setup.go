package machines

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Run as the target account. Keep the connection for rollback, but release
// the edit lock during verification. Never restore a stale snapshot over
// someone else's edits. EOF is ambiguous (the server may have committed).
const trustScript = `
set -eu
umask 077
export LC_ALL=C
rule=$1
line="$1 $2"
if [ "${3:-}" = stage ]; then
 echo ready
 IFS= read -r go
 [ "$go" = apply ]
fi
uid=$(id -u)
owned() {
 [ ! -L "$1" ] && [ "$(stat -c %u "$1" 2>/dev/null || stat -f %u "$1")" = "$uid" ]
}
cd "$HOME"
[ -d .ssh ] || mkdir -m 700 .ssh
owned .ssh
cd .ssh
file=authorized_keys
lock=.switchboard-edit
unlock() {
 rm -f "$lock/base" "$lock/next"
 rmdir "$lock"
 trap - EXIT
}
snapshot() {
 mkdir "$lock"
 trap unlock EXIT
 [ ! -L "$file" ]
 if [ ! -e "$file" ]; then
   (set -C; : > "$file")
 fi
 [ -f "$file" ] && owned "$file" || exit 1
 cp -p "$file" "$lock/base"
 cp -p "$lock/base" "$lock/next"
}
publish() {
 owned "$file"
 cmp -s "$file" "$lock/base"
 mv -f "$lock/next" "$file"
}
remove_rule() {
 snapshot
 awk -v line="$line" '$0==line && !removed {removed=1;next} {print} END{exit !removed}' "$lock/base" > "$lock/next"
 publish
 unlock
}
if [ "${3:-}" = remove ]; then
 [ -f "$file" ]
 remove_rule
 exit 0
fi
snapshot
if awk -v r="$rule" '$0==r || index($0,r" ")==1 {seen=1} END{exit !seen}' "$lock/base"; then
 unlock
 echo reused
 exit 0
fi
if [ -s "$file" ] && [ -n "$(tail -c 1 "$file")" ]; then printf '\n' >> "$lock/next"; fi
printf '%s\n' "$line" >> "$lock/next"
publish
unlock
echo added
IFS= read -r decision
case "$decision" in
 commit) exit 0 ;;
 rollback) remove_rule ;;
 *) exit 1 ;;
esac
`

// Setup options are deliberately separate from the certificate-only transport.
// The password prompt belongs to ssh on its controlling terminal.
func (e Enrollment) setupArgs(key, pin string) []string {
	a := []string{"-F", "/dev/null", "-T"}
	for _, opt := range []string{
		"IdentityAgent=none", "IdentitiesOnly=yes", "ControlMaster=no", "ControlPath=none",
		"ForwardAgent=no", "ForwardX11=no", "ClearAllForwardings=yes", "PermitLocalCommand=no", "ProxyCommand=none",
		"StrictHostKeyChecking=yes", "UpdateHostKeys=no", "GlobalKnownHostsFile=/dev/null",
		"UserKnownHostsFile=" + pin, "HostKeyAlias=" + Alias(e.Name),
		"ConnectTimeout=10", "ServerAliveInterval=5", "ServerAliveCountMax=3",
	} {
		a = append(a, "-o", opt)
	}
	a = append(a, "-p", fmt.Sprint(e.Port), "-l", e.User)
	if key == "" {
		a = append(a, "-o", "PubkeyAuthentication=no", "-o", "PreferredAuthentications=password", "-o", "IdentityFile=none")
	} else {
		a = append(a, "-o", "BatchMode=yes", "-o", "PreferredAuthentications=publickey", "-i", key, "-o", "IdentityFile=none")
	}
	return append(a, "--", e.Address, ShellJoin([]string{"sh", "-c", trustScript, "setup", e.Rule, "switchboard-" + e.ID, "stage"}))
}

func (e Enrollment) pin() (string, func(), error) {
	dir, err := os.MkdirTemp("", "sb-enroll-")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	pin := filepath.Join(dir, "known_hosts")
	if err = os.WriteFile(pin, []byte(Alias(e.Name)+" "+e.HostKey+"\n"), 0600); err != nil {
		cleanup()
		return "", nil, err
	}
	return pin, cleanup, nil
}

var ErrTrustUncertain = errors.New("SSH trust may remain")

func (e Enrollment) recoveryError() error {
	return fmt.Errorf("%w on %s@%s:%d. Check authorized_keys using independent access and remove only the entry marked switchboard-%s.", ErrTrustUncertain, e.User, e.Host, e.Port, e.ID)
}
func (e Enrollment) Warning() string {
	return e.recoveryError().Error()
}

var ErrUnknownCommit = errors.New("enrollment receipt unavailable")

// Setup holds one SSH child across the commit callback. A lost reply must
// be resolved by ID before deciding to undo a change.
func (e Enrollment) Setup(ctx context.Context, key string, authorize func() error, commit func(added bool) error) error {
	pin, cleanup, err := e.pin()
	if err != nil {
		return err
	}
	defer cleanup()
	cmd := exec.CommandContext(ctx, "ssh", e.setupArgs(key, pin)...)
	cmd.Env = sshEnv()
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return errors.New("could not start setup SSH")
	}
	// Login (including the interactive password prompt) can outlive an
	// approval. Ask the server again before the first filesystem change.
	reader := bufio.NewReader(io.LimitReader(out, 64))
	ready, err := reader.ReadString('\n')
	if err != nil || ready != "ready\n" {
		in.Close()
		_ = cmd.Wait()
		return errors.New("setup login failed. Check the host pin and use owner machines add --enroll with existing access")
	}
	if err = authorize(); err != nil {
		in.Close()
		_ = cmd.Wait()
		return err
	}
	_, _ = io.WriteString(in, "apply\n")
	result, err := reader.ReadString('\n')
	if err != nil || (result != "added\n" && result != "reused\n") {
		in.Close()
		_ = cmd.Wait()
		return fmt.Errorf("setup failed. Check the host pin and use owner machines add --enroll with existing access. %w", e.recoveryError())
	}
	if result == "reused\n" {
		if cmd.Wait() != nil {
			return errors.New("could not confirm existing rule")
		}
		return commit(false)
	}
	err = commit(true)
	decision := "commit\n"
	if err != nil && !errors.Is(err, ErrUnknownCommit) {
		decision = "rollback\n"
	}
	_, writeErr := in.Write([]byte(decision))
	in.Close()
	if waitErr := cmd.Wait(); err != nil && (waitErr != nil || writeErr != nil || errors.Is(err, ErrUnknownCommit)) {
		return fmt.Errorf("%w. %w", err, e.recoveryError())
	}
	return err
}

func setupFingerprint(key string) (string, error) {
	if !filepath.IsAbs(key) {
		return "", errors.New("owner must select an absolute setup key path")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ssh-keygen", "-y", "-P", "", "-f", key)
	cmd.Env = sshEnv()
	out, err := cmd.Output()
	f := strings.Fields(string(out))
	if err != nil || len(f) < 2 {
		return "", errors.New("owner must configure a usable setup identity")
	}
	return (HostKey{Type: f[0], Key: f[1]}).Fingerprint(), nil
}
