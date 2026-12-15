package main

import (
	"os"
	"regexp"
	"strings"
)

var workerCommands = []string{"speak", "plan", "step", "notes", "history"}

// A relay approval is for the whole shell command. Only accept literal
// arguments, never substitutions, redirections or a second command.
// More complex shell syntax stays on the normal approval path.
// MCP commands delegate tool approval to the Switchboard server.
var workerCommand = regexp.MustCompile(`^switchboard[ \t]+(?:` + strings.Join(workerCommands, "|") +
	`|mcp[ \t]+(?:list|tools|call|result))(?:[ \t]+(?:[-a-zA-Z0-9_.,:/@+=^]+|'[^'\r\n]*'|"[^"$\x60\\\r\n]*"))*[ \t]*$`)
var workerEndCall = regexp.MustCompile(`^switchboard[ \t]+end_call[ \t]+t[0-9a-f]{6}[ \t]*$`)

func hostTool(command string) bool {
	return os.Getenv("SWITCHBOARD_HOST_WORKER") == "1" && (workerCommand.MatchString(command) || workerEndCall.MatchString(command))
}
