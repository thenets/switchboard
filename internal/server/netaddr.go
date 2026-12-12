package server

import (
	"fmt"
	"net"
)

// The server only ever listens on loopback, the local network or a tailnet
// (CheckListenAddr; with --lan, ListenerSet picks the addresses by class,
// netclass.go), and Guard refuses requests from anywhere else.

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
