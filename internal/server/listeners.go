package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"sort"
	"strings"
	"sync"
	"time"
)

// Listener is one address the server listens on.
type Listener struct {
	Addr  string   `json:"addr"`
	Class NetClass `json:"class"`
	// Fixed: given with --addr (kept whatever the interfaces do), not
	// followed by --lan.
	Fixed bool `json:"fixed,omitempty"`
	Up    bool `json:"up"`
}

// ListenerSet keeps the server listening on the right addresses (docs/
// production.md, step 5): the fixed ones (--addr), and with Follow
// (--lan) every LAN and tailnet address of this machine, picked up when
// it appears and dropped when it goes. It never listens on the Docker
// VM's network or a public address, and it keeps Guard's list of VM
// subnets in step with the interfaces.
type ListenerSet struct {
	Port   string
	Fixed  []string
	Follow bool
	// AnyAddress (serve --any-address) allows a wildcard address
	// (0.0.0.0:port) in Fixed; without it one is refused.
	AnyAddress bool
	Guard      *Guard
	// NewServer makes the http.Server for one address.
	NewServer func(addr string) *http.Server
	// Defaults: Interfaces(), net.Listen, ServeTLS, 5 s.
	Interfaces func() []Iface
	Listen     func(network, addr string) (net.Listener, error)
	Serve      func(hs *http.Server, ln net.Listener) error
	Every      time.Duration

	mu     sync.Mutex
	live   map[string]*liveListener
	failed map[string]bool // dynamic addresses whose listen failed (logged once)
	closed bool
	errs   chan error
	done   chan struct{}
}

type liveListener struct {
	hs    *http.Server
	class NetClass
	fixed bool
	up    bool
}

// Errors delivers a fixed listener's failure: serve ends on it.
func (l *ListenerSet) Errors() <-chan error { return l.errs }

func (l *ListenerSet) init() {
	if l.Interfaces == nil {
		l.Interfaces = Interfaces
	}
	if l.Listen == nil {
		l.Listen = net.Listen
	}
	if l.Serve == nil {
		l.Serve = func(hs *http.Server, ln net.Listener) error { return hs.ServeTLS(ln, "", "") }
	}
	if l.Every == 0 {
		l.Every = 5 * time.Second
	}
	l.live = map[string]*liveListener{}
	l.failed = map[string]bool{}
	l.errs = make(chan error, len(l.Fixed)+1)
	l.done = make(chan struct{})
}

// Start listens on the fixed addresses (an error is returned: serve
// cannot start) and on what Follow finds now.
func (l *ListenerSet) Start() error {
	l.init()
	addrs := Classify(l.Interfaces())
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, a := range l.Fixed {
		if wildcard(a) && !l.AnyAddress {
			l.closeAllLocked()
			return fmt.Errorf("listen address %q is every address: only with serve --any-address", a)
		}
		ln, err := l.Listen("tcp", a)
		if err != nil {
			l.closeAllLocked()
			return err
		}
		l.startLocked(a, classOf(a, addrs), true, ln)
	}
	l.reconcileLocked(addrs)
	return nil
}

// Run follows the interfaces until ctx ends or Close.
func (l *ListenerSet) Run(ctx context.Context) {
	t := time.NewTicker(l.Every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-l.done:
			return
		case <-t.C:
			l.Reconcile()
		}
	}
}

// Reconcile brings the listeners in line with the interfaces now.
func (l *ListenerSet) Reconcile() {
	addrs := Classify(l.Interfaces())
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.closed {
		l.reconcileLocked(addrs)
	}
}

func (l *ListenerSet) reconcileLocked(addrs []LocalAddr) {
	if l.Guard != nil {
		l.Guard.SetVMNets(VMNets(addrs))
	}
	want := map[string]NetClass{}
	if l.Follow {
		for _, a := range addrs {
			if a.Servable() {
				want[net.JoinHostPort(a.IP.String(), l.Port)] = a.Class
			}
		}
	}
	for addr, ll := range l.live {
		if ll.fixed {
			ll.class = classOf(addr, addrs)
			continue
		}
		if _, ok := want[addr]; !ok || !ll.up {
			delete(l.live, addr)
			if ll.up {
				slog.Info("stopped listening: the address went away", "url", "https://"+addr, "class", ll.class)
			}
			go shutdownQuick(ll.hs)
		}
	}
	for addr, class := range want {
		if _, ok := l.live[addr]; ok {
			continue
		}
		if err := CheckListenAddr(addr); err != nil {
			continue
		}
		ln, err := l.Listen("tcp", addr)
		if err != nil {
			if !l.failed[addr] {
				l.failed[addr] = true
				slog.Warn("cannot listen yet; retrying", "addr", addr, "err", err)
			}
			continue
		}
		delete(l.failed, addr)
		l.startLocked(addr, class, false, ln)
	}
}

