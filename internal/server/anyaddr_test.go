package server

import (
	"crypto/tls"
	"net"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"switchboard/internal/auth"
	"switchboard/internal/tlsx"
)

// --any-address (TN-494): the server listens on every address, but only
// with TLS and device auth on; without the flag a wildcard address is
// refused as before.
func TestAnyAddressNeedsTLSAndAuth(t *testing.T) {
	cert, _, err := tlsx.LoadOrCreate(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	store, err := auth.Open(filepath.Join(t.TempDir(), "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckAnyAddress(tlsx.ServerConfig(cert), store); err != nil {
		t.Fatalf("TLS and auth on: %v", err)
	}
	for name, c := range map[string]struct {
		tls  *tls.Config
		auth *auth.Store
	}{
		"no TLS":         {nil, store},
		"TLS, no cert":   {&tls.Config{}, store},
		"no device auth": {tlsx.ServerConfig(cert), nil},
	} {
		if err := CheckAnyAddress(c.tls, c.auth); err == nil {
			t.Errorf("%s: allowed", name)
		}
	}
}

func TestWildcardOnlyWithAnyAddress(t *testing.T) {
	for _, a := range []string{"0.0.0.0:7317", "[::]:7317", ":7317"} {
		if err := CheckListenAddr(a); err == nil {
			t.Errorf("CheckListenAddr(%s) allowed a wildcard", a)
		}
	}
	f := &fakeNet{open: map[string]net.Listener{}, refuse: map[string]bool{}}
	f.set(thisMac())
	newSet := func(any bool) *ListenerSet {
		return &ListenerSet{
			Port: "7317", Fixed: []string{"0.0.0.0:7317"}, AnyAddress: any, Guard: &Guard{AnyAddress: any},
			NewServer: func(a string) *http.Server {
				return &http.Server{Addr: a, Handler: http.NotFoundHandler()}
			},
			Interfaces: f.interfaces, Listen: f.listen,
			Serve: func(hs *http.Server, ln net.Listener) error { return hs.Serve(ln) },
			Every: time.Hour,
		}
	}
	if err := newSet(false).Start(); err == nil {
		t.Fatal("a wildcard listener started without --any-address")
	}
	l := newSet(true)
	if err := l.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, hs := range l.Close() {
			hs.Close()
		}
	})
	if got := addrsOf(l.List()); !reflect.DeepEqual(got, []string{"0.0.0.0:7317 any"}) {
		t.Fatalf("listeners %v", got)
	}
	// Pairing offers this machine's real addresses, not 0.0.0.0, and never
	// the Docker VM's.
	want := []string{"https://192.168.50.16:7317", "https://100.80.0.7:7317"}
	if got := l.RemoteURLs(); !reflect.DeepEqual(got, want) {
		t.Errorf("remote URLs %v, want %v", got, want)
	}
	// /health says it, and stays ok: it was asked for.
	if c := l.Check(); !c.OK || !strings.Contains(c.Detail, "every address") {
		t.Errorf("check %+v", c)
	}
}

func TestGuardInAnyAddressMode(t *testing.T) {
	g := &Guard{AnyAddress: true}
	g.SetVMNets(VMNets(Classify(thisMac())))
	for remote, want := range map[string]bool{
		"8.8.8.8:5000":            true, // the internet: let through to TLS and the token check
		"[2001:db8::1]:5000":      true,
		"192.168.50.42:5000":      true,
		"127.0.0.1:5000":          true,
		"192.168.64.2:5000":       false, // the Docker VM: never
		"[::ffff:192.168.64.2]:1": false,
		"0.0.0.0:5000":            false,
		"garbage":                 false,
	} {
		if _, got := g.Allowed(remote); got != want {
			t.Errorf("Allowed(%s) = %v, want %v", remote, got, want)
		}
	}
	// The default stays private-only.
	if _, ok := (&Guard{}).Allowed("8.8.8.8:5000"); ok {
		t.Error("the default guard lets the internet in")
	}
}
