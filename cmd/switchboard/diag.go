package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	"switchboard/internal/diag"
)

// cmdDiag prints the voice diagnostics timeline: the app's events and the
// server's own, merged and sorted by time, one line each
// (docs/diagnostics.md). It reads <state>/diag on this Mac directly.
func cmdDiag(args []string) error {
	fs := flag.NewFlagSet("diag", flag.ContinueOnError)
	client := fs.String("client", "", "one device's events (its paired name), with the server's; \"server\" for the server's alone")
	since := fs.String("since", "30m", "how far back: a duration (10m, 2h) or a time (RFC 3339); \"all\" for everything kept")
	conv := fs.String("conv", "", "one voice conversation (its id, as conv.start shows it)")
	follow := fs.Bool("follow", false, "keep printing new events as they arrive")
	state := fs.String("state", defaultStateDir(), "the server's state directory")
	utc := fs.Bool("utc", false, "print times in UTC")
	if err := fs.Parse(args); err != nil {
		return err
	}
	from, err := parseSince(*since, time.Now())
	if err != nil {
		return err
	}
	loc := time.Local
	if *utc {
		loc = time.UTC
	}
	f := diag.Filter{Client: *client, Since: from, Conv: *conv}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	return runDiag(ctx, os.Stdout, filepath.Join(*state, "diag"), f, *follow, loc, time.Second)
}

func parseSince(v string, now time.Time) (time.Time, error) {
	if v == "" || v == "all" {
		return time.Time{}, nil
	}
	if d, err := time.ParseDuration(v); err == nil {
		return now.Add(-d), nil
	}
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return t, nil
	}
	return time.Time{}, fmt.Errorf("--since %q: want a duration like 10m or an RFC 3339 time", v)
}

// runDiag prints what is there, then (follow) what arrives, every poll.
// The filter is worked out on everything read so far, so a server event
// about one of a conversation's tasks shows even when it comes later. A
// new event that sorts before what was printed (a late upload from the
// phone) is printed when it arrives.
func runDiag(ctx context.Context, w io.Writer, root string, f diag.Filter, follow bool, loc *time.Location, poll time.Duration) error {
	r := diag.NewReader(root)
	var all []diag.Event
	for first := true; ; first = false {
		evs, err := r.Poll(f.Since)
		if err != nil {
			return err
		}
		all = append(all, evs...)
		out := diag.Merge(all, f)
		if !first {
			out = onlyNew(out, evs)
		} else if len(out) == 0 && !follow {
			fmt.Fprintln(w, "no diagnostics in", root, "for that filter")
		}
		for _, e := range out {
			fmt.Fprintln(w, diag.Format(e, loc))
		}
		if !follow {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(poll):
		}
	}
}

// onlyNew keeps the merged events that came in this poll.
func onlyNew(merged, fresh []diag.Event) []diag.Event {
	in := map[int]bool{}
	for _, e := range fresh {
		in[e.Seq()] = true
	}
	var out []diag.Event
	for _, e := range merged {
		if in[e.Seq()] {
			out = append(out, e)
		}
	}
	return out
}
