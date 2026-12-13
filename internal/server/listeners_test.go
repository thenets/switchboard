package server

import (
	"net"
	"net/http"
	"net/netip"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeNet hands out real loopback listeners for any address, and
// remembers which address each one stands for.
type fakeNet struct {
	mu     sync.Mutex
	ifs    []Iface
	open   map[string]net.Listener
	refuse map[string]bool
}

func (f *fakeNet) interfaces() []Iface {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Iface(nil), f.ifs...)
}

func (f *fakeNet) listen(_, addr string) (net.Listener, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refuse[addr] {
		return nil, &net.OpError{Op: "listen", Err: errFakeBusy}
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err == nil {
		f.open[addr] = ln
	}
	return ln, err
}

var errFakeBusy = &net.AddrError{Err: "address not available yet"}

func (f *fakeNet) set(ifs []Iface) {
	f.mu.Lock()
	f.ifs = ifs
	f.mu.Unlock()
}

func newFakeSet(t *testing.T, f *fakeNet, follow bool) (*ListenerSet, *Guard) {
	g := &Guard{}
	l := &ListenerSet{
		Port: "7317", Fixed: []string{"127.0.0.1:7317"}, Follow: follow, Guard: g,
		NewServer: func(a string) *http.Server {
			return &http.Server{Addr: a, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(a)) })}
		},
		Interfaces: f.interfaces,
		Listen:     f.listen,
		Serve:      func(hs *http.Server, ln net.Listener) error { return hs.Serve(ln) },
		Every:      time.Hour, // the tests call Reconcile themselves
	}
	if err := l.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, hs := range l.Close() {
			hs.Close()
		}
	})
	return l, g
}

func addrsOf(ls []Listener) []string {
	var out []string
	for _, l := range ls {
		out = append(out, l.Addr+" "+string(l.Class))
	}
	return out
}

