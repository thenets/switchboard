package main

// Retention's commands (docs/production.md, step 3): the hidden
// `pipe-log` that tmux pipes a terminal into, and `prune --dry-run`.

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"switchboard/internal/agent"
	"switchboard/internal/fsutil"
	"switchboard/internal/redact"
	"switchboard/internal/server"
)

// cmdPipeLog copies stdin into FILE, rotating it to FILE.1 at --max bytes.
// tmux runs it (`pipe-pane`) for each local session; nobody else does.
func cmdPipeLog(args []string) error {
	fs := flag.NewFlagSet("pipe-log", flag.ContinueOnError)
	maxFlag := fs.String("max", "5MB", "rotate at this size (bytes, or with KB/MB/GB)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("usage: switchboard pipe-log --max 5MB FILE")
	}
	limit, err := parseSize(*maxFlag)
	if err != nil {
		return err
	}
	pipeLog(os.Stdin, &fsutil.CappedFile{Path: fs.Arg(0), Max: limit, Keep: 1})
	return nil
}

// pipeLog copies r into w until r ends. It never stops reading: a write
// that fails is dropped (the file is tried again on the next one), so the
// terminal writing into r is never held up.
func pipeLog(r io.Reader, w *fsutil.CappedFile) {
	defer w.Close()
	var filter redact.Stream
	buf := make([]byte, 32*1024)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			_, _ = w.Write([]byte(filter.Filter(string(buf[:n]))))
		}
		if err != nil {
			return
		}
	}
}

// parseSize reads 5242880, 512KB, 5MB or 1GB (powers of 1024).
func parseSize(v string) (int64, error) {
	s := strings.ToUpper(strings.TrimSpace(v))
	mult := int64(1)
	for _, u := range []struct {
		suffix string
		m      int64
	}{{"GB", 1 << 30}, {"MB", 1 << 20}, {"KB", 1 << 10}, {"B", 1}} {
		if strings.HasSuffix(s, u.suffix) {
			s, mult = strings.TrimSuffix(s, u.suffix), u.m
			break
		}
	}
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("bad size %q", v)
	}
	return n * mult, nil
}

// cmdPrune says what the server's next pruning pass would remove. It only
// reads the state folder; the server itself prunes, hourly.
func cmdPrune(args []string) error {
	fs := flag.NewFlagSet("prune", flag.ContinueOnError)
	dry := fs.Bool("dry-run", false, "print what the next pass would remove, change nothing")
	state := fs.String("state", defaultStateDir(), "the server's state directory")
	agentsDir := fs.String("agents", filepath.Join(configDir(), "agents"), "extra agent key files")
	days := fs.Int("days", -1, "retention in days (default: the server's retention_days setting)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if !*dry {
		return errors.New("the server prunes by itself, once an hour (docs/production.md, step 3); `switchboard prune --dry-run` shows what it would remove")
	}
	defs, err := agent.LoadAll(*agentsDir)
	if err != nil {
		return err
	}
	rep, err := server.DryRunPrune(*state, defs, *days, time.Now())
	if err != nil {
		return err
	}
	printPruneReport(os.Stdout, *state, rep)
	return nil
}

func printPruneReport(w io.Writer, state string, rep server.PruneReport) {
	if rep.Days == 0 {
		fmt.Fprintln(w, "retention_days is 0: nothing is pruned.")
		return
	}
	fmt.Fprintf(w, "Dry run on %s: retention %d days, sessions that ended before %s.\n\n",
		state, rep.Days, rep.Cutoff.Local().Format("2006-01-02 15:04"))
	fmt.Fprintf(w, "Sessions to remove (%d):\n", len(rep.Sessions))
	for _, s := range rep.Sessions {
		what := s.Title
		if what == "" {
			what = s.Name
		}
		where := ""
		if s.Channel != "" {
			where = " channel " + s.Channel
		}
		fmt.Fprintf(w, "  %s  %-8s %-7s ended %s (%s ago)%s  %d tasks  %s  %s\n", s.ID, s.Agent, s.Status,
			s.Ended.Local().Format("2006-01-02 15:04"), ago(time.Since(s.Ended)), where, s.Tasks, mb(s.Bytes), what)
	}
	fmt.Fprintf(w, "\nTasks to archive into tasks-archive.jsonl: %d\n", rep.Tasks)
	fmt.Fprintf(w, "\nOrphan session folders to remove (%d):\n", len(rep.Orphans))
	for _, o := range rep.Orphans {
		fmt.Fprintf(w, "  %s  %s\n", o.Path, mb(o.Bytes))
	}
	fmt.Fprintf(w, "\nFreed: %s\n", mb(rep.Freed))
	if len(rep.OverCap) > 0 {
		fmt.Fprintf(w, "\nLogs over their cap (rotated on their next write):\n")
		for _, o := range rep.OverCap {
			fmt.Fprintf(w, "  %s  %s\n", o.Path, mb(o.Bytes))
		}
	}
}

func mb(n int64) string { return fmt.Sprintf("%.1f MB", float64(n)/(1<<20)) }

func ago(d time.Duration) string {
	if d >= 48*time.Hour {
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
	return fmt.Sprintf("%dh", int(d.Hours()))
}
