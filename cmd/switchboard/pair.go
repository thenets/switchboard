package main

import (
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"rsc.io/qr"

	"switchboard/internal/auth"
	"switchboard/internal/client"
	"switchboard/internal/tlsx"
)

// A pairing link carries all a new client needs: where the server is, the
// key it must have (so the first connection is already authenticated), and
// a one-time code to trade for a token. It is shown as a QR code for the
// iPhone and as text for `switchboard join`.
const pairScheme = "switchboard"

func pairLink(serverURL, pin, code string) string {
	q := url.Values{"url": {serverURL}, "pin": {pin}, "code": {code}}
	return pairScheme + "://pair?" + q.Encode()
}

func parsePairLink(link string) (serverURL, pin, code string, err error) {
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil || u.Scheme != pairScheme || u.Host != "pair" {
		return "", "", "", fmt.Errorf("not a pairing link (it starts with %s://pair?): %q", pairScheme, link)
	}
	q := u.Query()
	serverURL, pin, code = q.Get("url"), q.Get("pin"), q.Get("code")
	if serverURL == "" || pin == "" || code == "" {
		return "", "", "", errors.New("pairing link is missing url, pin or code")
	}
	return serverURL, pin, code, nil
}

func cmdPair(args []string) error {
	fs := flag.NewFlagSet("pair", flag.ExitOnError)
	name := fs.String("name", "iPhone", "name for the new client")
	role := fs.String("role", string(auth.Owner), "owner (full control) or main (the main session: no prompts, no stop)")
	at := fs.String("url", "", "address the new client should use (default: the server's first LAN address)")
	_ = parse(fs, args)

	var out struct {
		Code    string
		Expires time.Time
		URLs    []string
		Pin     string
	}
	c := api()
	if err := c.Do("POST", "/pair", map[string]string{"name": *name, "role": *role}, &out); err != nil {
		return err
	}
	target := *at
	if target == "" && len(out.URLs) > 0 {
		target = out.URLs[0]
	}
	if target == "" {
		target = c.Base
		fmt.Fprintln(os.Stderr, "note: the server listens on this Mac only; restart it with --lan for the iPhone")
	}
	link := pairLink(target, out.Pin, out.Code)
	if err := printQR(link); err != nil {
		return err
	}
	fmt.Printf("\nScan this with the Switchboard app (or paste the link into it):\n  %s\n\n", link)
	fmt.Printf("Pairs one %s client named %q with %s.\n", *role, *name, target)
	fmt.Printf("Server key %s. The code works once, until %s.\n", tlsx.Short(out.Pin), out.Expires.Local().Format("15:04"))
	if len(out.URLs) > 1 {
		fmt.Printf("Other addresses (--url): %s\n", strings.Join(out.URLs[1:], ", "))
	}
	return nil
}

func cmdJoin(args []string) error {
	fs := flag.NewFlagSet("join", flag.ExitOnError)
	name := fs.String("name", "", "name for this client (default: the name the code was made with)")
	cfg := fs.String("config", clientConfigPath(), "where to save the credentials")
	pos := parse(fs, args)
	if err := need(pos, 1, "join PAIRING-LINK [--name NAME]"); err != nil {
		return err
	}
	serverURL, pin, code, err := parsePairLink(pos[0])
	if err != nil {
		return err
	}
	c, err := client.New(client.Credentials{URL: serverURL, Pin: pin})
	if err != nil {
		return err
	}
	var out struct {
		Token  string
		Device auth.Device
	}
	if err := c.Do("POST", "/pair/claim", map[string]string{"code": code, "name": *name}, &out); err != nil {
		return err
	}
	if err := client.SaveCredentials(*cfg, client.Credentials{URL: serverURL, Pin: pin, Token: out.Token}); err != nil {
		return err
	}
	fmt.Printf("paired as %s %q (%s); credentials in %s\n", out.Device.Role, out.Device.Name, out.Device.ID, *cfg)
	return nil
}

func cmdDevices() error {
	var ds []auth.Device
	if err := api().Do("GET", "/devices", nil, &ds); err != nil {
		return err
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "DEVICE\tNAME\tROLE\tPAIRED\tLAST SEEN")
	for _, d := range ds {
		seen := "-"
		if !d.LastSeen.IsZero() {
			seen = d.LastSeen.Local().Format("2006-01-02 15:04")
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", d.ID, d.Name, d.Role, d.Created.Local().Format("2006-01-02 15:04"), seen)
	}
	return tw.Flush()
}

func cmdRevoke(args []string) error {
	if err := need(args, 1, "revoke DEVICE"); err != nil {
		return err
	}
	if err := api().Do("DELETE", "/devices/"+args[0], nil, nil); err != nil {
		return err
	}
	fmt.Println("revoked")
	return nil
}

// printQR draws text as a QR code with half-block characters, two modules
// per line, white on black with explicit colours so it scans on light and
// dark terminals alike.
func printQR(text string) error {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return err
	}
	const quiet = 2
	n := code.Size
	light := func(x, y int) bool {
		if x < 0 || y < 0 || x >= n || y >= n {
			return true
		}
		return !code.Black(x, y)
	}
	var b strings.Builder
	for y := -quiet; y < n+quiet; y += 2 {
		b.WriteString("\x1b[97;40m")
		for x := -quiet; x < n+quiet; x++ {
			top, bottom := light(x, y), light(x, y+1)
			switch {
			case top && bottom:
				b.WriteString("█")
			case top:
				b.WriteString("▀")
			case bottom:
				b.WriteString("▄")
			default:
				b.WriteString(" ")
			}
		}
		b.WriteString("\x1b[0m\n")
	}
	_, err = os.Stdout.WriteString(b.String())
	return err
}
