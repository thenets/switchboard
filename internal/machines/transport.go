package machines

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Transport runs commands on one machine. The real one is SSH; tests use
// a local one.
type Transport interface {
	// Shell runs a POSIX shell script (only for detection, before the OS
	// is known to be Linux or macOS).
	Shell(ctx context.Context, script string) ([]byte, error)
	// Run runs argv; each argument reaches the program as is.
	Run(ctx context.Context, argv []string) ([]byte, error)
	// Stream runs argv and connects to its stdin and stdout.
	Stream(argv []string) (Stream, error)
	// Upload copies a local file to path on the machine.
	Upload(ctx context.Context, local, remote string) error
	// Close ends the shared connection.
	Close()
}

// Stream is a running remote command's stdio.
type Stream interface {
	io.Reader
	io.Writer
	Close() error
}

// ---- SSH ----

// SSH reaches a machine with the system's OpenSSH client and the options
// of docs/machines.md §3, whatever the user's SSH config says: the config
// is never read at connect time (-F /dev/null).
type SSH struct {
	Name, Host, User, Key   string
	Certificate, Generation string
	check                   func() error
	independent             bool
	Port                    int
	KnownHosts              string // the server's own file of pinned keys
	ControlDir              string // where the ControlMaster socket lives
}

// Alias is the name the machine's host key is pinned under, so two
// machines on one address never share a pin.
func Alias(name string) string { return "switchboard-" + name }

func (s SSH) opts() []string {
	socket := s.Name
	if s.Generation != "" {
		sum := sha256.Sum256([]byte(s.Name + "/" + s.Generation))
		socket = fmt.Sprintf("%x", sum[:10])
	}
	master, path, persist := "auto", filepath.Join(s.ControlDir, socket), "60"
	// OpenSSH binds a temporary path with a random suffix before renaming
	// it to ControlPath. Leave room for that suffix in Darwin's sockaddr_un.
	if s.independent || len(path)+17 >= 104 {
		master, path, persist = "no", "none", "no"
	}
	return []string{
		"-F", "/dev/null",
		"-o", "BatchMode=yes",
		"-o", "ForwardAgent=no",
		"-o", "ForwardX11=no",
		"-o", "ClearAllForwardings=yes",
		"-o", "PermitLocalCommand=no",
		"-o", "ProxyCommand=none",
		"-o", "IdentitiesOnly=yes",
		// Load the sibling certificate through IdentityFile. Listing the
		// certificate separately can orphan its private key when the raw
		// public-key algorithm is excluded below.
		"-o", "IdentityFile=" + s.Key,
		"-o", "IdentityAgent=none",
		"-o", "PreferredAuthentications=publickey",
		"-o", "PubkeyAcceptedAlgorithms=ssh-ed25519-cert-v01@openssh.com",
		"-o", "UserKnownHostsFile=" + s.KnownHosts,
		"-o", "GlobalKnownHostsFile=/dev/null",
		"-o", "StrictHostKeyChecking=yes",
		"-o", "UpdateHostKeys=no",
		"-o", "HostKeyAlias=" + Alias(s.Name),
		"-o", "ControlMaster=" + master,
		"-o", "ControlPath=" + path,
		"-o", "ControlPersist=" + persist,
		"-o", "ServerAliveInterval=5",
		"-o", "ServerAliveCountMax=3",
		"-o", "ConnectTimeout=10",
		"-o", "LogLevel=ERROR",
		"-o", "Port=" + strconv.Itoa(s.Port),
		"-o", "User=" + s.User,
	}
}

// Args is the full ssh command line for a remote command (for tests and
// the record).
func (s SSH) Args(remote string) []string {
	a := append(s.opts(), "--", s.Host)
	if remote != "" {
		a = append(a, remote)
	}
	return a
}

// SSHError carries what ssh said on stderr.
type SSHError struct {
	Err    error
	Stderr string
}

func (e *SSHError) Error() string {
	msg := strings.TrimSpace(e.Stderr)
	if msg == "" {
		return e.Err.Error()
	}
	return msg
}

