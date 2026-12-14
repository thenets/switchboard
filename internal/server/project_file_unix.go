//go:build unix

package server

import (
	"fmt"
	"os"
	"syscall"
)

const projectReadFlags = os.O_RDONLY | syscall.O_NOFOLLOW | syscall.O_NONBLOCK

func projectSingleLink(st os.FileInfo) bool {
	info, ok := st.Sys().(*syscall.Stat_t)
	return ok && info.Nlink == 1
}

func projectSameDevice(a, b os.FileInfo) bool {
	first, firstOK := a.Sys().(*syscall.Stat_t)
	second, secondOK := b.Sys().(*syscall.Stat_t)
	return firstOK && secondOK && first.Dev == second.Dev
}

func projectFileIdentity(st os.FileInfo) string {
	if info, ok := st.Sys().(*syscall.Stat_t); ok {
		return fmt.Sprintf("%d:%d", info.Dev, info.Ino)
	}
	return ""
}
