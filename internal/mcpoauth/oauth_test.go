package mcpoauth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

const nativeCallback = "switchboard://mcp/oauth/callback"

func TestOAuthThroughOIDCDiscoveryAndRefresh(t *testing.T) {
	var endpoint string
	var visited []string
	var tokenRequests int
	var authorization *url.URL
	fixture := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		visited = append(visited, r.URL.Path)
		switch r.URL.Path {
		case "/metadata":
			fmt.Fprintf(w, `{"resource":%q,"authorization_servers":[%q],"scopes_supported":["other"]}`, endpoint+"/mcp", endpoint+"/abc")
		case "/abc/.well-known/openid-configuration":
			fmt.Fprintf(w, `{"issuer":%q,"authorization_endpoint":%q,"token_endpoint":%q,"registration_endpoint":%q,"code_challenge_methods_supported":["S256"],"authorization_response_iss_parameter_supported":true}`,
				endpoint+"/abc", endpoint+"/authorize?provider=fixture", endpoint+"/token", endpoint+"/register")
		case "/register":
			var metadata struct {
				ClientMetadataDocument
				ApplicationType string `json:"application_type"`
			}
			if err := json.NewDecoder(r.Body).Decode(&metadata); err != nil {
				t.Error(err)
			}
			if metadata.ClientID != "" || !slices.Equal(metadata.RedirectURIs, []string{nativeCallback}) ||
				!slices.Contains(metadata.GrantTypes, "refresh_token") || metadata.ApplicationType != "native" || metadata.TokenEndpointAuthMethod != "none" {
				t.Errorf("unexpected registration metadata: %+v", metadata)
			}
			w.WriteHeader(http.StatusCreated)
			fmt.Fprint(w, `{"client_id":"fixture-client","token_endpoint_auth_method":"none"}`)
		case "/token":
			tokenRequests++
			if err := r.ParseForm(); err != nil {
				t.Error(err)
			}
			if r.Form.Get("resource") != endpoint+"/mcp" || r.Form.Get("client_id") != "fixture-client" {
				t.Errorf("unexpected token request: %v", r.Form)
			}
			switch tokenRequests {
			case 1:
				digest := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
				if got := base64.RawURLEncoding.EncodeToString(digest[:]); got != authorization.Query().Get("code_challenge") {
					t.Errorf("verifier did not match authorization challenge")
				}
				if r.Form.Get("grant_type") != "authorization_code" || r.Form.Get("code") != "fixture-code" || r.Form.Get("redirect_uri") != nativeCallback {
					t.Errorf("unexpected token exchange: %v", r.Form)
				}
				fmt.Fprint(w, `{"access_token":"token-1","refresh_token":"refresh-1","token_type":"bearer","expires_in":3600}`)
			case 2:
				if r.Form.Get("grant_type") != "refresh_token" || r.Form.Get("refresh_token") != "refresh-1" {
					t.Errorf("unexpected refresh exchange: %v", r.Form)
				}
				fmt.Fprint(w, `{"access_token":"token-2","refresh_token":"refresh-2","token_type":"Bearer","expires_in":"3600"}`)
			case 3:
				if r.Form.Get("refresh_token") != "refresh-2" {
					t.Errorf("rotated refresh token was not used")
				}
				fmt.Fprint(w, `{"access_token":"token-3","token_type":"Bearer"}`)
			default:
				w.WriteHeader(http.StatusBadRequest)
				fmt.Fprint(w, `{"error":"invalid_grant","error_description":"a provider-specific detail"}`)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer fixture.Close()
	endpoint = fixture.URL

	client := newFixture(t, fixture, Options{RedirectURI: nativeCallback})
	discovery, err := client.Discover(t.Context(), endpoint+"/mcp", []string{
		`Basic realm="realm, with comma", Bearer realm="mcp", resource_metadata="` + endpoint + `/metadata", scope="files:read tools:run"`,
	})
	if err != nil {
		t.Fatal(err)
	}
	wantVisited := []string{"/metadata", "/.well-known/oauth-authorization-server/abc", "/.well-known/openid-configuration/abc", "/abc/.well-known/openid-configuration"}
	if !slices.Equal(visited, wantVisited) {
		t.Fatalf("metadata paths visited = %v, want %v", visited, wantVisited)
	}
	binding := Binding{DeviceID: "phone", ConnectorID: "mcp"}
	location, pending, err := client.Begin(t.Context(), discovery, binding, Registration{})
	if err != nil {
		t.Fatal(err)
	}
	authorization, err = url.Parse(location)
	if err != nil {
		t.Fatal(err)
	}
	if authorization.Query().Get("scope") != "files:read tools:run" ||
		authorization.Query().Get("provider") != "fixture" ||
		authorization.Query().Get("resource") != endpoint+"/mcp" ||
		authorization.Query().Get("code_challenge_method") != "S256" ||
		authorization.Query().Get("state") != pending.State ||
		authorization.Query().Get("redirect_uri") != nativeCallback ||
		strings.Contains(location, pending.Verifier) {
		t.Fatalf("unexpected authorization URL %s", location)
	}

	// Verify the data that must survive an exchange or refresh can be persisted.
	encoded, err := json.Marshal(pending)
	if err != nil {
		t.Fatal(err)
	}
	var rehydrated Pending
	if err := json.Unmarshal(encoded, &rehydrated); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(pending.Registration, rehydrated.Registration) || pending.Verifier != rehydrated.Verifier {
		t.Fatal("pending OAuth flow did not round trip")
	}

	callback := Callback{State: pending.State, Code: "fixture-code", Issuer: endpoint + "/abc"}
	if _, err := client.Exchange(t.Context(), pending, Binding{DeviceID: "other", ConnectorID: "mcp"}, callback); !errors.Is(err, ErrInvalidCallback) {
		t.Errorf("mismatched device: %v", err)
	}
	if _, err := client.Exchange(t.Context(), pending, Binding{DeviceID: "phone", ConnectorID: "other"}, callback); !errors.Is(err, ErrInvalidCallback) {
		t.Errorf("mismatched connector: %v", err)
	}
	invalid := callback
	invalid.State = "wrong-state"
	if _, err := client.Exchange(t.Context(), pending, binding, invalid); !errors.Is(err, ErrInvalidCallback) {
		t.Errorf("mismatched state: %v", err)
	}
	invalid = callback
	invalid.Issuer += "/"
	if _, err := client.Exchange(t.Context(), pending, binding, invalid); !errors.Is(err, ErrIssuerMismatch) {
		t.Errorf("mismatched issuer: %v", err)
	}
	invalid.Issuer = ""
	if _, err := client.Exchange(t.Context(), pending, binding, invalid); !errors.Is(err, ErrIssuerMismatch) {
		t.Errorf("missing required issuer: %v", err)
	}
	invalid.Code = ""
	invalid.Error = "access_denied"
	if _, err := client.Exchange(t.Context(), pending, binding, invalid); !errors.Is(err, ErrIssuerMismatch) {
		t.Errorf("missing required issuer on denial: %v", err)
	}
	invalid.Issuer = callback.Issuer
	if _, err := client.Exchange(t.Context(), pending, binding, invalid); !errors.Is(err, ErrAuthorizationDenied) {
		t.Errorf("denial: %v", err)
	}
	expired := pending
	expired.ExpiresAt = time.Now().Add(-time.Minute)
	if _, err := client.Exchange(t.Context(), expired, binding, callback); !errors.Is(err, ErrInvalidCallback) {
		t.Errorf("expired state: %v", err)
	}
	if tokenRequests != 0 {
		t.Fatalf("made %d token requests before accepting callback", tokenRequests)
	}

	token, err := client.Exchange(t.Context(), rehydrated, binding, callback)
	if err != nil || token.AccessToken != "token-1" || token.RefreshToken != "refresh-1" || token.TokenType != "Bearer" ||
		token.Scope != "files:read tools:run" || !token.ExpiresAt.After(time.Now()) {
		t.Fatalf("exchange: %+v, %v", token, err)
	}
	token, err = client.Refresh(t.Context(), discovery, pending.Registration, token)
	if err != nil || token.AccessToken != "token-2" || token.RefreshToken != "refresh-2" || token.Scope != "files:read tools:run" {
		t.Fatalf("rotation: %+v, %v", token, err)
	}
	token, err = client.Refresh(t.Context(), discovery, pending.Registration, token)
	if err != nil || token.AccessToken != "token-3" || token.RefreshToken != "refresh-2" || !token.ExpiresAt.IsZero() {
		t.Fatalf("refresh with no rotated token: %+v, %v", token, err)
	}
	if _, err := client.Refresh(t.Context(), discovery, pending.Registration, token); !errors.Is(err, ErrInvalidGrant) {
		t.Errorf("invalid refresh grant: %v", err)
	}
}

func TestDiscoveryValidation(t *testing.T) {
	for _, scenario := range []struct {
		name, resource, issuer, methods string
		want                            error
	}{
		{name: "valid", resource: "/mcp", issuer: "/issuer", methods: `["S256"]`},
		{name: "mismatched resource", resource: "/another", issuer: "/issuer", methods: `["S256"]`},
		{name: "mismatched issuer", resource: "/mcp", issuer: "/another", methods: `["S256"]`, want: ErrIssuerMismatch},
		{name: "missing PKCE", resource: "/mcp", issuer: "/issuer", methods: `null`, want: ErrPKCEUnsupported},
		{name: "plain PKCE only", resource: "/mcp", issuer: "/issuer", methods: `["plain"]`, want: ErrPKCEUnsupported},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			var endpoint string
			fixture := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/.well-known/oauth-protected-resource/mcp":
					http.Error(w, "requires authorization", http.StatusUnauthorized)
				case "/.well-known/oauth-protected-resource":
					fmt.Fprintf(w, `{"resource":%q,"authorization_servers":[%q,%q],"scopes_supported":["tools:read"]}`, endpoint+scenario.resource, endpoint+"/other", endpoint+"/issuer")
				case "/.well-known/oauth-authorization-server/issuer":
					fmt.Fprintf(w, `{"issuer":%q,"authorization_endpoint":%q,"token_endpoint":%q,"code_challenge_methods_supported":%s}`,
						endpoint+scenario.issuer, endpoint+"/authorize", endpoint+"/token", scenario.methods)
				default:
					t.Errorf("unexpected request: %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer fixture.Close()
			endpoint = fixture.URL
			client := newFixture(t, fixture, Options{RedirectURI: nativeCallback})
			discovery, err := client.DiscoverForIssuer(t.Context(), endpoint+"/mcp", nil, endpoint+"/issuer")
			switch {
			case scenario.want != nil:
				if !errors.Is(err, scenario.want) {
					t.Errorf("discovery error = %v, want %v", err, scenario.want)
				}
			case scenario.resource != "/mcp":
				if err == nil {
					t.Error("discovery accepted a different resource")
				}
			case err != nil || discovery.Scope != "tools:read" || discovery.Resource != endpoint+"/mcp":
				t.Errorf("discovery = %+v, %v", discovery, err)
			}
		})
	}
}

func TestRegistrationPreferenceAndCredentialRedirect(t *testing.T) {
	var endpoint string
	var tokenRequests, redirected int
	fixture := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			tokenRequests++
			user, secret, ok := r.BasicAuth()
			if !ok || user != "client%3Aid" || secret != "client+secret" {
				t.Errorf("unexpected client authentication: %v %q %q", ok, user, secret)
			}
			http.Redirect(w, r, endpoint+"/unexpected", http.StatusTemporaryRedirect)
		case "/unexpected":
			redirected++
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer fixture.Close()
	endpoint = fixture.URL
	cimd := endpoint + "/client.json"
	client := newFixture(t, fixture, Options{RedirectURI: nativeCallback, ClientMetadataURL: cimd})
	discovery := Discovery{
		Resource: endpoint + "/mcp",
		Server: ServerMetadata{
			Issuer: endpoint, AuthorizationEndpoint: endpoint + "/authorization", TokenEndpoint: endpoint + "/token",
			RegistrationEndpoint: endpoint + "/register", PKCEMethods: []string{"S256"}, ClientMetadataSupported: true,
		},
	}
	if doc := client.ClientMetadata(); doc.ClientID != cimd || !slices.Equal(doc.RedirectURIs, []string{nativeCallback}) {
		t.Fatalf("incorrect CIMD: %+v", doc)
	}
	binding := Binding{DeviceID: "phone", ConnectorID: "mcp"}
	_, pending, err := client.Begin(t.Context(), discovery, binding, Registration{})
	if err != nil || pending.Registration.ClientID != cimd {
		t.Fatalf("CIMD prioritized over DCR: registration %+v, %v", pending.Registration, err)
	}

	preregistered := Registration{Issuer: endpoint, ClientID: "client:id", ClientSecret: "client secret"}
	_, pending, err = client.Begin(t.Context(), discovery, binding, preregistered)
	if err != nil || pending.Registration.ClientID != preregistered.ClientID {
		t.Fatalf("preregistration prioritized over CIMD: registration %+v, %v", pending.Registration, err)
	}
	// A legacy issuer may omit authorization-response iss.
	callback := Callback{State: pending.State, Code: "fixture-code"}
	if _, err := client.Exchange(t.Context(), pending, binding, callback); err == nil {
		t.Error("token redirect should fail")
	}
	if tokenRequests != 1 || redirected != 0 {
		t.Errorf("redirect request counts: token=%d unexpected=%d", tokenRequests, redirected)
	}

	pending.Discovery.Server.TokenEndpoint = endpoint + "/unexpected"
	if _, err := client.Exchange(t.Context(), pending, binding, callback); !errors.Is(err, ErrEndpointMismatch) {
		t.Errorf("token endpoint pin error: %v", err)
	}
	preregistered.Issuer = endpoint + "/different"
	if _, _, err := client.Begin(t.Context(), discovery, binding, preregistered); !errors.Is(err, ErrIssuerMismatch) {
		t.Errorf("preregistered issuer mismatch: %v", err)
	}
}

func TestBearerChallenge(t *testing.T) {
	tests := []struct {
		headers []string
		wantURL string
		scope   string
	}{
		{headers: []string{`Basic realm="a,b", Bearer scope="read,write", resource_metadata="https://fixture.test/prm?a=b,c=d", Basic realm="end"`}, wantURL: "https://fixture.test/prm?a=b,c=d", scope: "read,write"},
		{headers: []string{`Bearer`, `Bearer resource_metadata="https://fixture.test/prm"`}, wantURL: "https://fixture.test/prm"},
		{headers: []string{`bEaReR ScOpE = "read write", Basic realm="end"`}, scope: "read write"},
		{headers: []string{`Basic realm="Bearer resource_metadata=ignore"`}},
	}
	for _, test := range tests {
		metadata, scope, err := bearerChallenge(test.headers)
		if err != nil || metadata != test.wantURL || scope != test.scope {
			t.Errorf("challenge %q = %q, %q, %v", test.headers, metadata, scope, err)
		}
	}
	if _, _, err := bearerChallenge([]string{`Bearer resource_metadata="https://fixture.test/a", resource_metadata="https://fixture.test/b"`}); err == nil {
		t.Error("duplicate resource_metadata accepted")
	}
}

func TestOutboundValidationPrecedesRequests(t *testing.T) {
	calls := 0
	httpClient := &http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
		t.Error("blocked URL reached HTTP transport")
		return nil, errors.New("unexpected request")
	})}
	client, err := New(httpClient, Options{RedirectURI: nativeCallback, ValidateURL: func(string) error {
		calls++
		return errors.New("blocked")
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Discover(context.Background(), "https://fixture.test/mcp", nil); err == nil || calls != 1 {
		t.Errorf("expected validation before discover: err=%v calls=%d", err, calls)
	}
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func newFixture(t *testing.T, server *httptest.Server, options Options) *Client {
	t.Helper()
	client, err := New(server.Client(), options)
	if err != nil {
		t.Fatal(err)
	}
	return client
}
