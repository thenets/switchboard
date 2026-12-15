// Package mcpoauth implements OAuth authorization for HTTP MCP connectors.
package mcpoauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

var (
	ErrInvalidCallback      = errors.New("invalid or expired OAuth callback")
	ErrAuthorizationDenied  = errors.New("OAuth authorization was declined or failed")
	ErrRegistrationRequired = errors.New("this OAuth issuer requires pre-registered client information")
	ErrIssuerMismatch       = errors.New("OAuth issuer does not match")
	ErrEndpointMismatch     = errors.New("OAuth token endpoint does not match the registered endpoint")
	ErrPKCEUnsupported      = errors.New("OAuth issuer does not advertise S256 PKCE support")
	ErrInvalidGrant         = errors.New("OAuth grant is invalid or expired")
	ErrNoRefreshToken       = errors.New("OAuth refresh token is unavailable")
)

const pendingTTL = 10 * time.Minute

type Options struct {
	RedirectURI       string
	ClientMetadataURL string
	ClientName        string
	ValidateURL       func(string) error
}

type Client struct {
	http    *http.Client
	options Options
}

// New takes a connector-scoped HTTP client for outbound requests. The caller
// supplies a transport that enforces its address policy at dial time and may
// also supply URL validation for endpoints opened in a user agent.
func New(httpClient *http.Client, options Options) (*Client, error) {
	if httpClient == nil {
		return nil, errors.New("OAuth HTTP client is required")
	}
	callback, err := url.Parse(options.RedirectURI)
	if strings.Contains(options.RedirectURI, "#") || err != nil || callback.User != nil || callback.Scheme == "" || callback.Opaque != "" {
		return nil, errors.New("invalid OAuth redirect URI")
	}
	switch callback.Scheme {
	case "https":
		if callback.Hostname() == "" {
			return nil, errors.New("invalid HTTPS OAuth redirect URI")
		}
	case "http":
		if !slices.Contains([]string{"localhost", "127.0.0.1", "::1"}, callback.Hostname()) {
			return nil, errors.New("HTTP OAuth redirect URI must be loopback")
		}
	default:
		if callback.Host == "" && callback.Path == "" {
			return nil, errors.New("invalid native OAuth redirect URI")
		}
	}

	if options.ClientName == "" {
		options.ClientName = "Switchboard"
	}
	if options.ClientMetadataURL != "" {
		metadata, err := httpsURL(options.ClientMetadataURL)
		if err != nil || metadata.Path == "" || metadata.Path == "/" || metadata.ForceQuery || metadata.RawQuery != "" {
			return nil, errors.New("OAuth client metadata URL must be an HTTPS URL with a document path")
		}
	}

	safeClient := *httpClient
	safeClient.Jar = nil
	if safeClient.Timeout == 0 {
		safeClient.Timeout = 30 * time.Second
	}
	safeClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Client{http: &safeClient, options: options}, nil
}

type ClientMetadataDocument struct {
	ClientID                string   `json:"client_id,omitempty"`
	ClientName              string   `json:"client_name"`
	RedirectURIs            []string `json:"redirect_uris"`
	GrantTypes              []string `json:"grant_types"`
	ResponseTypes           []string `json:"response_types"`
	TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
}

func (c *Client) ClientMetadata() ClientMetadataDocument {
	if c.options.ClientMetadataURL == "" {
		return ClientMetadataDocument{}
	}
	return c.publicClientMetadata(c.options.ClientMetadataURL)
}

func (c *Client) publicClientMetadata(clientID string) ClientMetadataDocument {
	return ClientMetadataDocument{
		ClientID:                clientID,
		ClientName:              c.options.ClientName,
		RedirectURIs:            []string{c.options.RedirectURI},
		GrantTypes:              []string{"authorization_code", "refresh_token"},
		ResponseTypes:           []string{"code"},
		TokenEndpointAuthMethod: "none",
	}
}

// Registration is specific to an issuer and token endpoint. Keep confidential
// client registrations in the same protected storage as refresh tokens.
type Registration struct {
	Issuer                  string `json:"issuer"`
	ClientID                string `json:"client_id"`
	ClientSecret            string `json:"client_secret,omitempty"`
	TokenEndpointAuthMethod string `json:"token_endpoint_auth_method,omitempty"`
	TokenEndpoint           string `json:"token_endpoint,omitempty"`
}

type Binding struct {
	DeviceID    string `json:"device_id"`
	ConnectorID string `json:"connector_id"`
}

// Pending is server-only. The caller must atomically consume each record once
// for the authenticated device and connector before calling Exchange.
type Pending struct {
	State        string       `json:"state"`
	Verifier     string       `json:"verifier"`
	RedirectURI  string       `json:"redirect_uri"`
	ExpiresAt    time.Time    `json:"expires_at"`
	Binding      Binding      `json:"binding"`
	Discovery    Discovery    `json:"discovery"`
	Registration Registration `json:"registration"`
}

type Callback struct {
	State  string `json:"state"`
	Code   string `json:"code,omitempty"`
	Issuer string `json:"iss,omitempty"`
	Error  string `json:"error,omitempty"`
}

