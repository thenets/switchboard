package main

import (
	"flag"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"switchboard/internal/server"
)

// The main session's action requests and its direct actions
// (docs/contract.md, "What the main session can do").

// cmdRequest: `request KIND TARGET [--why W]` files a request (main
// session); `request withdraw ID` drops one of its own.
func cmdRequest(args []string) error {
	fs := flag.NewFlagSet("request", flag.ExitOnError)
	why := fs.String("why", "", "one line: why (Luiz sees it on the confirmation)")
	pos := parse(fs, args)
	if len(pos) == 2 && pos[0] == "withdraw" {
		var r server.ActionRequest
		if err := api().Do("POST", "/requests/"+url.PathEscape(pos[1])+"/withdraw", nil, &r); err != nil {
			return err
		}
		fmt.Printf("withdrew %s: %s\n", r.ID, r.Title)
		return nil
	}
	if err := need(pos, 2, "request channel.archive|channel.delete|channel.stop|task.cancel|schedule.delete TARGET [--why W]\n       switchboard request withdraw REQUEST"); err != nil {
		return err
	}
	var out struct {
		Request server.ActionRequest
		Filed   bool
	}
	body := map[string]string{"kind": server.NormalizeActionKind(pos[0]), "target": pos[1], "why": *why}
	if err := api().Do("POST", "/requests", body, &out); err != nil {
		return err
	}
	if out.Filed {
		fmt.Printf("asked Luiz (%s): %s Nothing happens until he approves.\n", out.Request.ID, out.Request.Title)
	} else {
		fmt.Printf("the same request already waits for Luiz (%s): %s Nothing new was filed.\n", out.Request.ID, out.Request.Title)
	}
	return nil
}

