package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"time"

	"switchboard/internal/client"
	"switchboard/internal/server"
)

func cmdSettings(args []string) error {
	c := api()
	var st server.Settings
	if len(args) == 0 {
		if err := c.Do("GET", "/settings", nil, &st); err != nil {
			return err
		}
	} else {
		var in server.Settings
		switch {
		case len(args) == 2 && args[0] == "main-starts-workers":
			in.MainStartsWorkers = args[1]
		case len(args) == 2 && args[0] == "session-policy":
			in.SessionPolicy = args[1]
		case len(args) == 2 && args[0] == "default-harness":
			in.DefaultHarness = args[1]
		case len(args) == 2 && args[0] == "voice-cleanup" && (args[1] == "on" || args[1] == "off"):
			on := args[1] == "on"
			in.VoiceCleanup = &on
		case len(args) == 2 && args[0] == "voice-pacing" && (args[1] == "on" || args[1] == "off"):
			on := args[1] == "on"
			in.VoicePacing = &on
		case len(args) == 2 && retentionSetting(&in, args[0]) != nil:
			n, err := strconv.Atoi(args[1])
			if err != nil {
				return fmt.Errorf("%s takes a number", args[0])
			}
			*retentionSetting(&in, args[0]) = &n
		default:
			return errors.New("usage: switchboard settings [main-starts-workers ask|free | session-policy auto|continue|new | default-harness claude|codex|opencode | voice-cleanup on|off | voice-pacing on|off |\n" +
				"  retention-days N (0 keeps everything) | terminal-log-mb N | events-mb N | tasks-archive-mb N]")
		}
		if err := c.Do("PUT", "/settings", in, &st); err != nil {
			return err
		}
	}
	what := "asks you first (approve or deny the start)"
	if st.MainStartsWorkers == server.StartFree {
		what = "starts them on its own"
	}
	fmt.Printf("main-starts-workers %s: the main session %s\n", st.MainStartsWorkers, what)
	fmt.Printf("session-policy %s: which session a channel task gets (auto: main decides, your messages continue)\n", st.SessionPolicy)
	if st.DefaultHarness != "" {
		fmt.Printf("default-harness %s: what a session on this server runs when none is named\n", st.DefaultHarness)
	}
	if st.VoiceCleanup != nil {
		cleanup := "on: Haiku fixes misheard words in what you say"
		if !*st.VoiceCleanup {
			cleanup = "off: what you say goes as heard"
		}
		fmt.Printf("voice-cleanup %s\n", cleanup)
	}
	if st.VoicePacing != nil {
		pacing := "on: a voice conversation gets an instant acknowledgment, progress updates and status answers"
		if !*st.VoicePacing {
			pacing = "off: only the main session's own replies are spoken"
		}
		fmt.Printf("voice-pacing %s\n", pacing)
	}
	if st.RetentionDays != nil && st.TerminalLogMB != nil && st.EventsMB != nil && st.TasksArchiveMB != nil {
		keep := fmt.Sprintf("ended sessions are removed %d days after they end, their tasks archived", *st.RetentionDays)
		if *st.RetentionDays == 0 {
			keep = "ended sessions are kept for good"
		}
		fmt.Printf("retention-days %d: %s\n", *st.RetentionDays, keep)
		fmt.Printf("terminal-log-mb %d, events-mb %d, tasks-archive-mb %d: the logs' rotation caps\n",
			*st.TerminalLogMB, *st.EventsMB, *st.TasksArchiveMB)
	}
	return nil
}

// retentionSetting is the field a retention setting's name sets, or nil.
func retentionSetting(in *server.Settings, name string) **int {
	switch name {
	case "retention-days":
		return &in.RetentionDays
	case "terminal-log-mb":
		return &in.TerminalLogMB
	case "events-mb":
		return &in.EventsMB
	case "tasks-archive-mb":
		return &in.TasksArchiveMB
	}
	return nil
}

// cmdProfile shows the owner's profile, or changes the fields given.
func cmdProfile(args []string) error {
	fs := flag.NewFlagSet("profile", flag.ExitOnError)
	var in server.ProfileUpdate
	set := func(to **string) func(string) error {
		return func(v string) error { *to = &v; return nil }
	}
	fs.Func("name", "your name", set(&in.Name))
	fs.Func("call-me", "what spoken lines call you (default: your name)", set(&in.CallMe))
	fs.Func("pronunciation", "how your name sounds, as a hint (optional)", set(&in.Pronunciation))
	fs.Func("language", "the language of spoken lines (default English)", set(&in.Language))
	asJSON := fs.Bool("json", false, "print the profile as JSON")
	if pos := parse(fs, args); len(pos) > 0 {
		return errors.New("usage: switchboard profile [--name N] [--call-me N] [--pronunciation P] [--language L] [--json]")
	}
	c := api()
	var p server.Profile
	var err error
	if in.Name == nil && in.CallMe == nil && in.Pronunciation == nil && in.Language == nil {
		err = c.Do("GET", "/profile", nil, &p)
	} else {
		err = c.Do("POST", "/profile", in, &p)
	}
	if err != nil {
		return err
	}
	if *asJSON {
		return json.NewEncoder(os.Stdout).Encode(p)
	}
	show := func(v string) string {
		if v == "" {
			return "(not set)"
		}
		return v
	}
	fmt.Printf("name           %s\n", show(p.Name))
	fmt.Printf("call me        %s\n", show(p.CallMe))
	fmt.Printf("pronunciation  %s\n", show(p.Pronunciation))
	fmt.Printf("language       %s\n", p.Language)
	return nil
}

