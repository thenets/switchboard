// Package mcpconn stores and connects to owner-configured remote MCP servers.
package mcpconn

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	AuthBearer = "bearer"
	AuthOAuth  = "oauth"

	maxStoreSize   = 2 << 20
	maxSecretSize  = 256 << 10
	maxConnections = 128
)

var (
	ErrNotFound     = errors.New("MCP connection not found")
	ErrInvalid      = errors.New("invalid MCP configuration or request")
	ErrDisabled     = errors.New("MCP connection is disabled")
	ErrAuthRequired = errors.New("MCP connection needs authorization")
	ErrUpstream     = errors.New("MCP server request failed")
	ErrConflict     = errors.New("MCP connection already exists or has changed")

	validID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
)

type ApprovalMode string

const (
	AskAlways      ApprovalMode = "ask_always"
	AllowReadOnly  ApprovalMode = "allow_read_only"
	AllowReadWrite ApprovalMode = "allow_read_write"
)

func (m ApprovalMode) AllowsUnreviewedTools() bool {
	return m == AllowReadOnly || m == AllowReadWrite
}

// Connection contains the owner's settings and public authorization state.
// PrivateCAPEM is write-only. Revision identifies the current configuration in
// this process so callers can bind a pending approval or sign-in to it.
type Connection struct {
	ID              string            `json:"id"`
	Name            string            `json:"name"`
	URL             string            `json:"url"`
	Auth            string            `json:"auth"`
	Enabled         bool              `json:"enabled"`
	Main            bool              `json:"main"`
	Channels        []string          `json:"channels"`
	ApprovalMode    ApprovalMode      `json:"approval_mode,omitempty"`
	AutoTools       []string          `json:"auto_tools"`
	Private         bool              `json:"private"`
	Authenticated   bool              `json:"authenticated,omitempty"`
	PrivateCAPEM    *string           `json:"-"`
	Revision        uint64            `json:"-"`
	AutoToolDigests map[string]string `json:"-"`
}

func (c *Connection) ResetApprovals() {
	c.ApprovalMode = AskAlways
	c.AutoTools = nil
	c.AutoToolDigests = map[string]string{}
}

type storedConnection struct {
	Connection
	AutoToolDigests map[string]string `json:"auto_tool_digests,omitempty"`
	AutoToolGrant   string            `json:"auto_tool_grant,omitempty"`
}

// Token is the credential held by the broker and the OAuth flow. Resource, if
// supplied, must be the exact configured MCP URL.
type Token struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	TokenType    string    `json:"token_type,omitempty"`
	ExpiresAt    time.Time `json:"expires_at,omitzero"`
	Resource     string    `json:"resource,omitempty"`
	GrantID      string    `json:"grant_id,omitempty"`
	ClientSecret string    `json:"client_secret,omitempty"`
}

func (t Token) hasApprovalGrant(c Connection) bool {
	return t.GrantID != "" && t.Resource == c.URL && strings.EqualFold(t.TokenType, "Bearer") &&
		validBearer(t.AccessToken) && (t.ExpiresAt.IsZero() || time.Now().Before(t.ExpiresAt) ||
		(c.Auth == AuthOAuth && t.RefreshToken != ""))
}

type credentials struct {
	Token Token  `json:"token"`
	CA    string `json:"ca,omitempty"`
}

type entry struct {
	connection Connection
	secret     credentials
	outbound   *outbound
}

// Options defines installation-wide outbound HTTPS settings. PrivateHosts are
// literal hostnames or IP addresses. Each connection can additionally approve
// its endpoint's host and supply a CA for that host.
type Options struct {
	PrivateHosts []string
	RootCAs      *x509.CertPool
	Timeout      time.Duration
}

type Broker struct {
	mu         sync.RWMutex
	entries    map[string]entry
	revision   uint64
	configPath string
	secretsDir string
	network    *outbound
}

