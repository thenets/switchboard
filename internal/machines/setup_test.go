package machines

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestTrustTransaction(t *testing.T) {
	for _, mode := range []string{"commit", "rollback", "duplicate", "concurrent", "symlink", "failed-cleanup", "new"} {
		t.Run(mode, func(t *testing.T) {
			home := t.TempDir()
			dir := filepath.Join(home, ".ssh")
			file := filepath.Join(dir, "authorized_keys")
			old := "independent recovery\n"
			if mode == "duplicate" {
				old += "rule switchboard-old\n"
			}
			if mode != "new" {
				if err := os.Mkdir(dir, 0700); err != nil {
					t.Fatal(err)
				}
				if mode == "symlink" {
					os.Symlink(filepath.Join(home, "no"), file)
				} else {
					os.WriteFile(file, []byte(old), 0640)
				}
			}
			cmd := exec.Command("/bin/sh", "-c", trustScript, "setup", "rule", "switchboard-test")
			cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin"}
			cmd.Dir = home
			in, _ := cmd.StdinPipe()
			out, _ := cmd.StdoutPipe()
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer in.Close()
			buf := make([]byte, 32)
			n, _ := out.Read(buf)
			if mode == "symlink" {
				if cmd.Wait() == nil {
					t.Fatal("accepted symlink")
				}
				return
			}
			result := strings.TrimSpace(string(buf[:n]))
			if result != "added" && !(mode == "duplicate" && result == "reused") {
				t.Fatalf("stage %q", result)
			}
			if mode == "concurrent" {
				f, _ := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0)
				f.WriteString("other\n")
				f.Close()
				old += "other\n"
			}
			if mode == "failed-cleanup" {
				os.Rename(file, file+".backup")
				os.Symlink(file+".backup", file)
			}
			if mode == "commit" || mode == "new" {
				in.Write([]byte("commit\n"))
				if mode == "new" {
					old = ""
				}
				old += "rule switchboard-test\n"
			} else {
				in.Write([]byte("rollback\n"))
			}
			in.Close()
			err := cmd.Wait()
			if mode == "failed-cleanup" {
				if err == nil {
					t.Fatal("ignored failed cleanup")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			b, err := os.ReadFile(file)
			if err != nil || string(b) != old {
				t.Fatalf("changed other rules %q %v", b, err)
			}
			st, _ := os.Stat(file)
			if mode == "new" && st.Mode().Perm() != 0600 || mode != "new" && st.Mode().Perm() != 0640 {
				t.Fatal(st.Mode())
			}
		})
	}
}
