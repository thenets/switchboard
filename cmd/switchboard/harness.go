package main

// Harnesses: which coding agents each machine has, whether they are
// signed in there, and the default (docs/harnesses.md).

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"strings"
	"text/tabwriter"

	"switchboard/internal/server"
)

func cmdHarnesses(args []string) error {
	fs := flag.NewFlagSet("harnesses", flag.ExitOnError)
	machine := fs.String("machine", "", `one machine ("this" for this server)`)
	asJSON := fs.Bool("json", false, "print an array of machines and their harnesses")
	parse(fs, args)
	var all []server.MachineHarnesses
	c := api()
	if *machine != "" {
		var one server.MachineHarnesses
		if err := c.Do("GET", "/harnesses?machine="+url.QueryEscape(*machine), nil, &one); err != nil {
			return err
		}
		all = []server.MachineHarnesses{one}
	} else if err := c.Do("GET", "/harnesses", nil, &all); err != nil {
		return err
	}
	if *asJSON {
		return json.NewEncoder(os.Stdout).Encode(all)
	}
	printHarnesses(os.Stdout, all)
	return nil
}

func printHarnesses(w *os.File, all []server.MachineHarnesses) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "MACHINE\tISOLATION\tHARNESS\tINSTALLED\tSIGNED IN\tREADY\tDEFAULT")
	var notes []string
	for _, m := range all {
		for _, h := range m.Harnesses {
			inst := "no"
			if h.Installed {
				inst = "yes"
				if h.Version != "" {
					inst = h.Version
				}
			}
			ready, def := "no", ""
			if h.Ready {
				ready = "yes"
			}
			if h.Default {
				def = "default"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s (%s)\t%s\t%s\t%s\t%s\n", m.Name, dash(m.Isolation), h.Display, h.Name, inst, h.SignedIn, ready, def)
			if h.Message != "" {
				notes = append(notes, fmt.Sprintf("%s, %s: %s", m.Name, h.Display, h.Message))
			}
		}
	}
	_ = tw.Flush()
	for _, n := range notes {
		fmt.Fprintln(w, "\n"+n)
	}
}

// machinesDefault: switchboard machines default NAME [HARNESS]. NAME
// "this" is this server; no HARNESS shows the current one, "-" clears it.
func machinesDefault(args []string) error {
	if len(args) < 1 || len(args) > 2 {
		return errors.New(`usage: switchboard machines default NAME|this [HARNESS|-]`)
	}
	c := api()
	if len(args) == 1 {
		var one server.MachineHarnesses
		if err := c.Do("GET", "/harnesses?machine="+url.QueryEscape(args[0]), nil, &one); err != nil {
			return err
		}
		fmt.Printf("%s: default harness %s\n", one.Name, one.Default)
		return nil
	}
	h := args[1]
	if h == "-" {
		h = ""
	}
	var out map[string]string
	if err := c.Do("POST", "/machines/"+url.PathEscape(args[0])+"/default-harness", map[string]string{"harness": h}, &out); err != nil {
		return err
	}
	fmt.Printf("%s: default harness %s\n", args[0], out["default"])
	return nil
}

// startBody is what start sends: the harness positional or --harness, or
// neither (the machine's default).
func startBody(pos []string, harness, dir, name, machine string) (map[string]string, error) {
	if len(pos) > 1 {
		return nil, errors.New("usage: switchboard start [HARNESS] [--harness H] [--dir DIR] [--name NAME] [--machine M]")
	}
	agentName := strings.TrimSpace(harness)
	if len(pos) == 1 {
		if agentName != "" && agentName != pos[0] {
			return nil, fmt.Errorf("two harnesses named: %q and --harness %q", pos[0], harness)
		}
		agentName = pos[0]
	}
	return map[string]string{"agent": agentName, "dir": dir, "name": name, "machine": machine}, nil
}

func machineName(name string) string {
	if name == "" {
		return server.ThisServer
	}
	return name
}