type Token struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	TokenType    string    `json:"token_type"`
	Scope        string    `json:"scope,omitempty"`
	ExpiresAt    time.Time `json:"expires_at,omitempty"`
}

func (c *Client) Begin(ctx context.Context, discovery Discovery, binding Binding, registration Registration) (string, Pending, error) {
	if binding.DeviceID == "" || binding.ConnectorID == "" {
		return "", Pending{}, errors.New("OAuth requires an authenticated device and connector")
	}
	authorization, err := c.endpoint(discovery.Server.AuthorizationEndpoint)
	if err != nil {
		return "", Pending{}, fmt.Errorf("invalid OAuth authorization endpoint: %w", err)
	}
	if _, err := c.endpoint(discovery.Resource); err != nil {
		return "", Pending{}, fmt.Errorf("invalid OAuth resource: %w", err)
	}
	if _, err := c.endpoint(discovery.Server.TokenEndpoint); err != nil {
		return "", Pending{}, fmt.Errorf("invalid OAuth token endpoint: %w", err)
	}
	if !slices.Contains(discovery.Server.PKCEMethods, "S256") {
		return "", Pending{}, ErrPKCEUnsupported
	}
	registration, err = c.registration(ctx, discovery.Server, registration)
	if err != nil {
		return "", Pending{}, err
	}

	state, err := randomString()
	if err != nil {
		return "", Pending{}, err
	}
	verifier, err := randomString()
	if err != nil {
		return "", Pending{}, err
	}
	challenge := sha256.Sum256([]byte(verifier))
	query := authorization.Query()
	query.Set("client_id", registration.ClientID)
	query.Set("response_type", "code")
	query.Set("code_challenge", base64.RawURLEncoding.EncodeToString(challenge[:]))
	query.Set("code_challenge_method", "S256")
	query.Set("redirect_uri", c.options.RedirectURI)
	query.Set("resource", discovery.Resource)
	query.Set("state", state)
	query.Del("scope")
	if discovery.Scope != "" {
		query.Set("scope", discovery.Scope)
	}
	authorization.RawQuery = query.Encode()
	pending := Pending{
		State: state, Verifier: verifier, RedirectURI: c.options.RedirectURI, ExpiresAt: time.Now().Add(pendingTTL),
		Binding: binding, Discovery: discovery, Registration: registration,
	}
	return authorization.String(), pending, nil
}

func (c *Client) Exchange(ctx context.Context, pending Pending, binding Binding, callback Callback) (Token, error) {
	if pending.Binding != binding || binding.DeviceID == "" || binding.ConnectorID == "" || pending.Verifier == "" ||
		!time.Now().Before(pending.ExpiresAt) || pending.RedirectURI != c.options.RedirectURI ||
		pending.State == "" || subtle.ConstantTimeCompare([]byte(callback.State), []byte(pending.State)) != 1 {
		return Token{}, ErrInvalidCallback
	}
	if callback.Issuer != "" {
		if callback.Issuer != pending.Discovery.Server.Issuer {
			return Token{}, ErrIssuerMismatch
		}
	} else if pending.Discovery.Server.ResponseIssuerSupported {
		return Token{}, ErrIssuerMismatch
	}
	if callback.Error != "" && callback.Code == "" {
		return Token{}, ErrAuthorizationDenied
	}
	if callback.Code == "" || callback.Error != "" {
		return Token{}, ErrInvalidCallback
	}
	token, err := c.requestToken(ctx, pending.Discovery, pending.Registration, url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {callback.Code},
		"code_verifier": {pending.Verifier},
		"redirect_uri":  {pending.RedirectURI},
	})
	if err == nil && token.Scope == "" {
		token.Scope = pending.Discovery.Scope
	}
	return token, err
}

func (c *Client) Refresh(ctx context.Context, discovery Discovery, registration Registration, token Token) (Token, error) {
	if token.RefreshToken == "" {
		return Token{}, ErrNoRefreshToken
	}
	updated, err := c.requestToken(ctx, discovery, registration, url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {token.RefreshToken},
	})
	if err != nil {
		return Token{}, err
	}
	if updated.RefreshToken == "" {
		updated.RefreshToken = token.RefreshToken
	}
	if updated.Scope == "" {
		updated.Scope = token.Scope
	}
	return updated, nil
}

func httpsURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Opaque != "" || strings.Contains(raw, "#") {
		return nil, errors.New("URL must use HTTPS without credentials or a fragment")
	}
	return u, nil
}

func (c *Client) endpoint(raw string) (*url.URL, error) {
	u, err := httpsURL(raw)
	if err != nil {
		return nil, err
	}
	if c.options.ValidateURL != nil {
		if err := c.options.ValidateURL(raw); err != nil {
			return nil, errors.New("URL blocked by connector outbound policy")
		}
	}
	return u, nil
}

func randomString() (string, error) {
	var value [32]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", errors.New("could not generate OAuth randomness")
	}
	return base64.RawURLEncoding.EncodeToString(value[:]), nil
}
