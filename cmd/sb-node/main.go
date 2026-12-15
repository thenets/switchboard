// Command sb-node is Switchboard's thin layer on a remote machine
// (docs/machines.md §5). The server copies it there over SSH and drives it
// with these commands; the agents in its sessions run `sb-node speak`.
//
//	sb-node version                     print the build version
//	sb-node start [--cap BYTES]         start the daemon if it isn't running
//	sb-node daemon [--cap BYTES]        run the daemon in the foreground
//	sb-node attach                      relay the daemon's protocol over stdio
//	sb-node daemons                     list running daemons (JSON)
//	sb-node speak TEXT...               reply from inside a session
//	sb-node mcp list|tools|call|result   use tools shared with this session
//	sb-node probe [--harness N=CMD]... [--root R]...   read-only look (JSON)
//	sb-node folders --root R...         candidate folders (JSON)
//	sb-node git clone|merge|remove ...  channel clones, with git's safety flags
//	sb-node uninstall [--delete-logs]   stop everything and remove the layer
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"switchboard/internal/client"
	"switchboard/internal/gitsafe"
	"switchboard/internal/mcpcli"
	"switchboard/internal/node"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: sb-node version|start|daemon|attach|daemons|speak|mcp|probe|folders|git|uninstall")
		os.Exit(2)
	}
	l := node.Layout{Base: node.BaseDir()}
	cmd, args := os.Args[1], os.Args[2:]
	var err error
	switch cmd {
	case "version":
		fmt.Println(node.Version)
	case "start":
		err = cmdStart(l, args)
	case "daemon":
		err = cmdDaemon(l, args)
	case "attach":
		err = cmdAttach(l)
	case "daemons":
		err = printJSON(nonNil(node.Daemons(l)))
	case "speak":
		err = cmdSpeak(args)
	case "mcp":
		err = cmdMCP(args)
	case "probe":
		err = cmdProbe(args)
	case "folders":
		roots := multi{}
		fs := flag.NewFlagSet("folders", flag.ExitOnError)
		fs.Var(&roots, "root", "a folder root (repeatable)")
		_ = fs.Parse(args)
		err = printJSON(node.ListFolders(roots))
	case "git":
		err = cmdGit(args)
	case "uninstall":
		err = cmdUninstall(l, args)
	default:
		err = fmt.Errorf("unknown command %q", cmd)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "sb-node:", err)
		os.Exit(1)
	}
}

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(v string) error { *m = append(*m, v); return nil }

func nonNil(d []node.DaemonInfo) []node.DaemonInfo {
	if d == nil {
		return []node.DaemonInfo{}
	}
	return d
}

func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	return enc.Encode(v)
}

func capFlag(fs *flag.FlagSet) *int64 {
	return fs.Int64("cap", node.DefaultCap, "journal bytes kept for the whole machine")
}

