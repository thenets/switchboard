// airdrop-inbox moves files that arrived by AirDrop from ~/Downloads into an
// inbox folder Claude can read. Temporary: `make airdrop-inbox-off` stops it.
//
// launchd runs it whenever ~/Downloads changes (and every 30 s). A file is
// AirDrop's when its com.apple.quarantine attribute names sharingd, the
// daemon that receives AirDrop; browser downloads name the browser. Files
// still being written (changed in the last 3 s) wait for the next run.
package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: airdrop-inbox <downloads dir> <inbox dir>")
		os.Exit(2)
	}
	from, to := os.Args[1], os.Args[2]
	entries, err := os.ReadDir(from)
	if err != nil {
		// Without Downloads access (System Settings → Privacy & Security →
		// Files and Folders → airdrop-inbox → Downloads Folder) this fails.
		log.Fatalf("reading %s: %v", from, err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		path := filepath.Join(from, e.Name())
		info, err := os.Stat(path)
		if err != nil || time.Since(info.ModTime()) < 3*time.Second {
			continue
		}
		agent := quarantineAgent(path)
		if agent != "sharingd" {
			continue
		}
		if err := os.MkdirAll(to, 0o700); err != nil {
			log.Fatal(err)
		}
		dest := free(filepath.Join(to, e.Name()))
		if err := os.Rename(path, dest); err != nil {
			log.Printf("moving %s: %v", e.Name(), err)
			continue
		}
		log.Printf("moved %s -> %s", e.Name(), dest)
	}
}

// quarantineAgent is the third field of "flags;time;agent;uuid".
func quarantineAgent(path string) string {
	out, err := exec.Command("/usr/bin/xattr", "-p", "com.apple.quarantine", path).Output()
	if err != nil {
		return ""
	}
	f := strings.Split(strings.TrimSpace(string(out)), ";")
	if len(f) < 3 {
		return ""
	}
	return f[2]
}

// free finds a name in the inbox that isn't taken: "a.png", "a 2.png", ...
func free(p string) string {
	ext := filepath.Ext(p)
	base := strings.TrimSuffix(p, ext)
	for i := 2; ; i++ {
		if _, err := os.Lstat(p); os.IsNotExist(err) {
			return p
		}
		p = fmt.Sprintf("%s %d%s", base, i, ext)
	}
}
