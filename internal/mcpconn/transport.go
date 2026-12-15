package mcpconn

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const defaultTimeout = 30 * time.Second

var dnsLabel = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

type outbound struct {
	client  *http.Client
	private map[string]bool
	roots   *x509.CertPool
	timeout time.Duration
}

type guardedTransport struct {
	policy       *outbound
	base         *http.Transport
	endpointHost string
	endpoint     *http.Transport
}

func newOutbound(options Options) (*outbound, error) {
	p := &outbound{
		private: make(map[string]bool),
		timeout: options.Timeout,
	}
	if p.timeout <= 0 {
		p.timeout = defaultTimeout
	}
	if p.timeout > 2*time.Minute {
		p.timeout = 2 * time.Minute
	}
	if options.RootCAs != nil {
		p.roots = options.RootCAs.Clone()
	}
	for _, input := range options.PrivateHosts {
		host := hostKey(strings.TrimSpace(input))
		if !validHost(host) {
			return nil, fmt.Errorf("%w: invalid private host", ErrInvalid)
		}
		p.private[host] = true
	}
	p.setupClient("", nil)
	return p, nil
}

func (p *outbound) forEndpoint(raw string, allowPrivate bool, ca string) (*outbound, error) {
	endpoint, err := parseHTTPS(raw)
	if err != nil {
		return nil, err
	}
	if endpoint.RawQuery != "" || endpoint.ForceQuery {
		return nil, fmt.Errorf("%w: enter the MCP endpoint without URL query parameters", ErrInvalid)
	}
	if !allowPrivate && ca == "" {
		return p, p.validateURL(raw)
	}
	host := hostKey(endpoint.Hostname())
	scoped := &outbound{private: make(map[string]bool, len(p.private)+1), roots: p.roots, timeout: p.timeout}
	for known := range p.private {
		scoped.private[known] = true
	}
	if allowPrivate {
		scoped.private[host] = true
	}
	if err := scoped.validateURL(raw); err != nil {
		return nil, err
	}
	var roots *x509.CertPool
	if ca != "" {
		if len(ca) > 128<<10 {
			return nil, fmt.Errorf("%w: private CA exceeds size limit", ErrInvalid)
		}
		if p.roots != nil {
			roots = p.roots.Clone()
		} else {
			roots, err = x509.SystemCertPool()
			if err != nil {
				return nil, fmt.Errorf("read system certificate roots: %w", err)
			}
		}
		if !roots.AppendCertsFromPEM([]byte(ca)) {
			return nil, fmt.Errorf("%w: enter a valid CA certificate in PEM format", ErrInvalid)
		}
	}
	scoped.setupClient(host, roots)
	return scoped, nil
}

func (p *outbound) setupClient(host string, roots *x509.CertPool) {
	t := &guardedTransport{policy: p, base: p.transport(p.roots)}
	if roots != nil {
		t.endpointHost = host
		t.endpoint = p.transport(roots)
	}
	p.client = &http.Client{
		Transport: t,
		Timeout:   p.timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func (p *outbound) transport(roots *x509.CertPool) *http.Transport {
	return &http.Transport{
		DialContext:            p.dialContext,
		TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots},
		ForceAttemptHTTP2:      true,
		TLSHandshakeTimeout:    5 * time.Second,
		ResponseHeaderTimeout:  15 * time.Second,
		IdleConnTimeout:        30 * time.Second,
		MaxIdleConns:           32,
		MaxIdleConnsPerHost:    4,
		MaxConnsPerHost:        8,
		MaxResponseHeaderBytes: 64 << 10,
	}
}

func (t *guardedTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if err := t.policy.validateURL(r.URL.String()); err != nil {
		return nil, err
	}
	if r.Host != "" && r.Host != r.URL.Host {
		return nil, fmt.Errorf("%w: unexpected HTTPS host override", ErrInvalid)
	}
	if t.endpoint != nil && hostKey(r.URL.Hostname()) == t.endpointHost {
		return t.endpoint.RoundTrip(r)
	}
	return t.base.RoundTrip(r)
}

func (t *guardedTransport) CloseIdleConnections() {
	t.base.CloseIdleConnections()
	if t.endpoint != nil {
		t.endpoint.CloseIdleConnections()
	}
}

func parseHTTPS(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 4096 || u.Scheme != "https" || u.User != nil ||
		u.Opaque != "" || strings.Contains(raw, "#") || !validHost(hostKey(u.Hostname())) {
		return nil, fmt.Errorf("%w: enter a valid HTTPS URL without credentials or a fragment", ErrInvalid)
	}
	if strings.HasSuffix(u.Host, ":") {
		return nil, fmt.Errorf("%w: invalid HTTPS port", ErrInvalid)
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return nil, fmt.Errorf("%w: invalid HTTPS port", ErrInvalid)
		}
	}
	return u, nil
}

