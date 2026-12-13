package sshca

import (
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Regenerate from the repository root on macOS:
// swiftc ios/Sources/SSHCertificate.swift ios/Tests/SSHCertificateTests.swift -o /tmp/export-ssh
// /tmp/export-ssh > internal/sshca/testdata/swift.pub
func TestSwiftCertificate(t *testing.T) {
	data, err := os.ReadFile("testdata/swift.pub")
	if err != nil {
		t.Fatal(err)
	}
	line := strings.TrimSpace(string(data))
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(line, certType+" "))
	if err != nil {
		t.Fatal(err)
	}
	// Extract the ephemeral software CA's point. verify independently checks
	// every field, the P-256 signature and the exact signed byte range.
	r := reader{data: raw}
	r.str()
	r.str()
	r.str()
	r.take(12)
	r.str()
	r.str()
	r.take(16)
	r.str()
	r.str()
	r.str()
	blob := r.str()
	ca := reader{data: blob}
	ca.str()
	ca.str()
	point := ca.str()
	if r.bad || !ca.done() {
		t.Fatal("malformed CA")
	}
	const server = "00112233-4455-4677-8899-aabbccddeeff"
	req := Request{Server: server, Serial: 42, Public: make([]byte, 32)}
	for i := range req.Public {
		req.Public[i] = byte(i)
	}
	now := time.Unix(1800000000, 0)
	if end, err := verify(line, req, point, now, true); err != nil || !end.Equal(now.Add(24*time.Hour)) {
		t.Fatal(end, err)
	}
	t.Run("OpenSSH", func(t *testing.T) {
		tool, err := exec.LookPath("ssh-keygen")
		if err != nil {
			t.Skip("ssh-keygen unavailable")
		}
		dir := t.TempDir()
		path := filepath.Join(dir, "fixture.pub")
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(tool, "-L", "-f", path)
		cmd.Env = []string{"HOME=" + dir, "TZ=UTC", "LC_ALL=C"}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		for _, want := range []string{certType + " user certificate", "Signing CA: ECDSA " + fingerprint(blob), `Key ID: "sb/` + server + `/42"`, "Serial: 42", "from 2027-01-15T08:00:00 to 2027-01-16T08:00:00", "sb-" + server, "Critical Options: (none)", "Extensions: (none)"} {
			if !strings.Contains(string(out), want) {
				t.Errorf("missing %q in %s", want, out)
			}
		}
	})
}
