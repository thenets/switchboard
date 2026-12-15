package server

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"switchboard/internal/auth"
)

type mcpWorkerRequest struct {
	ID         string          `json:"id"`
	Op         string          `json:"op"`
	Connection string          `json:"connection"`
	Tool       string          `json:"tool"`
	Arguments  json.RawMessage `json:"arguments"`
	Request    string          `json:"request"`
}

type mcpWorkerReply struct {
	OK    bool   `json:"ok"`
	Value any    `json:"value,omitempty"`
	Error string `json:"error,omitempty"`
}

// Bound the work that untrusted local outboxes can hand to the broker at once.
var mcpWorkerSlots = make(chan struct{}, 8)

// mcpWorkerLocked only snapshots the session identity and starts the work.
// The broker checks current channel access and can acquire s.mu itself.
func (s *Server) mcpWorkerLocked(sess *Session, req mcpWorkerRequest) {
	outbox := sess.Outbox
	if outbox == "" || !toolIDRe.MatchString(req.ID) {
		return
	}
	if s.mcp == nil {
		writeMCPWorkerReply(outbox, req.ID, nil, errors.New("MCP connections are unavailable"))
		return
	}
	if !sess.live() || sess.Machine != "" || sess.Channel == "" || sess.Agent == "main" {
		writeMCPWorkerReply(outbox, req.ID, nil, errors.New("MCP requires a local channel worker"))
		return
	}
	select {
	case mcpWorkerSlots <- struct{}{}:
	default:
		writeMCPWorkerReply(outbox, req.ID, nil, errors.New("MCP worker requests are busy. Try again shortly."))
		return
	}
	caller := auth.Caller{Role: auth.Agent, Session: sess.ID}
	go func() {
		defer func() { <-mcpWorkerSlots }()
		if req.Op == "call" {
			err := markMCPWorkerCall(outbox, req.ID)
			if errors.Is(err, fs.ErrExist) {
				return
			}
			if err != nil {
				writeMCPWorkerReply(outbox, req.ID, nil, errors.New("Could not record the MCP call"))
				return
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		value, err := s.runMCPWorker(ctx, caller, req)
		writeMCPWorkerReply(outbox, req.ID, value, err)
	}()
}

func (s *Server) runMCPWorker(ctx context.Context, caller auth.Caller, req mcpWorkerRequest) (any, error) {
	switch req.Op {
	case "list":
		list := make([]map[string]string, 0)
		for _, conn := range s.mcp.broker.List() {
			if s.mcpAllowed(caller, conn) {
				list = append(list, map[string]string{"id": conn.ID, "name": conn.Name})
			}
		}
		return list, nil
	case "tools":
		conn, err := s.mcpCallConnection(caller, req.Connection)
		if err != nil {
			return nil, err
		}
		return s.mcpTools(ctx, conn)
	case "call":
		return s.mcpInvoke(ctx, caller, req.Connection, req.Tool, req.Arguments)
	case "result":
		return s.mcpResult(caller, req.Request)
	default:
		return nil, errors.New("Unknown MCP worker command")
	}
}

// Keep the marker beside the outbox, outside the worker's bind mount. A
// persisted outbox line can be read again after a crash, but the same call ID
// can only reach the broker once. Mark before invoking the tool.
func markMCPWorkerCall(outbox, id string) error {
	root, err := os.OpenRoot(filepath.Dir(outbox))
	if err != nil {
		return err
	}
	defer root.Close()
	const dir = "mcp-worker-calls"
	if err := root.Mkdir(dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	marker, err := root.OpenFile(filepath.Join(dir, id), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if err = errors.Join(marker.Sync(), marker.Close()); err != nil {
		return err
	}
	markers, err := root.Open(dir)
	if err != nil {
		return err
	}
	if err = errors.Join(markers.Sync(), markers.Close()); err != nil {
		return err
	}
	parent, err := root.Open(".")
	if err != nil {
		return err
	}
	return errors.Join(parent.Sync(), parent.Close())
}

func writeMCPWorkerReply(outbox, id string, value any, failure error) {
	reply := mcpWorkerReply{OK: failure == nil, Value: value}
	if failure != nil {
		reply.Error = failure.Error()
	}
	data, err := json.Marshal(reply)
	if err != nil {
		return
	}
	root, err := os.OpenRoot(outbox)
	if err != nil {
		return
	}
	defer root.Close()
	if err := root.Mkdir("replies", 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
		return
	}
	replies, err := root.OpenRoot("replies")
	if err != nil {
		return
	}
	defer replies.Close()
	// The worker can write to this directory. Publish the entire response in
	// one operation and refuse to replace any path the worker already put there.
	tmp := "." + rand.Text() + ".mcp.tmp"
	file, err := replies.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return
	}
	defer replies.Remove(tmp)
	_, err = file.Write(data)
	if closeErr := file.Close(); err != nil || closeErr != nil {
		return
	}
	_ = replies.Link(tmp, id+".mcp.json")
}
