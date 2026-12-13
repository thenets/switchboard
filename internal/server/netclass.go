package server

import (
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Network reach (docs/production.md, step 5). The server listens on, and
// answers, four kinds of network only:
//
//   - loopback: this Mac. The container agents arrive here too: Colima's
//     host.docker.internal (192.168.5.2 in the VM) is Lima's user-mode
//     network, whose host agent (limactl) opens the connection on the
//     Mac's 127.0.0.1;
//   - lan: the home LAN/Wi-Fi (RFC 1918, IPv6 ULA and link-local);
//   - tailnet: Tailscale/Headscale (100.64.0.0/10, fd7a:115c:a1e0::/48) on
//     a tunnel interface;
//
// and never on the Docker VM's network (a VM bridge such as bridge100,
// 192.168.64.1/24) or a public address.

// NetClass is the kind of network an address belongs to.
type NetClass string

const (
	ClassLoopback NetClass = "loopback"
	ClassLAN      NetClass = "lan"
	ClassTailnet  NetClass = "tailnet"
	ClassDockerVM NetClass = "docker-vm"
	ClassPublic   NetClass = "public" // anything else: never served
	// ClassAny is a wildcard listener (0.0.0.0), only with serve
	// --any-address: every address, public ones too (docs/security.md).
	ClassAny NetClass = "any"
)

var (
	tailnet4 = netip.MustParsePrefix("100.64.0.0/10")
	tailnet6 = netip.MustParsePrefix("fd7a:115c:a1e0::/48")
)

// Iface is one interface of this machine, as Classify sees it.
type Iface struct {
	Name  string
	Up    bool
	Addrs []netip.Prefix // the address, with its subnet's length
}

// LocalAddr is one of this machine's addresses, with its class.
type LocalAddr struct {
	IP     netip.Addr
	Prefix netip.Prefix // its subnet
	Iface  string
	Class  NetClass
}

// Interfaces reads this machine's interfaces.
func Interfaces() []Iface {
	ifs, _ := net.Interfaces()
	var out []Iface
	for _, ifc := range ifs {
		f := Iface{Name: ifc.Name, Up: ifc.Flags&net.FlagUp != 0}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip, ok := netip.AddrFromSlice(ipn.IP)
			if !ok {
				continue
			}
			ones, _ := ipn.Mask.Size()
			f.Addrs = append(f.Addrs, netip.PrefixFrom(ip.Unmap(), ones))
		}
		out = append(out, f)
	}
	return out
}

