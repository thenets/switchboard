package main

// The server's own life (docs/production.md, step 1a): `switchboard version`,
// `switchboard health`, and serve's graceful stop.

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"switchboard/internal/server"
	"switchboard/internal/version"
)

// gracefulStop ends serve: stop (the signal context's cancel) ends the
// watcher loop and gives SIGINT/SIGTERM back their default, so a second
// one quits at once; then srv.Shutdown tells the SSE clients, lets the
// requests and the pass in flight finish and saves the registry, within
// server.ShutdownTimeout. Sessions keep running. failed is a listener's
// error that brought it here (nil: a signal).
func gracefulStop(srv *server.Server, stop func(), servers []*http.Server, runDone <-chan struct{}, failed error) error {
	stop()
	fmt.Fprintf(os.Stderr, "switchboard: stopping (up to %s; sessions keep running; a second Ctrl-C quits at once)\n", server.ShutdownTimeout)
	sctx, cancel := context.WithTimeout(context.Background(), server.ShutdownTimeout)
	defer cancel()
	start := time.Now()
	if err := srv.Shutdown(sctx, servers, runDone); err != nil {
		fmt.Fprintln(os.Stderr, "switchboard: stopped with loose ends:", err)
	} else {
		fmt.Fprintf(os.Stderr, "switchboard: stopped cleanly in %s\n", time.Since(start).Round(time.Millisecond))
	}
	return failed
}

// listenersCheck: every address serve listens on still serves.
func listenersCheck(addrs []string, up []atomic.Bool) server.Check {
	var down []string
	for i, a := range addrs {
		if !up[i].Load() {
			down = append(down, a)
		}
	}
	if len(down) > 0 {
		return server.Check{Name: "listeners", Detail: "not serving: " + strings.Join(down, ", "), Value: len(addrs) - len(down)}
	}
	return server.Check{Name: "listeners", OK: true, Detail: strings.Join(addrs, ", "), Value: len(addrs)}
}

// cmdVersion prints this binary's version (not the server's: GET /version).
func cmdVersion(args []string) error {
	fs := flag.NewFlagSet("version", flag.ExitOnError)
	asJSON := fs.Bool("json", false, "print the version, build, commit and protocol numbers as JSON")
	_ = fs.Parse(args)
	v := server.VersionInfo()
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(v)
	}
	fmt.Printf("switchboard %s %s/%s %s\n", version.String(), v.OS, v.Arch, v.Go)
	fmt.Printf("api %d, node proto %d (min %d), relay proto %d, registry schema %d\n",
		v.API, v.NodeProto, v.MinNodeProto, v.RelayProto, v.RegistrySchema)
	return nil
}

// cmdHealth asks the server how it is; exit 0 if it is well, 1 if not or
// if it can't be reached.
func cmdHealth(args []string) error {
	fs := flag.NewFlagSet("health", flag.ExitOnError)
	asJSON := fs.Bool("json", false, "print the server's answer as JSON")
	_ = fs.Parse(args)
	code, body, err := api().Get("/health")
	if err != nil {
		return err
	}
	var h server.Health
	if err := json.Unmarshal(body, &h); err != nil || (code != http.StatusOK && code != http.StatusServiceUnavailable) {
		return fmt.Errorf("health: HTTP %d: %s", code, strings.TrimSpace(string(body)))
	}
	if *asJSON {
		os.Stdout.Write(body)
	} else {
		state := "ok"
		if !h.OK {
			state = "NOT OK"
		}
		fmt.Printf("%s: switchboard %s (build %d), up %s\n", state, h.Version, h.Build, (time.Duration(h.UptimeSec) * time.Second).String())
		for _, c := range h.Checks {
			mark := "ok  "
			if !c.OK {
				mark = "FAIL"
			}
			fmt.Printf("  %s %-11s %s\n", mark, c.Name, c.Detail)
		}
	}
	if !h.OK {
		os.Exit(1)
	}
	return nil
}
