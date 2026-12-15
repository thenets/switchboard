package mcpconn

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	modernVersion = "2026-07-28"
	legacyVersion = "2025-11-25"
	maxResponse   = 2 << 20
	maxArguments  = 256 << 10
	maxToolPages  = 16
	maxTools      = 1024
)

// Tool is the discovery metadata exposed to the owner and to scoped callers.
// ReadOnly is the server's advisory annotation. The caller enforces policy.
type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
	ReadOnly    bool            `json:"read_only"`
}

type remoteTool struct {
	Tool
	headers []toolHeader
}

// UpstreamError retains status and JSON-RPC code for classification without
// including provider error messages, response bodies or URLs.
type UpstreamError struct {
	Status  int
	RPCCode int
	reason  string
}

func (e *UpstreamError) Error() string {
	if e.reason != "" {
		return "MCP server " + e.reason
	}
	if e.RPCCode != 0 {
		return fmt.Sprintf("MCP server returned JSON-RPC error %d", e.RPCCode)
	}
	return fmt.Sprintf("MCP server returned HTTP status %d", e.Status)
}

func (e *UpstreamError) Is(target error) bool {
	return target == ErrUpstream || (target == ErrAuthRequired &&
		(e.Status == http.StatusUnauthorized || e.Status == http.StatusForbidden))
}

