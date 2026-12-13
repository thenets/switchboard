// Package client is a thin HTTP client for the switchboard API.
package client

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"switchboard/internal/tlsx"
)

// Credentials say where the server is, which TLS key it must have, and
// what token to show it.
type Credentials struct {
	URL   string `json:"url"`   // https://host:port
	Pin   string `json:"pin"`   // the server's TLS key pin (internal/tlsx)
	Token string `json:"token"` // bearer token
}

// LoadCredentials reads a credentials file, then lets SWITCHBOARD_URL,
// SWITCHBOARD_PIN and SWITCHBOARD_TOKEN override each field.
func LoadCredentials(path string) (Credentials, error) {
	var c Credentials
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return c, err
	}
	if err == nil {
		if err := json.Unmarshal(data, &c); err != nil {
			return c, fmt.Errorf("%s: %w", path, err)
		}
	}
	for env, f := range map[string]*string{"SWITCHBOARD_URL": &c.URL, "SWITCHBOARD_PIN": &c.Pin, "SWITCHBOARD_TOKEN": &c.Token} {
		if v := os.Getenv(env); v != "" {
			*f = v
		}
	}
	return c, nil
}

// SaveCredentials writes c to path, readable by this user only.
func SaveCredentials(path string, c Credentials) error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// SetPin changes the pin in the credentials file at path, keeping the
// rest as the file has it (never the environment's overrides): after
// switchboard cert rotate. The file must exist.
func SetPin(path, pin string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var c Credentials
	if err := json.Unmarshal(data, &c); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	c.Pin = pin
	return SaveCredentials(path, c)
}

// Client talks to one server over TLS, trusting only the pinned key.
type Client struct {
	Base  string
	Token string
	HTTP  *http.Client // with a timeout, for API calls
	long  *http.Client // without one, for the event stream
}

// New returns a client for c. It refuses plain HTTP and a missing pin.
func New(c Credentials) (*Client, error) {
	base := strings.TrimRight(c.URL, "/")
	if !strings.HasPrefix(base, "https://") {
		return nil, fmt.Errorf("server address %q must start with https://", c.URL)
	}
	if c.Pin == "" {
		return nil, errors.New("no server key pin: pair this client first (switchboard join, or run it on the server's Mac)")
	}
	tr := &http.Transport{TLSClientConfig: tlsx.ClientConfig(c.Pin), ForceAttemptHTTP2: true}
	return &Client{
		Base:  base,
		Token: c.Token,
		HTTP:  &http.Client{Timeout: 30 * time.Second, Transport: tr},
		long:  &http.Client{Transport: tr},
	}, nil
}

// connErr explains a failed connection: a server with another key is
// reachable but not ours (pair again), anything else is not reachable.
func (c *Client) connErr(err error) error {
	var km *tlsx.KeyMismatch
	if errors.As(err, &km) {
		return fmt.Errorf("server at %s: %w", c.Base, km)
	}
	return fmt.Errorf("server not reachable at %s (is `switchboard serve` running?): %w", c.Base, err)
}

// Do sends a request with an optional JSON body and decodes the JSON answer.
func (c *Client) Do(method, path string, in, out any) error {
	var body *bytes.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	} else {
		body = bytes.NewReader(nil)
	}
	req, err := http.NewRequest(method, c.Base+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return c.connErr(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		var e struct{ Error string }
		_ = json.NewDecoder(resp.Body).Decode(&e)
		if e.Error == "" {
			e.Error = resp.Status
		}
		return fmt.Errorf("%s", e.Error)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// Get sends a GET and returns the status and body whatever the status
// (GET /health answers 503 with a body worth reading).
func (c *Client) Get(path string) (int, []byte, error) {
	req, err := http.NewRequest("GET", c.Base+path, nil)
	if err != nil {
		return 0, nil, err
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, nil, c.connErr(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, body, err
}

// Events streams events (optionally for one session) until ctx ends,
// calling fn for each raw JSON event.
func (c *Client) Events(ctx context.Context, session string, fn func([]byte)) error {
	u := c.Base + "/events"
	if session != "" {
		u += "?session=" + url.QueryEscape(session)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.long.Do(req)
	if err != nil {
		return c.connErr(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		var e struct{ Error string }
		_ = json.NewDecoder(resp.Body).Decode(&e)
		if e.Error == "" {
			e.Error = resp.Status
		}
		return fmt.Errorf("%s", e.Error)
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		if line, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
			fn([]byte(line))
		}
	}
	if ctx.Err() != nil {
		return nil
	}
	return sc.Err()
}

// Pick tries every address of a server at once (a pairing link names them
// all: LAN, tailnet, VPN; TN-472) and returns the first that answers GET
// /health with the pinned key. When none does, the error is a key mismatch
// if some address answered with another key (pair again), else "not
// reachable".
func Pick(urls []string, pin string, timeout time.Duration) (string, error) {
	if len(urls) == 0 {
		return "", errors.New("no server address to try")
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	type result struct {
		url string
		err error
	}
	results := make(chan result, len(urls))
	for _, u := range urls {
		go func(u string) {
			c, err := New(Credentials{URL: u, Pin: pin})
			if err != nil {
				results <- result{u, err}
				return
			}
			req, _ := http.NewRequestWithContext(ctx, "GET", c.Base+"/health", nil)
			resp, err := c.HTTP.Do(req)
			if err != nil {
				results <- result{u, c.connErr(err)}
				return
			}
			resp.Body.Close()
			results <- result{c.Base, nil}
		}(u)
	}
	var mismatch, last error
	for range urls {
		r := <-results
		if r.err == nil {
			return r.url, nil
		}
		var km *tlsx.KeyMismatch
		if errors.As(r.err, &km) {
			mismatch = r.err
		}
		last = r.err
	}
	if mismatch != nil {
		return "", mismatch
	}
	if len(urls) > 1 {
		return "", fmt.Errorf("server not reachable at any of %s: %w", strings.Join(urls, ", "), last)
	}
	return "", last
}