// cmdStart makes sure this version's daemon runs, detached from the SSH
// connection, and clears old binaries no daemon uses.
func cmdStart(l node.Layout, args []string) error {
	fs := flag.NewFlagSet("start", flag.ExitOnError)
	capBytes := capFlag(fs)
	_ = fs.Parse(args)
	out := map[string]any{"version": node.Version, "started": false}
	sock := l.Socket(node.Version)
	if r, err := node.Request(sock, &node.Msg{Op: "ping"}, 2*time.Second); err == nil && r.OK {
		out["running"] = true
		pruneBins(l)
		return printJSON(out)
	}
	if err := os.MkdirAll(l.LogDir(), 0o700); err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err := spawnDetached(exe, []string{"daemon", fmt.Sprintf("--cap=%d", *capBytes)}, filepath.Join(l.LogDir(), "sb-node.log")); err != nil {
		return err
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if r, err := node.Request(sock, &node.Msg{Op: "ping"}, time.Second); err == nil && r.OK {
			out["running"], out["started"] = true, true
			pruneBins(l)
			return printJSON(out)
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.New("the daemon did not come up; see " + filepath.Join(l.LogDir(), "sb-node.log"))
}

// pruneBins keeps this version, any version a daemon runs, and the newest
// other one; older folders go (§5.3).
func pruneBins(l node.Layout) {
	entries, err := os.ReadDir(l.BinDir())
	if err != nil {
		return
	}
	running := map[string]bool{node.Version: true}
	for _, d := range node.Daemons(l) {
		running[d.Version] = true
	}
	type bin struct {
		name string
		mod  time.Time
	}
	var others []bin
	for _, e := range entries {
		if !e.IsDir() || running[e.Name()] || strings.HasSuffix(e.Name(), ".tmp") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		others = append(others, bin{e.Name(), info.ModTime()})
	}
	sort.Slice(others, func(i, j int) bool { return others[i].mod.After(others[j].mod) })
	for i, b := range others {
		if i == 0 {
			continue // the one before
		}
		_ = os.RemoveAll(filepath.Join(l.BinDir(), b.name))
	}
}

func cmdDaemon(l node.Layout, args []string) error {
	fs := flag.NewFlagSet("daemon", flag.ExitOnError)
	capBytes := capFlag(fs)
	_ = fs.Parse(args)
	logPath := filepath.Join(l.LogDir(), "sb-node.log")
	if fi, err := os.Stat(logPath); err == nil && fi.Size() > 1<<20 {
		_ = os.Rename(logPath, logPath+".1")
	}
	_ = os.MkdirAll(l.LogDir(), 0o700)
	var w io.Writer = os.Stderr
	if f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		defer f.Close()
		w = f
	}
	d := &node.Daemon{L: l, Version: node.Version, Cap: *capBytes, Log: log.New(w, "", log.LstdFlags)}
	return d.Run()
}

// cmdAttach relays frames between stdio (the SSH channel) and the daemon.
func cmdAttach(l node.Layout) error {
	c, err := net.DialTimeout("unix", l.Socket(node.Version), 5*time.Second)
	if err != nil {
		return fmt.Errorf("no sb-node %s daemon running: %w", node.Version, err)
	}
	defer c.Close()
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(c, os.Stdin); done <- struct{}{} }()
	go func() { _, _ = io.Copy(os.Stdout, c); done <- struct{}{} }()
	<-done
	return nil
}

func cmdSpeak(args []string) error {
	text := strings.TrimSpace(strings.Join(args, " "))
	if text == "" {
		return errors.New(`usage: sb-node speak "short spoken reply"`)
	}
	id, sock := os.Getenv("SWITCHBOARD_SESSION"), os.Getenv("SWITCHBOARD_NODE_SOCK")
	if id == "" || sock == "" {
		return errors.New("SWITCHBOARD_SESSION is not set: speak only works inside a Switchboard session")
	}
	r, err := node.Request(sock, &node.Msg{Op: "speak", Session: id, Text: text}, 10*time.Second)
	if err != nil {
		return err
	}
	if !r.OK {
		return errors.New(r.Error)
	}
	fmt.Println("said.")
	return nil
}

