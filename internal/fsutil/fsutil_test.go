package fsutil

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range ents {
		out = append(out, e.Name())
	}
	sort.Strings(out)
	return out
}

func TestWriteFileAtomicFailureLeavesOldFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	if err := WriteFileAtomic(path, []byte(`{"v":1}`)); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode().Perm())
	}
	orig := writeData
	t.Cleanup(func() { writeData = orig })
	writeData = func(f *os.File, data []byte) (int, error) { // half, then the disk fills
		n, _ := f.Write(data[:len(data)/2])
		return n, errors.New("injected: no space left on device")
	}
	if err := WriteFileAtomic(path, []byte(`{"v":2,"padding":"xxxxxxxxxxxxxxxx"}`)); err == nil {
		t.Fatal("injected failure not reported")
	}
	if got := read(t, path); got != `{"v":1}` {
		t.Fatalf("old file damaged: %q", got)
	}
	if got := names(t, dir); len(got) != 1 || got[0] != "state.json" {
		t.Fatalf("temporary file left behind: %v", got)
	}
}

func TestWriteStateFileKeepsLastGoodCopy(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "registry.json")
	for _, v := range []string{`{"v":1}`, `{"v":2}`, `{"v":3}`} {
		if err := WriteStateFile(path, []byte(v)); err != nil {
			t.Fatal(err)
		}
	}
	if read(t, path) != `{"v":3}` || read(t, path+PrevSuffix) != `{"v":2}` {
		t.Fatalf("main %q prev %q", read(t, path), read(t, path+PrevSuffix))
	}
	// A corrupt current file never replaces the last good copy.
	os.WriteFile(path, []byte(`{"v":`), 0o600)
	if err := WriteStateFile(path, []byte(`{"v":4}`)); err != nil {
		t.Fatal(err)
	}
	if read(t, path) != `{"v":4}` || read(t, path+PrevSuffix) != `{"v":2}` {
		t.Fatalf("after corrupt: main %q prev %q", read(t, path), read(t, path+PrevSuffix))
	}
}

func TestReadStateFileRecoversFromPrev(t *testing.T) {
	ResetRecoveries()
	t.Cleanup(ResetRecoveries)
	dir := t.TempDir()
	path := filepath.Join(dir, "registry.json")
	WriteStateFile(path, []byte(`{"v":1}`))
	WriteStateFile(path, []byte(`{"v":2}`))
	os.WriteFile(path, []byte("{\"v\":2,\x00\x00"), 0o600) // torn

	data, err := ReadStateFile(path, ParseObject)
	if err != nil || string(data) != `{"v":1}` {
		t.Fatalf("got %q %v", data, err)
	}
	if read(t, path) != `{"v":1}` {
		t.Fatalf("main not restored: %q", read(t, path))
	}
	var corrupt []string
	for _, n := range names(t, dir) {
		if strings.HasPrefix(n, "registry.json.corrupt-") {
			corrupt = append(corrupt, n)
		}
	}
	if len(corrupt) != 1 || read(t, filepath.Join(dir, corrupt[0])) != "{\"v\":2,\x00\x00" {
		t.Fatalf("bad file not moved aside intact: %v", names(t, dir))
	}
	recs := Recoveries()
	if len(recs) != 1 || recs[0].Path != path || recs[0].Corrupt != filepath.Join(dir, corrupt[0]) {
		t.Fatalf("recoveries %+v", recs)
	}
	if !strings.Contains(recs[0].String(), "recovered from last-good registry.json.prev") {
		t.Fatalf("recovery line %q", recs[0])
	}

	// A missing main file with a good copy comes back too.
	os.Remove(path)
	if data, err := ReadStateFile(path, ParseObject); err != nil || string(data) != `{"v":1}` {
		t.Fatalf("missing main: %q %v", data, err)
	}
	if len(Recoveries()) != 2 {
		t.Fatalf("recoveries %+v", Recoveries())
	}
}

