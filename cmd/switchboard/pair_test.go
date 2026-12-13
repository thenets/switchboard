package main

import (
	"reflect"
	"strings"
	"testing"
)

// The pairing link carries every address the server listens on (TN-472),
// as repeated url= values, the first one first: an app or a CLI that knows
// only one url= still pairs with the first.
func TestPairLinkCarriesEveryAddress(t *testing.T) {
	urls := []string{"https://192.168.50.16:7317", "https://100.80.0.7:7317"}
	link := pairLink(urls, "PIN", "CODE")
	if !strings.HasPrefix(link, "switchboard://pair?") {
		t.Fatal(link)
	}
	if i, j := strings.Index(link, "192.168.50.16"), strings.Index(link, "100.80.0.7"); i < 0 || j < i {
		t.Fatalf("order lost: %s", link)
	}
	got, pin, code, err := parsePairLink(link)
	if err != nil || !reflect.DeepEqual(got, urls) || pin != "PIN" || code != "CODE" {
		t.Fatalf("parsed %v %q %q %v", got, pin, code, err)
	}
	// The link of before (one url) still parses.
	got, _, _, err = parsePairLink("switchboard://pair?code=C&pin=P&url=https%3A%2F%2F10.0.0.2%3A7317")
	if err != nil || !reflect.DeepEqual(got, []string{"https://10.0.0.2:7317"}) {
		t.Fatalf("one-url link: %v %v", got, err)
	}
	if _, _, _, err := parsePairLink("switchboard://pair?code=C&pin=P"); err == nil {
		t.Fatal("no url: no error")
	}
}

// Which addresses go in the code: --url alone when given; else every
// address the server reaches devices on; else (loopback only) this Mac's.
func TestLinkURLs(t *testing.T) {
	all := []string{"https://192.168.50.16:7317", "https://100.80.0.7:7317"}
	if got := linkURLs("", all, "https://127.0.0.1:7317"); !reflect.DeepEqual(got, all) {
		t.Errorf("default: %v", got)
	}
	if got := linkURLs("https://100.80.0.7:7317", all, "https://127.0.0.1:7317"); !reflect.DeepEqual(got, []string{"https://100.80.0.7:7317"}) {
		t.Errorf("--url: %v", got)
	}
	if got := linkURLs("", nil, "https://127.0.0.1:7317"); !reflect.DeepEqual(got, []string{"https://127.0.0.1:7317"}) {
		t.Errorf("loopback only: %v", got)
	}
}

func TestPrivateListenDefaults(t *testing.T) {
	for _, tc := range []struct {
		in, want []string
		follow   bool
	}{
		{nil, []string{defaultAddr}, true},
		{[]string{"10.1.2.3:8123"}, []string{"127.0.0.1:8123", "10.1.2.3:8123"}, false},
		{[]string{"127.0.0.1:7777"}, []string{"127.0.0.1:7777"}, false},
		{[]string{defaultAddr, "10.1.2.3:7317"}, []string{defaultAddr, "10.1.2.3:7317"}, false},
	} {
		got, follow := privateListeners(tc.in)
		if !reflect.DeepEqual(got, tc.want) || follow != tc.follow {
			t.Errorf("%v => %v, follow=%v", tc.in, got, follow)
		}
	}
}
