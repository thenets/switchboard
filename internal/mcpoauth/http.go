package mcpoauth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

const maxResponseSize = 1 << 20

type httpStatusError struct {
	code int
}

func (e *httpStatusError) Error() string {
	return fmt.Sprintf("OAuth endpoint returned HTTP %d", e.code)
}

func (c *Client) getJSON(ctx context.Context, endpoint string, dest any) error {
	req, err := c.newRequest(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	_, err = c.doJSON(req, dest)
	return err
}

func (c *Client) newRequest(ctx context.Context, method, endpoint string, body io.Reader) (*http.Request, error) {
	if _, err := c.endpoint(endpoint); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, errors.New("could not construct OAuth request")
	}
	req.Header.Set("Accept", "application/json")
	return req, nil
}

func (c *Client) doJSON(req *http.Request, dest any) (int, error) {
	response, err := c.http.Do(req)
	if err != nil {
		if req.Context().Err() != nil {
			return 0, req.Context().Err()
		}
		return 0, errors.New("OAuth endpoint could not be reached")
	}
	defer response.Body.Close()
	// Redirects are never followed, including 307/308 that could replay
	// confidential client credentials or a code to an unrelated origin.
	if response.StatusCode >= 300 && response.StatusCode < 400 {
		return response.StatusCode, &httpStatusError{code: response.StatusCode}
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxResponseSize+1))
	if err != nil || len(body) > maxResponseSize {
		return response.StatusCode, errors.New("could not read OAuth endpoint response")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		// A token endpoint may report invalid_grant on a non-success status.
		// Keep response contents out of logs and externally visible errors.
		if req.Method == http.MethodPost {
			var failure struct {
				Error string `json:"error"`
			}
			if json.Unmarshal(body, &failure) == nil {
				switch failure.Error {
				case "invalid_grant":
					return response.StatusCode, ErrInvalidGrant
				case "invalid_redirect_uri":
					return response.StatusCode, errors.New("the OAuth provider rejected Switchboard's callback URL")
				}
			}
		}
		return response.StatusCode, &httpStatusError{code: response.StatusCode}
	}
	if err := json.Unmarshal(body, dest); err != nil {
		return response.StatusCode, errors.New("OAuth endpoint returned invalid JSON")
	}
	return response.StatusCode, nil
}

func (c *Client) registration(ctx context.Context, server ServerMetadata, registration Registration) (Registration, error) {
	var err error
	switch {
	case registration.ClientID != "":
		// Caller-supplied IDs and credentials must always be associated with
		// the intended issuer by trusted local connector configuration.
	case c.options.ClientMetadataURL != "" && server.ClientMetadataSupported:
		registration = Registration{ClientID: c.options.ClientMetadataURL, Issuer: server.Issuer}
	case server.RegistrationEndpoint != "":
		registration, err = c.register(ctx, server)
		if err != nil {
			return Registration{}, err
		}
	default:
		return Registration{}, ErrRegistrationRequired
	}
	registration, err = boundRegistration(server, registration)
	if err != nil {
		return Registration{}, err
	}
	registration.TokenEndpoint = server.TokenEndpoint
	return registration, nil
}

func boundRegistration(server ServerMetadata, registration Registration) (Registration, error) {
	if registration.Issuer == "" || registration.Issuer != server.Issuer {
		return Registration{}, ErrIssuerMismatch
	}
	if registration.TokenEndpoint != "" && registration.TokenEndpoint != server.TokenEndpoint {
		return Registration{}, ErrEndpointMismatch
	}
	if registration.ClientID == "" {
		return Registration{}, ErrRegistrationRequired
	}
	if registration.TokenEndpointAuthMethod == "" {
		switch {
		case registration.ClientSecret == "":
			registration.TokenEndpointAuthMethod = "none"
		case len(server.TokenEndpointAuthMethods) == 0 || slices.Contains(server.TokenEndpointAuthMethods, "client_secret_basic"):
			registration.TokenEndpointAuthMethod = "client_secret_basic"
		default:
			registration.TokenEndpointAuthMethod = "client_secret_post"
		}
	}
	switch registration.TokenEndpointAuthMethod {
	case "none":
		if registration.ClientSecret != "" {
			return Registration{}, errors.New("OAuth public client registration contains a client secret")
		}
	case "client_secret_basic", "client_secret_post":
		if registration.ClientSecret == "" {
			return Registration{}, errors.New("OAuth confidential client registration requires a client secret")
		}
		if len(server.TokenEndpointAuthMethods) != 0 && !slices.Contains(server.TokenEndpointAuthMethods, registration.TokenEndpointAuthMethod) {
			return Registration{}, errors.New("OAuth issuer does not support the configured client authentication method")
		}
	default:
		return Registration{}, errors.New("unsupported OAuth client authentication method")
	}
	return registration, nil
}

