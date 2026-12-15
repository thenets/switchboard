package mcpoauth

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
)

// Discovery identifies the OAuth audience and the selected authorization server.
type Discovery struct {
	Resource string         `json:"resource"`
	Scope    string         `json:"scope,omitempty"`
	Server   ServerMetadata `json:"server"`
}

type ServerMetadata struct {
	Issuer                   string   `json:"issuer"`
	AuthorizationEndpoint    string   `json:"authorization_endpoint"`
	TokenEndpoint            string   `json:"token_endpoint"`
	RegistrationEndpoint     string   `json:"registration_endpoint,omitempty"`
	PKCEMethods              []string `json:"code_challenge_methods_supported,omitempty"`
	TokenEndpointAuthMethods []string `json:"token_endpoint_auth_methods_supported,omitempty"`
	ClientMetadataSupported  bool     `json:"client_id_metadata_document_supported,omitempty"`
	ResponseIssuerSupported  bool     `json:"authorization_response_iss_parameter_supported,omitempty"`
}

type resourceMetadata struct {
	Resource             string   `json:"resource"`
	AuthorizationServers []string `json:"authorization_servers"`
	Scopes               []string `json:"scopes_supported"`
}

// Discover uses the Bearer challenge when supplied and otherwise tries both
// protected resource well-known locations. It selects the first usable issuer.
func (c *Client) Discover(ctx context.Context, resourceURL string, wwwAuthenticate []string) (Discovery, error) {
	return c.DiscoverForIssuer(ctx, resourceURL, wwwAuthenticate, "")
}

// DiscoverForIssuer constrains discovery to an already registered issuer.
func (c *Client) DiscoverForIssuer(ctx context.Context, resourceURL string, wwwAuthenticate []string, expectedIssuer string) (Discovery, error) {
	resource, err := c.endpoint(resourceURL)
	if err != nil {
		return Discovery{}, fmt.Errorf("invalid MCP resource URL: %w", err)
	}
	metadataURL, scope, err := bearerChallenge(wwwAuthenticate)
	if err != nil {
		return Discovery{}, err
	}
	resourceDocument, err := c.discoverResource(ctx, resource, resourceURL, metadataURL)
	if err != nil {
		return Discovery{}, err
	}
	if expectedIssuer != "" && !slices.Contains(resourceDocument.AuthorizationServers, expectedIssuer) {
		return Discovery{}, ErrIssuerMismatch
	}
	if scope == "" {
		scope = strings.Join(resourceDocument.Scopes, " ")
	}
	audience, err := c.endpoint(resourceDocument.Resource)
	if err != nil {
		return Discovery{}, errors.New("invalid OAuth resource identifier")
	}
	audience.Scheme = strings.ToLower(audience.Scheme)
	audience.Host = strings.ToLower(audience.Host)
	if audience.Path == "/" && audience.RawPath == "" && audience.RawQuery == "" && !audience.ForceQuery {
		audience.Path = ""
	}
	var discoveryErrors []error
	for _, issuer := range resourceDocument.AuthorizationServers {
		if expectedIssuer != "" && issuer != expectedIssuer {
			continue
		}
		server, err := c.discoverServer(ctx, issuer)
		if err == nil {
			return Discovery{Resource: audience.String(), Scope: scope, Server: server}, nil
		}
		discoveryErrors = append(discoveryErrors, err)
	}
	return Discovery{}, fmt.Errorf("OAuth authorization server discovery failed: %w", errors.Join(discoveryErrors...))
}

func (c *Client) discoverResource(ctx context.Context, resource *url.URL, resourceURL, metadataURL string) (resourceMetadata, error) {
	type candidate struct {
		url          string
		resource     string
		rootFallback bool
	}
	candidates := []candidate{{url: metadataURL, resource: resourceURL}}
	root := rootURL(resource)
	if metadataURL == "" {
		const wellKnown = "/.well-known/oauth-protected-resource"
		path := resource.EscapedPath()
		if path == "/" {
			path = ""
		}
		pathURL := root + wellKnown + path
		if resource.ForceQuery || resource.RawQuery != "" {
			pathURL += "?" + resource.RawQuery
		}
		candidates = []candidate{{url: pathURL, resource: resourceURL}}
		if pathURL != root+wellKnown {
			candidates = append(candidates, candidate{url: root + wellKnown, resource: root, rootFallback: true})
		}
	}
	var lastErr error
	for _, item := range candidates {
		var document resourceMetadata
		if err := c.getJSON(ctx, item.url, &document); err != nil {
			lastErr = err
			if status, ok := errors.AsType[*httpStatusError](err); ok && status.code >= 400 && status.code < 500 {
				continue
			}
			break
		}
		// The root fallback is allowed to describe the MCP endpoint itself
		// or the origin-wide protected resource served at that well-known URL.
		exactMatch := document.Resource == item.resource
		if item.rootFallback {
			exactMatch = exactMatch || document.Resource == root+"/" || document.Resource == resourceURL
		}
		if !exactMatch {
			return resourceMetadata{}, errors.New("OAuth protected resource metadata identifies a different resource")
		}
		if len(document.AuthorizationServers) == 0 {
			return resourceMetadata{}, errors.New("OAuth protected resource metadata contains no authorization servers")
		}
		return document, nil
	}
	return resourceMetadata{}, fmt.Errorf("OAuth protected resource metadata unavailable: %w", lastErr)
}

func (c *Client) discoverServer(ctx context.Context, issuer string) (ServerMetadata, error) {
	issuerURL, err := c.endpoint(issuer)
	if err != nil || issuerURL.ForceQuery || issuerURL.RawQuery != "" {
		return ServerMetadata{}, errors.New("invalid OAuth issuer URL")
	}
	root := rootURL(issuerURL)
	path := strings.TrimSuffix(issuerURL.EscapedPath(), "/")
	locations := []string{
		root + "/.well-known/oauth-authorization-server" + path,
		root + "/.well-known/openid-configuration" + path,
	}
	if path != "" {
		locations = append(locations, root+path+"/.well-known/openid-configuration")
	}
	var lookupErrors []error
	for _, location := range locations {
		var document ServerMetadata
		if err := c.getJSON(ctx, location, &document); err != nil {
			lookupErrors = append(lookupErrors, err)
			continue
		}
		if document.Issuer != issuer {
			return ServerMetadata{}, ErrIssuerMismatch
		}
		if _, err := c.endpoint(document.AuthorizationEndpoint); err != nil {
			return ServerMetadata{}, fmt.Errorf("invalid OAuth authorization endpoint: %w", err)
		}
		if _, err := c.endpoint(document.TokenEndpoint); err != nil {
			return ServerMetadata{}, fmt.Errorf("invalid OAuth token endpoint: %w", err)
		}
		if !slices.Contains(document.PKCEMethods, "S256") {
			return ServerMetadata{}, ErrPKCEUnsupported
		}
		return document, nil
	}
	return ServerMetadata{}, errors.Join(lookupErrors...)
}

func rootURL(u *url.URL) string {
	return (&url.URL{Scheme: u.Scheme, Host: u.Host}).String()
}
