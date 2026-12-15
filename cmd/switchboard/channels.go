package main

import (
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"switchboard/internal/server"
)

// channelView is GET /channels: a channel with its status.
type channelView struct {
	server.Channel
	Status  string       `json:"status"`
	Summary string       `json:"summary"`
	Queued  int          `json:"queued"`
	Running *server.Task `json:"running"`
	Session string       `json:"session"`
}

func cmdChannels(args []string) error {
	fs := flag.NewFlagSet("channels", flag.ExitOnError)
	archived := fs.Bool("archived", false, "list archived channels too")
	parse(fs, args)
	path := "/channels"
	if *archived {
		path += "?archived=1"
	}
	var cs []channelView
	if err := api().Do("GET", path, nil, &cs); err != nil {
		return err
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "CHANNEL\tSTATUS\tQUEUED\tMACHINE\tFOLDER\tSUMMARY")
	for _, c := range cs {
		folder := c.Repo
		if c.Branch != "" {
			folder += " (" + c.Branch + ")"
		}
		fmt.Fprintf(tw, "%s\t%s\t%d\t%s\t%s\t%s\n", c.Name, c.Status, c.Queued, machineName(c.Machine), folder, clip(c.Summary, 70))
	}
	return tw.Flush()
}

func cmdChannel(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: switchboard channel new|send|tasks|stop|approve|deny|archive|unarchive|delete|merge|rename|topic|withdraw ...")
	}
	sub, args := args[0], args[1:]
	c := api()
	esc := url.PathEscape
	switch sub {
	case "new":
		fs := flag.NewFlagSet("channel new", flag.ExitOnError)
		folder := fs.String("folder", ".", "the project folder")
		topic := fs.String("topic", "", "what the channel is for")
		agentName := fs.String("agent", "", "the harness (claude, codex, opencode); default: the machine's")
		machine := fs.String("machine", "", "a remote machine (the folder is on it)")
		pos := parse(fs, args)
		if err := need(pos, 1, "channel new NAME --folder DIR [--topic T] [--agent A] [--machine M]"); err != nil {
			return err
		}
		abs := *folder
		if *machine == "" {
			var err error
			if abs, err = filepath.Abs(*folder); err != nil {
				return err
			}
		}
		var ch server.Channel
		if err := c.Do("POST", "/channels", map[string]string{"name": pos[0], "folder": abs, "topic": *topic, "agent": *agentName, "machine": *machine}, &ch); err != nil {
			return err
		}
		switch {
		case ch.Pending:
			fmt.Printf("channel %s (%s) waits for Luiz to approve it\n", ch.Name, ch.ID)
		case ch.Branch != "":
			fmt.Printf("channel %s (%s): a clone of %s at %s, on branch %s\n", ch.Name, ch.ID, ch.Repo, ch.Dir, ch.Branch)
		default:
			fmt.Printf("channel %s (%s): works in %s itself (not a git repo; shared)\n", ch.Name, ch.ID, ch.Dir)
		}
		return nil
	case "send":
		fs := flag.NewFlagSet("channel send", flag.ExitOnError)
		mode := fs.String("mode", "auto", "auto, continue or fresh")
		why := fs.String("why", "", "why this channel (shown in the app)")
		wait := fs.Bool("wait", false, "wait for the reply")
		timeout := fs.Duration("timeout", 30*time.Minute, "with --wait: how long")
		pos := parse(fs, args)
		if err := need(pos, 2, "channel send CHANNEL TEXT... [--mode auto|continue|fresh] [--why W]"); err != nil {
			return err
		}
		var t server.Task
		body := map[string]string{"text": strings.Join(pos[1:], " "), "mode": *mode, "why": *why}
		if err := c.Do("POST", "/channels/"+esc(pos[0])+"/tasks", body, &t); err != nil {
			return err
		}
		if !*wait {
			if t.Status == server.TaskWaiting {
				fmt.Printf("task %s on %s is waiting for owner review in Pending approvals. Nothing has been delivered yet.\n", t.ID, pos[0])
				return nil
			}
			fmt.Printf("queued %s on %s\n", t.ID, pos[0])
			return nil
		}
		fmt.Fprintf(os.Stderr, "task %s queued\n", t.ID)
		return waitTask(c, t, *timeout)
	case "tasks":
		ch := "all"
		if len(args) > 0 {
			ch = args[0]
		}
		var ts []server.Task
		if err := c.Do("GET", "/tasks?channel="+url.QueryEscape(ch), nil, &ts); err != nil {
			return err
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "TASK\tCHANNEL\tFROM\tSTATUS\tTEXT\tREPLY")
		for _, t := range ts {
			r := t.Reply
			if r == "" {
				r = t.Note
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", t.ID, t.Channel, t.Origin, t.Status, clip(t.Text, 40), clip(r, 60))
		}
		return tw.Flush()
	case "rename", "topic", "withdraw":
		return channelAction(sub, args)
	case "stop", "archive", "unarchive", "approve", "deny", "merge", "delete":
		if err := need(args, 1, "channel "+sub+" CHANNEL"); err != nil {
			return err
		}
		method, path := "POST", "/channels/"+esc(args[0])+"/"+sub
		if sub == "delete" {
			method, path = "DELETE", "/channels/"+esc(args[0])
		}
		var out map[string]any
		if err := c.Do(method, path, nil, &out); err != nil {
			return err
		}
		if r, _ := out["result"].(string); r != "" {
			fmt.Println(r)
		}
		fmt.Printf("%s: done\n", sub)
		return nil
	}
	return fmt.Errorf("unknown channel command %q", sub)
}