func (s SSH) cmd(ctx context.Context, remote string) *exec.Cmd {
	c := exec.CommandContext(ctx, "ssh", s.Args(remote)...)
	c.Env = sshEnv()
	return c
}

// No agent or interactive authentication on machine connections.
func (s SSH) valid() error {
	if s.check == nil || s.Key == "" || s.Certificate != s.Key+"-cert.pub" || s.Generation == "" {
		return errors.New("missing SSH certificate generation")
	}
	return s.check()
}
func sshEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "SSH_AUTH_SOCK=") || strings.HasPrefix(kv, "SSH_AGENT_PID=") || strings.HasPrefix(kv, "SSH_ASKPASS") || strings.HasPrefix(kv, "DISPLAY=") {
			continue
		}
		env = append(env, kv)
	}
	return env
}

func (s SSH) runRemote(ctx context.Context, remote string) ([]byte, error) {
	if err := s.valid(); err != nil {
		return nil, err
	}
	var out, errb bytes.Buffer
	c := s.cmd(ctx, remote)
	c.Stdout, c.Stderr = &out, &errb
	if err := c.Run(); err != nil {
		if e := s.valid(); e != nil {
			return out.Bytes(), e
		}
		return out.Bytes(), &SSHError{Err: err, Stderr: errb.String()}
	}
	return out.Bytes(), nil
}

func (s SSH) Shell(ctx context.Context, script string) ([]byte, error) {
	return s.runRemote(ctx, script)
}

func (s SSH) Run(ctx context.Context, argv []string) ([]byte, error) {
	return s.runRemote(ctx, ShellJoin(argv))
}

type sshStream struct {
	c    *exec.Cmd
	in   io.WriteCloser
	out  io.ReadCloser
	errb *bytes.Buffer
}

func (st *sshStream) Read(p []byte) (int, error)  { return st.out.Read(p) }
func (st *sshStream) Write(p []byte) (int, error) { return st.in.Write(p) }
func (st *sshStream) Close() error {
	_ = st.in.Close()
	if st.c.Process != nil {
		_ = st.c.Process.Kill()
	}
	_ = st.c.Wait()
	return nil
}

func (s SSH) Stream(argv []string) (Stream, error) {
	if err := s.valid(); err != nil {
		return nil, err
	}
	c := s.cmd(context.Background(), ShellJoin(argv))
	in, err := c.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := c.StdoutPipe()
	if err != nil {
		return nil, err
	}
	errb := &bytes.Buffer{}
	c.Stderr = errb
	if err := c.Start(); err != nil {
		return nil, err
	}
	return &sshStream{c: c, in: in, out: out, errb: errb}, nil
}

func (s SSH) sftpArgs() []string { return append(s.opts(), "-b", "-", "--", s.Host) }

// Upload uses SFTP, which every OpenSSH server (Windows' included) offers.
func (s SSH) Upload(ctx context.Context, local, remote string) error {
	if strings.ContainsAny(local+remote, "\"\n") {
		return errors.New("a path with a quote or newline can't be uploaded")
	}
	if err := s.valid(); err != nil {
		return err
	}
	args := s.sftpArgs()
	c := exec.CommandContext(ctx, "sftp", args...)
	c.Env = sshEnv()
	c.Stdin = strings.NewReader(fmt.Sprintf("put \"%s\" \"%s\"\n", local, remote))
	var errb bytes.Buffer
	c.Stderr = &errb
	if err := c.Run(); err != nil {
		if e := s.valid(); e != nil {
			return e
		}
		return &SSHError{Err: err, Stderr: errb.String()}
	}
	return nil
}

// Close ends the shared connection (the ControlMaster).
func (s SSH) Close() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, "ssh", append(s.opts(), "-O", "exit", "--", s.Host)...)
	c.Env = sshEnv()
	_ = c.Run()
}

// ShellJoin quotes argv for a POSIX shell.
func ShellJoin(argv []string) string {
	q := make([]string, len(argv))
	for i, a := range argv {
		q[i] = ShellQuote(a)
	}
	return strings.Join(q, " ")
}

