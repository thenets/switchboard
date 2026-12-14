package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"

	"switchboard/internal/server"
)

func cmdProjectRules(args []string) error {
	const path = "/project-permissions/rules"
	switch {
	case len(args) == 0 || len(args) == 1 && args[0] == "list":
		var rules []server.ProjectRule
		if err := api().Do("GET", path, nil, &rules); err != nil {
			return err
		}
		for _, r := range rules {
			fmt.Printf("%s\t%s\t%s\t%s\n", r.ID, r.Project, r.Tool, r.Target)
		}
		return nil
	case len(args) == 4 && args[0] == "add":
		var rule server.ProjectRule
		in := server.ProjectRule{Project: args[1], Tool: args[2], Target: args[3]}
		if err := api().Do("POST", path, in, &rule); err != nil {
			return err
		}
		fmt.Println(rule.ID)
		return nil
	case len(args) == 2 && args[0] == "revoke":
		return api().Do("DELETE", path+"/"+url.PathEscape(args[1]), nil, nil)
	default:
		return errors.New("usage: switchboard project-rules [list | add PROJECT TOOL TARGET | revoke ID]")
	}
}

func cmdProjectAction(args []string) error {
	var t server.Task
	if len(args) == 2 && args[0] == "show" {
		if err := api().Do("GET", "/project-actions/"+url.PathEscape(args[1]), nil, &t); err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(t)
	}
	if len(args) < 4 || len(args) > 6 {
		return errors.New("usage: switchboard project-action {channel|worker} ID TOOL TARGET [CONTENT [BEFORE]]")
	}
	ref := url.PathEscape(args[1])
	var path string
	switch args[0] {
	case "channel":
		path = "/channels/" + ref + "/tasks"
	case "worker":
		path = "/sessions/" + ref + "/messages"
	default:
		return errors.New("choose channel or worker for the project action")
	}
	action := server.ProjectAction{Tool: args[2], Target: args[3]}
	if len(args) >= 5 {
		action.Content = args[4]
	}
	if len(args) == 6 {
		action.Before = args[5]
	}
	in := map[string]server.ProjectAction{"action": action}
	if err := api().Do("POST", path, in, &t); err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(t)
}

func cmdResend(args []string) error {
	if len(args) == 0 || len(args) > 2 {
		return errors.New("usage: switchboard resend TASK [WORKER]")
	}
	var task server.Task
	in := map[string]string{"session": ""}
	if len(args) == 2 {
		in["session"] = args[1]
	}
	if err := api().Do("POST", "/tasks/"+url.PathEscape(args[0])+"/resend", in, &task); err != nil {
		return err
	}
	fmt.Printf("queued %s on %s\n", task.ID, task.Session)
	return nil
}
