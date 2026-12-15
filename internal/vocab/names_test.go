package vocab

import (
	"slices"
	"testing"
)

func TestNames(t *testing.T) {
	n := Names{Recent: []string{"DedOTP", "Tailscale", "OpenLinear"}}
	for _, tc := range []struct{ in, want string }{
		{"Yeah, so yeah, just ask it to take a look into that OTP and give me a summary.", "Yeah, so yeah, just ask it to take a look into DedOTP and give me a summary."},
		{"Check dead OTP and tail scale.", "Check DedOTP and Tailscale."},
		{"Open the ded O T P project.", "Open the DedOTP project."},
		{"No projeto dead OTP, abra o open linear.", "No projeto DedOTP, abra o OpenLinear."},
		{"Tailscale I think is ready.", "Tailscale I think is ready."},
		{"Look at `dead OTP` then dead OTP.", "Look at `dead OTP` then DedOTP."},
	} {
		if got := n.Resolve(tc.in); got != tc.want {
			t.Errorf("%q => %q, want %q", tc.in, got, tc.want)
		}
	}
	for _, text := range []string{"Enter that OTP in the app", "that OTP", "The OTP project", "Copy that OTP code", "I said DedOTP, not that OTP.", "OTP", "Use that OTP to log in", "Cole esse OTP no aplicativo", "Check `that OTP` project", "that OTP is valid for the app", "The app rejected that OTP", "Check that OTP for my account"} {
		if got := n.Resolve(text); got != text {
			t.Errorf("%q became %q", text, got)
		}
	}
	if got := (Names{}).Resolve("that OTP project"); got != "that OTP project" {
		t.Fatal(got)
	}
	if got := (Names{Recent: []string{"DedOTP", "DadOTP"}}).Resolve("that OTP project"); got != "that OTP project" {
		t.Fatal(got)
	}
}

func TestNameDictionary(t *testing.T) {
	n := Names{Recent: []string{"DedOTP"}, Learned: []Pair{{Heard: "that OTP", Meant: "DedOTP"}, {Heard: "dead OTP", Meant: "OtherApp"}}}
	if got := n.Hints([]string{"dedotp", "CLI"}); !slices.Equal(got, []string{"DedOTP", "OtherApp", "CLI"}) {
		t.Fatal(got)
	}
	if got := n.Resolve("check dead OTP"); got != "check OtherApp" {
		t.Fatal(got)
	}
	if got := n.Resolve("enter that OTP in the app"); got != "enter that OTP in the app" {
		t.Fatal(got)
	}
	if AllowSwap("enter that OTP", "that OTP", "DedOTP") {
		t.Fatal("unsafe learned swap")
	}
	n.Learned = append(n.Learned, Pair{Heard: "OtherApp", Meant: "ThirdApp"})
	if got := n.Resolve("check dead OTP"); got != "check dead OTP" {
		t.Fatal(got)
	}
}
