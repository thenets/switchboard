package auth

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"switchboard/internal/fsutil"
)

// fixture is a generated auth.json: a random secret, one device.
func fixture(t *testing.T, schema int, extra string) (string, []byte) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "auth.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	code, _, err := s.NewCode("phone", Owner, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Claim(code, ""); err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	json.Unmarshal(mustRead(t, path), &m)
	if schema < 0 {
		delete(m, "schema")
	} else {
		m["schema"] = schema
	}
	if extra != "" {
		m[extra] = map[string]any{"kept": true}
	}
	b, _ := json.Marshal(m)
	os.WriteFile(path, b, 0o600)
	os.Remove(path + fsutil.PrevSuffix)
	return path, b
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestOpenSchema(t *testing.T) {
	// Schema 0 (no field): read, stamped 1.
	path, _ := fixture(t, -1, "")
	if _, err := Open(path); err != nil {
		t.Fatal(err)
	}
	if n, _ := fsutil.SchemaOf(mustRead(t, path)); n != Schema {
		t.Fatalf("schema %d", n)
	}

	// Newer: refused untouched, accepted with force, unknown fields kept.
	path, orig := fixture(t, Schema+1, "future")
	if _, err := Open(path); err == nil || !strings.Contains(err.Error(), "--force-schema") {
		t.Fatalf("newer accepted: %v", err)
	}
	if string(mustRead(t, path)) != string(orig) {
		t.Fatal("refused file changed")
	}
	s, err := OpenForce(path, true)
	if err != nil {
		t.Fatal(err)
	}
	if devs := s.Devices(); len(devs) != 1 {
		t.Fatalf("devices %d", len(devs))
	} else if err := s.Revoke(devs[0].ID); err != nil { // forces a save
		t.Fatal(err)
	}
	var m map[string]any
	json.Unmarshal(mustRead(t, path), &m)
	if m["schema"] != float64(Schema+1) || m["future"] == nil {
		t.Fatalf("forced save: schema %v future %v", m["schema"], m["future"])
	}
}

func TestOpenRecoversAndRefusesBothBad(t *testing.T) {
	fsutil.ResetRecoveries()
	t.Cleanup(fsutil.ResetRecoveries)
	path, good := fixture(t, Schema, "")
	os.WriteFile(path+fsutil.PrevSuffix, good, 0o600)
	os.WriteFile(path, []byte(`{"secret":"short","devices":[]}`), 0o600) // parses, unusable
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Devices()) != 1 || len(fsutil.Recoveries()) != 1 {
		t.Fatalf("not recovered: %d devices, %v", len(s.Devices()), fsutil.Recoveries())
	}

	dir := t.TempDir()
	path = filepath.Join(dir, "auth.json")
	os.WriteFile(path, []byte(`{`), 0o600)
	os.WriteFile(path+fsutil.PrevSuffix, []byte(`{`), 0o600)
	if _, err := Open(path); !errors.Is(err, fsutil.ErrBothBad) {
		t.Fatalf("both bad: %v", err)
	}
	if string(mustRead(t, path)) != `{` {
		t.Fatal("touched; a new secret would unpair every device")
	}
}
