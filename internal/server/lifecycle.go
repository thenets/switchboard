package server

// The server's own life (docs/production.md, step 1a): which build it is
// (GET /version), whether it is well (GET /health), and a graceful stop.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"switchboard/internal/host"
	"switchboard/internal/version"
)

// Health thresholds.
const (
	// TickMaxAge: the watcher loop (Run, Tick) must have finished a pass
	// this recently. A pass reads every session's screen and types the
	// messages due, so a few seconds is normal; this means stuck.
	TickMaxAge = 30 * time.Second
	// probeEvery and probeTimeout pace the slow checks (tmux, docker),
	// run in the background so GET /health never waits on them.
	probeEvery   = 15 * time.Second
	probeTimeout = 5 * time.Second
	// probeStale: a probe result older than this is no answer.
	probeStale = 4 * probeEvery
	// lockWait: the registry check fails if the server's lock is held
	// this long (a deadlock, or a call stuck under it).
	lockWait = 2 * time.Second
	// MaxGoroutines and fdShare: leak alarms.
	MaxGoroutines = 10000
	fdShare       = 0.9 // of the open-files limit
	// MinFreeDisk on the state folder's volume.
	MinFreeDisk = 256 << 20
)

// EventRestarting is the event SSE clients get as the server stops: it
// will be back soon, so reconnect (docs/contract.md "Restarts").
const EventRestarting = "server.restarting"

// Check is one health check's result.
type Check struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
	// Value is the measured number, when there is one (seconds, a count,
	// bytes), for a card or a graph.
	Value any `json:"value,omitempty"`
}

// Health is GET /health's answer.
type Health struct {
	OK        bool    `json:"ok"`
	Version   string  `json:"version"`
	Build     int     `json:"build"`
	UptimeSec float64 `json:"uptime_s"`
	Checks    []Check `json:"checks"`
}

// lifecycle is the Server's own state for the above; its zero value is
// ready.
type lifecycle struct {
	drainOnce sync.Once
	drainCh   chan struct{} // closed when the server begins to stop
	restart   Event         // the server.restarting event, set before drainCh closes
	begun     atomic.Bool

	running  atomic.Bool  // Run is looping
	lastTick atomic.Int64 // UnixNano when Run last finished a Tick

	mu     sync.Mutex
	main   Check
	checks []func() Check   // the caller's own (listeners)
	probes map[string]probe // the slow checks' last results
	flying map[string]bool  // a probe in progress, by name
	tmax   time.Duration    // TickMaxAge unless a test changes it
}

type probe struct {
	at time.Time
	c  Check
}

// draining is closed once the server begins to stop.
func (s *Server) draining() <-chan struct{} {
	s.life.drainOnce.Do(func() { s.life.drainCh = make(chan struct{}) })
	return s.life.drainCh
}

// AddCheck adds a health check of the caller's, such as whether its
// listeners still serve. fn must be quick and must not block.
func (s *Server) AddCheck(fn func() Check) {
	s.life.mu.Lock()
	s.life.checks = append(s.life.checks, fn)
	s.life.mu.Unlock()
}

// VersionInfo is GET /version's answer: the build, and the protocol
// numbers it speaks (internal/version), with the registry's schema.
func VersionInfo() version.Info {
	v := version.Get()
	v.RegistrySchema = RegistrySchema
	return v
}

// ---- health ----

// tickedNow records a finished pass of the watcher loop.
func (s *Server) tickedNow() { s.life.lastTick.Store(time.Now().UnixNano()) }

