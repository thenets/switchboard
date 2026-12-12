//go:build !unix

package server

import "errors"

var errNotHere = errors.New("not measured on this system")

func openFiles() (int, uint64, error) { return 0, 0, errNotHere }
func diskFree(string) (uint64, error) { return 0, errNotHere }
