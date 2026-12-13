package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"switchboard/internal/client"
	"switchboard/internal/server"
	"switchboard/internal/tlsx"
)

// cmdCert is `switchboard cert rotate [--yes]` (docs/security.md).
func cmdCert(args []string) error {
	if len(args) == 0 || args[0] != "rotate" {
		return errors.New("usage: switchboard cert rotate [--yes]")
	}
	fs := flag.NewFlagSet("cert rotate", flag.ExitOnError)
	yes := fs.Bool("yes", false, "do not ask")
	_ = fs.Parse(args[1:])
	return certRotate(api(), clientConfigPath(), os.Stdin, os.Stdout, *yes)
}

// certRotate asks the server for a new TLS key, then gives this CLI's
// credentials file the new pin (the answer came over the old, pinned
// connection, so it is the server's word).
func certRotate(c *client.Client, cfgPath string, in io.Reader, out io.Writer, yes bool) error {
	if !yes {
		fmt.Fprint(out, `Rotate the server's TLS key?

  The server makes a new key and certificate and serves them at once. Every
  paired iPhone and every other client is unpaired and must pair again
  (switchboard pair, then scan the code): their old pairing stops working
  now, and the iPhone shows "server certificate changed". This CLI and the
  running main session get the new key.

Rotate? [y/N] `)
		a, _ := bufio.NewReader(in).ReadString('\n')
		if a = strings.TrimSpace(a); a != "y" && a != "Y" && a != "yes" {
			return errors.New("not rotated")
		}
	}
	var r server.Rotated
	if err := c.Do("POST", "/tls/rotate", nil, &r); err != nil {
		return err
	}
	if r.Pin == "" {
		return errors.New("the server answered no new key")
	}
	if os.Getenv("SWITCHBOARD_PIN") != "" {
		fmt.Fprintln(out, "note: $SWITCHBOARD_PIN is set; it overrides the new pin until you change it")
	}
	if err := client.SetPin(cfgPath, r.Pin); err != nil {
		fmt.Fprintf(out, "warning: could not save the new pin in %s: %v\n", cfgPath, err)
	}
	fmt.Fprintf(out, "\nNew server key %s.\n", tlsx.Short(r.Pin))
	fmt.Fprintf(out, "%d device(s) unpaired: pair each again with `switchboard pair` (the iPhone: scan the new code).\n", r.Unpaired)
	fmt.Fprintf(out, "Main sessions given the new key: %d. Host agents (--allow-host-agents) started before now keep the old key until they restart.\n", r.MainSessions)
	return nil
}
