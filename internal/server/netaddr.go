package server

import (
	"fmt"
	"net"
)

// No authentication: the server only ever listens on loopback, the local
// network or a tailnet (CheckListenAddr). Fine for testing on a home
// network; a token comes with the permissions gate (TN-476).

// cgnat is 100.64.0.0/10, the range Tailscale hands out.
var cgnat = &net.IPNet{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)}

// PrivateIP says whether ip is reachable only from this machine, the local
// network or a tailnet: loopback, RFC 1918, IPv6 ULA, link-local or CGNAT.
func PrivateIP(ip net.IP) bool {
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || cgnat.Contains(ip)
}

// CheckListenAddr refuses anything but a private IP literal, so the server
// cannot end up on a public interface. 0.0.0.0 is refused too: it would
// include whatever interface comes up later.
func CheckListenAddr(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("listen address %q: %w", addr, err)
	}
	if host == "localhost" {
		return nil
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return fmt.Errorf("listen address %q: use an IP address, not a name", addr)
	}
	if ip.IsUnspecified() || !PrivateIP(ip) {
		return fmt.Errorf("listen address %q is not a private address; refusing to serve on it", addr)
	}
	return nil
}

// LANAddrs lists this machine's private, non-loopback IPv4 addresses
// (Wi-Fi/Ethernet, and Tailscale when it is up).
func LANAddrs() []string {
	var out []string
	ifaces, _ := net.Interfaces()
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok || ipn.IP.To4() == nil || ipn.IP.IsLinkLocalUnicast() {
				continue
			}
			if PrivateIP(ipn.IP) {
				out = append(out, ipn.IP.String())
			}
		}
	}
	return out
}