type rpcReply struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      int             `json:"id"`
	Method  string          `json:"method"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code int `json:"code"`
	} `json:"error"`
}

type session struct {
	client    *http.Client
	endpoint  string
	token     Token
	version   string
	sessionID string
	nextID    int
	revision  uint64
}

func (b *Broker) Tools(ctx context.Context, id string) ([]Tool, error) {
	return b.tools(ctx, id, 0)
}

// ToolsForConnection binds discovery to a specific owner configuration snapshot.
func (b *Broker) ToolsForConnection(ctx context.Context, original Connection) ([]Tool, error) {
	if original.Revision == 0 {
		return nil, ErrConflict
	}
	return b.tools(ctx, original.ID, original.Revision)
}

func (b *Broker) tools(ctx context.Context, id string, revision uint64) ([]Tool, error) {
	s, timeout, err := b.session(id, revision)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := s.connect(ctx); err != nil {
		return nil, err
	}
	defer s.close(ctx)
	remote, err := s.list(ctx)
	if err != nil {
		return nil, err
	}
	tools := make([]Tool, 0, len(remote))
	for _, tool := range remote {
		tools = append(tools, tool.Tool)
	}
	return tools, nil
}

func (b *Broker) Call(ctx context.Context, id, tool string, args json.RawMessage) (json.RawMessage, error) {
	return b.call(ctx, id, 0, tool, args, nil)
}

// CallForConnection acquires credentials and an endpoint atomically with the
// revision check. A change to the connection invalidates earlier approvals.
func (b *Broker) CallForConnection(ctx context.Context, original Connection, tool string, args json.RawMessage) (json.RawMessage, error) {
	if original.Revision == 0 {
		return nil, ErrConflict
	}
	return b.call(ctx, original.ID, original.Revision, tool, args, nil)
}

// CallReviewedTool verifies the definition in the same discovery used by the
// call, preventing a changed definition from bypassing the owner's review.
func (b *Broker) CallReviewedTool(ctx context.Context, original Connection, tool Tool, args json.RawMessage) (json.RawMessage, error) {
	if original.Revision == 0 {
		return nil, ErrConflict
	}
	return b.call(ctx, original.ID, original.Revision, tool.Name, args, &tool)
}

func (b *Broker) call(ctx context.Context, id string, revision uint64, tool string, args json.RawMessage, reviewed *Tool) (json.RawMessage, error) {
	if !validToolName(tool) {
		return nil, fmt.Errorf("%w: invalid tool name", ErrInvalid)
	}
	var arguments map[string]any
	if len(args) == 0 {
		args = json.RawMessage(`{}`)
	}
	if len(args) > maxArguments || decodeJSON(args, &arguments) != nil || arguments == nil {
		return nil, fmt.Errorf("%w: tool arguments must be a JSON object within the size limit", ErrInvalid)
	}
	s, timeout, err := b.session(id, revision)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := s.connect(ctx); err != nil {
		return nil, err
	}
	defer s.close(ctx)
	remote, err := s.list(ctx)
	if err != nil {
		return nil, err
	}
	for _, definition := range remote {
		if tool == definition.Name {
			if reviewed != nil && (reviewed.Description != definition.Description ||
				reviewed.ReadOnly != definition.ReadOnly || !bytes.Equal(reviewed.InputSchema, definition.InputSchema)) {
				return nil, fmt.Errorf("%w: tool definition changed; review it again", ErrConflict)
			}
			headers, err := callHeaders(definition.headers, arguments)
			if err != nil {
				return nil, err
			}
			if _, _, err := b.session(id, s.revision); err != nil {
				return nil, err
			}
			result, _, err := s.rpc(ctx, "tools/call", map[string]any{"name": tool, "arguments": arguments}, headers, false)
			if err != nil {
				return nil, err
			}
			var mode struct {
				ResultType string `json:"resultType"`
			}
			if json.Unmarshal(result, &mode) != nil {
				return nil, &UpstreamError{reason: "returned an invalid tool result"}
			}
			if mode.ResultType == "input_required" {
				return nil, &UpstreamError{reason: "requires an unsupported follow-up interaction"}
			}
			return redactResult(result, s.token)
		}
	}
	return nil, fmt.Errorf("%w: tool is unavailable on the MCP server", ErrInvalid)
}

func (b *Broker) session(id string, revision uint64) (*session, time.Duration, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	e, ok := b.entries[id]
	if !ok {
		return nil, 0, ErrNotFound
	}
	if !e.connection.Enabled {
		return nil, 0, ErrDisabled
	}
	if revision != 0 && revision != e.connection.Revision {
		return nil, 0, ErrConflict
	}
	token := e.secret.Token
	if !validBearer(token.AccessToken) || (!token.ExpiresAt.IsZero() && !time.Now().Before(token.ExpiresAt)) {
		return nil, 0, ErrAuthRequired
	}
	return &session{client: e.outbound.client, endpoint: e.connection.URL, token: token, revision: e.connection.Revision}, e.outbound.timeout, nil
}

func (s *session) connect(ctx context.Context) error {
	s.version = modernVersion
	if _, _, err := s.rpc(ctx, "server/discover", nil, nil, false); err != nil {
		var upstream *UpstreamError
		if !errors.As(err, &upstream) || errors.Is(err, ErrAuthRequired) ||
			upstream.RPCCode == -32020 || upstream.RPCCode == -32022 ||
			(upstream.Status != http.StatusBadRequest && upstream.RPCCode != -32601) {
			return err
		}
	} else {
		return nil
	}

	s.version = ""
	params := map[string]any{
		"protocolVersion": legacyVersion,
		"clientInfo":      map[string]string{"name": "Switchboard", "version": "1"},
		"capabilities":    map[string]any{},
	}
	raw, headers, err := s.rpc(ctx, "initialize", params, nil, false)
	if err != nil {
		return err
	}
	var initialized struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if json.Unmarshal(raw, &initialized) != nil {
		return &UpstreamError{reason: "returned an invalid initialization result"}
	}
	switch initialized.ProtocolVersion {
	case legacyVersion, "2025-06-18", "2025-03-26":
		s.version = initialized.ProtocolVersion
	default:
		return &UpstreamError{reason: "uses an unsupported protocol revision"}
	}
	s.sessionID = headers.Get("Mcp-Session-Id")
	if !validSessionID(s.sessionID) {
		return &UpstreamError{reason: "returned an invalid session identifier"}
	}
	_, _, err = s.rpc(ctx, "notifications/initialized", nil, nil, true)
	return err
}

func validSessionID(id string) bool {
	if len(id) > 1024 {
		return false
	}
	for _, ch := range id {
		if ch < 0x21 || ch > 0x7e {
			return false
		}
	}
	return true
}

func (s *session) close(ctx context.Context) {
	if s.sessionID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, s.endpoint, nil)
	if err != nil {
		return
	}
	s.setHeaders(req)
	resp, err := s.client.Do(req)
	if err == nil {
		resp.Body.Close()
	}
}

func (s *session) list(ctx context.Context) ([]remoteTool, error) {
	tools := make([]remoteTool, 0)
	cursor := ""
	seenCursors := make(map[string]bool)
	seenTools := make(map[string]bool)
	total := 0
	for range maxToolPages {
		params := make(map[string]any)
		if cursor != "" {
			params["cursor"] = cursor
		}
		raw, _, err := s.rpc(ctx, "tools/list", params, nil, false)
		if err != nil {
			return nil, err
		}
		total += len(raw)
		var page struct {
			Tools []struct {
				Name        string          `json:"name"`
				Description string          `json:"description"`
				InputSchema json.RawMessage `json:"inputSchema"`
				Annotations struct {
					ReadOnly    bool  `json:"readOnlyHint"`
					Destructive *bool `json:"destructiveHint"`
				} `json:"annotations"`
			} `json:"tools"`
			NextCursor string `json:"nextCursor"`
		}
		if total > maxResponse || json.Unmarshal(raw, &page) != nil || page.Tools == nil ||
			len(page.Tools)+len(tools) > maxTools {
			return nil, &UpstreamError{reason: "returned an invalid or oversized tool list"}
		}
		for _, item := range page.Tools {
			var schema map[string]any
			if !validToolName(item.Name) || redactString(item.Name, s.token.secrets()) != item.Name || len(item.Description) > 32<<10 ||
				decodeJSON(item.InputSchema, &schema) != nil || schema == nil || seenTools[item.Name] {
				continue
			}
			var headers []toolHeader
			if s.version == modernVersion {
				var valid bool
				headers, valid = extractToolHeaders(schema)
				if !valid {
					continue
				}
			}
			safeSchema, err := json.Marshal(redactValue(schema, s.token.secrets()))
			if err != nil {
				continue
			}
			seenTools[item.Name] = true
			tools = append(tools, remoteTool{
				Tool: Tool{
					Name: item.Name, Description: redactString(item.Description, s.token.secrets()), InputSchema: safeSchema,
					ReadOnly: item.Annotations.ReadOnly && (item.Annotations.Destructive == nil || !*item.Annotations.Destructive),
				},
				headers: headers,
			})
		}
		cursor = page.NextCursor
		if cursor == "" {
			return tools, nil
		}
		if len(cursor) > 4096 || seenCursors[cursor] {
			return nil, &UpstreamError{reason: "returned invalid tool pagination"}
		}
		seenCursors[cursor] = true
	}
	return nil, &UpstreamError{reason: "returned too many tool pages"}
}

func (s *session) rpc(ctx context.Context, method string, params map[string]any, custom http.Header, notification bool) (json.RawMessage, http.Header, error) {
	message := map[string]any{"jsonrpc": "2.0", "method": method}
	if !notification {
		s.nextID++
		message["id"] = s.nextID
	}
	if s.version == modernVersion {
		if params == nil {
			params = make(map[string]any)
		}
		params["_meta"] = map[string]any{
			"io.modelcontextprotocol/protocolVersion":    modernVersion,
			"io.modelcontextprotocol/clientInfo":         map[string]string{"name": "Switchboard", "version": "1"},
			"io.modelcontextprotocol/clientCapabilities": map[string]any{},
		}
	}
	if params != nil {
		message["params"] = params
	}
	body, err := json.Marshal(message)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: invalid JSON-RPC request", ErrInvalid)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, nil, fmt.Errorf("%w: invalid endpoint", ErrInvalid)
	}
	s.setHeaders(req)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if s.version == modernVersion {
		req.Header.Set("Mcp-Method", method)
		if name, ok := params["name"].(string); ok {
			req.Header.Set("Mcp-Name", encodeHeader(name))
		}
		for key, values := range custom {
			req.Header[key] = values
		}
	}
	response, err := s.client.Do(req)
	if err != nil {
		return nil, nil, requestError(ctx, err)
	}
	defer response.Body.Close()
	status := response.StatusCode
	if status >= 300 && status < 400 {
		return nil, nil, &UpstreamError{Status: status, reason: "redirected the request; configure the final HTTPS endpoint"}
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return nil, nil, &UpstreamError{Status: status, reason: "rejected authorization"}
	}
	if notification {
		if status < 200 || status >= 300 {
			return nil, nil, &UpstreamError{Status: status}
		}
		return nil, response.Header, nil
	}
	limited := &io.LimitedReader{R: response.Body, N: maxResponse + 1}
	media, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	var reply rpcReply
	switch media {
	case "application/json":
		raw, readErr := io.ReadAll(limited)
		if readErr != nil {
			err = readErr
		} else {
			err = json.Unmarshal(raw, &reply)
		}
	case "text/event-stream":
		reply, err = readSSE(limited, s.nextID)
	default:
		err = errors.New("unexpected content type")
	}
	if limited.N <= 0 {
		return nil, nil, &UpstreamError{reason: "response exceeds the size limit"}
	}
	if status < 200 || status >= 300 {
		e := &UpstreamError{Status: status}
		if err == nil && reply.JSONRPC == "2.0" && reply.Error != nil {
			e.RPCCode = reply.Error.Code
		}
		return nil, nil, e
	}
	if ctx.Err() != nil {
		return nil, nil, ctx.Err()
	}
	if err != nil || reply.JSONRPC != "2.0" || reply.ID != s.nextID || reply.Method != "" {
		return nil, nil, &UpstreamError{reason: "returned an invalid Streamable HTTP response"}
	}
	if reply.Error != nil {
		return nil, nil, &UpstreamError{RPCCode: reply.Error.Code}
	}
	if !bytes.HasPrefix(bytes.TrimSpace(reply.Result), []byte("{")) {
		return nil, nil, &UpstreamError{reason: "returned an invalid JSON-RPC result"}
	}
	return reply.Result, response.Header, nil
}

func (s *session) setHeaders(req *http.Request) {
	req.Header.Set("Authorization", "Bearer "+s.token.AccessToken)
	if s.version != "" {
		req.Header.Set("MCP-Protocol-Version", s.version)
	}
	if s.sessionID != "" {
		req.Header.Set("Mcp-Session-Id", s.sessionID)
	}
}

func requestError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, ErrInvalid) {
		return fmt.Errorf("%w: destination rejected by outbound policy", ErrInvalid)
	}
	var timeout net.Error
	if errors.As(err, &timeout) && timeout.Timeout() {
		return &UpstreamError{reason: "did not respond in time"}
	}
	return &UpstreamError{reason: "could not be reached over verified HTTPS"}
}

func readSSE(r io.Reader, id int) (rpcReply, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 4096), maxResponse)
	scanner.Split(splitSSELine)
	var data bytes.Buffer
	first := true
	for scanner.Scan() {
		line := scanner.Bytes()
		if first {
			line = bytes.TrimPrefix(line, []byte{0xef, 0xbb, 0xbf})
			first = false
		}
		if len(line) == 0 {
			if len(bytes.TrimSpace(data.Bytes())) == 0 {
				data.Reset()
				continue
			}
			var reply rpcReply
			err := json.Unmarshal(data.Bytes(), &reply)
			data.Reset()
			if err != nil {
				return rpcReply{}, err
			}
			if reply.Method == "" && reply.ID == id {
				return reply, nil
			}
			continue
		}
		field, value, _ := bytes.Cut(line, []byte(":"))
		if string(field) == "data" {
			data.Write(bytes.TrimPrefix(value, []byte(" ")))
			data.WriteByte('\n')
		}
	}
	if err := scanner.Err(); err != nil {
		return rpcReply{}, err
	}
	return rpcReply{}, io.ErrUnexpectedEOF
}

func splitSSELine(data []byte, atEOF bool) (int, []byte, error) {
	if at := bytes.IndexAny(data, "\r\n"); at >= 0 {
		if data[at] == '\r' {
			if at+1 == len(data) && !atEOF {
				return 0, nil, nil
			}
			if at+1 < len(data) && data[at+1] == '\n' {
				return at + 2, data[:at], nil
			}
		}
		return at + 1, data[:at], nil
	}
	if atEOF && len(data) > 0 {
		return len(data), data, nil
	}
	return 0, nil, nil
}

func validToolName(name string) bool {
	return name != "" && len(name) <= 256 && utf8.ValidString(name) &&
		!strings.ContainsFunc(name, unicode.IsControl)
}

func decodeJSON(data []byte, dest any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	if err := d.Decode(dest); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return errors.New("unexpected additional JSON data")
	}
	return nil
}
