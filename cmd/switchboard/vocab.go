package main

import (
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"strings"
	"text/tabwriter"

	"switchboard/internal/server"
)

// cmdVocab: the recognizer's word list of a project (docs/vocab.md).
//
//	vocab [--session S | --channel C | --project P]          the list and its fixes
//	vocab fix [--session S | …] HEARD => MEANT               add a fix by hand
//	vocab forget [--session S | …] HEARD                     drop a fix
func cmdVocab(args []string) error {
	sub := ""
	if len(args) > 0 && (args[0] == "fix" || args[0] == "forget") {
		sub, args = args[0], args[1:]
	}
	fs := flag.NewFlagSet("vocab", flag.ExitOnError)
	session := fs.String("session", "", "a session's project")
	channel := fs.String("channel", "", "a channel's project")
	project := fs.String("project", "", "a project key (a folder, or main)")
	pos := parse(fs, args)
	if *session == "" && *channel == "" && *project == "" {
		*project = "main"
	}
	q := url.Values{}
	for k, v := range map[string]string{"session": *session, "channel": *channel, "project": *project} {
		if v != "" {
			q.Set(k, v)
		}
	}
	c := api()
	switch sub {
	case "fix":
		heard, meant, ok := strings.Cut(strings.Join(pos, " "), "=>")
		if !ok {
			return errors.New(`usage: switchboard vocab fix [--session S|--channel C|--project P] HEARD => MEANT`)
		}
		body := map[string]string{"session": *session, "channel": *channel, "project": *project,
			"heard": strings.TrimSpace(heard), "meant": strings.TrimSpace(meant)}
		if err := c.Do("POST", "/vocab/fixes", body, nil); err != nil {
			return err
		}
		fmt.Printf("%q is now swapped for %q\n", strings.TrimSpace(heard), strings.TrimSpace(meant))
		return nil
	case "forget":
		if len(pos) == 0 {
			return errors.New("usage: switchboard vocab forget [--session S|--channel C|--project P] HEARD")
		}
		q.Set("heard", strings.Join(pos, " "))
		if err := c.Do("DELETE", "/vocab/fixes?"+q.Encode(), nil, nil); err != nil {
			return err
		}
		fmt.Println("forgotten")
		return nil
	}
	if len(pos) > 0 {
		return errors.New("usage: switchboard vocab [fix|forget] [--session S|--channel C|--project P]")
	}
	var l server.VocabList
	if err := c.Do("GET", "/vocab?"+q.Encode(), nil, &l); err != nil {
		return err
	}
	fmt.Printf("%s: version %d, %d words\n%s\n", l.Project, l.Version, len(l.Words), strings.Join(l.Words, ", "))
	if len(l.Pairs) == 0 {
		return nil
	}
	fmt.Println()
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "HEARD\tMEANT\tFROM\tSEEN\tSWAPPED")
	for _, p := range l.Pairs {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%v\n", p.Heard, p.Meant, p.Source, p.Count, p.Active())
	}
	return tw.Flush()
}
