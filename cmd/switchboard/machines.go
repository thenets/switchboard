package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"switchboard/internal/machines"
)

const machinesUsage = `usage: switchboard machines suggest|add|trust|ls|check|ack|default|isolation|rm ...
  suggest                                hosts from this server's SSH config
  add NAME --host HOST --user USER [--port 22] [--root DIR]...
                                         --request or --enroll (--key FILE | --password)
  trust NAME [--yes]                     show its host key's fingerprint, ask, pin it
  ls                                     name, address, state, agents, warnings
  check NAME                             connect, update sb-node, probe again
  ack NAME WARNING                       acknowledge a warning (W1...)
  isolation this host|container          set where local workers run
  default NAME|this [HARNESS|-]          show or set its default harness
  rm NAME [--stop-sessions --uninstall [--delete-logs | --keep-logs]] [--config-only]
                                         remove it; asks when flags are missing`

func cmdMachines(args []string) error {
	if len(args) == 0 {
		args = []string{"ls"}
	}
	c := api()
	c.HTTP.Timeout = 3 * time.Minute // a check connects and probes
	switch args[0] {
	case "suggest":
		var out []machines.Suggestion
		if err := c.Do("GET", "/machines/suggestions", nil, &out); err != nil {
			return err
		}
		if len(out) == 0 {
			fmt.Println("no hosts in this server's SSH config: type the target with switchboard machines add")
			return nil
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "NAME\tTARGET\tKEY")
		for _, s := range out {
			key := "default"
			if s.IdentityFile != "" {
				key = s.IdentityFile
			}
			fmt.Fprintf(tw, "%s\t%s@%s:%d\t%s\n", s.Name, s.User, s.Host, s.Port, key)
		}
		return tw.Flush()
	case "add":
		return machinesAdd(args[1:])
	case "isolation":
		if len(args) != 3 || args[1] != "this" || (args[2] != "host" && args[2] != "container") {
			return errors.New("usage: switchboard machines isolation this host|container")
		}
		var out struct {
			Isolation string `json:"isolation"`
		}
		if err := c.Do("POST", "/machines/this/isolation", map[string]string{"isolation": args[2]}, &out); err != nil {
			return err
		}
		fmt.Println("this: worker isolation", out.Isolation)
		return nil
	case "default":
		return machinesDefault(args[1:])
	case "trust":
		return machinesTrust(args[1:])
	case "ls", "list":
		var local struct {
			Isolation string `json:"isolation"`
			Default   string `json:"default_harness"`
		}
		if err := c.Do("GET", "/settings", nil, &local); err != nil {
			return err
		}
		fmt.Printf("this: worker isolation %s, default harness %s\n", dash(local.Isolation), dash(local.Default))
		var out []machines.View
		if err := c.Do("GET", "/machines", nil, &out); err != nil {
			return err
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "NAME\tADDRESS\tSTATE\tAGENTS\tDEFAULT\tWARNINGS")
		for _, m := range out {
			warn := "-"
			if m.Unacked > 0 {
				warn = fmt.Sprintf("!%d", m.Unacked)
			}
			agents := strings.Join(m.Agents, ",")
			fmt.Fprintf(tw, "%s\t%s@%s:%d\t%s\t%s\t%s\t%s\n", m.Name, m.User, m.Host, m.Port, m.State, dash(agents), dash(m.DefaultHarness), warn)
		}
		if err := tw.Flush(); err != nil {
			return err
		}
		for _, m := range out {
			for _, w := range m.Warnings {
				if !w.Acked && !w.CantTell {
					fmt.Printf("\n%s: ", m.Name)
					printWarning(w)
				}
			}
		}
		return nil
	case "check":
		if len(args) < 2 {
			return errors.New("usage: switchboard machines check NAME")
		}
		var v machines.View
		if err := c.Do("POST", "/machines/"+args[1]+"/check", nil, &v); err != nil {
			return err
		}
		printMachine(v)
		return nil
	case "ack":
		if len(args) < 3 {
			return errors.New("usage: switchboard machines ack NAME WARNING")
		}
		var v machines.View
		if err := c.Do("POST", "/machines/"+args[1]+"/ack", map[string]string{"id": args[2]}, &v); err != nil {
			return err
		}
		fmt.Printf("%s: %s acknowledged\n", v.Name, args[2])
		return nil
	case "rm", "remove":
		return machinesRemove(args[1:])
	}
	return errors.New(machinesUsage)
}

type multiFlag []string

func (m *multiFlag) String() string     { return strings.Join(*m, ",") }
func (m *multiFlag) Set(v string) error { *m = append(*m, v); return nil }

