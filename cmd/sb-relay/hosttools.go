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
var workerCommand = regexp.MustCompile(`^switchboard[ \t]+(?:` + strings.Join(workerCommands, "|") +
	`)(?:[ \t]+(?:[-a-zA-Z0-9_.,:/@+=^]+|'[^'\r\n]*'|"[^"$\x60\\\r\n]*"))*[ \t]*$`)

func hostTool(command string) bool {
	return os.Getenv("SWITCHBOARD_HOST_WORKER") == "1" && workerCommand.MatchString(command)
}