func TestReadStateFileBothBadTouchesNothing(t *testing.T) {
	ResetRecoveries()
	t.Cleanup(ResetRecoveries)
	dir := t.TempDir()
	path := filepath.Join(dir, "auth.json")
	os.WriteFile(path, []byte(`{"secret":`), 0o600)
	os.WriteFile(path+PrevSuffix, []byte(`not json`), 0o600)
	before := names(t, dir)

	_, err := ReadStateFile(path, ParseObject)
	if !errors.Is(err, ErrBothBad) || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), path+PrevSuffix) {
		t.Fatalf("error %v", err)
	}
	if got := names(t, dir); strings.Join(got, ",") != strings.Join(before, ",") {
		t.Fatalf("files changed: %v -> %v", before, got)
	}
	if read(t, path) != `{"secret":` || read(t, path+PrevSuffix) != `not json` {
		t.Fatal("contents changed")
	}

	// Corrupt with no last good copy: refused too, never an empty start.
	os.Remove(path + PrevSuffix)
	if _, err := ReadStateFile(path, ParseObject); !errors.Is(err, ErrBothBad) {
		t.Fatalf("no prev: %v", err)
	}
	if read(t, path) != `{"secret":` || len(Recoveries()) != 0 {
		t.Fatal("touched")
	}

	// A good copy that is not valid: also refused.
	os.WriteFile(path+PrevSuffix, []byte(`[1]`), 0o600)
	if _, err := ReadStateFile(path, ParseObject); !errors.Is(err, ErrBothBad) {
		t.Fatalf("array prev: %v", err)
	}
}

func TestReadStateFileFresh(t *testing.T) {
	_, err := ReadStateFile(filepath.Join(t.TempDir(), "x.json"), ParseObject)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("fresh: %v", err)
	}
}

func TestSecureDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	os.Mkdir(dir, 0o755)
	os.Chmod(dir, 0o755)
	if changed, err := SecureDir(dir); err != nil || !changed {
		t.Fatalf("changed %v %v", changed, err)
	}
	if fi, _ := os.Stat(dir); fi.Mode().Perm() != 0o700 {
		t.Fatalf("mode %v", fi.Mode().Perm())
	}
	if changed, _ := SecureDir(dir); changed {
		t.Fatal("changed a 0700 dir")
	}
}

type inner struct {
	ID   string `json:"id"`
	Note string `json:"note,omitempty"`
}

type outer struct {
	Schema int      `json:"schema"`
	Name   string   `json:"name,omitempty"`
	Kid    inner    `json:"kid"`
	List   []*inner `json:"list"`
}

func TestExtrasRoundTrip(t *testing.T) {
	in := `{"schema":2,"name":"a","future":{"x":[1,2]},
		"kid":{"id":"k","note":"n","deep":true},
		"list":[{"id":"e1","color":"red"},{"id":"e2"},{"id":"e3","size":3}]}`
	var v outer
	if err := json.Unmarshal([]byte(in), &v); err != nil {
		t.Fatal(err)
	}
	ex := CollectExtras([]byte(in), &v)
	if ex == nil {
		t.Fatal("no extras found")
	}
	// This binary changes what it knows: clears a field, drops e3, adds e4.
	v.Name, v.Kid.Note = "", ""
	v.List = []*inner{v.List[0], v.List[1], {ID: "e4"}}
	data, _ := json.MarshalIndent(v, "", "  ")
	out, err := ex.Merge(data)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	if _, ok := got["future"]; !ok {
		t.Fatalf("top-level unknown lost: %s", out)
	}
	if _, ok := got["name"]; ok {
		t.Fatalf("a cleared known field came back: %s", out)
	}
	kid := got["kid"].(map[string]any)
	if kid["deep"] != true || kid["note"] != nil {
		t.Fatalf("nested: %s", out)
	}
	list := got["list"].([]any)
	if list[0].(map[string]any)["color"] != "red" || len(list) != 3 || list[2].(map[string]any)["size"] != nil {
		t.Fatalf("list: %s", out)
	}

	// Nothing unknown: no extras, and Merge is the identity.
	var plain outer
	if CollectExtras([]byte(`{"schema":1,"kid":{"id":"k"},"list":[{"id":"a"}]}`), &plain) != nil {
		t.Fatal("extras from a known-only file")
	}
	var none *Extras
	if b, _ := none.Merge([]byte(`{"a":1}`)); string(b) != `{"a":1}` {
		t.Fatal("nil merge changed data")
	}
}