// cmdChat is a terminal stand-in for the iPhone: lines go to the main
// session, its spoken replies and anything that needs Luiz come back.
const mainStartRequestTimeout = 35 * time.Second

func cmdChat(args []string) error {
	if len(args) > 0 {
		if args[0] == "--help" || args[0] == "-h" {
			fmt.Println("Usage: switchboard chat\nTalk to the main session, starting it if needed. Use /approve ID, /deny ID or /quit.")
			return nil
		}
		return fmt.Errorf("usage: switchboard chat")
	}
	c := api()
	m, err := mainSession(c)
	if err != nil {
		return err
	}
	fmt.Printf("talking to the main session %s. /approve ID, /deny ID, /quit\n", m.ID)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	names := map[string]string{}
	go func() {
		_ = c.Events(ctx, "", func(b []byte) {
			var e server.Event
			if json.Unmarshal(b, &e) != nil {
				return
			}
			switch {
			case e.Type == "speak" && e.Session == m.ID:
				fmt.Printf("\rmain: %s\n> ", e.Text)
			case e.Type == "task.done" && e.Session == m.ID && strings.HasPrefix(e.Text, "finished without"):
				fmt.Printf("\r(main finished without a spoken reply)\n> ")
			case e.Type == "session.prompt":
				label := e.Session
				if n := names[e.Session]; n != "" {
					label += " " + n
				} else {
					var s server.Session
					if c.Do("GET", "/sessions/"+e.Session, nil, &s) == nil && s.Name != "" {
						names[e.Session] = s.Name
						label += " " + s.Name
					}
				}
				fmt.Printf("\rneeds you [%s, %s]:\n%s\n  /approve %s  or  /deny %s\n> ", label, e.Status, indent(lastLines(e.Text, 6)), e.Session, e.Session)
			case e.Type == "session.status" && e.Session == m.ID && (e.Status == server.SessExited || e.Status == server.SessLost):
				fmt.Printf("\rthe main session %s: %s\n", e.Status, e.Text)
				stop()
			}
		})
	}()

	in := bufio.NewScanner(os.Stdin)
	lines := make(chan string)
	go func() {
		for in.Scan() {
			lines <- in.Text()
		}
		close(lines)
	}()
	fmt.Print("> ")
	for {
		select {
		case <-ctx.Done():
			fmt.Println()
			return nil
		case line, ok := <-lines:
			if !ok {
				return nil
			}
			line = strings.TrimSpace(line)
			switch {
			case line == "":
			case line == "/quit":
				return nil
			case strings.HasPrefix(line, "/approve ") || strings.HasPrefix(line, "/deny "):
				verb, id, _ := strings.Cut(strings.TrimPrefix(line, "/"), " ")
				var out struct{ Prompt string }
				if err := c.Do("POST", "/sessions/"+strings.TrimSpace(id)+"/"+verb, nil, &out); err != nil {
					fmt.Println("error:", err)
				} else {
					fmt.Printf("%s: %s\n", verb, out.Prompt)
				}
			default:
				if err := c.Do("POST", "/sessions/"+m.ID+"/messages", map[string]string{"text": line}, nil); err != nil {
					fmt.Println("error:", err)
				}
			}
			fmt.Print("> ")
		}
	}
}

// mainSession finds the live main session, or starts one and waits for it.
func mainSession(c *client.Client) (server.Session, error) {
	var agents []struct{ Name, Role string }
	if err := c.Do("GET", "/agents", nil, &agents); err != nil {
		return server.Session{}, err
	}
	name := ""
	for _, a := range agents {
		if a.Role == "main" {
			name = a.Name
		}
	}
	if name == "" {
		return server.Session{}, errors.New("no agent key file has [container] role = \"main\"")
	}
	var ss []server.Session
	if err := c.Do("GET", "/sessions", nil, &ss); err != nil {
		return server.Session{}, err
	}
	for _, s := range ss {
		if s.Agent == name && s.Status != server.SessExited && s.Status != server.SessLost {
			return s, nil
		}
	}
	fmt.Println("starting the main session…")
	// A start can probe both Linux backends. Keep the usual deadlines for
	// follow-up calls and other requests made by this client.
	startClient, startHTTP := *c, *c.HTTP
	startHTTP.Timeout = mainStartRequestTimeout
	startClient.HTTP = &startHTTP
	home, _ := os.UserHomeDir()
	var s server.Session
	if err := startClient.Do("POST", "/sessions", map[string]string{"agent": name, "dir": home, "name": "main"}, &s); err != nil {
		// Automatic recovery or an earlier request may already have won.
		var current []server.Session
		if c.Do("GET", "/sessions", nil, &current) == nil {
			for _, live := range current {
				if live.Agent == name && live.Status != server.SessExited && live.Status != server.SessLost {
					return live, nil
				}
			}
		}
		return s, err
	}
	for deadline := time.Now().Add(90 * time.Second); time.Now().Before(deadline); time.Sleep(time.Second) {
		if err := c.Do("GET", "/sessions/"+s.ID, nil, &s); err != nil {
			return s, err
		}
		switch s.Status {
		case server.SessIdle:
			return s, nil
		case server.SessExited, server.SessLost:
			return s, fmt.Errorf("the main session %s before it was ready; see: switchboard screen %s", s.Status, s.ID)
		}
	}
	return s, fmt.Errorf("the main session is not ready after 90s; see: switchboard screen %s", s.ID)
}

func lastLines(s string, n int) string {
	l := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(l) > n {
		l = l[len(l)-n:]
	}
	return strings.Join(l, "\n")
}
