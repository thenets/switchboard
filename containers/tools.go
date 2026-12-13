// Package containers makes the worker image's command available to host workers.
package containers

import _ "embed"

// WorkerTool is the same script shipped in all three worker images.
//
//go:embed claude/switchboard
var WorkerTool []byte
