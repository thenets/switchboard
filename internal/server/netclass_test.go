package server

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"reflect"
	"strings"
	"testing"
	"time"
)

func pfx(s string) netip.Prefix { return netip.MustParsePrefix(s) }

// This Mac as it was when step 5 was written: Wi-Fi, Tailscale, Colima's
// vmnet bridge, loopback (with an alias), an IPv6 global address.
func thisMac() []Iface {
	return []Iface{
		{Name: "lo0", Up: true, Addrs: []netip.Prefix{pfx("127.0.0.1/8"), pfx("127.86.93.204/8"), pfx("::1/128")}},
		{Name: "en0", Up: true, Addrs: []netip.Prefix{pfx("192.168.50.16/24"), pfx("fe80::1c2b:3a4d:5e6f:7081/64"), pfx("2804:14c:1:2::16/64"), pfx("fd12:3456:789a::16/64")}},
		{Name: "bridge100", Up: true, Addrs: []netip.Prefix{pfx("192.168.64.1/24"), pfx("fe80::fcb2:14ff:fecb:e364/64"), pfx("fda5:ac1f:2b7d:2141::1/64")}},
		{Name: "utun8", Up: true, Addrs: []netip.Prefix{pfx("100.80.0.7/32"), pfx("fd7a:115c:a1e0::57/128")}},
		{Name: "en7", Up: false, Addrs: []netip.Prefix{pfx("10.0.0.5/24")}},
	}
}

func TestClassifyLocal(t *testing.T) {
	for _, c := range []struct {
		iface, ip string
		want      NetClass
	}{
		{"lo0", "127.0.0.1", ClassLoopback},
		{"lo0", "::1", ClassLoopback},
		{"en0", "192.168.50.16", ClassLAN},
		{"en0", "10.1.2.3", ClassLAN},
		{"en0", "172.16.0.9", ClassLAN},
		{"en0", "fd12:3456:789a::16", ClassLAN},
		{"en0", "fe80::1", ClassLAN},
		{"en0", "::ffff:192.168.50.16", ClassLAN}, // IPv4-mapped
		{"utun8", "100.80.0.7", ClassTailnet},
		{"utun8", "fd7a:115c:a1e0::57", ClassTailnet},
		{"tailscale0", "100.101.102.103", ClassTailnet},
		// VPN tunnels are kept (TN-472): WireGuard, other tun devices.
		{"wg0", "100.64.3.4", ClassTailnet},
		{"wg0", "10.8.0.2", ClassLAN},
		{"tun0", "100.70.0.1", ClassTailnet},
		{"utun4", "10.9.0.2", ClassLAN},
		{"en0", "100.80.0.9", ClassPublic}, // a carrier's CGNAT, not a tailnet
		{"bridge100", "192.168.64.1", ClassDockerVM},
		{"bridge101", "192.168.106.1", ClassDockerVM},
		{"vmenet0", "192.168.64.2", ClassDockerVM},
		{"docker0", "172.17.0.1", ClassDockerVM},
		{"br-5c76ea8b88b4", "172.31.0.1", ClassDockerVM},
		{"veth3f2a1b", "172.17.0.5", ClassDockerVM},
		{"virbr0", "192.168.122.1", ClassDockerVM},
		{"bridge0", "192.168.2.1", ClassLAN}, // Thunderbolt bridge: not a VM's
		{"en0", "2804:14c:1:2::16", ClassPublic},
		{"en0", "203.0.113.9", ClassPublic},
		{"en0", "8.8.8.8", ClassPublic},
	} {
		if got := ClassifyLocal(c.iface, netip.MustParseAddr(c.ip)); got != c.want {
			t.Errorf("%s %s: %s, want %s", c.iface, c.ip, got, c.want)
		}
	}
}