func New(stateDir string, options Options) (*Broker, error) {
	network, err := newOutbound(options)
	if err != nil {
		return nil, err
	}
	secretsRoot := filepath.Join(stateDir, "secrets")
	secretsDir := filepath.Join(secretsRoot, "mcp")
	for _, dir := range []string{secretsRoot, secretsDir} {
		if err := secureDirectory(dir); err != nil {
			return nil, err
		}
	}
	b := &Broker{
		configPath: filepath.Join(stateDir, "mcp-connections.json"),
		secretsDir: secretsDir,
		entries:    make(map[string]entry),
		network:    network,
	}
	var saved []storedConnection
	if err := readJSON(b.configPath, &saved, maxStoreSize); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read MCP settings: %w", err)
	}
	if len(saved) > maxConnections {
		return nil, errors.New("too many stored MCP connections")
	}
	liveSecrets := make(map[string]bool)
	for _, stored := range saved {
		c := stored.Connection
		c.AutoToolDigests = stored.AutoToolDigests
		var secret credentials
		if !validID.MatchString(c.ID) || b.entries[c.ID].connection.ID != "" {
			return nil, errors.New("invalid stored MCP connection ID")
		}
		path := b.secretPath(c)
		liveSecrets[filepath.Base(path)] = true
		if err := readJSON(path, &secret, maxSecretSize); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("read MCP credentials: %w", err)
		}
		if stored.AutoToolGrant != secret.Token.GrantID ||
			(c.ApprovalMode.AllowsUnreviewedTools() && !secret.Token.hasApprovalGrant(c)) {
			c.ResetApprovals()
		}
		outbound, err := b.validate(c, secret.CA)
		if err != nil {
			return nil, err
		}
		c.Authenticated = false
		c.Revision = b.nextRevision()
		b.entries[c.ID] = entry{c, secret, outbound}
	}
	if err := pruneOrphanSecrets(secretsDir, liveSecrets); err != nil {
		return nil, err
	}
	return b, nil
}

func (b *Broker) nextRevision() uint64 {
	b.revision++
	return b.revision
}

func (b *Broker) List() []Connection {
	b.mu.RLock()
	defer b.mu.RUnlock()
	connections := make([]Connection, 0, len(b.entries))
	for _, e := range b.entries {
		connections = append(connections, e.public())
	}
	slices.SortFunc(connections, func(a, b Connection) int { return strings.Compare(a.ID, b.ID) })
	return connections
}

func (b *Broker) Get(id string) (Connection, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	e, ok := b.entries[id]
	if !ok {
		return Connection{}, ErrNotFound
	}
	return e.public(), nil
}

func (e entry) public() Connection {
	c := e.connection
	c.Authenticated = e.secret.Token.AccessToken != "" &&
		(e.secret.Token.ExpiresAt.IsZero() || time.Now().Before(e.secret.Token.ExpiresAt) || e.secret.Token.RefreshToken != "")
	c.Channels = append([]string{}, c.Channels...)
	c.AutoTools = append([]string{}, c.AutoTools...)
	c.AutoToolDigests = maps.Clone(c.AutoToolDigests)
	return c
}

func (b *Broker) Create(c Connection, bearer string) (Connection, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if c.ID == "" {
		var id [12]byte
		if _, err := rand.Read(id[:]); err != nil {
			return Connection{}, err
		}
		c.ID = hex.EncodeToString(id[:])
	}
	if _, exists := b.entries[c.ID]; exists {
		return Connection{}, ErrConflict
	}
	if len(b.entries) >= maxConnections {
		return Connection{}, fmt.Errorf("%w: too many connections", ErrInvalid)
	}
	var newBearer *string
	if bearer != "" {
		newBearer = &bearer
	}
	return b.save(c, entry{}, newBearer, nil)
}

func (b *Broker) Update(id string, c Connection, bearer *string) (Connection, error) {
	return b.update(id, c, bearer, nil)
}

// UpdateAndDisconnect atomically applies a configuration change and revokes
// the OAuth token for the previous registration.
func (b *Broker) UpdateAndDisconnect(id string, c Connection) (Connection, error) {
	return b.update(id, c, nil, &Token{})
}

func (b *Broker) update(id string, c Connection, bearer *string, oauth *Token) (Connection, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	old, ok := b.entries[id]
	if !ok {
		return Connection{}, ErrNotFound
	}
	if c.Revision != 0 && c.Revision != old.connection.Revision {
		return Connection{}, ErrConflict
	}
	c.ID = id
	return b.save(c, old, bearer, oauth)
}

