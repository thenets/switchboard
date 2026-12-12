//go:build !windows

package node

import (
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func memBytes() uint64 {
	if runtime.GOOS == "linux" {
		b, err := os.ReadFile("/proc/meminfo")
		if err != nil {
			return 0
		}
		for _, l := range strings.Split(string(b), "\n") {
			if f := strings.Fields(l); len(f) >= 2 && f[0] == "MemTotal:" {
				kb, _ := strconv.ParseUint(f[1], 10, 64)
				return kb << 10
			}
		}
		return 0
	}
	out, _ := run(5*time.Second, "sysctl", "-n", "hw.memsize")
	n, _ := strconv.ParseUint(strings.TrimSpace(out), 10, 64)
	return n
}

func diskFree(path string) uint64 {
	var st syscall.Statfs_t
	if syscall.Statfs(path, &st) != nil {
		return 0
	}
	return uint64(st.Bavail) * uint64(st.Bsize)
}
