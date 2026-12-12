package update

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestRealSelftest runs RealSelftest on a real build, when one is named:
//
//	SB_SELFTEST_DIR=<a folder with bin/switchboard> go test ./internal/update -run RealSelftest
//
// (make build, then a folder with bin/ pointing at it). It starts a
// throwaway serve on a free loopback port over a scratch state folder.
func TestRealSelftest(t *testing.T) {
	dir := os.Getenv("SB_SELFTEST_DIR")
	if dir == "" {
		t.Skip("SB_SELFTEST_DIR not set")
	}
	out, err := exec.Command(filepath.Join(dir, "bin", "switchboard"), "version", "--json").Output()
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Version        string `json:"version"`
		Build          int    `json:"build"`
		Commit         string `json:"commit"`
		RegistrySchema int    `json:"registry_schema"`
	}
	json.Unmarshal(out, &v)
	c := Compat{Format: 1, Version: v.Version, Build: v.Build, Commit: v.Commit, Schema: v.RegistrySchema}
	state := t.TempDir()
	os.WriteFile(filepath.Join(state, "registry.json"), []byte(`{"schema":1}`), 0o600)
	if err := RealSelftest(context.Background(), dir, c, state, true); err != nil {
		t.Fatal(err)
	}
	c.Build++
	if err := RealSelftest(context.Background(), dir, c, state, false); err == nil {
		t.Fatal("a wrong build passed")
	}
}
