package server

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	"switchboard/internal/fsutil"
	"switchboard/internal/mcpconn"
	"switchboard/internal/mcpoauth"
)

const mcpAppCallback = "switchboard://mcp-oauth/callback"
const mcpPhoneLoopback = "http://127.0.0.1:49285/mcp/oauth/callback"

type mcpOAuthRecord struct {
	URL          string                `json:"url"`
	ClientID     string                `json:"client_id,omitempty"`
	ClientSecret string                `json:"client_secret,omitempty"`
	ClientIssuer string                `json:"client_issuer,omitempty"`
	GrantID      string                `json:"grant_id,omitempty"`
	Discovery    mcpoauth.Discovery    `json:"discovery"`
	Registration mcpoauth.Registration `json:"registration"`
	RedirectURI  string                `json:"redirect_uri,omitempty"`
}

type mcpOAuthPending struct {
	Connection mcpconn.Connection
	Flow       mcpoauth.Pending
}

type mcpOAuth struct {
	mu            sync.Mutex
	refreshMu     sync.Mutex
	file          string
	options       mcpoauth.Options
	httpsCallback bool
	phoneLoopback bool
	records       map[string]mcpOAuthRecord
	pending       map[string]mcpOAuthPending
}

func newMCPOAuth(state, redirect, metadata string) (*mcpOAuth, error) {
	defaultCallback := redirect == ""
	if redirect == "" {
		redirect = mcpAppCallback
	}
	u, err := url.Parse(redirect)
	if err != nil || (redirect != mcpAppCallback &&
		(u.Scheme != "https" || u.User != nil || u.Host == "" || u.Path != "/mcp/oauth/callback" || u.RawQuery != "" || u.Fragment != "")) {
		return nil, errors.New("MCP OAuth redirect must be Switchboard's app callback or an HTTPS /mcp/oauth/callback URL")
	}
	dir := filepath.Join(state, "secrets")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	if st, statErr := os.Lstat(dir); statErr != nil || !st.IsDir() || st.Mode().Perm()&0077 != 0 {
		return nil, errors.New("MCP OAuth secrets directory must be private")
	}
	o := &mcpOAuth{file: filepath.Join(dir, "mcp-oauth.json"), options: mcpoauth.Options{RedirectURI: redirect, ClientMetadataURL: metadata, ClientName: "Switchboard"},
		httpsCallback: u.Scheme == "https", phoneLoopback: defaultCallback && metadata == "",
		records: make(map[string]mcpOAuthRecord), pending: make(map[string]mcpOAuthPending)}
	if st, statErr := os.Lstat(o.file); statErr == nil {
		if !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 {
			return nil, errors.New("MCP OAuth credentials file must be private")
		}
		data, readErr := os.ReadFile(o.file)
		if readErr != nil {
			return nil, readErr
		}
		if json.Unmarshal(data, &o.records) != nil || o.records == nil {
			return nil, errors.New("cannot read MCP OAuth credentials")
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return nil, statErr
	}
	return o, nil
}

func (o *mcpOAuth) saveLocked(id string, record mcpOAuthRecord) error {
	prior, found := o.records[id]
	if record.URL == "" {
		delete(o.records, id)
	} else {
		o.records[id] = record
	}
	data, err := json.Marshal(o.records)
	if err == nil {
		err = fsutil.WriteFileAtomic(o.file, data)
	}
	if err != nil {
		if found {
			o.records[id] = prior
		} else {
			delete(o.records, id)
		}
	}
	return err
}

func (o *mcpOAuth) configure(conn mcpconn.Connection, id, secret, issuer *string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	prior, found := o.records[conn.ID]
	if conn.Auth != "oauth" {
		if found {
			return o.saveLocked(conn.ID, mcpOAuthRecord{})
		}
		return nil
	}
	next := prior
	if found && prior.URL == conn.URL && id == nil && secret == nil && issuer == nil {
		return nil
	}
	if next.URL != conn.URL {
		next = mcpOAuthRecord{URL: conn.URL}
	}
	if id != nil {
		if next.ClientID != mcpTrim(id) && secret == nil {
			next.ClientSecret = ""
		}
		next.ClientID = mcpTrim(id)
		next.Registration = mcpoauth.Registration{}
		next.GrantID = ""
	}
	if secret != nil {
		next.ClientSecret = *secret
		next.Registration = mcpoauth.Registration{}
		next.GrantID = ""
	}
	if issuer != nil {
		next.ClientIssuer = mcpTrim(issuer)
		if next.ClientIssuer != "" {
			u, err := url.Parse(next.ClientIssuer)
			if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
				return errors.New("The OAuth issuer must be a trusted HTTPS URL")
			}
		}
		next.Registration = mcpoauth.Registration{}
		next.GrantID = ""
	}
	if next.ClientSecret != "" && (next.ClientID == "" || next.ClientIssuer == "") {
		return errors.New("Set an OAuth client ID and trusted issuer with the client secret")
	}
	return o.saveLocked(conn.ID, next)
}