// Health runs the checks. It never blocks for long: the slow ones (tmux,
// docker) are read from the background probes' last results.
func (s *Server) Health() Health {
	var cs []Check
	s.life.mu.Lock()
	own := append([]func() Check(nil), s.life.checks...)
	tmax := s.life.tmax
	main := s.life.main
	s.life.mu.Unlock()
	if tmax == 0 {
		tmax = TickMaxAge
	}
	for _, fn := range own {
		cs = append(cs, fn())
	}

	if s.life.begun.Load() {
		cs = append(cs, Check{Name: "serving", OK: false, Detail: "shutting down"})
	} else {
		cs = append(cs, Check{Name: "serving", OK: true})
	}
	cs = append(cs, s.registryCheck())
	// State files loaded from their last good copy (state.go): loaded, so
	// well, but the last change or so to them may be gone; said here.
	if rec := Recovered(); len(rec) > 0 {
		cs = append(cs, Check{Name: "state_files", OK: true, Value: len(rec),
			Detail: "recovered from the last good copy: " + strings.Join(rec, "; ")})
	} else {
		cs = append(cs, Check{Name: "state_files", OK: true, Value: 0, Detail: "all loaded as written"})
	}

	tc := Check{Name: "tick"}
	switch last := s.life.lastTick.Load(); {
	case last == 0 && !s.life.running.Load():
		tc.Detail = "the watcher loop is not running"
	case last == 0:
		tc.Detail = "the watcher loop has not finished a pass yet"
	default:
		age := time.Since(time.Unix(0, last))
		tc.Value = age.Round(time.Millisecond).Seconds()
		tc.OK = age <= tmax
		tc.Detail = fmt.Sprintf("last pass %s ago (limit %s)", age.Round(time.Millisecond), tmax)
	}
	cs = append(cs, tc)

	if _, ok := s.cfg.Host.(tmuxPinger); ok {
		cs = append(cs, s.probeResult("tmux"))
	}
	if main.Name != "" {
		cs = append(cs, main)
	} else if s.cfg.MainJail != nil {
		cs = append(cs, Check{Name: "main_backend", OK: true, Detail: "selected on the next Main start"})
	}
	if s.cfg.Sandbox != nil {
		if _, ok := s.cfg.Sandbox.(dockerPinger); ok {
			docker := s.probeResult("docker")
			if s.cfg.MainJail != nil && !docker.OK {
				docker.OK, docker.Value = true, "unavailable"
			}
			cs = append(cs, docker)
		} else {
			cs = append(cs, Check{Name: "docker", OK: true, Detail: "this sandbox has no check"})
		}
	}

	if worker := s.probeResult("container_workers"); s.cfg.MainJail != nil {
		worker.OK = true // Container workers are optional for server health.
		cs = append(cs, worker)
	}

	n := runtime.NumGoroutine()
	cs = append(cs, Check{Name: "goroutines", OK: n < MaxGoroutines, Value: n,
		Detail: fmt.Sprintf("%d (limit %d)", n, MaxGoroutines)})

	if open, limit, err := openFiles(); err != nil {
		cs = append(cs, Check{Name: "fds", OK: true, Detail: "unknown: " + err.Error()})
	} else {
		c := Check{Name: "fds", OK: limit == 0 || float64(open) < fdShare*float64(limit), Value: open,
			Detail: fmt.Sprintf("%d open (limit %d)", open, limit)}
		cs = append(cs, c)
	}

	if free, err := diskFree(s.cfg.StateDir); err != nil {
		cs = append(cs, Check{Name: "disk", OK: false, Detail: "state folder: " + err.Error()})
	} else {
		cs = append(cs, Check{Name: "disk", OK: free >= MinFreeDisk, Value: free,
			Detail: fmt.Sprintf("%d MiB free on the state folder's volume (minimum %d MiB)", free>>20, MinFreeDisk>>20)})
	}

	h := Health{OK: true, Checks: cs}
	v := version.Get()
	h.Version, h.Build, h.UptimeSec = v.Version, v.Build, v.UptimeSec
	for _, c := range cs {
		if !c.OK {
			h.OK = false
		}
	}
	return h
}

func (s *Server) recordMainBackend(backend string, err error) {
	c := Check{Name: "main_backend", OK: true, Value: backend, Detail: "last selected: " + backend}
	if err != nil {
		c.Value, c.Detail = "held", err.Error()
	}
	s.life.mu.Lock()
	s.life.main = c
	s.life.mu.Unlock()
}

// registryCheck says the registry is loaded, and fails when the server's
// lock can't be had in lockWait (a deadlock would hang every route).
func (s *Server) registryCheck() Check {
	done := make(chan Check, 1)
	go func() {
		s.mu.Lock()
		c := Check{Name: "registry", OK: s.reg != nil}
		if s.reg != nil {
			c.Detail = fmt.Sprintf("%d sessions, %d tasks, seq %d", len(s.reg.Sessions), len(s.reg.Tasks), s.reg.Seq)
		} else {
			c.Detail = "not loaded"
		}
		s.mu.Unlock()
		done <- c
	}()
	select {
	case c := <-done:
		return c
	case <-time.After(lockWait):
		return Check{Name: "registry", Detail: fmt.Sprintf("the server's lock was held for over %s", lockWait)}
	}
}