func (l *ListenerSet) startLocked(addr string, class NetClass, fixed bool, ln net.Listener) {
	hs := l.NewServer(addr)
	ll := &liveListener{hs: hs, class: class, fixed: fixed, up: true}
	l.live[addr] = ll
	go func() {
		err := l.Serve(hs, ln)
		l.mu.Lock()
		ll.up = false
		closed := l.closed
		l.mu.Unlock()
		if fixed && !closed {
			select {
			case l.errs <- err:
			default:
			}
		} else if !fixed && !errors.Is(err, http.ErrServerClosed) {
			slog.Warn("a listener stopped; it is retried", "addr", addr, "err", err)
		}
	}()
	slog.Info("listening", "url", "https://"+addr, "class", class)
}

func shutdownQuick(hs *http.Server) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := hs.Shutdown(ctx); err != nil {
		_ = hs.Close()
	}
}

// wildcard says whether host:port names every address (0.0.0.0, ::, or
// no host).
func wildcard(hostport string) bool {
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		return false
	}
	if host == "" {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.IsUnspecified()
}

// classOf is the class of the address in host:port, from the interface
// that holds it.
func classOf(hostport string, addrs []LocalAddr) NetClass {
	host, _, _ := net.SplitHostPort(hostport)
	if host == "localhost" {
		return ClassLoopback
	}
	if wildcard(hostport) {
		return ClassAny
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return ClassPublic
	}
	ip = ip.Unmap()
	for _, a := range addrs {
		if a.IP == ip {
			return a.Class
		}
	}
	return ClassifyLocal("", ip)
}

// Close stops following the interfaces and returns every listener's
// server, for a graceful Shutdown; nothing new starts after it.
func (l *ListenerSet) Close() []*http.Server {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.closed {
		l.closed = true
		close(l.done)
	}
	var out []*http.Server
	for _, ll := range l.live {
		out = append(out, ll.hs)
	}
	return out
}

func (l *ListenerSet) closeAllLocked() {
	l.closed = true
	close(l.done)
	for _, ll := range l.live {
		_ = ll.hs.Close()
	}
}

// List is what the server listens on, loopback first, then LAN, tailnet.
func (l *ListenerSet) List() []Listener {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []Listener
	for addr, ll := range l.live {
		out = append(out, Listener{Addr: addr, Class: ll.class, Fixed: ll.fixed, Up: ll.up})
	}
	rank := map[NetClass]int{ClassLoopback: 0, ClassLAN: 1, ClassTailnet: 2, ClassAny: 3, ClassDockerVM: 4, ClassPublic: 5}
	sort.Slice(out, func(i, j int) bool {
		if rank[out[i].Class] != rank[out[j].Class] {
			return rank[out[i].Class] < rank[out[j].Class]
		}
		return out[i].Addr < out[j].Addr
	})
	return out
}

// RemoteURLs are where a device reaches the server now: every listener
// but loopback's.
// A wildcard listener (--any-address) stands for this machine's LAN,
// tailnet and public IPv4 addresses.
func (l *ListenerSet) RemoteURLs() []string {
	out := []string{}
	for _, li := range l.List() {
		switch {
		case !li.Up || li.Class == ClassLoopback:
		case li.Class == ClassAny:
			_, port, _ := net.SplitHostPort(li.Addr)
			ifs := l.Interfaces
			if ifs == nil {
				ifs = Interfaces
			}
			for _, a := range Classify(ifs()) {
				if (a.Servable() || a.Class == ClassPublic) && a.IP.Is4() && !a.IP.IsLinkLocalUnicast() {
					out = append(out, "https://"+net.JoinHostPort(a.IP.String(), port))
				}
			}
		default:
			out = append(out, "https://"+li.Addr)
		}
	}
	return out
}

// Check is GET /health's "listeners": each listener with its class; not
// ok when a fixed one stopped serving or one is on a public address.
func (l *ListenerSet) Check() Check {
	return ListenersCheck(l.List())
}

// ListenersCheck judges a list of listeners (ListenerSet.Check).
func ListenersCheck(ls []Listener) Check {
	var parts, bad []string
	for _, li := range ls {
		if li.Class == ClassAny {
			parts = append(parts, fmt.Sprintf("%s (every address: --any-address, reachable from any network; TLS and pairing required)", li.Addr))
		} else {
			parts = append(parts, fmt.Sprintf("%s (%s)", li.Addr, li.Class))
		}
		switch {
		case li.Fixed && !li.Up:
			bad = append(bad, "not serving: "+li.Addr)
		case li.Class == ClassPublic:
			bad = append(bad, "on a public address: "+li.Addr)
		}
	}
	if ls == nil {
		ls = []Listener{}
	}
	c := Check{Name: "listeners", OK: len(bad) == 0, Detail: strings.Join(parts, ", "), Value: ls}
	if len(bad) > 0 {
		c.Detail = strings.Join(bad, "; ") + " — " + c.Detail
	}
	return c
}
