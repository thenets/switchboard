package server

import "golang.org/x/sys/unix"

func projectRenameAt(source int, from string, destination int, to string) error {
	return unix.Renameat2(source, from, destination, to, unix.RENAME_NOREPLACE)
}