func cmdSchedules() error {
	var ss []server.Schedule
	if err := api().Do("GET", "/schedules", nil, &ss); err != nil {
		return err
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "SCHEDULE\tCHANNEL\tWHEN\tNEXT\tSTATE\tTEXT")
	for _, s := range ss {
		when, next := "every "+s.Every, "-"
		if s.On != "" {
			when = "on " + s.On
		}
		if s.NextRun != nil && s.On == "" {
			next = s.NextRun.Local().Format("Jan 2 15:04")
		}
		state := "on"
		if s.Paused {
			state = "paused: " + s.PausedWhy
		} else if s.Failures > 0 {
			state = fmt.Sprintf("on (%d failed)", s.Failures)
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", s.ID, s.Channel, when, next, clip(state, 40), clip(s.Text, 50))
	}
	return tw.Flush()
}

func cmdSchedule(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: switchboard schedule add|pause|resume|delete ...")
	}
	sub, args := args[0], args[1:]
	c := api()
	switch sub {
	case "add":
		fs := flag.NewFlagSet("schedule add", flag.ExitOnError)
		every := fs.String("every", "", "how often, at least 5m (30m, 6h)")
		on := fs.String("on", "", "done:CHANNEL or failed:CHANNEL")
		limit := fs.Int("limit", 0, "minutes a run may take (default 30)")
		retries := fs.Int("retries", -1, "retries of a failed run (default 2)")
		pos := parse(fs, args)
		if err := need(pos, 2, "schedule add CHANNEL TEXT... (--every DUR | --on done:CH|failed:CH)"); err != nil {
			return err
		}
		spec := server.ScheduleSpec{Channel: pos[0], Text: strings.Join(pos[1:], " "), Every: *every, On: *on, LimitMin: *limit}
		if *retries >= 0 {
			spec.MaxRetries = retries
		}
		var s server.Schedule
		if err := c.Do("POST", "/schedules", spec, &s); err != nil {
			return err
		}
		fmt.Printf("schedule %s on %s\n", s.ID, s.Channel)
		return nil
	case "pause", "resume", "delete":
		if err := need(args, 1, "schedule "+sub+" SCHEDULE"); err != nil {
			return err
		}
		method, path := "POST", "/schedules/"+url.PathEscape(args[0])+"/"+sub
		if sub == "delete" {
			method, path = "DELETE", "/schedules/"+url.PathEscape(args[0])
		}
		if err := c.Do(method, path, nil, nil); err != nil {
			return err
		}
		fmt.Printf("%s: done\n", sub)
		return nil
	}
	return fmt.Errorf("unknown schedule command %q", sub)
}
