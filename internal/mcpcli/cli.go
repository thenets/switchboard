package mcpcli

import (
	"encoding/json"
	"errors"
	"io"
	"net/url"

	"switchboard/internal/client"
)

// Run executes the same session-scoped tool command for host and remote workers.
func Run(c *client.Client, args []string, out io.Writer) error {
	usage := errors.New("usage: switchboard mcp list | tools CONNECTION | call CONNECTION TOOL JSON | result REQUEST")
	if len(args) == 0 {
		return usage
	}
	method, path := "GET", "/mcp/tools"
	var body any
	switch {
	case len(args) == 1 && args[0] == "list":
	case len(args) == 2 && args[0] == "tools":
		path += "/" + url.PathEscape(args[1])
	case len(args) == 4 && args[0] == "call":
		raw := json.RawMessage(args[3])
		if !json.Valid(raw) {
			return errors.New("MCP arguments must be valid JSON")
		}
		method, path = "POST", path+"/call"
		body = map[string]any{"connection": args[1], "tool": args[2], "arguments": raw}
	case len(args) == 2 && args[0] == "result":
		path = "/mcp/results/" + url.PathEscape(args[1])
	default:
		return usage
	}
	var response json.RawMessage
	if err := c.Do(method, path, body, &response); err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(response)
}
