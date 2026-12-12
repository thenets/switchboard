package machines

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"switchboard/internal/fsutil"
)

func TestStoreSchema(t *testing.T) {
	dir := t.TempDir()
	st := &store{path: filepath.Join(dir, "machines.json"), knownHosts: filepath.Join(dir, "known_hosts")}

	// Schema 0, a bare array: read, snapshot kept, rewritten as schema 1.
	old := `[{"name":"lab","host":"lab.lan","port":22,"user":"dev","key":"/k","roots":["~/w"],"host_key":"ssh-ed25519 AAAA","added":"2026-01-01T00:00:00Z"}]`
	os.WriteFile(st.path, []byte(old), 0o600)
	all, err := st.load()
	if err != nil || all["lab"] == nil || all["lab"].Host != "lab.lan" {
		t.Fatalf("schema 0: %v %v", all, err)
	}
	if b, _ := os.ReadFile(st.path + ".schema-0"); string(b) != old {
		t.Fatalf("snapshot %q", b)
	}
	if err := st.save(all); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(st.path)
	if n, _ := fsutil.SchemaOf(b); n != Schema || !strings.Contains(string(b), `"machines"`) {
		t.Fatalf("saved %s", b)
	}
	if kh, _ := os.ReadFile(st.knownHosts); !strings.Contains(string(kh), "ssh-ed25519 AAAA") {
		t.Fatalf("known_hosts %q", kh)
	}

	// Newer: refused, then forced with unknown fields kept.
	newer := `{"schema":7,"zone":"eu","machines":[{"name":"lab","host":"lab.lan","port":22,"user":"dev","key":"/k","gpu":"yes","added":"2026-01-01T00:00:00Z"}]}`
	os.WriteFile(st.path, []byte(newer), 0o600)
	if _, err := (&store{path: st.path, knownHosts: st.knownHosts}).load(); err == nil || !strings.Contains(err.Error(), "--force-schema") {
		t.Fatalf("newer accepted: %v", err)
	}
	fst := &store{path: st.path, knownHosts: st.knownHosts, force: true}
	all, err = fst.load()
	if err != nil {
		t.Fatal(err)
	}
	all["lab"].User = "ops"
	if err := fst.save(all); err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	b, _ = os.ReadFile(st.path)
	json.Unmarshal(b, &m)
	lab := m["machines"].([]any)[0].(map[string]any)
	if m["schema"] != float64(7) || m["zone"] != "eu" || lab["gpu"] != "yes" || lab["user"] != "ops" {
		t.Fatalf("forced save: %s", b)
	}
}