// ShellQuote quotes one word for a POSIX shell.
func ShellQuote(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_./=:,+@%") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// ---- host keys and keys ----

// HostKey is a scanned host key: "type base64".
type HostKey struct {
	Type, Key string
}

func (k HostKey) String() string { return k.Type + " " + k.Key }

// Fingerprint is the key's SHA256 fingerprint as ssh shows it.
func (k HostKey) Fingerprint() string {
	raw, err := base64.StdEncoding.DecodeString(k.Key)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
}

// Keyscan fetches a machine's host key, preferring ed25519.
func Keyscan(ctx context.Context, host string, port int) (HostKey, error) {
	c := exec.CommandContext(ctx, "ssh-keyscan", "-T", "5", "-p", strconv.Itoa(port), "-t", "ed25519,ecdsa,rsa", "--", host)
	c.Env = sshEnv()
	var out, errb bytes.Buffer
	c.Stdout, c.Stderr = &out, &errb
	_ = c.Run()
	var keys []HostKey
	for _, l := range strings.Split(out.String(), "\n") {
		f := strings.Fields(l)
		if len(f) >= 3 && !strings.HasPrefix(f[0], "#") {
			keys = append(keys, HostKey{Type: f[1], Key: f[2]})
		}
	}
	for _, pref := range []string{"ssh-ed25519", "ecdsa-sha2-nistp256", "ecdsa-sha2-nistp384", "ecdsa-sha2-nistp521", "ssh-rsa"} {
		for _, k := range keys {
			if k.Type == pref {
				return k, nil
			}
		}
	}
	if len(keys) > 0 {
		return keys[0], nil
	}
	msg := strings.TrimSpace(errb.String())
	if msg == "" {
		msg = "no answer"
	}
	return HostKey{}, fmt.Errorf("could not fetch the host key of %s:%d: %s", host, port, msg)
}

// DefaultKey is the key a plain ssh would offer first for this user
// (§3): ~/.ssh/id_ed25519, then id_ecdsa, then id_rsa.
func DefaultKey(home string) string {
	for _, n := range []string{"id_ed25519", "id_ecdsa", "id_rsa"} {
		p := filepath.Join(home, ".ssh", n)
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

// PublicKey is the one-line public half of a private key: its .pub file,
// or derived from the key.
func PublicKey(key string) (string, error) {
	if b, err := os.ReadFile(key + ".pub"); err == nil {
		return strings.TrimSpace(string(b)), nil
	}
	out, err := exec.Command("ssh-keygen", "-y", "-P", "", "-f", key).Output()
	if err != nil {
		return "", fmt.Errorf("could not read the public half of %s", key)
	}
	return strings.TrimSpace(string(out)), nil
}

// CheckKey refuses a key the server can't use unattended (§3): a hardware
// key that needs a touch, or one with a passphrase that no agent holds.
func CheckKey(key string) error {
	st, err := os.Stat(key)
	if err != nil || !st.Mode().IsRegular() {
		return fmt.Errorf("no key file %s", key)
	}
	pub, _ := PublicKey(key)
	if strings.HasSuffix(key, "_sk") || strings.Contains(pub, "sk-ssh-") || strings.Contains(pub, "sk-ecdsa-") {
		return fmt.Errorf("%s is a hardware key that needs a touch, which nobody can give the server: choose a custom key made for Switchboard", key)
	}
	if err := exec.Command("ssh-keygen", "-y", "-P", "", "-f", key).Run(); err == nil {
		return nil
	}
	// A passphrase: fine only if a running agent holds this key.
	if os.Getenv("SSH_AUTH_SOCK") != "" && pub != "" {
		if out, err := exec.Command("ssh-add", "-L").Output(); err == nil {
			f := strings.Fields(pub)
			if len(f) >= 2 && strings.Contains(string(out), f[1]) {
				return nil
			}
		}
	}
	return fmt.Errorf("%s has a passphrase and no running SSH agent holds it, so the server can't use it unattended: choose a custom key without one", key)
}
