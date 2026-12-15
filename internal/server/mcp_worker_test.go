package server

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"switchboard/internal/mcpconn"
)

func TestMCPWorkerOutboxUsesTheLocalSessionChannel(t *testing.T) {
	s, _ := newMCPHTTPServer(t, Config{MCP: true})
	conn, err := s.mcp.broker.Create(mcpconn.Connection{
		Name: "Channel fixture", URL: "https://example.com/mcp", Auth: "bearer", Enabled: true,
		Channels: []string{"allowed"},
	}, "test-worker-token")
	if err != nil {
		t.Fatal(err)
	}
	for _, channel := range []string{"allowed", "other"} {
		outbox := filepath.Join(t.TempDir(), "outbox")
		if err := os.Mkdir(outbox, 0700); err != nil {
			t.Fatal(err)
		}
		worker := &Session{ID: "s-" + channel, Agent: "codex", Channel: channel, Status: SessIdle, Outbox: outbox}
		s.mu.Lock()
		s.reg.Channels = append(s.reg.Channels, &Channel{ID: channel, Name: channel})
		s.reg.Sessions = append(s.reg.Sessions, worker)
		s.mcpWorkerLocked(worker, mcpWorkerRequest{ID: "list", Op: "list"})
		s.mu.Unlock()
		path := filepath.Join(outbox, "replies", "list.mcp.json")
		deadline := time.Now().Add(3 * time.Second)
		for {
			data, err := os.ReadFile(path)
			if err != nil && time.Now().Before(deadline) && errors.Is(err, fs.ErrNotExist) {
				time.Sleep(10 * time.Millisecond)
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
			var result struct {
				OK    bool
				Value []map[string]string
			}
			err = json.Unmarshal(data, &result)
			if err != nil || !result.OK {
				t.Fatalf("list result for %s: %s, %v", channel, data, err)
			}
			if channel == "allowed" && (len(result.Value) != 1 || result.Value[0]["id"] != conn.ID) ||
				channel == "other" && len(result.Value) != 0 {
				t.Fatalf("wrong visibility for %s: %s", channel, data)
			}
			break
		}
		if err := markMCPWorkerCall(outbox, "once"); err != nil {
			t.Fatal(err)
		}
		if err := markMCPWorkerCall(outbox, "once"); !errors.Is(err, fs.ErrExist) {
			t.Fatalf("a replay could claim the worker call: %v", err)
		}
	}
}
