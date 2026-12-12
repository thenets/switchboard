//go:build windows

package node

func memBytes() uint64            { return 0 }
func diskFree(path string) uint64 { return 0 }