func (c *Client) register(ctx context.Context, server ServerMetadata) (Registration, error) {
	metadata := struct {
		ClientMetadataDocument
		ApplicationType string `json:"application_type"`
	}{
		ClientMetadataDocument: c.publicClientMetadata(""),
		ApplicationType:        "native",
	}
	if strings.HasPrefix(c.options.RedirectURI, "https://") {
		metadata.ApplicationType = "web"
	}
	body, err := json.Marshal(metadata)
	if err != nil {
		return Registration{}, errors.New("could not encode OAuth client registration")
	}
	req, err := c.newRequest(ctx, http.MethodPost, server.RegistrationEndpoint, bytes.NewReader(body))
	if err != nil {
		return Registration{}, fmt.Errorf("invalid OAuth registration endpoint: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	var response struct {
		ClientID                string   `json:"client_id"`
		ClientSecret            string   `json:"client_secret"`
		TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
		RedirectURIs            []string `json:"redirect_uris"`
	}
	if _, err := c.doJSON(req, &response); err != nil {
		return Registration{}, fmt.Errorf("OAuth dynamic registration failed for the configured redirect URI: %w", err)
	}
	if response.ClientID == "" || (response.RedirectURIs != nil && !slices.Contains(response.RedirectURIs, c.options.RedirectURI)) {
		return Registration{}, errors.New("OAuth dynamic registration returned invalid client metadata")
	}
	if response.TokenEndpointAuthMethod == "" || response.TokenEndpointAuthMethod == "none" {
		response.TokenEndpointAuthMethod = "none"
		response.ClientSecret = ""
	}
	return Registration{
		Issuer: server.Issuer, ClientID: response.ClientID, ClientSecret: response.ClientSecret,
		TokenEndpointAuthMethod: response.TokenEndpointAuthMethod, TokenEndpoint: server.TokenEndpoint,
	}, nil
}

func (c *Client) requestToken(ctx context.Context, discovery Discovery, registration Registration, form url.Values) (Token, error) {
	registration, err := boundRegistration(discovery.Server, registration)
	if err != nil {
		return Token{}, err
	}
	if _, err := c.endpoint(discovery.Resource); err != nil {
		return Token{}, fmt.Errorf("invalid OAuth resource: %w", err)
	}
	form.Set("resource", discovery.Resource)
	if registration.TokenEndpointAuthMethod != "client_secret_basic" {
		form.Set("client_id", registration.ClientID)
	}
	if registration.TokenEndpointAuthMethod == "client_secret_post" {
		form.Set("client_secret", registration.ClientSecret)
	}
	req, err := c.newRequest(ctx, http.MethodPost, discovery.Server.TokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return Token{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if registration.TokenEndpointAuthMethod == "client_secret_basic" {
		req.SetBasicAuth(url.QueryEscape(registration.ClientID), url.QueryEscape(registration.ClientSecret))
	}
	var response struct {
		AccessToken  string      `json:"access_token"`
		RefreshToken string      `json:"refresh_token"`
		TokenType    string      `json:"token_type"`
		ExpiresIn    json.Number `json:"expires_in"`
		Scope        string      `json:"scope"`
		Error        string      `json:"error"`
	}
	if _, err := c.doJSON(req, &response); err != nil {
		return Token{}, err
	}
	if response.Error == "invalid_grant" {
		return Token{}, ErrInvalidGrant
	}
	if response.Error != "" || !validBearer(response.AccessToken) || !strings.EqualFold(response.TokenType, "Bearer") {
		return Token{}, errors.New("OAuth token endpoint returned an invalid Bearer token response")
	}
	var expiresAt time.Time
	if response.ExpiresIn != "" {
		seconds, err := strconv.ParseInt(string(response.ExpiresIn), 10, 64)
		if err != nil || seconds < 0 || seconds > int64((1<<63-1)/time.Second) {
			return Token{}, errors.New("OAuth token endpoint returned an invalid expiration")
		}
		expiresAt = time.Now().Add(time.Duration(seconds) * time.Second)
	}
	return Token{
		AccessToken: response.AccessToken, RefreshToken: response.RefreshToken, TokenType: "Bearer",
		ExpiresAt: expiresAt, Scope: response.Scope,
	}, nil
}

// RFC 6750 b64token syntax permits padding only after token characters.
func validBearer(token string) bool {
	unpadded := strings.TrimRight(token, "=")
	if unpadded == "" {
		return false
	}
	for _, r := range unpadded {
		if (r >= '0' && r <= '9') || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || strings.ContainsRune("-._~+/", r) {
			continue
		}
		return false
	}
	return true
}
