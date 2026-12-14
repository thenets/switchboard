package native

import "testing"

func TestCodexStream(t *testing.T) {
	a, tr := NewAdapter("codex"), NewTranscript()
	feed := func(line string) []Signal { return a.Fold(tr, tr.Apply, []byte(line)) }
	feed(`{"kind":"ready","session":"th","version":"0.177.4"}`)
	a.Sent(Sent{Task: "t", Show: "check", Origin: "main"})
	feed(`{"kind":"reply","op":"prompt","id":"t","ok":true}`)
	if tr.State.Harness != "codex" || !tr.State.Busy || tr.Get("u-t").Str("origin") != "main" {
		t.Fatalf("start %+v", tr)
	}
	event := func(body string) []Signal { return feed(`{"kind":"event","event":` + body + `}`) }
	event(`{"method":"item/started","params":{"threadId":"th","item":{"id":"c","type":"commandExecution","command":"check"}}}`)
	sig := event(`{"method":"item/commandExecution/requestApproval","id":9,"params":{"threadId":"th","itemId":"c","command":"check"}}`)
	if len(sig) != 1 || sig[0].Kind != "waiting" || sig[0].Prompt.Request != "9" {
		t.Fatalf("request %+v", sig)
	}
	feed(`{"kind":"reply","op":"permission","ok":true,"request":"9","decision":"reject"}`)
	event(`{"method":"item/completed","params":{"threadId":"th","item":{"id":"c","type":"commandExecution","command":"check","status":"failed","exitCode":2,"aggregatedOutput":"failed"}}}`)
	if tr.Get("p-9").Str("answer") != "reject" || tr.Get("c-c").Int("exit") != 2 || tr.Get("c-c").Str("status") != "failed" {
		t.Fatalf("items %+v", tr.List())
	}
	if tr.Get("c-c")["_permission_rejected"] != true {
		t.Fatal("the failed item did not retain its linked permission rejection")
	}
	event(`{"method":"item/completed","params":{"threadId":"th","item":{"id":"declined","type":"commandExecution","command":"check","status":"declined","exitCode":2}}}`)
	if tr.Get("c-declined")["_process_completed"] != false {
		t.Fatal("the declined command counted as completed")
	}
	for _, status := range []string{"interrupted", "failed"} {
		sig = event(`{"method":"turn/completed","params":{"threadId":"th","turn":{"id":"` + status + `","status":"` + status + `"}}}`)
		if len(sig) != 1 || sig[0].Outcome != status || tr.State.Busy {
			t.Fatalf("end %+v", sig)
		}
	}
}

func TestCodexUpdatedPatch(t *testing.T) {
	a, tr := NewAdapter("codex"), NewTranscript()
	tr.State.HarnessSession = "th"
	a.Fold(tr, tr.Apply, []byte(`{"kind":"event","event":{"method":"item/fileChange/patchUpdated","params":{"threadId":"th","itemId":"f","changes":[{"path":"/work/test","kind":{"type":"update"},"diff":"@@ -1 +1 @@\n-old\n+new\n"}]}}}`))
	if it := tr.Get("c-f"); it.Int("lines_added") != 1 || it.Int("lines_removed") != 1 || it.Str("title") != "test" {
		t.Fatalf("patch %+v", it)
	}
}