func TestClassifyThisMac(t *testing.T) {
	addrs := Classify(thisMac())
	var served, all []string
	for _, a := range addrs {
		all = append(all, a.IP.String()+" "+string(a.Class))
		if a.Servable() {
			served = append(served, a.IP.String())
		}
	}
	// --lan serves the Wi-Fi and tailnet private addresses, never the VM bridge,
	// a link-local, an interface that is down, or a public address.
	if want := []string{"192.168.50.16", "fd12:3456:789a::16", "100.80.0.7", "fd7a:115c:a1e0::57"}; !reflect.DeepEqual(served, want) {
		t.Errorf("served %v, want %v (all: %v)", served, want, all)
	}
	if strings.Contains(strings.Join(all, ","), "10.0.0.5") {
		t.Errorf("an interface that is down: %v", all)
	}
	if got, want := VMNets(addrs), []netip.Prefix{pfx("192.168.64.0/24"), pfx("fda5:ac1f:2b7d:2141::/64")}; !reflect.DeepEqual(got, want) {
		t.Errorf("VM nets %v, want %v", got, want)
	}
}

func TestRemoteAllowed(t *testing.T) {
	vm := VMNets(Classify(thisMac()))
	for _, c := range []struct {
		remote string
		want   bool
	}{
		// This Mac, and the containers: Lima's host agent connects from
		// loopback.
		{"127.0.0.1:59151", true},
		{"[::1]:5000", true},
		{"[::ffff:127.0.0.1]:5000", true},
		// The LAN.
		{"192.168.50.42:5000", true},
		{"[::ffff:192.168.50.42]:5000", true},
		{"10.0.0.8:5000", true},
		{"172.20.1.1:5000", true},
		{"[fd12:3456:789a::42]:5000", true},
		{"[fe80::1c2b:3a4d:5e6f:9999%en0]:5000", true},
		{"169.254.10.10:5000", true},
		// The tailnet.
		{"100.80.0.12:5000", true},
		{"100.127.255.254:5000", true},
		{"[::ffff:100.80.0.12]:5000", true},
		{"[fd7a:115c:a1e0::512]:5000", true},
		// The Docker VM's network: refused, also IPv4-mapped.
		{"192.168.64.2:5000", false},
		{"192.168.64.1:5000", false},
		{"[::ffff:192.168.64.2]:5000", false},
		{"[fda5:ac1f:2b7d:2141::9]:5000", false},
		// The internet.
		{"8.8.8.8:5000", false},
		{"[::ffff:8.8.8.8]:5000", false},
		{"203.0.113.9:5000", false},
		{"100.128.0.1:5000", false}, // just past 100.64.0.0/10
		{"[2804:14c:1:2::99]:5000", false},
		{"[2001:db8::1]:5000", false},
		{"0.0.0.0:5000", false},
		{"[::]:5000", false},
		{"garbage", false},
		{"", false},
	} {
		g := &Guard{}
		g.SetVMNets(vm)
		if _, got := g.Allowed(c.remote); got != c.want {
			t.Errorf("%q: allowed=%v, want %v", c.remote, got, c.want)
		}
	}
}

func TestGuard403AndLogOncePerMinute(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	var logged []string
	g := &Guard{Now: func() time.Time { return now }, Log: func(s string) { logged = append(logged, s) }}
	g.SetVMNets([]netip.Prefix{pfx("192.168.64.0/24")})
	h := g.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) }))
	get := func(remote string) int {
		r := httptest.NewRequest("GET", "/health", nil)
		r.RemoteAddr = remote
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if c := get("127.0.0.1:1"); c != 200 {
		t.Fatalf("loopback: %d", c)
	}
	if c := get("8.8.8.8:1"); c != 403 {
		t.Fatalf("internet: %d", c)
	}
	get("8.8.8.8:2") // same source, another port: not logged again
	now = now.Add(30 * time.Second)
	get("8.8.8.8:3")
	if c := get("192.168.64.5:1"); c != 403 { // another source: logged
		t.Fatalf("docker vm: %d", c)
	}
	if len(logged) != 2 {
		t.Fatalf("logged %v, want 8.8.8.8 and 192.168.64.5 once each", logged)
	}
	now = now.Add(31 * time.Second) // a minute after the first
	get("8.8.8.8:4")
	if len(logged) != 3 || logged[2] != "8.8.8.8:4" {
		t.Fatalf("after a minute: %v", logged)
	}
	// The VM's subnet follows the interfaces: once it is gone, its range
	// is a LAN range again.
	g.SetVMNets(nil)
	if c := get("192.168.64.5:1"); c != 200 {
		t.Fatalf("after the bridge went away: %d", c)
	}
}
