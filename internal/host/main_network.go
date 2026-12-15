package host

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"switchboard/internal/tlsx"
)

const (
	controlSocket  = "control"
	providerSocket = "provider"
	providerHost   = "api.anthropic.com"
)

func serveMainBridges(ctx context.Context, dir, control string, ready func()) error {
	controlLn, err := net.Listen("unix", filepath.Join(dir, controlSocket))
	if err != nil {
		return err
	}
	providerLn, err := net.Listen("unix", filepath.Join(dir, providerSocket))
	if err != nil {
		controlLn.Close()
		return err
	}
	forwardConnections(ctx, controlLn, func(ctx context.Context) (net.Conn, error) {
		d := net.Dialer{Timeout: 4 * time.Second}
		return d.DialContext(ctx, "tcp", control)
	})
	handler := providerHandler(&http.Transport{
		DialContext:         providerDial,
		TLSHandshakeTimeout: 5 * time.Second,
		IdleConnTimeout:     30 * time.Second,
	}, ready)
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, MaxHeaderBytes: 32 << 10}
	go func() {
		<-ctx.Done()
		server.Close()
	}()
	go server.Serve(providerLn)
	return nil
}

func providerHandler(transport http.RoundTripper, ready func()) http.Handler {
	dest := &url.URL{Scheme: "https", Host: providerHost}
	proxy := &httputil.ReverseProxy{
		Transport: transport,
		ModifyResponse: func(r *http.Response) error {
			if ready != nil && r.Request.Method == http.MethodHead && r.Request.URL.Path == "/v1/models" && r.StatusCode < 500 {
				ready()
			}
			return nil
		},
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(dest)
			r.Out.Host = providerHost
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != mainProvider || r.URL.IsAbs() || !strings.HasPrefix(r.URL.Path, "/v1/") ||
			(r.Method != http.MethodGet && r.Method != http.MethodPost && r.Method != http.MethodHead) ||
			r.Header.Get("Upgrade") != "" {
			http.Error(w, "outside the Main provider boundary", http.StatusForbidden)
			return
		}
		proxy.ServeHTTP(w, r)
	})
}

func providerDial(ctx context.Context, network, addr string) (net.Conn, error) {
	if network != "tcp" || addr != providerHost+":443" {
		return nil, errors.New("unsupported provider destination")
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", providerHost)
	if err != nil {
		return nil, err
	}
	last := errors.New("provider DNS did not return a usable public IP")
	d := net.Dialer{Timeout: 4 * time.Second}
	for _, ip := range ips {
		if ip = ip.Unmap(); providerPublicIP(ip) {
			conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), "443"))
			if err == nil {
				return conn, nil
			}
			last = err
		}
	}
	return nil, last
}

func providerPublicIP(ip netip.Addr) bool {
	// Permit globally routed IPv6, with no transition tunnels, and exclude
	// IPv4 shared, private and non-routed destinations even if DNS returns one.
	if ip.Is6() {
		return netip.MustParsePrefix("2000::/3").Contains(ip) &&
			!netip.MustParsePrefix("2001::/23").Contains(ip) &&
			!netip.MustParsePrefix("2001:db8::/32").Contains(ip) &&
			!netip.MustParsePrefix("2002::/16").Contains(ip)
	}
	if !ip.IsGlobalUnicast() {
		return false
	}
	for _, prefix := range linuxBlocked {
		if netip.MustParsePrefix(prefix).Contains(ip) {
			return false
		}
	}
	return true
}

func forwardConnections(ctx context.Context, ln net.Listener, dial func(context.Context) (net.Conn, error)) {
	go func() {
		<-ctx.Done()
		ln.Close()
	}()
	go func() {
		slots := make(chan struct{}, 64)
		for {
			from, err := ln.Accept()
			if err != nil {
				return
			}
			select {
			case slots <- struct{}{}:
				go func() {
					defer func() { <-slots }()
					forwardMainConnection(ctx, from, dial)
				}()
			default:
				from.Close()
			}
		}
	}()
}

