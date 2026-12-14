package host

import (
	"strings"
	"testing"
)

func TestLinuxWorkerFirewall(t *testing.T) {
	required, err := linuxRouteDestinations([]byte(`[{"dst":"default"},{"dst":"203.0.113.0/24"},{"dst":"10.0.1.0/24"}]`))
	if err != nil {
		t.Fatal(err)
	}
	var rules strings.Builder
	rules.WriteString("-A INPUT -i sb-workers -j DROP\n-A FORWARD -i sb-workers -j SWITCHBOARD-WORKERS\n")
	rules.WriteString("-A SWITCHBOARD-WORKERS -o sb-workers -j DROP\n")
	for _, n := range required {
		rules.WriteString("-A SWITCHBOARD-WORKERS -d " + n + " -j DROP\n")
	}
	if err := validateLinuxWorkerFirewall(rules.String(), required); err != nil {
		t.Fatal(err)
	}
	for _, rules := range []string{
		"-A FORWARD -j ACCEPT\n" + rules.String(),
		"-A INPUT -j ACCEPT\n" + rules.String(),
		strings.Replace(rules.String(), "-A SWITCHBOARD-WORKERS -d 203.0.113.0/24 -j DROP\n", "", 1),
		strings.Replace(rules.String(), "-A SWITCHBOARD-WORKERS -o sb-workers -j DROP", "-A SWITCHBOARD-WORKERS -j RETURN", 1),
	} {
		if err := validateLinuxWorkerFirewall(rules, required); err == nil {
			t.Fatalf("accepted unsafe worker firewall:\n%s", rules)
		}
	}
}

func TestLinuxWorkerNetworkMustBeIsolated(t *testing.T) {
	fresh := `[{"Driver":"bridge","Scope":"local","EnableIPv6":false,"Options":{"com.docker.network.bridge.name":"sb-workers","com.docker.network.bridge.enable_icc":"false"}}]`
	if err := validateLinuxWorkerNet([]byte(fresh)); err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{strings.Replace(fresh, "false", "true", 1), strings.Replace(fresh, "sb-workers", "docker0", 1)} {
		if err := validateLinuxWorkerNet([]byte(v)); err == nil {
			t.Fatalf("accepted unsafe Docker network: %s", v)
		}
	}
}
