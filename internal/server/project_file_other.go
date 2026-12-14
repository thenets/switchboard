//go:build !unix

package server

import "os"

const projectReadFlags = os.O_RDONLY

func projectSingleLink(os.FileInfo) bool { return false }

func projectSameDevice(os.FileInfo, os.FileInfo) bool { return false }

func projectFileIdentity(os.FileInfo) string { return "" }
