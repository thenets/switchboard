package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"switchboard/internal/auth"
	"switchboard/internal/mcpconn"
)

const (
	mcpApprovalPrefix  = "rmcp-"
	mcpApprovalTTL     = 10 * time.Minute
	mcpResultTTL       = 30 * time.Minute
	mcpMaxCalls        = 128
	mcpMaxStoredResult = 256 << 10
)

var mcpReviewEpoch = rand.Text()

type mcpServer struct {
	broker   *mcpconn.Broker
	mu       sync.Mutex
	configMu sync.Mutex
	calls    map[string]*mcpInvocation
	oauth    *mcpOAuth
}

type mcpInvocation struct {
	id      string
	caller  auth.Caller
	channel string
	conn    mcpconn.Connection
	tool    mcpconn.Tool
	args    json.RawMessage
	created time.Time
	state   string
	result  json.RawMessage
	failure string
}

type mcpCallReply struct {
	ID     string          `json:"id"`
	State  string          `json:"state"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

func (i *mcpInvocation) reply() mcpCallReply {
	return mcpCallReply{ID: i.id, State: i.state, Result: i.result, Error: i.failure}
}

func (i *mcpInvocation) approval() ActionRequest {
	detail := "Provider " + i.conn.Name + "\nTool " + i.tool.Name
	if !i.tool.ReadOnly {
		detail += "\nThis tool may change data."
	}
	if i.tool.Description != "" {
		detail += "\n\n" + clip(i.tool.Description, 500)
	}
	detail += "\n\nArguments\n" + string(i.args)
	return ActionRequest{ID: i.id, Kind: "mcp.call", Channel: i.channel, Target: i.conn.ID, Label: i.conn.Name,
		Title: "Run " + i.tool.Name + " on " + i.conn.Name + "?", Detail: detail, Asked: i.created}
}

func (m *mcpServer) prune(now time.Time) {
	for id, i := range m.calls {
		switch {
		case i.state == "pending" && now.Sub(i.created) >= mcpApprovalTTL:
			i.state, i.failure = "expired", "Approval expired. Ask for the tool again."
			i.args = nil
		case i.state != "running" && now.Sub(i.created) >= mcpResultTTL:
			delete(m.calls, id)
		}
	}
}

func (s *Server) mcpAllowed(c auth.Caller, conn mcpconn.Connection) bool {
	if !conn.Enabled {
		return false
	}
	switch c.Role {
	case auth.Owner:
		return true
	case auth.Main:
		return conn.Main
	case auth.Agent, mcpAssistant:
		channel := s.mcpCallerChannel(c)
		return channel != "" && slices.Contains(conn.Channels, channel)
	}
	return false
}

func (s *Server) mcpCallConnection(c auth.Caller, id string) (mcpconn.Connection, error) {
	conn, err := s.mcp.broker.Get(id)
	if errors.Is(err, mcpconn.ErrNotFound) {
		for _, match := range s.mcp.broker.List() {
			if !strings.EqualFold(match.Name, id) || !s.mcpAllowed(c, match) {
				continue
			}
			if conn.ID != "" {
				return mcpconn.Connection{}, errors.New("Multiple MCP connections have that name. Use the connection ID.")
			}
			conn = match
		}
		if conn.ID != "" {
			return conn, nil
		}
	}
	if err != nil {
		return conn, err
	}
	if !s.mcpAllowed(c, conn) {
		return conn, errors.New("MCP connection is disabled or unavailable to this session")
	}
	return conn, nil
}

func mcpSameCaller(a, b auth.Caller) bool {
	// Assistant turns in the same channel and plan share request history.
	return a.Role == b.Role && a.Device == b.Device && a.Session == b.Session &&
		a.AssistantChannel == b.AssistantChannel && a.AssistantPlan == b.AssistantPlan
}

// Called under s.mu while composing a dispatched message. The prompt is
// a hint. Access is still enforced on every request.
func (s *Server) mcpWorkerInstructionsLocked(sess *Session) string {
	if s.mcp == nil || sess.Channel == "" || (sess.Machine != "" && s.cfg.MCPWorkerURL == "") {
		return ""
	}
	for _, c := range s.mcp.broker.List() {
		if c.Enabled && slices.Contains(c.Channels, sess.Channel) {
			command := "switchboard mcp"
			if sess.Machine != "" {
				command = s.cfg.Machines.Exe(sess.Machine) + " mcp"
			}
			return "[Web MCP tools are enabled for this channel. Use " + command + " list, then tools CONNECTION, call CONNECTION TOOL JSON, and result REQUEST. For connections listed there, use these commands even if the harness offers the same provider separately. Run one command at a time and pass JSON as a literal shell argument. If approval is pending, tell the user it appears in this channel and in Main and check the original request; do not resubmit it.]\n\n"
		}
	}
	return ""
}

func (s *Server) mcpPending() []ActionRequest {
	if s.mcp == nil {
		return nil
	}
	m := s.mcp
	m.mu.Lock()
	defer m.mu.Unlock()
	m.prune(time.Now())
	out := make([]ActionRequest, 0)
	for _, i := range m.calls {
		if i.state != "pending" {
			continue
		}
		current, err := m.broker.Get(i.conn.ID)
		if err == nil && current.Revision == i.conn.Revision && s.mcpAllowed(i.caller, current) {
			out = append(out, i.approval())
		}
	}
	return out
}

func (s *Server) mcpAnswer(id string, allow bool) (ActionRequest, error) {
	if s.mcp == nil {
		return ActionRequest{}, fmt.Errorf("no request %q", id)
	}
	m := s.mcp
	m.mu.Lock()
	m.prune(time.Now())
	i := m.calls[id]
	if i == nil || i.state != "pending" {
		m.mu.Unlock()
		return ActionRequest{}, fmt.Errorf("no request %q", id)
	}
	approval := i.approval()
	c, err := s.mcpCallConnection(i.caller, i.conn.ID)
	if err != nil || c.Revision != i.conn.Revision {
		i.state, i.failure, i.args = "expired", "Connection or channel access changed. Ask for the tool again.", nil
		m.mu.Unlock()
		return ActionRequest{}, errors.New(i.failure)
	}
	if allow {
		i.state = "running"
	} else {
		i.state, i.args = "denied", nil
	}
	m.mu.Unlock()
	if allow {
		go s.mcpExecute(i)
	} else {
		s.mcpEvent("mcp.completed", i, "MCP tool request denied.")
	}
	s.mcpEvent("request.answered", i, "MCP tool request answered.")
	return approval, nil
}

func (s *Server) mcpEvent(kind string, i *mcpInvocation, message string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e := Event{Type: kind, Request: i.id, Text: message, Channel: i.channel}
	switch i.caller.Role {
	case auth.Agent:
		e.Session = i.caller.Session
	case mcpAssistant:
		e.Plan = i.caller.AssistantPlan
	}
	s.emit(e)
}

func (s *Server) mcpExecute(i *mcpInvocation) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var result json.RawMessage
	current, err := s.mcpCallConnection(i.caller, i.conn.ID)
	if err == nil && current.Revision != i.conn.Revision {
		err = errors.New("MCP connection changed. Ask for the tool again.")
	}
	if err == nil && current.Auth == "oauth" {
		err = s.mcpRefresh(ctx, current, false)
	}
	if err == nil {
		result, err = s.mcp.broker.CallReviewedTool(ctx, i.conn, i.tool, i.args)
	}
	s.mcp.mu.Lock()
	i.args = nil
	if err != nil {
		i.state, i.failure = "failed", err.Error()
	} else {
		var outcome struct {
			IsError bool `json:"isError"`
		}
		_ = json.Unmarshal(result, &outcome)
		i.state = "done"
		if outcome.IsError {
			i.state, i.failure = "failed", "The MCP tool reported an error."
		}
		if len(result) <= mcpMaxStoredResult {
			i.result = result
		} else {
			i.result = json.RawMessage(`{"omitted":"The response exceeded Switchboard's result limit."}`)
		}
	}
	completion := i.state
	s.mcp.mu.Unlock()
	s.mcpEvent("mcp.completed", i, "MCP tool "+i.tool.Name+" on "+i.conn.Name+": "+completion+".")
}

func mcpToolMatches(a, b mcpconn.Tool) bool {
	return mcpToolDigest(a) == mcpToolDigest(b)
}

func mcpToolDigest(t mcpconn.Tool) string {
	var schema any
	d := json.NewDecoder(strings.NewReader(string(t.InputSchema)))
	d.UseNumber()
	if d.Decode(&schema) != nil {
		schema = string(t.InputSchema)
	}
	data, _ := json.Marshal(struct {
		Name, Description string
		ReadOnly          bool
		Schema            any
	}{t.Name, t.Description, t.ReadOnly, schema})
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func mcpToolAutoApproved(c mcpconn.Connection, tool mcpconn.Tool) bool {
	switch c.ApprovalMode {
	case mcpconn.AllowReadWrite:
		return true
	case mcpconn.AllowReadOnly:
		return tool.ReadOnly
	case "":
		return tool.ReadOnly && slices.Contains(c.AutoTools, tool.Name) &&
			c.AutoToolDigests[tool.Name] == mcpToolDigest(tool)
	default:
		return false
	}
}

type mcpToolReview struct {
	mcpconn.Tool
	ReviewToken  string `json:"review_token,omitempty"`
	AutoApproved bool   `json:"auto_approved"`
}

func mcpToolReviewToken(c mcpconn.Connection, tool mcpconn.Tool) string {
	review := fmt.Sprintf("%s:%s:%d:%s", mcpReviewEpoch, c.ID, c.Revision, mcpToolDigest(tool))
	digest := sha256.Sum256([]byte(review))
	return hex.EncodeToString(digest[:])
}

type mcpConnectionView struct {
	mcpconn.Connection
	ApprovalRevision string `json:"approval_revision"`
}

func mcpConnectionForOwner(c mcpconn.Connection) mcpConnectionView {
	revision := fmt.Sprintf("%s:%s:%d", mcpReviewEpoch, c.ID, c.Revision)
	digest := sha256.Sum256([]byte(revision))
	return mcpConnectionView{Connection: c, ApprovalRevision: hex.EncodeToString(digest[:])}
}

func (s *Server) mcpInvoke(ctx context.Context, c auth.Caller, id, name string, args json.RawMessage) (mcpCallReply, error) {
	conn, err := s.mcpCallConnection(c, id)
	if err != nil {
		return mcpCallReply{}, err
	}
	if len(args) == 0 {
		args = json.RawMessage("{}")
	}
	var obj map[string]json.RawMessage
	if len(args) > 8<<10 || json.Unmarshal(args, &obj) != nil || obj == nil {
		return mcpCallReply{}, errors.New("MCP tool arguments must be a JSON object up to 8 KiB")
	}
	// Use deterministic, compact arguments for the owner's approval card.
	args, _ = json.Marshal(obj)
	tools, err := s.mcpTools(ctx, conn)
	if err != nil {
		return mcpCallReply{}, err
	}
	at := slices.IndexFunc(tools, func(t mcpconn.Tool) bool { return t.Name == name })
	if at < 0 {
		return mcpCallReply{}, errors.New("unknown MCP tool")
	}
	i := &mcpInvocation{id: mcpApprovalPrefix + rand.Text(), caller: c, conn: conn, tool: tools[at], args: args, created: time.Now(), state: "pending"}
	if c.Role == auth.Agent || c.Role == mcpAssistant {
		i.channel = s.mcpCallerChannel(c)
		if i.channel == "" || !slices.Contains(conn.Channels, i.channel) {
			return mcpCallReply{}, errors.New("MCP caller channel unavailable")
		}
	}
	if mcpToolAutoApproved(conn, i.tool) {
		i.state = "running"
	}
	out, created, err := s.mcpRecordInvocation(ctx, i)
	if err != nil || !created {
		return out, err
	}
	if out.State == "running" {
		go s.mcpExecute(i)
	} else {
		s.mcpEvent("request.filed", i, "An MCP tool needs approval.")
	}
	return out, nil
}

func (s *Server) mcpRecordInvocation(ctx context.Context, i *mcpInvocation) (mcpCallReply, bool, error) {
	m := s.mcp
	m.mu.Lock()
	defer m.mu.Unlock()
	if i.caller.Role == mcpAssistant {
		// Discovery can take time. Hold the turn's lock until the call is
		// recorded so cancellation and filing are ordered with each other.
		s.mu.Lock()
		defer s.mu.Unlock()
		if ctx.Err() != nil {
			return mcpCallReply{}, false, ctx.Err()
		}
		if !s.mcpAssistantTurnOpenLocked(i.caller) {
			return mcpCallReply{}, false, errors.New("channel turn ended")
		}
	}
	m.prune(time.Now())
	for _, prior := range m.calls {
		if prior.state == "pending" && prior.conn.ID == i.conn.ID && prior.conn.Revision == i.conn.Revision && mcpSameCaller(i.caller, prior.caller) &&
			mcpToolMatches(i.tool, prior.tool) && string(prior.args) == string(i.args) {
			return prior.reply(), false, nil
		}
	}
	if len(m.calls) >= mcpMaxCalls {
		return mcpCallReply{}, false, errors.New("Too many recent MCP calls. Try again shortly.")
	}
	m.calls[i.id] = i
	return i.reply(), true, nil
}

func (s *Server) mcpResult(c auth.Caller, id string) (mcpCallReply, error) {
	m := s.mcp
	m.mu.Lock()
	defer m.mu.Unlock()
	m.prune(time.Now())
	i := m.calls[id]
	if i == nil || (c.Role != auth.Owner && !mcpSameCaller(c, i.caller)) {
		return mcpCallReply{}, fmt.Errorf("no request %q", id)
	}
	if c.Role != auth.Owner {
		if current, err := s.mcpCallConnection(c, i.conn.ID); err != nil || current.Revision != i.conn.Revision {
			return mcpCallReply{}, errors.New("MCP connection is no longer available to this session")
		}
	}
	return i.reply(), nil
}

func (s *Server) mcpRoutes(handle func(string, right, http.HandlerFunc)) {
	if s.mcp == nil {
		return
	}
	b := s.mcp.broker
	handle("GET /mcp/capabilities", owner, func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]bool{"ssh_workers": s.cfg.MCPWorkerURL != ""}, nil)
	})
	handle("GET /mcp/connections", owner, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		connections := b.List()
		views := make([]mcpConnectionView, 0, len(connections))
		for _, c := range connections {
			views = append(views, mcpConnectionForOwner(c))
		}
		reply(w, views, nil)
	})
	handle("POST /mcp/connections", owner, s.mcpCreate)
	handle("PATCH /mcp/connections/{id}", owner, s.mcpUpdate)
	handle("DELETE /mcp/connections/{id}", owner, func(w http.ResponseWriter, r *http.Request) {
		s.mcp.configMu.Lock()
		defer s.mcp.configMu.Unlock()
		id := r.PathValue("id")
		err := b.Remove(id)
		if err == nil {
			err = s.mcp.oauth.remove(id)
		}
		reply(w, ok(), err)
	})
	handle("GET /mcp/connections/{id}/tools", owner, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		c, err := b.Get(r.PathValue("id"))
		if err != nil {
			reply(w, nil, err)
			return
		}
		tools, err := s.mcpTools(r.Context(), c)
		reviews := make([]mcpToolReview, 0, len(tools))
		for _, tool := range tools {
			review := mcpToolReview{Tool: tool, AutoApproved: mcpToolAutoApproved(c, tool)}
			if tool.ReadOnly {
				review.ReviewToken = mcpToolReviewToken(c, tool)
			}
			reviews = append(reviews, review)
		}
		reply(w, reviews, err)
	})
	handle("GET /mcp/tools", anyRole, func(w http.ResponseWriter, r *http.Request) {
		list := make([]map[string]string, 0)
		for _, c := range b.List() {
			if s.mcpAllowed(callerOf(r), c) {
				list = append(list, map[string]string{"id": c.ID, "name": c.Name})
			}
		}
		reply(w, list, nil)
	})
	handle("GET /mcp/tools/{id}", anyRole, func(w http.ResponseWriter, r *http.Request) {
		c, err := s.mcpCallConnection(callerOf(r), r.PathValue("id"))
		if err != nil {
			reply(w, nil, err)
			return
		}
		tools, err := s.mcpTools(r.Context(), c)
		reply(w, tools, err)
	})
	handle("POST /mcp/tools/call", anyRole, func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Connection string
			Tool       string
			Arguments  json.RawMessage
		}
		if !decode(w, r, &in) {
			return
		}
		out, err := s.mcpInvoke(r.Context(), callerOf(r), in.Connection, in.Tool, in.Arguments)
		reply(w, out, err)
	})
	handle("GET /mcp/results/{id}", anyRole, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		out, err := s.mcpResult(callerOf(r), r.PathValue("id"))
		reply(w, out, err)
	})
	handle("POST /mcp/connections/{id}/oauth/begin", owner, s.mcpOAuthBegin)
	handle("POST /mcp/connections/{id}/oauth/finish", owner, s.mcpOAuthFinish)
	if s.mcp.oauth.httpsCallback {
		handle("GET /mcp/oauth/callback", public, s.mcpOAuthRelay)
	}
}

type mcpConnectionInput struct {
	Name             *string               `json:"name"`
	URL              *string               `json:"url"`
	Auth             *string               `json:"auth"`
	Enabled          *bool                 `json:"enabled"`
	Main             *bool                 `json:"main"`
	Private          *bool                 `json:"private"`
	Channels         *[]string             `json:"channels"`
	AutoTools        *[]string             `json:"auto_tools"`
	ApprovalMode     *mcpconn.ApprovalMode `json:"approval_mode"`
	ApprovalRevision string                `json:"approval_revision"`
	ToolApproval     *mcpToolApproval      `json:"tool_approval"`
	PrivateCAPEM     *string               `json:"private_ca_pem"`
	Token            *string               `json:"token"`
	ClientID         *string               `json:"client_id"`
	ClientSecret     *string               `json:"client_secret"`
	ClientIssuer     *string               `json:"client_issuer"`
}

type mcpToolApproval struct {
	Name        string `json:"name"`
	ReviewToken string `json:"review_token"`
}

func (in mcpConnectionInput) validateApprovals() error {
	if in.ApprovalMode != nil && *in.ApprovalMode != mcpconn.AskAlways && !in.ApprovalMode.AllowsUnreviewedTools() {
		return errors.New("Choose a valid MCP approval mode")
	}
	if in.ToolApproval != nil && (in.AutoTools != nil || in.ApprovalMode != nil) {
		return errors.New("Update individual MCP tool approvals separately")
	}
	// Older clients can still clear a connection's automatic approvals.
	if in.AutoTools != nil && len(*in.AutoTools) != 0 {
		return errors.New("Test the connection and review each read-only MCP tool before allowing it")
	}
	return nil
}

func (in mcpConnectionInput) apply(c mcpconn.Connection) mcpconn.Connection {
	if in.Name != nil {
		c.Name = *in.Name
	}
	if in.URL != nil {
		c.URL = strings.TrimSpace(*in.URL)
	}
	if in.Auth != nil {
		c.Auth = *in.Auth
	}
	if in.Enabled != nil {
		c.Enabled = *in.Enabled
	}
	if in.Main != nil {
		c.Main = *in.Main
	}
	if in.Private != nil {
		c.Private = *in.Private
	}
	if in.Channels != nil {
		c.Channels = *in.Channels
	}
	if in.AutoTools != nil || in.ApprovalMode != nil {
		c.ResetApprovals()
	}
	if in.ApprovalMode != nil {
		c.ApprovalMode = *in.ApprovalMode
	}
	if in.PrivateCAPEM != nil {
		c.PrivateCAPEM = in.PrivateCAPEM
	}
	return c
}

func (s *Server) mcpValidateChannels(ids []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range ids {
		ch, err := s.findChannelLocked(id)
		if err != nil || ch.ID != id || ch.Archived || ch.Pending {
			return errors.New("Select active worker channels for this MCP connection")
		}
	}
	return nil
}

func (s *Server) mcpCreate(w http.ResponseWriter, r *http.Request) {
	var in mcpConnectionInput
	if !decode(w, r, &in) {
		return
	}
	if err := in.validateApprovals(); err != nil {
		reply(w, nil, err)
		return
	}
	conn := in.apply(mcpconn.Connection{Enabled: true, Main: true, ApprovalMode: mcpconn.AskAlways})
	if in.ToolApproval != nil {
		reply(w, nil, errors.New("Connect the MCP server and review its tools before allowing automatic calls"))
		return
	}
	if conn.ApprovalMode.AllowsUnreviewedTools() {
		reply(w, nil, errors.New("Connect the MCP server before allowing automatic calls"))
		return
	}
	if err := s.mcpValidateChannels(conn.Channels); err != nil {
		reply(w, nil, err)
		return
	}
	if in.ClientSecret != nil && (mcpTrim(in.ClientID) == "" || mcpTrim(in.ClientIssuer) == "") {
		reply(w, nil, errors.New("Set an OAuth client ID and trusted issuer with the client secret"))
		return
	}
	token := ""
	if in.Token != nil {
		token = *in.Token
	}
	s.mcp.configMu.Lock()
	defer s.mcp.configMu.Unlock()
	created, err := s.mcp.broker.Create(conn, token)
	if err == nil {
		err = s.mcp.oauth.configure(created, in.ClientID, in.ClientSecret, in.ClientIssuer)
		if err != nil {
			_ = s.mcp.broker.Remove(created.ID)
		}
	}
	reply(w, mcpConnectionForOwner(created), err)
}

func (s *Server) mcpUpdate(w http.ResponseWriter, r *http.Request) {
	var in mcpConnectionInput
	if !decode(w, r, &in) {
		return
	}
	if err := in.validateApprovals(); err != nil {
		reply(w, nil, err)
		return
	}
	id := r.PathValue("id")
	s.mcp.configMu.Lock()
	defer s.mcp.configMu.Unlock()
	previous, err := s.mcp.broker.Get(id)
	if err != nil {
		reply(w, nil, err)
		return
	}
	if in.ApprovalMode != nil && in.ApprovalMode.AllowsUnreviewedTools() &&
		in.ApprovalRevision != mcpConnectionForOwner(previous).ApprovalRevision {
		reply(w, nil, errors.New("Reload this MCP connection before allowing automatic calls"))
		return
	}
	next := in.apply(previous)
	if in.ClientSecret != nil && (mcpTrim(in.ClientID) == "" || mcpTrim(in.ClientIssuer) == "") {
		reply(w, nil, errors.New("Set an OAuth client ID and trusted issuer with the client secret"))
		return
	}
	if in.Channels != nil {
		if err = s.mcpValidateChannels(next.Channels); err != nil {
			reply(w, nil, err)
			return
		}
	}
	// Automatic approvals apply to this endpoint and credential.
	changedRegistration := in.ClientID != nil || in.ClientSecret != nil || in.ClientIssuer != nil
	if next.URL != previous.URL || next.Auth != previous.Auth || in.Token != nil || changedRegistration {
		next.ResetApprovals()
	} else if in.ToolApproval != nil {
		if err := s.mcpChangeToolApproval(r.Context(), &next, *in.ToolApproval); err != nil {
			reply(w, nil, err)
			return
		}
	}
	o := s.mcp.oauth
	o.refreshMu.Lock()
	defer o.refreshMu.Unlock()
	o.mu.Lock()
	priorOAuth := o.records[id]
	o.mu.Unlock()
	if err = o.configure(next, in.ClientID, in.ClientSecret, in.ClientIssuer); err != nil {
		reply(w, nil, err)
		return
	}
	var updated mcpconn.Connection
	if changedRegistration && next.Auth == "oauth" {
		updated, err = s.mcp.broker.UpdateAndDisconnect(id, next)
	} else {
		updated, err = s.mcp.broker.Update(id, next, in.Token)
	}
	if err != nil {
		o.mu.Lock()
		err = errors.Join(err, o.saveLocked(id, priorOAuth))
		o.mu.Unlock()
	}
	reply(w, mcpConnectionForOwner(updated), err)
}

func (s *Server) mcpChangeToolApproval(ctx context.Context, c *mcpconn.Connection, review mcpToolApproval) error {
	if review.Name == "" {
		return errors.New("Select an MCP tool")
	}
	if review.ReviewToken == "" {
		if c.ApprovalMode.AllowsUnreviewedTools() {
			return errors.New("Change the connection's approval mode before revoking individual MCP tool approvals")
		}
		c.AutoTools = slices.DeleteFunc(c.AutoTools, func(name string) bool { return name == review.Name })
		delete(c.AutoToolDigests, review.Name)
		return nil
	}
	tools, err := s.mcpTools(ctx, *c)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(tools, func(t mcpconn.Tool) bool { return t.Name == review.Name && t.ReadOnly })
	if at < 0 || mcpToolReviewToken(*c, tools[at]) != review.ReviewToken {
		return errors.New("Test the connection and review the current read-only MCP tool again")
	}
	if c.ApprovalMode.AllowsUnreviewedTools() {
		c.ResetApprovals()
	}
	if !slices.Contains(c.AutoTools, review.Name) {
		c.AutoTools = append(c.AutoTools, review.Name)
	}
	if c.AutoToolDigests == nil {
		c.AutoToolDigests = make(map[string]string)
	}
	c.AutoToolDigests[review.Name] = mcpToolDigest(tools[at])
	c.ApprovalMode = ""
	return nil
}

func (s *Server) mcpTools(ctx context.Context, c mcpconn.Connection) ([]mcpconn.Tool, error) {
	if c.Auth == "oauth" {
		if err := s.mcpRefresh(ctx, c, false); err != nil {
			return nil, err
		}
	}
	tools, err := s.mcp.broker.ToolsForConnection(ctx, c)
	if c.Auth == "oauth" && errors.Is(err, mcpconn.ErrAuthRequired) {
		if err = s.mcpRefresh(ctx, c, true); err == nil {
			tools, err = s.mcp.broker.ToolsForConnection(ctx, c)
		}
	}
	if tools == nil && err == nil {
		tools = []mcpconn.Tool{}
	}
	return tools, err
}

func mcpTrim(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}
