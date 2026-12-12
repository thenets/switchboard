//go:build !linux && !darwin

package node

func bootID() string { return "" }
