// Package client is a thin HTTP client for the switchboard API.
package client

import (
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
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"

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
		HTTP:  &http.Client{Timeout: 30 * time.Second, Transport: tr, CheckRedirect: tlsx.NoRedirect},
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

// ResponseError is a rejection returned by the server after an HTTP request.
type ResponseError struct {
	StatusCode int
	Message    string
}

func (e *ResponseError) Error() string { return e.Message }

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
	if method != http.MethodGet {
		if operation := os.Getenv("SWITCHBOARD_MAIN_OPERATION"); operation != "" {
			req.Header.Set("Switchboard-Main-Operation", operation)
			req.Header.Set("Switchboard-Main-Turn", os.Getenv("SWITCHBOARD_MAIN_TURN"))
		}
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
		return &ResponseError{StatusCode: resp.StatusCode, Message: e.Error}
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

// eventHTTP uses the same pin and redirect policy with HTTP/1.1 Upgrade.
func (c *Client) eventHTTP() *http.Client {
	h := *c.HTTP
	tr := h.Transport.(*http.Transport).Clone()
	tr.Protocols = new(http.Protocols)
	tr.Protocols.SetHTTP1(true)
	tr.TLSClientConfig.NextProtos = []string{"http/1.1"}
	h.Transport = tr
	return &h
}

// Events keeps one read-only WebSocket, resuming after the last event
// delivered to fn. The client timeout applies to the handshake only.
func (c *Client) Events(ctx context.Context, session string, fn func([]byte)) error {
	return c.events(ctx, session, false, fn)
}

// LiveMainEvents receives scoped live hints. Durable results have their own
// acknowledged replay protocol.
func (c *Client) LiveMainEvents(ctx context.Context, fn func([]byte)) error {
	return c.events(ctx, "", true, fn)
}

func (c *Client) events(ctx context.Context, session string, liveMain bool, fn func([]byte)) error {
	q := url.Values{}
	if liveMain {
		q.Set("main_live", "true")
	}
	if session != "" {
		q.Set("session", session)
	}
	opts := &websocket.DialOptions{HTTPClient: c.eventHTTP(), HTTPHeader: http.Header{}}
	if c.Token != "" {
		opts.HTTPHeader.Set("Authorization", "Bearer "+c.Token)
	}
	delay := time.Second
	connected := false
	for ctx.Err() == nil {
		u := "wss://" + strings.TrimPrefix(c.Base, "https://") + "/events"
		if len(q) > 0 {
			u += "?" + q.Encode()
		}
		ws, resp, err := websocket.Dial(ctx, u, opts)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			var mismatch *tlsx.KeyMismatch
			if resp != nil {
				return errors.New(resp.Status)
			}
			if !connected || errors.As(err, &mismatch) {
				return c.connErr(err)
			}
		} else {
			connected = true
			ws.SetReadLimit(16 << 20)
			for ctx.Err() == nil {
				read, cancel := context.WithTimeout(ctx, 40*time.Second)
				_, data, err := ws.Read(read)
				cancel()
				if err != nil {
					break
				}
				if string(data) == ": reset" {
					q.Del("after")
				}
				var e struct{ Seq int64 }
				if json.Unmarshal(data, &e) != nil || e.Seq <= 0 {
					continue
				}
				fn(data)
				if !liveMain {
					q.Set("after", strconv.FormatInt(e.Seq, 10))
				}
				delay = time.Second
			}
			ws.CloseNow()
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(delay):
			delay = min(delay*2, 10*time.Second)
		}
	}
	return nil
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
