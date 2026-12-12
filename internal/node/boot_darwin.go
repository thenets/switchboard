package node

import (
	"encoding/hex"
	"syscall"
)

func bootID() string {
	v, err := syscall.Sysctl("kern.boottime")
	if err != nil {
		return ""
	}
	return hex.EncodeToString([]byte(v))
}