func machinesAdd(args []string) error {
	fs := flag.NewFlagSet("machines add", flag.ExitOnError)
	host := fs.String("host", "", "address of the machine")
	user := fs.String("user", "", "SSH user")
	port := fs.Int("port", 22, "SSH port")
	key := fs.String("key", "", "absolute existing identity for setup only")
	enroll := fs.Bool("enroll", false, "enroll or migrate this account")
	request := fs.Bool("request", false, "request enrollment from the signing phone")
	password := fs.Bool("password", false, "let ssh prompt on this terminal for setup")
	capMiB := fs.Int64("journal-cap-mib", 0, "sb-node's journal cap on the machine, MiB (default 500)")
	var roots multiFlag
	fs.Var(&roots, "root", "a folder root on the machine sessions may use (repeatable)")
	pos := parse(fs, args)
	if len(pos) != 1 || *host == "" || *user == "" || *enroll == *request {
		return errors.New("usage: switchboard machines add NAME --host HOST --user USER [--port 22] [--root DIR]... (--request | --enroll (--key FILE | --password))")
	}
	req := machines.AddRequest{Name: pos[0], Host: *host, User: *user, Port: *port, Roots: roots, JournalCap: *capMiB << 20}
	if *request {
		if *password || *key != "" || *capMiB != 0 {
			return errors.New("a request accepts only the account, port and roots")
		}
		var out struct{ Request struct{ ID string } }
		if err := api().Do("POST", "/requests", map[string]any{"kind": "machine.enroll", "target": req.Name, "machine": req}, &out); err != nil {
			return err
		}
		fmt.Println("Waiting for the signing iPhone to approve", out.Request.ID)
		return nil
	}
	if (*key != "") == *password || (*key != "" && !filepath.IsAbs(*key)) {
		return errors.New("choose --password or --key with an absolute path")
	}
	c := api()
	var e machines.Enrollment
	if err := c.Do("POST", "/machine-enrollments", req, &e); err != nil {
		return err
	}
	fmt.Printf("Enroll %s as %s@%s (%s), port %d, roots %q\nPhone CA %s\n%s switchboard-%s\nHost fingerprint %s\nCompare with the target console, then type the host fingerprint to confirm: ", e.Name, e.User, e.Host, e.Address, e.Port, e.Roots, e.CA, e.Rule, e.ID, e.Fingerprint)
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil || strings.TrimSpace(line) != e.Fingerprint {
		return errors.New("host fingerprint not confirmed")
	}
	path := "/machine-enrollments/" + e.ID + "/"
	if err = c.Do("POST", path+"confirm", map[string]string{"fingerprint": e.Fingerprint}, nil); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), machines.EnrollmentWindow+time.Minute)
	defer cancel()
	err = e.Setup(ctx, *key, func() error { return c.Do("POST", path+"apply", struct{}{}, nil) }, func(added bool) error {
		var receipt struct{ Committed bool }
		err := c.Do("POST", path+"commit", map[string]bool{"added": added}, &receipt)
		if err == nil && receipt.Committed {
			return nil
		}
		if resolveErr := c.Do("POST", path+"resolve", struct{}{}, &receipt); resolveErr != nil {
			return machines.ErrUnknownCommit
		}
		if receipt.Committed {
			return nil
		}
		if err == nil {
			return errors.New("enrollment was not committed")
		}
		return err
	})
	if err != nil {
		if !errors.Is(err, machines.ErrTrustUncertain) {
			_ = c.Do("POST", path+"rollback", struct{}{}, nil)
		}
		return err
	}
	fmt.Println("Enrolled", e.Name, "using the phone CA. Check node and harness status with switchboard machines check", e.Name)
	return nil
}

func machinesTrust(args []string) error {
	fs := flag.NewFlagSet("machines trust", flag.ExitOnError)
	yes := fs.Bool("yes", false, "trust without asking (only after checking the fingerprint)")
	pos := parse(fs, args)
	if len(pos) < 1 {
		return errors.New("usage: switchboard machines trust NAME [--yes]")
	}
	c := api()
	var v machines.View
	if err := c.Do("GET", "/machines/"+pos[0], nil, &v); err != nil {
		return err
	}
	if v.PendingFingerprint == "" {
		// Fetch it now (the server scans it and says what it is).
		err := c.Do("POST", "/machines/"+pos[0]+"/trust", map[string]string{"fingerprint": ""}, &v)
		if err == nil {
			fmt.Printf("%s: its host key is already trusted (%s)\n", v.Name, v.Fingerprint)
			return nil
		}
		v = machines.View{}
		if err := c.Do("GET", "/machines/"+pos[0], nil, &v); err != nil || v.PendingFingerprint == "" {
			return fmt.Errorf("could not fetch the host key of %s", pos[0])
		}
	}
	if v.Fingerprint != "" {
		fmt.Println("The machine's identity changed: a reinstall, or someone in the middle. Connection stopped.")
		fmt.Printf("  trusted: %s\n  now:     %s\n", v.Fingerprint, v.PendingFingerprint)
	} else {
		fmt.Println("Check that this fingerprint is the machine's before you trust it.")
		fmt.Printf("  %s\n", v.PendingFingerprint)
	}
	if !*yes {
		fmt.Printf("Trust it for %s? [y/N] ", v.Name)
		if !answerYes() {
			return errors.New("not trusted")
		}
	}
	if err := c.Do("POST", "/machines/"+v.Name+"/trust", map[string]string{"fingerprint": v.PendingFingerprint}, &v); err != nil {
		return err
	}
	fmt.Printf("trusted. connecting to %s…\n", v.Name)
	var now machines.View // fresh: fields left out of the answer must not keep old values
	if err := c.Do("POST", "/machines/"+v.Name+"/check", nil, &now); err != nil {
		return err
	}
	printMachine(now)
	return nil
}

