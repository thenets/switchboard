//go:build !darwin && !linux

package server

import "errors"

func projectRenameAt(int, string, int, string) error { return errors.ErrUnsupported }
