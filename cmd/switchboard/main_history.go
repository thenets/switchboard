package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"strings"
)

func printMainJSON(method, path string, body any) error {
	var out json.RawMessage
	if err := api().Do(method, path, body, &out); err != nil {
		return err
	}
	fmt.Println(string(out))
	return nil
}

func cmdHistory(args []string) error {
	usage := errors.New("usage: switchboard history search [--exact] [--session ID] [--channel ID] [--project PATH] [--task ID] [--from RFC3339] [--to RFC3339] [--after CURSOR] -- KEYWORD, or history source ID")
	if len(args) == 2 && args[0] == "source" {
		return printMainJSON("GET", "/history/source?"+url.Values{"id": {args[1]}}.Encode(), nil)
	}
	if len(args) == 0 || args[0] != "search" {
		return usage
	}
	fs := flag.NewFlagSet("history search", flag.ContinueOnError)
	q := url.Values{}
	names := []string{"session", "channel", "project", "task", "from", "to", "after"}
	flags := make(map[string]*string)
	for _, name := range names {
		flags[name] = fs.String(name, "", name+" filter")
	}
	exact := fs.Bool("exact", false, "match a whole keyword")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return usage
	}
	q.Set("q", strings.Join(fs.Args(), " "))
	if *exact {
		q.Set("exact", "true")
	}
	for _, name := range names {
		if value := *flags[name]; value != "" {
			q.Set(name, value)
		}
	}
	return printMainJSON("GET", "/history/search?"+q.Encode(), nil)
}

func cmdMainMemory(args []string) error {
	usage := errors.New("usage: switchboard memory list [--after ID] | memory delete ID | memory confirm SCOPE TOPIC TEXT")
	if len(args) == 1 && args[0] == "list" {
		return printMainJSON("GET", "/main/memory", nil)
	}
	if len(args) == 3 && args[0] == "list" && args[1] == "--after" {
		return printMainJSON("GET", "/main/memory?"+url.Values{"after": {args[2]}}.Encode(), nil)
	}
	if len(args) == 2 && args[0] == "delete" {
		return printMainJSON("DELETE", "/main/memory/"+url.PathEscape(args[1]), nil)
	}
	if len(args) >= 4 && args[0] == "confirm" {
		return printMainJSON("POST", "/main/memory", map[string]string{"scope": args[1], "topic": args[2], "text": strings.Join(args[3:], " ")})
	}
	return usage
}

func cmdMainRuntime(args []string) error {
	if len(args) == 0 {
		return errors.New("missing Main runtime command")
	}
	switch args[0] {
	case "work":
		path := "/main/work"
		if len(args) == 2 {
			path += "?" + url.Values{"after": {args[1]}}.Encode()
		}
		return printMainJSON("GET", path, nil)
	case "infer", "command":
		if len(args) != 2 || !json.Valid([]byte(args[1])) {
			return errors.New("invalid Main runtime request")
		}
		path := "/main/runtime"
		if args[0] == "infer" {
			path = "/main/memory/inferred"
		}
		return printMainJSON("POST", path, json.RawMessage(args[1]))
	default:
		return errors.New("invalid Main runtime command")
	}
}