func (o *mcpOAuth) remove(id string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	for state, p := range o.pending {
		if p.Connection.ID == id {
			delete(o.pending, state)
		}
	}
	if _, found := o.records[id]; found {
		return o.saveLocked(id, mcpOAuthRecord{})
	}
	return nil
}

func (s *Server) mcpOAuthClient(id string) (*mcpoauth.Client, *http.Client, error) {
	return s.mcpOAuthClientWithCallback(id, s.mcp.oauth.options.RedirectURI)
}

func (s *Server) mcpOAuthClientWithCallback(id, redirect string) (*mcpoauth.Client, *http.Client, error) {
	h, err := s.mcp.broker.HTTPClientFor(id)
	if err != nil {
		return nil, nil, err
	}
	opt := s.mcp.oauth.options
	opt.RedirectURI = redirect
	opt.ValidateURL = func(raw string) error { return s.mcp.broker.ValidateURLFor(id, raw) }
	c, err := mcpoauth.New(h, opt)
	return c, h, err
}

func mcpBinding(r *http.Request, id string) mcpoauth.Binding {
	device := callerOf(r).Device
	if device == "" {
		device = "local-owner"
	}
	return mcpoauth.Binding{DeviceID: device, ConnectorID: id}
}

func (s *Server) mcpOAuthBegin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	id := r.PathValue("id")
	o := s.mcp.oauth
	var in struct {
		PhoneLoopback bool `json:"phone_loopback"`
	}
	if r.ContentLength != 0 && !decode(w, r, &in) {
		return
	}
	redirect := o.options.RedirectURI
	loopback := in.PhoneLoopback && o.phoneLoopback
	if loopback {
		redirect = mcpPhoneLoopback
	}
	s.mcp.configMu.Lock()
	conn, err := s.mcp.broker.Get(id)
	if err != nil || conn.Auth != "oauth" || !conn.Enabled {
		s.mcp.configMu.Unlock()
		if err == nil {
			err = errors.New("Enable this OAuth connection before signing in")
		}
		reply(w, nil, err)
		return
	}
	client, h, err := s.mcpOAuthClientWithCallback(id, redirect)
	o.mu.Lock()
	record := o.records[id]
	o.mu.Unlock()
	s.mcp.configMu.Unlock()
	if err != nil {
		reply(w, nil, err)
		return
	}
	var challenges []string
	if request, reqErr := http.NewRequestWithContext(r.Context(), http.MethodGet, conn.URL, nil); reqErr == nil {
		request.Header.Set("Accept", "application/json, text/event-stream")
		if response, respErr := h.Do(request); respErr == nil {
			challenges = response.Header.Values("WWW-Authenticate")
			_ = response.Body.Close()
		}
	}
	registration := record.Registration
	// A registration made for another redirect cannot be reused.
	if record.RedirectURI != redirect {
		registration = mcpoauth.Registration{Issuer: registration.Issuer}
	}
	if record.ClientID != "" && registration.ClientID == "" {
		registration = mcpoauth.Registration{ClientID: record.ClientID, ClientSecret: record.ClientSecret, Issuer: record.ClientIssuer}
	}
	discovery, err := client.DiscoverForIssuer(r.Context(), conn.URL, challenges, registration.Issuer)
	if err != nil {
		reply(w, nil, err)
		return
	}
	if registration.ClientID != "" && registration.Issuer == "" {
		registration.Issuer = discovery.Server.Issuer // A public client ID carries no secret.
	}
	authURL, flow, err := client.Begin(r.Context(), discovery, mcpBinding(r, id), registration)
	if err != nil {
		reply(w, nil, err)
		return
	}
	o.mu.Lock()
	o.prunePending()
	if len(o.pending) >= 32 {
		o.mu.Unlock()
		reply(w, nil, errors.New("Too many pending MCP OAuth sign-ins"))
		return
	}
	o.pending[flow.State] = mcpOAuthPending{Connection: conn, Flow: flow}
	o.mu.Unlock()
	reply(w, struct {
		AuthorizationURL string `json:"authorization_url"`
		PhoneLoopback    bool   `json:"phone_loopback,omitempty"`
	}{AuthorizationURL: authURL, PhoneLoopback: loopback}, nil)
}

func (o *mcpOAuth) prunePending() {
	for state, p := range o.pending {
		if !time.Now().Before(p.Flow.ExpiresAt) {
			delete(o.pending, state)
		}
	}
}

