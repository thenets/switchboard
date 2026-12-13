package version_test

import (
	"runtime"
	"testing"

	"switchboard/internal/node"
	"switchboard/internal/version"
)

// An unstamped build (go test) is "dev", build 0, and node.Version follows.
func TestDefaults(t *testing.T) {
	if version.Version != "dev" || version.Build != 0 {
		t.Fatalf("unstamped: %q build %d", version.Version, version.Build)
	}
	if node.Version != version.Version {
		t.Fatalf("node.Version %q, want version.Version %q", node.Version, version.Version)
	}
	v := version.Get()
	if v.Go != runtime.Version() || v.API != version.API || v.NodeProto != node.Proto || v.MinNodeProto != node.MinProto ||
		v.RelayProto != version.RelayProto || v.Channel != "" || v.Update != nil || v.UptimeSec < 0 {
		t.Fatalf("Get: %+v", v)
	}
}

// Every shape the Makefile stamps can name sb-node's folder.
func TestStampedVersionsAreSafe(t *testing.T) {
	for _, v := range []string{"1.4.0", "dev-4da7c9d", "dev-4da7c9d-dirty", "dev-v1.2.0-3-gabc1234-dirty", "dev-unknown"} {
		if !node.SafeVersion(v) {
			t.Errorf("node.SafeVersion(%q) is false", v)
		}
	}
}

// The release repository: unset, the placeholder and anything that is not
// "owner/name" mean no release feed.
func TestReleaseRepoSet(t *testing.T) {
	if version.ReleaseRepo != "" {
		t.Fatalf("unstamped ReleaseRepo %q", version.ReleaseRepo)
	}
	for repo, want := range map[string]bool{
		"": false, version.ReleaseRepoPlaceholder: false, "CHANGEME/other": false, "luiz": false,
		"luiz/": false, "/sb": false, "a/b/c": false, "a b/c": false, "a/b?x": false,
		"luiz/switchboard": true, "thenets-org/switch.board_2": true,
	} {
		if got := version.ReleaseRepoSet(repo); got != want {
			t.Errorf("ReleaseRepoSet(%q) = %v, want %v", repo, got, want)
		}
	}
}