func (b *Broker) Disable(id string) (Connection, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	old, ok := b.entries[id]
	if !ok {
		return Connection{}, ErrNotFound
	}
	c := old.connection
	c.Enabled = false
	return b.save(c, old, nil, nil)
}

func (b *Broker) Remove(id string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	old, ok := b.entries[id]
	if !ok {
		return ErrNotFound
	}
	entries := maps.Clone(b.entries)
	delete(entries, id)
	if err := b.commit(entries); err != nil {
		return err
	}
	// Once the configuration commits, an unlinked secret is unreachable.
	// Startup also prunes orphaned credential files.
	_ = removeFile(b.secretPath(old.connection))
	return nil
}

func (b *Broker) save(c Connection, old entry, bearer *string, oauth *Token) (Connection, error) {
	c.Name = strings.TrimSpace(c.Name)
	c.URL = strings.TrimSpace(c.URL)
	c.Channels = slices.Clone(c.Channels)
	c.AutoTools = slices.Clone(c.AutoTools)
	c.Authenticated = false
	sameURL := old.connection.ID != "" && c.URL == old.connection.URL
	sameEndpoint := sameURL && c.Auth == old.connection.Auth
	var secret credentials
	if sameURL {
		secret.CA = old.secret.CA
	}
	if sameEndpoint {
		secret.Token = old.secret.Token
		if c.AutoToolDigests == nil {
			c.AutoToolDigests = old.connection.AutoToolDigests
		}
	} else if old.connection.ID != "" {
		c.ResetApprovals()
	}
	if old.connection.ID != "" {
		widerScope := (c.Main && !old.connection.Main) || slices.ContainsFunc(c.Channels, func(channel string) bool {
			return !slices.Contains(old.connection.Channels, channel)
		})
		if widerScope || c.Private != old.connection.Private ||
			(c.PrivateCAPEM != nil && strings.TrimSpace(*c.PrivateCAPEM) != old.secret.CA) {
			c.ResetApprovals()
		}
	}
	digests := make(map[string]string)
	for _, tool := range c.AutoTools {
		if digest := c.AutoToolDigests[tool]; digest != "" {
			digests[tool] = digest
		}
	}
	c.AutoToolDigests = digests
	if c.PrivateCAPEM != nil {
		secret.CA = strings.TrimSpace(*c.PrivateCAPEM)
	}
	c.PrivateCAPEM = nil
	outbound, err := b.validate(c, secret.CA)
	if err != nil {
		return Connection{}, err
	}
	if c.Auth == AuthOAuth && bearer != nil {
		return Connection{}, fmt.Errorf("%w: a bearer token requires bearer authentication", ErrInvalid)
	}
	if oauth != nil {
		if c.Auth != AuthOAuth {
			return Connection{}, ErrInvalid
		}
		c.ResetApprovals()
		secret.Token = *oauth
	}
	if c.Auth == AuthBearer {
		if bearer != nil {
			secret.Token = Token{AccessToken: strings.TrimSpace(*bearer), TokenType: "Bearer", Resource: c.URL, GrantID: rand.Text()}
			if old.connection.ID != "" {
				c.ResetApprovals()
			}
		}
		if !validBearer(secret.Token.AccessToken) {
			return Connection{}, fmt.Errorf("%w: enter a valid bearer token", ErrInvalid)
		}
	}
	if c.ApprovalMode.AllowsUnreviewedTools() && !secret.Token.hasApprovalGrant(c) {
		if old.connection.ApprovalMode != c.ApprovalMode {
			return Connection{}, fmt.Errorf("%w: authorize the MCP connection before allowing automatic calls", ErrInvalid)
		}
		c.ResetApprovals()
	}
	path := b.secretPath(c)
	changedSecret := !sameEndpoint || secret != old.secret
	if changedSecret {
		if err := storeCredentials(path, secret); err != nil {
			return Connection{}, err
		}
	}
	c.Revision = b.nextRevision()
	e := entry{c, secret, outbound}
	entries := maps.Clone(b.entries)
	entries[c.ID] = e
	if err := b.commit(entries); err != nil {
		if changedSecret {
			var restore credentials
			if sameEndpoint {
				restore = old.secret
			}
			err = errors.Join(err, storeCredentials(path, restore))
		}
		return Connection{}, err
	}
	if !sameEndpoint && old.connection.ID != "" {
		_ = removeFile(b.secretPath(old.connection))
	}
	return e.public(), nil
}