func cmdMCP(args []string) error {
	creds := client.Credentials{
		URL:   os.Getenv("SWITCHBOARD_MCP_URL"),
		Pin:   os.Getenv("SWITCHBOARD_MCP_PIN"),
		Token: os.Getenv("SWITCHBOARD_MCP_TOKEN"),
	}
	if creds.URL == "" || creds.Pin == "" || creds.Token == "" {
		return errors.New("MCP access is unavailable in this remote session")
	}
	u, err := url.Parse(creds.URL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		u.RawQuery != "" || u.ForceQuery || strings.Contains(creds.URL, "#") {
		return errors.New("invalid remote MCP server URL")
	}
	if !strings.HasPrefix(creds.Token, "sba_") {
		return errors.New("remote MCP requires a session credential")
	}
	c, err := client.New(creds)
	if err != nil {
		return err
	}
	return mcpcli.Run(c, args, os.Stdout)
}

func cmdProbe(args []string) error {
	var hs, roots multi
	fs := flag.NewFlagSet("probe", flag.ExitOnError)
	fs.Var(&hs, "harness", "NAME=COMMAND to look for (repeatable)")
	fs.Var(&roots, "root", "a folder root (repeatable)")
	_ = fs.Parse(args)
	m := map[string]string{}
	for _, h := range hs {
		n, c, ok := strings.Cut(h, "=")
		if !ok || n == "" || c == "" {
			return fmt.Errorf("--harness wants NAME=COMMAND, not %q", h)
		}
		m[n] = c
	}
	return printJSON(node.RunProbe(m, roots))
}

// cmdGit runs a channel's git work on this machine, with the same safety
// flags and throw-away git directory as the server (internal/gitsafe).
//
//	git clone --root R... REPO NAME     clone REPO for channel NAME; prints {"dir","branch"}
//	git merge --root R... REPO DIR BRANCH
//	git remove --root R... REPO DIR BRANCH   delete the clone if nothing would be lost
func cmdGit(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: sb-node git clone|merge|remove ...")
	}
	var roots multi
	fs := flag.NewFlagSet("git", flag.ExitOnError)
	fs.Var(&roots, "root", "a folder root (repeatable)")
	_ = fs.Parse(args[1:])
	pos := fs.Args()
	check := func(paths ...string) error {
		for _, p := range paths {
			if _, err := node.CheckDir(roots, p); err != nil {
				return err
			}
		}
		return nil
	}
	switch args[0] {
	case "clone":
		if len(pos) != 2 {
			return errors.New("usage: sb-node git clone --root R REPO NAME")
		}
		repo := pos[0]
		if err := check(repo); err != nil {
			return err
		}
		if !gitsafe.IsRepo(repo) {
			return printJSON(map[string]string{"dir": repo, "branch": ""})
		}
		dir, err := node.ChannelClone(roots, repo, pos[1])
		if err != nil {
			return err
		}
		branch := "sb/" + pos[1]
		if err := gitsafe.Clone(repo, dir, branch); err != nil {
			return err
		}
		return printJSON(map[string]string{"dir": dir, "branch": branch})
	case "merge":
		if len(pos) != 3 {
			return errors.New("usage: sb-node git merge --root R REPO DIR BRANCH")
		}
		if err := check(pos[0], pos[1]); err != nil {
			return err
		}
		out, err := gitsafe.Merge(pos[0], pos[1], pos[2])
		if err != nil {
			return err
		}
		return printJSON(map[string]string{"result": out})
	case "remove":
		if len(pos) != 3 {
			return errors.New("usage: sb-node git remove --root R REPO DIR BRANCH")
		}
		if err := check(pos[0], pos[1]); err != nil {
			return err
		}
		why, err := gitsafe.Removable(pos[0], pos[1], pos[2])
		if err != nil {
			return err
		}
		if why == "" {
			if err := os.RemoveAll(pos[1]); err != nil {
				return err
			}
		}
		return printJSON(map[string]string{"why": why})
	}
	return fmt.Errorf("unknown git command %q", args[0])
}

// cmdUninstall stops every daemon (and so every session), then removes the
// binaries and sockets; with --delete-logs, the whole folder.
func cmdUninstall(l node.Layout, args []string) error {
	fs := flag.NewFlagSet("uninstall", flag.ExitOnError)
	logs := fs.Bool("delete-logs", false, "also delete the sessions' journals and logs")
	_ = fs.Parse(args)
	socks, _ := filepath.Glob(filepath.Join(l.RunDir(), "sb-node-*.sock"))
	for _, s := range socks {
		_, _ = node.Request(s, &node.Msg{Op: "shutdown"}, 15*time.Second)
	}
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) && len(node.Daemons(l)) > 0 {
		time.Sleep(200 * time.Millisecond)
	}
	removeTask()
	if *logs {
		return os.RemoveAll(l.Base)
	}
	if err := os.RemoveAll(l.BinDir()); err != nil {
		return err
	}
	return os.RemoveAll(l.RunDir())
}