// cmdRequests lists what waits for Luiz; `requests approve|deny ID`
// answers one (owner).
func cmdRequests(args []string) error {
	if len(args) == 2 && (args[0] == "approve" || args[0] == "deny") {
		return answerRequest(args[0], args[1])
	}
	if len(args) >= 3 && (args[0] == "approve-group" || args[0] == "deny-group") {
		return answerProjectReview(args)
	}
	if len(args) != 0 {
		return fmt.Errorf("usage: switchboard requests [approve|deny ID | approve-group|deny-group REVIEW MEMBER... [--remember MEMBER]]")
	}
	var rs []server.ActionRequest
	if err := api().Do("GET", "/requests", nil, &rs); err != nil {
		return err
	}
	if len(rs) == 0 {
		fmt.Println("nothing waits for Luiz")
		return nil
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "REQUEST\tKIND\tASKED\tQUESTION\tWHY\tDETAIL")
	for _, r := range rs {
		detail, why := "", clip(r.Why, 50)
		if r.Kind == server.ActProjectPermission || r.Kind == server.ActProjectReview {
			detail, why = r.Detail, r.Why
			if r.Advisory != nil {
				detail += fmt.Sprintf(" Advisory risk: %s. %s", r.Advisory.Level, r.Advisory.Reason)
			}
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", r.ID, r.Kind, r.Asked.Local().Format("Jan 2 15:04"), r.Title, why, detail)
		for _, m := range r.Members {
			fmt.Fprintf(tw, "  %s\t%s\t\t%s\n", m.ID, m.Tool, m.Target)
		}
		if r.Expires != nil {
			fmt.Fprintf(tw, "  Remembered permissions end with the task or at %s.\n", r.Expires.Local().Format(time.RFC3339))
		}
	}
	return tw.Flush()
}

func answerProjectReview(args []string) error {
	verb := strings.TrimSuffix(args[0], "-group")
	usage := fmt.Errorf("usage: switchboard requests %s REVIEW MEMBER... [--remember MEMBER]", args[0])
	members := args[2:]
	remember := ""
	if len(members) >= 3 && members[len(members)-2] == "--remember" {
		remember = members[len(members)-1]
		members = members[:len(members)-2]
		if verb != "approve" || !slices.Contains(members, remember) {
			return usage
		}
	}
	if strings.HasPrefix(args[1], "-") || slices.ContainsFunc(members, func(member string) bool {
		return member == "" || strings.HasPrefix(member, "-")
	}) {
		return usage
	}
	in := server.ProjectReviewDecision{Members: members, Remember: remember}
	var r server.ActionRequest
	if err := api().Do("POST", "/project-permissions/reviews/"+url.PathEscape(args[1])+"/"+verb, in, &r); err != nil {
		return err
	}
	fmt.Printf("%s: %d project file reads\n", verb, len(r.Members))
	if in.Remember != "" && r.Expires != nil {
		fmt.Printf("Remembered %s until the task ends or at %s. Manage with switchboard project-grants.\n",
			in.Remember, r.Expires.Local().Format(time.RFC3339))
	}
	return nil
}

func answerRequest(verb, id string) error {
	var r server.ActionRequest
	if err := api().Do("POST", "/requests/"+url.PathEscape(id)+"/"+verb, nil, &r); err != nil {
		return err
	}
	fmt.Printf("%s: %s\n", verb, r.Title)
	return nil
}

// cmdRename: `rename SESSION TITLE...` names a session ("" hands it back
// to the model).
func cmdRename(args []string) error {
	if err := need(args, 1, "rename SESSION TITLE..."); err != nil {
		return err
	}
	var sess server.Session
	title := strings.Join(args[1:], " ")
	if err := api().Do("POST", "/sessions/"+url.PathEscape(args[0])+"/title", map[string]string{"title": title}, &sess); err != nil {
		return err
	}
	if sess.Title == "" {
		fmt.Printf("%s: its title is the model's again\n", sess.ID)
	} else {
		fmt.Printf("%s is now called %q\n", sess.ID, sess.Title)
	}
	return nil
}

// cmdWithdraw: `withdraw SESSION` drops a worker start the main session
// asked for and Luiz has not answered.
func cmdWithdraw(args []string) error {
	if err := need(args, 1, "withdraw SESSION"); err != nil {
		return err
	}
	var sess server.Session
	if err := api().Do("POST", "/sessions/"+url.PathEscape(args[0])+"/withdraw", nil, &sess); err != nil {
		return err
	}
	fmt.Printf("withdrew the start of %s (%s)\n", firstNonEmpty(sess.Name, sess.ID), sess.ID)
	return nil
}

// cmdCancel: `cancel TASK` (Luiz) ends a queued or running task.
func cmdCancel(args []string) error {
	if err := need(args, 1, "cancel TASK"); err != nil {
		return err
	}
	var t server.Task
	if err := api().Do("POST", "/tasks/"+url.PathEscape(args[0])+"/cancel", nil, &t); err != nil {
		return err
	}
	fmt.Printf("cancelled %s\n", t.ID)
	return nil
}

// channelAction runs `channel rename|topic|withdraw`.
func channelAction(sub string, args []string) error {
	esc := url.PathEscape
	var ch server.Channel
	switch sub {
	case "rename":
		if err := need(args, 2, "channel rename CHANNEL NEW-NAME"); err != nil {
			return err
		}
		if err := api().Do("POST", "/channels/"+esc(args[0])+"/rename", map[string]string{"name": args[1]}, &ch); err != nil {
			return err
		}
		fmt.Printf("channel %s is now %s\n", args[0], ch.Name)
	case "topic":
		if err := need(args, 1, "channel topic CHANNEL TEXT..."); err != nil {
			return err
		}
		if err := api().Do("POST", "/channels/"+esc(args[0])+"/topic", map[string]string{"topic": strings.Join(args[1:], " ")}, &ch); err != nil {
			return err
		}
		fmt.Printf("channel %s: topic %q\n", ch.Name, ch.Topic)
	case "withdraw":
		if err := need(args, 1, "channel withdraw CHANNEL"); err != nil {
			return err
		}
		if err := api().Do("POST", "/channels/"+esc(args[0])+"/withdraw", nil, &ch); err != nil {
			return err
		}
		fmt.Printf("withdrew the request for channel %s; nothing was made on disk\n", ch.Name)
	}
	return nil
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
