package host

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type roundTripFunc func(req *http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestMainProviderDestination(t *testing.T) {
	var requests int
	handler := providerHandler(roundTripFunc(func(req *http.Request) (*http.Response, error) {
		requests++
		if got := req.URL.String(); got != "https://api.anthropic.com/v1/messages?beta=true" {
			t.Errorf("upstream = %q", got)
		}
		if req.Host != providerHost || req.Header.Get("Forwarded") != "" || req.Header.Get("X-Forwarded-Host") != "" {
			t.Errorf("forwarded authority: host %q, forwarding headers %v", req.Host, req.Header)
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("ok"))}, nil
	}), nil)
	for _, tc := range []struct {
		method, uri, host, upgrade string
		status                     int
	}{
		{"POST", "/v1/messages?beta=true", mainProvider, "", 200},
		{"GET", "http://api.anthropic.com/v1/models", mainProvider, "", 403},
		{"GET", "/v1/models", "other.example", "", 403},
		{"CONNECT", "192.168.0.1:443", mainProvider, "", 403},
		{"GET", "/v1/models", mainProvider, "websocket", 403},
		{"GET", "/anything", mainProvider, "", 403},
	} {
		req := httptest.NewRequest(tc.method, tc.uri, nil)
		req.Host = tc.host
		req.Header.Set("Upgrade", tc.upgrade)
		req.Header.Set("Forwarded", "host=192.168.0.1")
		req.Header.Set("X-Forwarded-Host", "other.example")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != tc.status {
			t.Fatalf("%s %s returned %d, want %d", tc.method, tc.uri, w.Code, tc.status)
		}
	}
	if requests != 1 {
		t.Fatalf("%d requests reached upstream", requests)
	}
	for _, ip := range []string{"127.0.0.1", "10.0.0.1", "100.64.0.1", "172.16.0.1", "169.254.169.254", "192.168.1.1", "::1", "fe80::1", "fc00::1", "2002:7f00:1::"} {
		if providerPublicIP(netip.MustParseAddr(ip)) {
			t.Errorf("permitted non-public address %s", ip)
		}
	}
}

func TestMainControlUsesOnlyConfiguredListener(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	served := make(chan error, 1)
	go func() {
		c, err := ln.Accept()
		if err == nil {
			defer c.Close()
			_, err = io.Copy(c, c)
		}
		served <- err
	}()
	dir, err := os.MkdirTemp("/tmp", "sb-main-test.")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	if err := serveMainBridges(ctx, dir, ln.Addr().String(), nil); err != nil {
		t.Fatal(err)
	}
	c, err := net.Dial("unix", filepath.Join(dir, controlSocket))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	const message = "raw pinned TLS transport"
	if _, err := io.WriteString(c, message); err != nil {
		t.Fatal(err)
	}
	c.(*net.UnixConn).CloseWrite()
	b, err := io.ReadAll(c)
	if err != nil || string(b) != message {
		t.Fatalf("got %q, %v", b, err)
	}
	if err := <-served; err != nil {
		t.Fatal(err)
	}
}

func TestLinuxMainArguments(t *testing.T) {
	plan := mainLaunch{
		Name: "unique", Runtime: "/runtime", Pin: "pin", Image: "switchboard-main:5",
		Outbox: "/outbox", Client: "/private-client", Key: "/api-key",
	}
	s, _ := SandboxFor("linux")
	docker := strings.Join(mainDockerCommand(s, "/bin/switchboard", "/sockets", plan), " ")
	bwrap := strings.Join(bubblewrapCommand("/bin/switchboard", "/sockets", plan), " ")
	for _, item := range []struct {
		argv string
		want []string
	}{
		{docker, []string{"--network none", "--read-only", "--cap-drop ALL", "src=/private-client,dst=/run/switchboard,readonly"}},
		{bwrap, []string{"--unshare-net", "--unshare-pid", "--disable-userns", "--ro-bind /runtime /", "--clearenv",
			"--ro-bind /private-client /run/switchboard", "--ro-bind /api-key /run/anthropic/api-key"}},
	} {
		for _, want := range item.want {
			if !strings.Contains(item.argv, want) {
				t.Errorf("expected %q in %q", want, item.argv)
			}
		}
	}
}
