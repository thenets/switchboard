package main

import (
	"os"

	"switchboard/internal/mcpcli"
)

func cmdMCP(args []string) error { return mcpcli.Run(api(), args, os.Stdout) }
