//go:build unix

package server

import (
	"os"
	"syscall"
)

// openFiles counts this process's open file descriptors, and its limit.
func openFiles() (open int, limit uint64, err error) {
	ents, err := os.ReadDir("/dev/fd") // Linux: a link to /proc/self/fd
	if err != nil {
		return 0, 0, err
	}
	var rl syscall.Rlimit
	if syscall.Getrlimit(syscall.RLIMIT_NOFILE, &rl) == nil {
		limit = uint64(rl.Cur)
	}
	return len(ents) - 1, limit, nil // less the one ReadDir had open
}

// diskFree is the space an unprivileged user may still use on dir's volume.
func diskFree(dir string) (uint64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, err
	}
	return uint64(st.Bavail) * uint64(st.Bsize), nil
}