func (b *Broker) validate(c Connection, ca string) (*outbound, error) {
	if !validID.MatchString(c.ID) || c.Name == "" || len(c.Name) > 160 {
		return nil, fmt.Errorf("%w: enter a name up to 160 bytes and a valid ID", ErrInvalid)
	}
	if c.Auth != AuthBearer && c.Auth != AuthOAuth {
		return nil, fmt.Errorf("%w: choose bearer or OAuth authentication", ErrInvalid)
	}
	switch c.ApprovalMode {
	case "", AskAlways, AllowReadOnly, AllowReadWrite:
	default:
		return nil, fmt.Errorf("%w: choose a valid MCP approval mode", ErrInvalid)
	}
	if len(c.Channels) > 256 || len(c.AutoTools) > 256 {
		return nil, fmt.Errorf("%w: too many channels or automatic tools", ErrInvalid)
	}
	for _, channel := range c.Channels {
		if channel == "" || len(channel) > 160 {
			return nil, fmt.Errorf("%w: invalid channel", ErrInvalid)
		}
	}
	for _, tool := range c.AutoTools {
		if !validToolName(tool) {
			return nil, fmt.Errorf("%w: invalid automatic tool name", ErrInvalid)
		}
		if digest := c.AutoToolDigests[tool]; len(digest) > 128 {
			return nil, fmt.Errorf("%w: invalid automatic tool digest", ErrInvalid)
		}
	}
	return b.network.forEndpoint(c.URL, c.Private, ca)
}

func (b *Broker) commit(entries map[string]entry) error {
	saved := make([]storedConnection, 0, len(entries))
	for _, e := range entries {
		saved = append(saved, storedConnection{Connection: e.connection, AutoToolDigests: e.connection.AutoToolDigests, AutoToolGrant: e.secret.Token.GrantID})
	}
	slices.SortFunc(saved, func(a, b storedConnection) int { return strings.Compare(a.ID, b.ID) })
	if err := writeJSON(b.configPath, saved, maxStoreSize); err != nil {
		return fmt.Errorf("save MCP settings: %w", err)
	}
	b.entries = entries
	return nil
}

func (b *Broker) secretPath(c Connection) string {
	sum := sha256.Sum256([]byte(c.ID + "\x00" + c.Auth + "\x00" + c.URL))
	return filepath.Join(b.secretsDir, hex.EncodeToString(sum[:])+".json")
}

func (b *Broker) GetToken(id string) (Token, error) {
	return b.getToken(id, 0)
}

func (b *Broker) GetTokenForConnection(original Connection) (Token, error) {
	if original.Revision == 0 {
		return Token{}, ErrConflict
	}
	return b.getToken(original.ID, original.Revision)
}

func (b *Broker) getToken(id string, revision uint64) (Token, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	e, ok := b.entries[id]
	if !ok {
		return Token{}, ErrNotFound
	}
	if revision != 0 && revision != e.connection.Revision {
		return Token{}, ErrConflict
	}
	if e.secret.Token.AccessToken == "" {
		return Token{}, ErrAuthRequired
	}
	return e.secret.Token, nil
}

// Reauthorize publishes the new account and fresh revision together. An
// approval issued for the old upstream identity can never travel with it.
func (b *Broker) Reauthorize(original Connection, token Token) (Connection, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	old, ok := b.entries[original.ID]
	if !ok {
		return Connection{}, ErrNotFound
	}
	if old.connection.Revision != original.Revision {
		return Connection{}, ErrConflict
	}
	if !old.connection.Enabled {
		return Connection{}, ErrDisabled
	}
	token, err := normalizeOAuthToken(old.connection, token)
	if err != nil {
		return Connection{}, err
	}
	return b.save(old.connection, old, nil, &token)
}

func (b *Broker) PutToken(id string, token Token) error {
	return b.putToken(id, 0, token)
}

func (b *Broker) PutTokenForConnection(original Connection, token Token) error {
	if original.Revision == 0 {
		return ErrConflict
	}
	return b.putToken(original.ID, original.Revision, token)
}