func TestListenersFollowTheInterfaces(t *testing.T) {
	// At login: only loopback and the VM bridge; Wi-Fi and Tailscale
	// come later.
	f := &fakeNet{open: map[string]net.Listener{}, refuse: map[string]bool{}}
	f.set([]Iface{thisMac()[0], thisMac()[2]})
	l, g := newFakeSet(t, f, true)
	if got, want := addrsOf(l.List()), []string{"127.0.0.1:7317 loopback"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("at start: %v, want %v", got, want)
	}
	if _, ok := g.Allowed("192.168.64.2:1"); ok {
		t.Error("the VM bridge's subnet is allowed")
	}

	// Wi-Fi and Tailscale come up; Tailscale's address is not ready yet.
	f.refuse["100.80.0.7:7317"] = true
	f.set(thisMac())
	l.Reconcile()
	want := []string{"127.0.0.1:7317 loopback", "192.168.50.16:7317 lan", "[fd12:3456:789a::16]:7317 lan", "[fd7a:115c:a1e0::57]:7317 tailnet"}
	if got := addrsOf(l.List()); !reflect.DeepEqual(got, want) {
		t.Fatalf("after Wi-Fi: %v, want %v", got, want)
	}
	delete(f.refuse, "100.80.0.7:7317")
	l.Reconcile() // retried
	want = append(want[:3], "100.80.0.7:7317 tailnet", "[fd7a:115c:a1e0::57]:7317 tailnet")
	if got := addrsOf(l.List()); !reflect.DeepEqual(got, want) {
		t.Fatalf("after the retry: %v, want %v", got, want)
	}
	if got := l.RemoteURLs(); !reflect.DeepEqual(got, []string{"https://192.168.50.16:7317", "https://[fd12:3456:789a::16]:7317", "https://100.80.0.7:7317", "https://[fd7a:115c:a1e0::57]:7317"}) {
		t.Errorf("remote URLs %v", got)
	}
	if c := l.Check(); !c.OK || !strings.Contains(c.Detail, "192.168.50.16:7317 (lan)") || !strings.Contains(c.Detail, "127.0.0.1:7317 (loopback)") {
		t.Errorf("check %+v", c)
	}
	// The listener really serves.
	resp, err := http.Get("http://" + f.open["192.168.50.16:7317"].Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	// Wi-Fi changes network: the old address goes, its listener is shut.
	ifs := thisMac()
	ifs[1].Addrs = []netip.Prefix{pfx("10.0.0.20/24")}
	f.set(ifs)
	old := f.open["192.168.50.16:7317"].Addr().String()
	l.Reconcile()
	want = []string{"127.0.0.1:7317 loopback", "10.0.0.20:7317 lan", "100.80.0.7:7317 tailnet", "[fd7a:115c:a1e0::57]:7317 tailnet"}
	if got := addrsOf(l.List()); !reflect.DeepEqual(got, want) {
		t.Fatalf("after the move: %v, want %v", got, want)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		c, err := net.DialTimeout("tcp", old, 200*time.Millisecond)
		if err != nil {
			break
		}
		c.Close()
		if time.Now().After(deadline) {
			t.Fatal("the gone address's listener still accepts")
		}
		time.Sleep(20 * time.Millisecond)
	}
	// The bridge goes away: its subnet is no longer refused as the VM's.
	f.set(ifs[:2])
	l.Reconcile()
	if _, ok := g.Allowed("192.168.64.2:1"); !ok {
		t.Error("the VM subnet is still refused after the bridge went away")
	}
	// Loopback (fixed) is kept whatever the interfaces say.
	f.set(nil)
	l.Reconcile()
	if got := addrsOf(l.List()); !reflect.DeepEqual(got, []string{"127.0.0.1:7317 loopback"}) {
		t.Fatalf("with no interfaces: %v", got)
	}
}

func TestListenersWithoutLAN(t *testing.T) {
	f := &fakeNet{open: map[string]net.Listener{}, refuse: map[string]bool{}}
	f.set(thisMac())
	l, g := newFakeSet(t, f, false)
	if got := addrsOf(l.List()); !reflect.DeepEqual(got, []string{"127.0.0.1:7317 loopback"}) {
		t.Fatalf("without --lan: %v", got)
	}
	if len(l.RemoteURLs()) != 0 {
		t.Errorf("remote URLs %v", l.RemoteURLs())
	}
	// The guard still knows the VM subnet.
	if _, ok := g.Allowed("192.168.64.2:1"); ok {
		t.Error("the VM bridge's subnet is allowed")
	}
}

func TestListenersCheckWarnsOnPublic(t *testing.T) {
	c := ListenersCheck([]Listener{
		{Addr: "127.0.0.1:7317", Class: ClassLoopback, Fixed: true, Up: true},
		{Addr: "203.0.113.9:7317", Class: ClassPublic, Fixed: true, Up: true},
	})
	if c.OK || !strings.Contains(c.Detail, "on a public address: 203.0.113.9:7317") {
		t.Errorf("%+v", c)
	}
	c = ListenersCheck([]Listener{{Addr: "127.0.0.1:7317", Class: ClassLoopback, Fixed: true, Up: false}})
	if c.OK || !strings.Contains(c.Detail, "not serving: 127.0.0.1:7317") {
		t.Errorf("%+v", c)
	}
}

func TestFixedListenerFailureEndsServe(t *testing.T) {
	f := &fakeNet{open: map[string]net.Listener{}, refuse: map[string]bool{}}
	f.set(thisMac())
	l, _ := newFakeSet(t, f, true)
	f.open["127.0.0.1:7317"].Close() // the loopback listener dies
	select {
	case err := <-l.Errors():
		if err == nil {
			t.Fatal("nil error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a fixed listener's failure was not reported")
	}
	// A LAN listener that dies is retried, not fatal.
	f.open["192.168.50.16:7317"].Close()
	time.Sleep(50 * time.Millisecond)
	l.Reconcile()
	found := false
	for _, li := range l.List() {
		if li.Addr == "192.168.50.16:7317" && li.Up {
			found = true
		}
	}
	if !found {
		t.Errorf("the LAN listener was not restarted: %v", l.List())
	}
}

// serve --addr LAN-IP (no --lan) binds that one address beside loopback,
// whatever else the machine has, and the pairing code names only it
// (TN-472).
func TestListenersOnlyTheGivenAddress(t *testing.T) {
	f := &fakeNet{open: map[string]net.Listener{}, refuse: map[string]bool{}}
	f.set(thisMac())
	g := &Guard{}
	l := &ListenerSet{
		Port: "7317", Fixed: []string{"127.0.0.1:7317", "192.168.50.16:7317"}, Guard: g,
		NewServer:  func(a string) *http.Server { return &http.Server{Addr: a, Handler: http.NotFoundHandler()} },
		Interfaces: f.interfaces,
		Listen:     f.listen,
		Serve:      func(hs *http.Server, ln net.Listener) error { return hs.Serve(ln) },
		Every:      time.Hour,
	}
	if err := l.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, hs := range l.Close() {
			hs.Close()
		}
	})
	l.Reconcile()
	if got := addrsOf(l.List()); !reflect.DeepEqual(got, []string{"127.0.0.1:7317 loopback", "192.168.50.16:7317 lan"}) {
		t.Fatalf("listeners %v", got)
	}
	if got := l.RemoteURLs(); !reflect.DeepEqual(got, []string{"https://192.168.50.16:7317"}) {
		t.Fatalf("remote URLs %v", got)
	}
}

// serve --lan: every LAN and tailnet address goes in the pairing code,
// never loopback, the VM bridge, link-local or a public address (TN-472).
func TestRemoteURLsAreEveryPrivateAddress(t *testing.T) {
	f := &fakeNet{open: map[string]net.Listener{}, refuse: map[string]bool{}}
	ifs := append(thisMac(),
		Iface{Name: "wg0", Up: true, Addrs: []netip.Prefix{pfx("10.8.0.2/24")}},
		Iface{Name: "docker0", Up: true, Addrs: []netip.Prefix{pfx("172.17.0.1/16")}},
		Iface{Name: "veth9", Up: true, Addrs: []netip.Prefix{pfx("172.18.0.1/16")}},
		Iface{Name: "en1", Up: true, Addrs: []netip.Prefix{pfx("169.254.10.20/16")}},
	)
	f.set(ifs)
	l, _ := newFakeSet(t, f, true)
	want := []string{"https://10.8.0.2:7317", "https://192.168.50.16:7317", "https://[fd12:3456:789a::16]:7317", "https://100.80.0.7:7317", "https://[fd7a:115c:a1e0::57]:7317"}
	if got := l.RemoteURLs(); !reflect.DeepEqual(got, want) {
		t.Fatalf("remote URLs %v, want %v", got, want)
	}
}
