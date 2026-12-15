package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestCodexRelay(t *testing.T) {
	var in bytes.Buffer
	r := &relay{io: t.TempDir(), dir: "/work", session: "th"}
	c := newCodexRelay(r, &in)
	c.receive([]byte(`{"method":"account/updated","params":{"ignored":true}}`))
	c.receive([]byte(`{"method":"item/commandExecution/requestApproval","id":42,"params":{"threadId":"th","itemId":"c"}}`))
	c.do([]byte(`{"op":"permission","request":"42","decision":"reject"}`))
	var reply struct {
		ID     int
		Result struct{ Decision string }
	}
	if err := json.Unmarshal(in.Bytes(), &reply); err != nil || reply.ID != 42 || reply.Result.Decision != "decline" {
		t.Fatalf("reply %+v %v", reply, err)
	}
	raw, err := os.ReadFile(filepath.Join(r.io, "raw.jsonl"))
	if err != nil || bytes.Contains(raw, []byte("account")) || !bytes.Contains(raw, []byte("requestApproval")) {
		t.Fatal("unexpected journal")
	}
}

func TestCodexThread(t *testing.T) {
	var in bytes.Buffer
	r := &relay{io: t.TempDir(), dir: "/work"}
	c := newCodexRelay(r, &in)
	receive := func(line string) {
		t.Helper()
		if err := c.receive([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	receive(`{"id":"init","result":{}}`)
	if !bytes.Contains(in.Bytes(), []byte(`"approvalPolicy":"never"`)) || !bytes.Contains(in.Bytes(), []byte(`"method":"thread/start"`)) {
		t.Fatal("missing thread configuration")
	}
	in.Reset()
	receive(`{"id":"start","result":{"thread":{"id":"thread"}}}`)
	c.do([]byte(`{"id":"task","op":"prompt","text":"check"}`))
	if !bytes.Contains(in.Bytes(), []byte(`"threadId":"thread"`)) || !bytes.Contains(in.Bytes(), []byte(`"method":"turn/start"`)) {
		t.Fatal("missing turn")
	}
	in.Reset()
	receive(`{"id":"sb-task","result":{"turn":{"id":"turn"}}}`)
	receive(`{"id":"req","method":"item/fileChange/requestApproval","params":{"threadId":"thread","itemId":"f"}}`)
	c.do([]byte(`{"op":"permission","request":"\"req\"","decision":"once"}`))
	if !bytes.Contains(in.Bytes(), []byte(`"decision":"accept"`)) || !bytes.Contains(in.Bytes(), []byte(`"id":"req"`)) {
		t.Fatalf("approval: %s", in.String())
	}
	in.Reset()
	c.do([]byte(`{"id":"stop","op":"interrupt"}`))
	if !bytes.Contains(in.Bytes(), []byte(`"method":"turn/interrupt"`)) || !bytes.Contains(in.Bytes(), []byte(`"turnId":"turn"`)) {
		t.Fatal("interrupt")
	}
}

func TestCodexDefaultPolicy(t *testing.T) {
	var in bytes.Buffer
	c := newCodexRelay(&relay{dir: "/work"}, &in)
	if err := c.receive([]byte(`{"id":"init","result":{}}`)); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{`"approvalPolicy":"never"`, `"sandbox":"danger-full-access"`} {
		if !bytes.Contains(in.Bytes(), []byte(field)) {
			t.Errorf("missing %s in %s", field, in.String())
		}
	}
}

func TestCodexRecovery(t *testing.T) {
	for _, id := range []string{"", "prior"} {
		var in bytes.Buffer
		c := newCodexRelay(&relay{dir: "/work", session: id}, &in)
		if err := c.receive([]byte(`{"id":"init","result":{}}`)); err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(in.Bytes(), []byte(`"approvalPolicy":"never"`)) || !bytes.Contains(in.Bytes(), []byte(`"sandbox":"danger-full-access"`)) ||
			bytes.Contains(in.Bytes(), []byte(`"ephemeral":true`)) || id != "" && (!bytes.Contains(in.Bytes(), []byte(`"threadId":"prior"`)) || !bytes.Contains(in.Bytes(), []byte("thread/resume")) || bytes.Contains(in.Bytes(), []byte("ephemeral"))) {
			t.Errorf("unexpected handshake: %s", in.String())
		}
	}
}