func (b *Broker) ClearTokenForConnection(original Connection) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	e, ok := b.entries[original.ID]
	if !ok {
		return ErrNotFound
	}
	if original.Revision != e.connection.Revision || e.connection.Auth != AuthOAuth {
		return ErrConflict
	}
	_, err := b.save(e.connection, e, nil, &Token{})
	return err
}

func (b *Broker) putToken(id string, revision uint64, token Token) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	e, ok := b.entries[id]
	if !ok {
		return ErrNotFound
	}
	if !e.connection.Enabled {
		return ErrDisabled
	}
	if revision != 0 && revision != e.connection.Revision {
		return ErrConflict
	}
	if e.secret.Token.GrantID != "" && token.GrantID != e.secret.Token.GrantID {
		return ErrConflict
	}
	token, err := normalizeOAuthToken(e.connection, token)
	if err != nil {
		return err
	}
	e.secret.Token = token
	if err := storeCredentials(b.secretPath(e.connection), e.secret); err != nil {
		return err
	}
	b.entries[id] = e
	return nil
}

func normalizeOAuthToken(c Connection, token Token) (Token, error) {
	if token.Resource != "" && token.Resource != c.URL {
		return Token{}, ErrConflict
	}
	if c.Auth != AuthOAuth || !validBearer(token.AccessToken) ||
		(token.TokenType != "" && !strings.EqualFold(token.TokenType, "Bearer")) || len(token.RefreshToken) > 16<<10 {
		return Token{}, fmt.Errorf("%w: invalid OAuth token", ErrInvalid)
	}
	token.Resource = c.URL
	token.TokenType = "Bearer"
	return token, nil
}

func validBearer(token string) bool {
	if token == "" || len(token) > 16<<10 {
		return false
	}
	for _, ch := range token {
		if ch <= ' ' || ch >= 127 {
			return false
		}
	}
	return true
}

func storeCredentials(path string, secret credentials) error {
	if secret == (credentials{}) {
		return removeFile(path)
	}
	if err := writeJSON(path, secret, maxSecretSize); err != nil {
		return fmt.Errorf("save MCP credentials: %w", err)
	}
	return nil
}

func removeFile(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

var secretFilename = regexp.MustCompile(`^[a-f0-9]{64}\.json$`)

func pruneOrphanSecrets(dir string, live map[string]bool) error {
	files, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, file := range files {
		name := file.Name()
		if (secretFilename.MatchString(name) && !live[name]) || strings.HasPrefix(name, ".mcp-") {
			if err := removeFile(filepath.Join(dir, name)); err != nil {
				return err
			}
		}
	}
	return nil
}

func secureDirectory(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("MCP secret path must be a directory")
	}
	return os.Chmod(dir, 0o700)
}

func readJSON(path string, value any, limit int64) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("MCP state file must be a regular file")
	}
	if info.Mode().Perm() != 0o600 {
		if err := os.Chmod(path, 0o600); err != nil {
			return err
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return err
	}
	if int64(len(data)) > limit {
		return errors.New("MCP state file exceeds size limit")
	}
	if err := json.Unmarshal(data, value); err != nil {
		return errors.New("invalid MCP state file")
	}
	return nil
}

func writeJSON(path string, value any, limit int) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	if len(data)+1 > limit {
		return fmt.Errorf("%w: MCP state exceeds size limit", ErrInvalid)
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".mcp-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(append(data, '\n')); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (b *Broker) HTTPClient() *http.Client {
	return b.network.client
}

func (b *Broker) ValidateURL(raw string) error {
	return b.network.validateURL(raw)
}

func (b *Broker) HTTPClientFor(id string) (*http.Client, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	e, ok := b.entries[id]
	if !ok {
		return nil, ErrNotFound
	}
	if !e.connection.Enabled {
		return nil, ErrDisabled
	}
	return e.outbound.client, nil
}

func (b *Broker) ValidateURLFor(id, raw string) error {
	b.mu.RLock()
	defer b.mu.RUnlock()
	e, ok := b.entries[id]
	if !ok {
		return ErrNotFound
	}
	if !e.connection.Enabled {
		return ErrDisabled
	}
	return e.outbound.validateURL(raw)
}
