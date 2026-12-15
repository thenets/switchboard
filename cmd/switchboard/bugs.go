package main

import (
	"encoding/json"
	"errors"
	"os"
	"regexp"
)

func cmdBugs(args []string) error {
	method, path := "GET", "/bugs"
	var body any
	switch {
	case len(args) == 0:
	case len(args) == 1 && regexp.MustCompile(`^b[a-f0-9]{6}$`).MatchString(args[0]):
		path += "/" + args[0]
	case len(args) == 2 && args[0] == "capture-call":
		method = "POST"
		body = map[string]string{"conversation": args[1]}
	case len(args) == 2 && args[0] == "capture":
		method = "POST"
		body = map[string]string{"task": args[1]}
	default:
		return errors.New("usage: switchboard bugs [ID | capture TASK | capture-call CONVERSATION]")
	}
	var data json.RawMessage
	if err := api().Do(method, path, body, &data); err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(data)
}