func forwardMainConnection(ctx context.Context, from net.Conn, dial func(context.Context) (net.Conn, error)) {
	defer from.Close()
	to, err := dial(ctx)
	if err != nil {
		return
	}
	defer to.Close()
	stop := context.AfterFunc(ctx, func() { from.Close(); to.Close() })
	defer stop()
	done := make(chan struct{})
	copy := func(dst, src net.Conn) {
		_, _ = io.Copy(dst, src)
		if half, ok := dst.(interface{ CloseWrite() error }); ok {
			_ = half.CloseWrite()
		}
	}
	go func() { copy(to, from); close(done) }()
	copy(from, to)
	<-done
}

// RunMainInside opens the loopback side of the two fixed bridges. It receives
// only standard terminal descriptors. The agent gets a new environment.
func RunMainInside(data string) error {
	if runtime.GOOS != "linux" {
		return errors.New("Linux Main needs a Linux network namespace")
	}
	var p mainInside
	if err := json.Unmarshal([]byte(data), &p); err != nil {
		return err
	}
	if err := checkMainNetwork(); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for addr, name := range map[string]string{mainControl: controlSocket, mainProvider: providerSocket} {
		ln, err := net.Listen("tcp4", addr)
		if err != nil {
			return err
		}
		forwardConnections(ctx, ln, func(ctx context.Context) (net.Conn, error) {
			return (&net.Dialer{Timeout: 4 * time.Second}).DialContext(ctx, "unix", filepath.Join(jailSockets, name))
		})
	}
	if err := probeMainBridges(p.Pin); err != nil {
		return err
	}
	if p.Probe {
		node := exec.Command("/usr/local/bin/node", "--version")
		if out, err := node.CombinedOutput(); err != nil {
			return fmt.Errorf("packaged Node: %w: %s", err, out)
		}
		paths, _ := filepath.Glob("/app/node_modules/@anthropic-ai/claude-agent-sdk-linux-*/claude")
		if len(paths) != 1 {
			return errors.New("packaged Claude Agent SDK runtime is missing")
		}
		if out, err := exec.Command(paths[0], "--version").CombinedOutput(); err != nil {
			return fmt.Errorf("packaged Claude runtime: %w: %s", err, out)
		}
		return nil
	}
	node := exec.Command("/usr/local/bin/node", "/app/main.mjs")
	node.Stdin, node.Stdout, node.Stderr = os.Stdin, os.Stdout, os.Stderr
	node.Env = []string{
		"PATH=/usr/local/bin:/usr/bin:/bin", "HOME=/home/node", "XDG_CONFIG_HOME=/run",
		"TERM=xterm-256color", "LANG=C.UTF-8", "ANTHROPIC_BASE_URL=http://" + mainProvider,
		"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1", "DISABLE_AUTOUPDATER=1",
		"SWITCHBOARD_SESSION=" + p.Session, "SWITCHBOARD_MAIN_MODEL=" + p.Model,
		"SWITCHBOARD_MAC_HOME=" + p.ServerHome,
	}
	return node.Run()
}

func checkMainNetwork() error {
	ifaces, err := net.Interfaces()
	if err != nil {
		return err
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagLoopback == 0 {
			return fmt.Errorf("unexpected network interface %s in Main sandbox", iface.Name)
		}
	}
	for _, addr := range []string{"192.168.0.1:443", "1.1.1.1:443"} {
		c, err := net.DialTimeout("tcp4", addr, 200*time.Millisecond)
		if err == nil {
			c.Close()
			return fmt.Errorf("Main has a direct route to %s", addr)
		}
	}
	return nil
}

func probeMainBridges(pin string) error {
	tc := tlsx.ClientConfig(pin)
	conn, err := tls.DialWithDialer(&net.Dialer{Timeout: 4 * time.Second}, "tcp", mainControl, tc)
	if err != nil {
		return fmt.Errorf("pinned Switchboard control connection: %w", err)
	}
	conn.Close()
	h := &http.Client{Timeout: 7 * time.Second, Transport: &http.Transport{},
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := h.Head("http://" + mainProvider + "/v1/models")
	if err != nil {
		return fmt.Errorf("Anthropic HTTPS bridge: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode >= 500 {
		return fmt.Errorf("Anthropic HTTPS bridge returned HTTP %d", res.StatusCode)
	}
	return nil
}