func (s *Server) mcpOAuthFinish(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	id := r.PathValue("id")
	var in struct{ State, Code, Iss, Error string }
	if !decode(w, r, &in) {
		return
	}
	o := s.mcp.oauth
	o.mu.Lock()
	o.prunePending()
	p, found := o.pending[in.State]
	if !found || p.Flow.Binding != mcpBinding(r, id) {
		o.mu.Unlock()
		reply(w, nil, errors.New("OAuth sign-in expired or belongs to a different device"))
		return
	}
	delete(o.pending, in.State)
	o.mu.Unlock()
	conn, err := s.mcp.broker.Get(id)
	if err != nil || !conn.Enabled || conn.Revision != p.Connection.Revision {
		reply(w, nil, errors.New("MCP connection changed. Start sign-in again."))
		return
	}
	client, _, err := s.mcpOAuthClientWithCallback(id, p.Flow.RedirectURI)
	if err != nil {
		reply(w, nil, err)
		return
	}
	token, err := client.Exchange(r.Context(), p.Flow, mcpBinding(r, id), mcpoauth.Callback{State: in.State, Code: in.Code, Issuer: in.Iss, Error: in.Error})
	if err != nil {
		reply(w, nil, err)
		return
	}
	s.mcp.configMu.Lock()
	defer s.mcp.configMu.Unlock()
	o.refreshMu.Lock()
	defer o.refreshMu.Unlock()
	now, err := s.mcp.broker.Get(id)
	if err != nil || now.Revision != conn.Revision {
		reply(w, nil, errors.New("MCP connection changed. Start sign-in again."))
		return
	}
	o.mu.Lock()
	record := o.records[id]
	if record.URL != conn.URL {
		o.mu.Unlock()
		reply(w, nil, errors.New("MCP connection changed. Start sign-in again."))
		return
	}
	prior := record
	record.Discovery, record.Registration = p.Flow.Discovery, p.Flow.Registration
	record.RedirectURI = p.Flow.RedirectURI
	record.GrantID = rand.Text()
	err = o.saveLocked(id, record)
	if err == nil {
		conn, err = s.mcp.broker.Reauthorize(conn, mcpBrokerToken(conn, token, record))
		if err != nil {
			err = errors.Join(err, o.saveLocked(id, prior))
		}
	}
	o.mu.Unlock()
	reply(w, mcpConnectionForOwner(conn), err)
}

func mcpBrokerToken(conn mcpconn.Connection, t mcpoauth.Token, record mcpOAuthRecord) mcpconn.Token {
	return mcpconn.Token{AccessToken: t.AccessToken, RefreshToken: t.RefreshToken, TokenType: t.TokenType, ExpiresAt: t.ExpiresAt,
		Resource: conn.URL, GrantID: record.GrantID, ClientSecret: record.Registration.ClientSecret}
}

func (s *Server) mcpRefresh(ctx context.Context, conn mcpconn.Connection, force bool) error {
	if !conn.Enabled {
		return mcpconn.ErrDisabled
	}
	o := s.mcp.oauth
	o.refreshMu.Lock()
	defer o.refreshMu.Unlock()
	token, err := s.mcp.broker.GetTokenForConnection(conn)
	if err != nil || token.AccessToken == "" {
		return errors.New("Reconnect this MCP server to continue")
	}
	o.mu.Lock()
	record := o.records[conn.ID]
	o.mu.Unlock()
	if record.URL != conn.URL || record.GrantID == "" || record.GrantID != token.GrantID || record.Registration.ClientID == "" {
		return errors.New("Reconnect this MCP server to continue")
	}
	if !force && (token.ExpiresAt.IsZero() || time.Until(token.ExpiresAt) > 30*time.Second) {
		return nil
	}
	if token.RefreshToken == "" {
		return errors.New("Reconnect this MCP server to continue")
	}
	client, _, err := s.mcpOAuthClient(conn.ID)
	if err != nil {
		return err
	}
	fresh, err := client.Refresh(ctx, record.Discovery, record.Registration,
		mcpoauth.Token{AccessToken: token.AccessToken, RefreshToken: token.RefreshToken, TokenType: token.TokenType, ExpiresAt: token.ExpiresAt})
	if errors.Is(err, mcpoauth.ErrInvalidGrant) || errors.Is(err, mcpoauth.ErrNoRefreshToken) {
		return errors.New("MCP authorization expired. Reconnect this server to continue.")
	}
	if err != nil {
		return err
	}
	return s.mcp.broker.PutTokenForConnection(conn, mcpBrokerToken(conn, fresh, record))
}

// The public relay never exchanges the authorization code. Only the paired
// phone that started the flow can finish it through the authenticated API.
func (s *Server) mcpOAuthRelay(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	in := r.URL.Query()
	o := s.mcp.oauth
	o.mu.Lock()
	o.prunePending()
	_, pending := o.pending[in.Get("state")]
	o.mu.Unlock()
	if !pending {
		http.Error(w, "This sign-in has expired.", http.StatusBadRequest)
		return
	}
	redirect, _ := url.Parse(mcpAppCallback)
	q := url.Values{}
	for _, name := range []string{"state", "code", "iss", "error"} {
		if value := in.Get(name); value != "" {
			q.Set(name, value)
		}
	}
	redirect.RawQuery = q.Encode()
	w.Header().Set("Location", redirect.String())
	w.WriteHeader(http.StatusSeeOther)
}