// vmIface says whether an interface is a virtual machine's or container
// network's bridge: macOS vmnet (bridge100 and up, vmenet*), and on Linux
// docker0, br-*, veth*, virbr* and the like.
func vmIface(name string) bool {
	if rest, ok := strings.CutPrefix(name, "bridge"); ok && len(rest) >= 3 && rest[0] == '1' && allDigits(rest) {
		return true // macOS vmnet bridges are bridge100, bridge101...
	}
	for _, p := range []string{"vmenet", "vmnet", "docker", "br-", "veth", "virbr", "cni", "podman", "lxcbr", "lxdbr"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

func allDigits(s string) bool {
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return s != ""
}

// tunIface says whether an interface is a VPN tunnel: Tailscale's utun on
// macOS, tailscale0 on Linux, WireGuard's wg*, other tun* devices. Their
// CGNAT addresses are a tailnet's, not a carrier's (TN-472).
func tunIface(name string) bool {
	for _, p := range []string{"utun", "tailscale", "tun", "wg"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// ClassifyLocal says what kind of network an address of interface iface is.
func ClassifyLocal(iface string, ip netip.Addr) NetClass {
	ip = ip.Unmap()
	switch {
	case ip.IsLoopback():
		return ClassLoopback
	case vmIface(iface):
		return ClassDockerVM
	case tailnet4.Contains(ip) || tailnet6.Contains(ip):
		if tunIface(iface) {
			return ClassTailnet
		}
		// CGNAT on a LAN interface is a carrier's shared network (a phone
		// hotspot): not ours.
		return ClassPublic
	case ip.IsPrivate() || ip.IsLinkLocalUnicast():
		return ClassLAN
	}
	return ClassPublic
}

// Classify lists the addresses of the interfaces that are up, each with
// its class, in a stable order (loopback, lan, tailnet, docker-vm,
// public; then by address).
func Classify(ifs []Iface) []LocalAddr {
	var out []LocalAddr
	for _, f := range ifs {
		if !f.Up {
			continue
		}
		for _, p := range f.Addrs {
			ip := p.Addr().Unmap()
			out = append(out, LocalAddr{IP: ip, Prefix: p.Masked(), Iface: f.Name, Class: ClassifyLocal(f.Name, ip)})
		}
	}
	rank := map[NetClass]int{ClassLoopback: 0, ClassLAN: 1, ClassTailnet: 2, ClassDockerVM: 3, ClassPublic: 4}
	sort.SliceStable(out, func(i, j int) bool {
		if rank[out[i].Class] != rank[out[j].Class] {
			return rank[out[i].Class] < rank[out[j].Class]
		}
		return out[i].IP.Less(out[j].IP)
	})
	return out
}

// Servable says whether --lan listens on a: a LAN or tailnet IPv4
// address, never link-local (169.254/16 changes). IPv6 is left out as
// before step 5: the clients use IPv4 (and this Mac cannot reach its own
// tailnet IPv6 address to check it).
func (a LocalAddr) Servable() bool {
	switch a.Class {
	case ClassLAN, ClassTailnet:
		return a.IP.Is4() && !a.IP.IsLinkLocalUnicast()
	}
	return false
}

// VMNets are the subnets of the VM bridges: requests from there are
// refused even though they are private addresses. Link-local subnets are
// left out (fe80::/64 is on every interface).
func VMNets(addrs []LocalAddr) []netip.Prefix {
	var out []netip.Prefix
	for _, a := range addrs {
		if a.Class == ClassDockerVM && !a.IP.IsLinkLocalUnicast() {
			out = append(out, a.Prefix)
		}
	}
	return out
}

// RemoteAllowed says whether a client at ip may talk to the server:
// loopback, the tailnet ranges, or a private LAN range (RFC 1918, ULA,
// link-local) that is not one of vmNets. An IPv4-mapped IPv6 address
// counts as its IPv4 address.
func RemoteAllowed(ip netip.Addr, vmNets []netip.Prefix) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.IsUnspecified() {
		return false
	}
	if ip.IsLoopback() {
		return true
	}
	for _, n := range vmNets {
		if n.Contains(ip) {
			return false
		}
	}
	if tailnet4.Contains(ip) || tailnet6.Contains(ip) {
		return true
	}
	return ip.IsPrivate() || ip.IsLinkLocalUnicast()
}

// anyAllowed is RemoteAllowed for --any-address: anything but the Docker
// VM's subnets and the unspecified address.
func anyAllowed(ip netip.Addr, vmNets []netip.Prefix) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.IsUnspecified() {
		return false
	}
	for _, n := range vmNets {
		if n.Contains(ip) {
			return false
		}
	}
	return true
}

// Guard refuses requests from outside the allowed networks with 403
// (RemoteAllowed), and logs each refused source at most once a minute.
// The VM subnets it refuses follow the interfaces (SetVMNets).
type Guard struct {
	// AnyAddress (serve --any-address) lets any address through but the
	// Docker VM's: TLS and the device token are then the only gates.
	AnyAddress bool
	vm         atomic.Pointer[[]netip.Prefix]
	Log        func(source string) // default: a slog warning
	Now        func() time.Time
	mu         sync.Mutex
	seen       map[netip.Addr]time.Time
}

// guardLogEvery is how often one refused source is logged.
const guardLogEvery = time.Minute

// SetVMNets replaces the subnets refused as the Docker VM's.
func (g *Guard) SetVMNets(n []netip.Prefix) {
	n = append([]netip.Prefix(nil), n...)
	g.vm.Store(&n)
}

// Allowed says whether a request from remoteAddr (host:port) may go on.
func (g *Guard) Allowed(remoteAddr string) (netip.Addr, bool) {
	ap, err := netip.ParseAddrPort(remoteAddr)
	if err != nil {
		// A zone (fe80::1%en0) is fine to netip; anything else unparsable
		// is refused.
		return netip.Addr{}, false
	}
	var vm []netip.Prefix
	if p := g.vm.Load(); p != nil {
		vm = *p
	}
	ip := ap.Addr().WithZone("")
	if g.AnyAddress {
		return ip, anyAllowed(ip, vm)
	}
	return ip, RemoteAllowed(ip, vm)
}

// Wrap puts the guard in front of h.
func (g *Guard) Wrap(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip, ok := g.Allowed(r.RemoteAddr)
		if !ok {
			g.logRefused(ip, r.RemoteAddr)
			w.Header().Set("Connection", "close")
			http.Error(w, "forbidden: not from this Mac, its LAN or its tailnet", http.StatusForbidden)
			return
		}
		h.ServeHTTP(w, r)
	})
}

func (g *Guard) logRefused(ip netip.Addr, remote string) {
	now := time.Now
	if g.Now != nil {
		now = g.Now
	}
	t := now()
	g.mu.Lock()
	if g.seen == nil {
		g.seen = map[netip.Addr]time.Time{}
	}
	last, ok := g.seen[ip]
	if ok && t.Sub(last) < guardLogEvery {
		g.mu.Unlock()
		return
	}
	g.seen[ip] = t
	if len(g.seen) > 1024 { // forget the old ones
		for k, v := range g.seen {
			if t.Sub(v) >= guardLogEvery {
				delete(g.seen, k)
			}
		}
	}
	g.mu.Unlock()
	if g.Log != nil {
		g.Log(remote)
		return
	}
	slog.Warn("refused a request from outside the allowed networks (403; logged once a minute per source)", "source", remote)
}