// stdin is read through one buffer: a second reader would miss what the
// first one buffered (answers piped in, several lines at once).
var stdin = bufio.NewReader(os.Stdin)

func answer() string {
	line, _ := stdin.ReadString('\n')
	return strings.ToLower(strings.TrimSpace(line))
}

func answerYes() bool {
	a := answer()
	return a == "y" || a == "yes"
}

func machinesRemove(args []string) error {
	fs := flag.NewFlagSet("machines rm", flag.ExitOnError)
	stop := fs.Bool("stop-sessions", false, "stop all sessions there (with --uninstall)")
	uninstall := fs.Bool("uninstall", false, "stop its sessions and uninstall Switchboard's layer there")
	configOnly := fs.Bool("config-only", false, "leave everything on the machine as it is")
	deleteLogs := fs.Bool("delete-logs", false, "with --uninstall: delete the session logs there too")
	keepLogs := fs.Bool("keep-logs", false, "with --uninstall: keep the session logs there")
	pos := parse(fs, args)
	if len(pos) < 1 {
		return errors.New("usage: switchboard machines rm NAME [--stop-sessions --uninstall [--delete-logs]]")
	}
	name := pos[0]
	un := *stop || *uninstall
	if !un && !*configOnly {
		fmt.Printf("Also stop all sessions on %s and uninstall Switchboard's layer there? [y/N] ", name)
		un = answerYes()
	}
	del := *deleteLogs
	if un && !*deleteLogs && !*keepLogs {
		fmt.Printf("Keep the session logs on %s, or delete them? [keep/delete] ", name)
		del = answer() == "delete"
	}
	q := url.Values{"uninstall": {"0"}}
	if un {
		q.Set("uninstall", "1")
		q.Set("logs", "keep")
		if del {
			q.Set("logs", "delete")
		}
	}
	if err := api().Do("DELETE", "/machines/"+name+"?"+q.Encode(), nil, nil); err != nil {
		return err
	}
	switch {
	case !un:
		fmt.Printf("removed %s from this server; everything on it is left running and in place\n", name)
	case del:
		fmt.Printf("removed %s: its sessions stopped and Switchboard's folder deleted there\n", name)
	default:
		fmt.Printf("removed %s: its sessions stopped and Switchboard's layer uninstalled (logs kept there)\n", name)
	}
	return nil
}

// printWarning prints one warning; a fix goes on its own line, with no
// prompt characters, so it pastes cleanly (§8.1).
func printWarning(w machines.Warning) {
	mark := "!"
	if w.CantTell {
		mark = "?"
	}
	acked := ""
	if w.Acked {
		acked = " (acknowledged)"
	}
	fmt.Printf("%s %s %s%s\n", mark, w.ID, w.Text, acked)
	if w.Fix != "" {
		fmt.Printf("\n%s\n\n", w.Fix)
	}
}

func printMachine(v machines.View) {
	fmt.Printf("%s  %s@%s:%d  %s", v.Name, v.User, v.Host, v.Port, v.State)
	if v.Reason != "" {
		fmt.Printf(" (%s)", v.Reason)
	}
	fmt.Println()
	if v.OS != "" {
		fmt.Printf("  %s/%s, sb-node %s, git: %v\n", v.OS, v.Arch, dash(v.NodeVersion), v.Git)
	}
	if v.State == machines.StateKeyRefused {
		fmt.Printf("\nAdd this line to %s for %s on %s:\n\n%s\n\n", v.AuthorizedKeys, v.User, v.Host, v.PublicKey)
	}
	if len(v.Roots) > 0 {
		fmt.Printf("  roots: %s\n", strings.Join(v.Roots, ", "))
	}
	for _, h := range v.Harnesses {
		if h.Found && h.Message == "" {
			fmt.Printf("  %s: %s\n", h.Display, dash(h.Version))
		} else if h.Message != "" {
			fmt.Printf("  %s", h.Message)
			if h.Link != "" {
				fmt.Printf(" %s", h.Link)
			}
			fmt.Println()
		}
	}
	for _, w := range v.Warnings {
		printWarning(w)
	}
}
