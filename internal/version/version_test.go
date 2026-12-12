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
