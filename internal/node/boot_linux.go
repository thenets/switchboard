package node

import (
	"os"
	"strings"
)

// bootID names this boot of the machine. pid 1's start time is part of it,
// so a restarted container (which shares the kernel's boot_id) counts as a
// restart too, as a real machine's reboot does.
func bootID() string {
	id, _ := os.ReadFile("/proc/sys/kernel/random/boot_id")
	start := ""
	if stat, err := os.ReadFile("/proc/1/stat"); err == nil {
		s := string(stat)
		if i := strings.LastIndexByte(s, ')'); i >= 0 {
			if f := strings.Fields(s[i+1:]); len(f) > 19 {
				start = f[19] // field 22: starttime
			}
		}
	}
	return strings.TrimSpace(string(id)) + "/" + start
}