// tmuxPinger and dockerPinger are what a Host and a Sandbox offer to be
// checked (internal/host: Tmux.Ping, Sandbox.Ping).
type tmuxPinger interface {
	Ping(timeout time.Duration) (int, error)
}
type dockerPinger interface {
	Ping(timeout time.Duration) (string, error)
}

func (s *Server) probeResult(name string) Check {
	s.life.mu.Lock()
	p, ok := s.life.probes[name]
	s.life.mu.Unlock()
	switch {
	case !ok:
		return Check{Name: name, Detail: "not checked yet"}
	case time.Since(p.at) > probeStale:
		c := p.c
		c.OK = false
		c.Detail = fmt.Sprintf("no answer for %s (last: %s)", time.Since(p.at).Round(time.Second), p.c.Detail)
		return c
	}
	return p.c
}

// probeLoop runs the slow checks now and every probeEvery until ctx ends.
func (s *Server) probeLoop(ctx context.Context) {
	every := probeEvery
	if sandbox, ok := s.cfg.Sandbox.(host.Sandbox); ok && sandbox.Linux {
		every = 5 * time.Second
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		s.probeOnce()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// probeOnce starts each slow check that isn't already in flight; a hung
// one stays in flight and its result goes stale.
func (s *Server) probeOnce() {
	run := func(name string, fn func() Check) {
		s.life.mu.Lock()
		if s.life.flying[name] {
			s.life.mu.Unlock()
			return
		}
		if s.life.flying == nil {
			s.life.flying, s.life.probes = map[string]bool{}, map[string]probe{}
		}
		s.life.flying[name] = true
		s.life.mu.Unlock()
		go func() {
			c := fn()
			s.life.mu.Lock()
			s.life.flying[name] = false
			s.life.probes[name] = probe{at: time.Now(), c: c}
			s.life.mu.Unlock()
		}()
	}
	if p, ok := s.cfg.Host.(tmuxPinger); ok {
		run("tmux", func() Check {
			n, err := p.Ping(probeTimeout)
			if err != nil {
				return Check{Name: "tmux", Detail: err.Error()}
			}
			return Check{Name: "tmux", OK: true, Value: n, Detail: fmt.Sprintf("%d terminals", n)}
		})
	}
	if p, ok := s.cfg.Sandbox.(dockerPinger); ok {
		run("docker", func() Check {
			v, err := p.Ping(probeTimeout)
			if err != nil {
				return Check{Name: "docker", Detail: err.Error()}
			}
			return Check{Name: "docker", OK: true, Detail: "docker " + v}
		})
	}
	if p, ok := s.cfg.Sandbox.(host.Sandbox); ok && p.Linux {
		run("container_workers", func() Check {
			check := Check{Name: "container_workers", OK: true, Detail: "Linux worker firewall active", Value: "ready"}
			if err := p.CheckLinuxWorkerFirewall(); err != nil {
				check.Detail, check.Value = err.Error(), "held"
				s.containLinuxWorkers(p.RemoveLinuxWorker)
			}
			return check
		})
	}
}

// containLinuxWorkers closes only the registered Linux worker containers
// when the runtime firewall check fails. Their terminal history stays
// eligible for ordinary recovery once the firewall is verified again.
func (s *Server) containLinuxWorkers(remove func(name string) error) {
	s.mu.Lock()
	var workers []Session
	for _, sess := range s.reg.Sessions {
		def := s.cfg.Agents[sess.Agent]
		if sess.live() && sess.Machine == "" && sess.Container != "" && sess.MainBackend == "" && (def == nil || !def.IsMain()) {
			workers = append(workers, *sess)
		}
	}
	s.mu.Unlock()
	for _, worker := range workers {
		if err := remove(worker.Container); err != nil {
			slog.Warn("isolating Linux worker after firewall check failed", "session", worker.ID, "err", err)
			continue
		}
		s.mu.Lock()
		sess, err := s.findLocked(worker.ID)
		if err == nil && sess.live() && sess.Container == worker.Container {
			sess.containerRemoved = true
			_ = s.hostFor(sess).Kill(sess.Terminal)
			s.endSession(sess, SessLost, "", TaskLost, "Linux worker firewall could not be verified")
			s.saveLocked()
		}
		s.mu.Unlock()
	}
}

// ---- routes ----

// lifecycleRoutes adds GET /version and GET /health.
func (s *Server) lifecycleRoutes(handle func(string, right, http.HandlerFunc)) {
	handle("GET /version", anyRole, func(w http.ResponseWriter, r *http.Request) {
		reply(w, VersionInfo(), nil)
	})
	// No token needed from this machine's loopback (a local updater or
	// monitor has none); from anywhere else, any paired role's token.
	handle("GET /health", public, func(w http.ResponseWriter, r *http.Request) {
		if !fromLoopback(r) {
			c, err := s.caller(r)
			if err != nil {
				fail(w, http.StatusUnauthorized, err)
				return
			}
			if !allowed(c.Role, anyRole) {
				fail(w, http.StatusForbidden, errForbidden)
				return
			}
		}
		h := s.Health()
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if !h.OK {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		reply(w, h, nil)
	})
}

// fromLoopback says whether r came over this machine's loopback.
func fromLoopback(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// ---- graceful stop ----

// ShutdownTimeout is how long a graceful stop may take before the rest is
// cut (serve uses it).
const ShutdownTimeout = 15 * time.Second

// BeginShutdown starts the stop: GET /health turns not ok, every client of
// GET /events gets a server.restarting event and its stream ends, and
// every GET /sessions/{id}/stream ends (a ": server.restarting" comment
// first). Calling it again does nothing.
func (s *Server) BeginShutdown() {
	if s.life.begun.Swap(true) {
		return
	}
	s.draining() // made, so it can be closed below
	s.mu.Lock()
	e := Event{Type: EventRestarting, Text: "the server is restarting: reconnect in a few seconds"}
	s.emit(e) // in events.jsonl too, and to every subscriber that has room
	e.Seq, e.Time = s.reg.Seq, time.Now()
	s.life.restart = e
	s.mu.Unlock()
	close(s.life.drainCh)
	if s.asr != nil {
		s.asr.Close()
	}
	if s.tts != nil {
		s.tts.Close()
	}
	s.dlog("srv.shutdown.begin", nil)
}

// Shutdown stops the server gracefully, in order:
//
//  1. BeginShutdown: SSE clients are told and let go;
//  2. the HTTP servers stop taking connections, and the requests in
//     flight finish;
//  3. the watcher loop ends: runDone is closed when Run returns, after the
//     pass in flight, so a message being typed is typed whole (the caller
//     has cancelled Run's context);
//  4. a final save of the registry.
//
// Sessions are never touched: tmux, Docker and the machines keep them,
// and the next start reattaches them (New). By ctx's deadline the HTTP
// servers are closed hard and the save still happens; the error then
// says what was cut.
func (s *Server) Shutdown(ctx context.Context, servers []*http.Server, runDone <-chan struct{}) error {
	start := time.Now()
	s.BeginShutdown()
	var errs []error
	var wg sync.WaitGroup
	var emu sync.Mutex
	for _, hs := range servers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := hs.Shutdown(ctx); err != nil {
				_ = hs.Close()
				emu.Lock()
				errs = append(errs, fmt.Errorf("http %s: %w", hs.Addr, err))
				emu.Unlock()
			}
		}()
	}
	wg.Wait()
	if runDone != nil {
		select {
		case <-runDone:
		case <-ctx.Done():
			errs = append(errs, errors.New("the watcher loop did not finish in time"))
		}
	}
	saved := make(chan struct{})
	go func() {
		s.mu.Lock()
		s.saveLocked()
		s.dirty = false
		s.mu.Unlock()
		close(saved)
	}()
	select {
	case <-saved:
	case <-time.After(lockWait): // past the deadline too: the lock is stuck
		errs = append(errs, errors.New("the final save could not get the server's lock"))
	}
	s.dlog("srv.shutdown.done", map[string]any{"secs": time.Since(start).Seconds(), "errors": len(errs)})
	return errors.Join(errs...)
}