func hostKey(host string) string {
	return strings.ToLower(strings.TrimSuffix(host, "."))
}

func validHost(host string) bool {
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Zone() == ""
	}
	if host == "" || len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if !dnsLabel.MatchString(label) {
			return false
		}
	}
	return true
}

func (p *outbound) validateURL(raw string) error {
	u, err := parseHTTPS(raw)
	if err != nil {
		return err
	}
	host := hostKey(u.Hostname())
	if ip, err := netip.ParseAddr(host); err == nil {
		if !approvedIP(ip, p.private[host]) {
			return fmt.Errorf("%w: destination IP is outside the approved address space", ErrInvalid)
		}
		return nil
	}
	if host == "metadata.google.internal" || host == "instance-data" ||
		(!p.private[host] && (!strings.Contains(host, ".") || strings.HasSuffix(host, ".localhost") ||
			strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal"))) {
		return fmt.Errorf("%w: destination host is outside the approved address space", ErrInvalid)
	}
	return nil
}

func (p *outbound) dialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, errors.New("invalid MCP dial destination")
	}
	host = hostKey(host)
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil || len(addresses) == 0 || len(addresses) > 32 {
		return nil, errors.New("could not resolve a bounded set of MCP destination addresses")
	}
	for _, ip := range addresses {
		if !approvedIP(ip, p.private[host]) {
			return nil, fmt.Errorf("%w: DNS resolved an unapproved destination address", ErrInvalid)
		}
	}
	dialer := net.Dialer{Timeout: 3 * time.Second}
	for _, ip := range addresses {
		// Dial the checked numeric address. TLS still verifies the original host.
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		if ctx.Err() != nil {
			break
		}
	}
	return nil, errors.New("could not reach the MCP destination")
}

var (
	permanentlyBlocked = prefixes(
		"0.0.0.0/8", "169.254.0.0/16", "168.63.129.16/32", "100.100.100.200/32",
		"192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "198.18.0.0/15",
		"198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/3",
		"2001::/23", "2001:db8::/32", "2002::/16", "3fff::/20", "fd00:ec2::254/128",
	)
	sharedPrivate = netip.MustParsePrefix("100.64.0.0/10")
	publicIPv6    = netip.MustParsePrefix("2000::/3")
)

func prefixes(values ...string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(values))
	for _, value := range values {
		out = append(out, netip.MustParsePrefix(value))
	}
	return out
}

func approvedIP(ip netip.Addr, allowPrivate bool) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.Zone() != "" || ip.IsUnspecified() || ip.IsLinkLocalUnicast() ||
		ip.IsMulticast() {
		return false
	}
	for _, prefix := range permanentlyBlocked {
		if prefix.Contains(ip) {
			return false
		}
	}
	if ip.IsPrivate() || ip.IsLoopback() || sharedPrivate.Contains(ip) {
		return allowPrivate
	}
	return ip.Is4() || publicIPv6.Contains(ip)
}
