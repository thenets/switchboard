package server

import (
	"crypto/tls"
	"errors"
	"net/http"
	"strings"
	"time"

	"switchboard/internal/diag"
)

// Limits on what one request may cost (docs/production.md, step 5).
type Limits struct {
	// Body caps a request body: SmallBody for every route but the ones in
	// BigBody (pattern -> bytes).
	SmallBody int64
	BigBody   map[string]int64
	// Write is how long a handler may take to write its answer: WriteGET
	// for a GET, Write for the others (a machine's check or a remote merge
	// takes minutes). The streaming routes have none.
	WriteGET, Write time.Duration
	// Streaming are the long-lived routes (server-sent events): no read
	// or write deadline once they start.
	Streaming map[string]bool
}

// DefaultLimits are the server's.
func DefaultLimits() Limits {
	return Limits{
		SmallBody: 256 << 10,
		BigBody:   map[string]int64{"POST /diag": diag.MaxBody, "POST /asr": 3 << 20},
		WriteGET:  2 * time.Minute,
		Write:     10 * time.Minute,
		Streaming: map[string]bool{"GET /events": true, "GET /sessions/{id}/stream": true},
	}
}

// Timeouts of the HTTP server, per connection.
type Timeouts struct {
	ReadHeader time.Duration // the request's headers
	Read       time.Duration // headers and body
	Idle       time.Duration // between two requests on a kept-alive connection
	// Write is the server's backstop; Limits sets a tighter one per
	// request, and none for the streaming routes.
	Write time.Duration
}

// DefaultTimeouts are the server's.
func DefaultTimeouts() Timeouts {
	return Timeouts{ReadHeader: 10 * time.Second, Read: time.Minute, Idle: 2 * time.Minute, Write: 15 * time.Minute}
}

// MaxHeaderBytes caps a request's headers (a token is under 100 bytes).
const MaxHeaderBytes = 64 << 10

// NewHTTPServer is the http.Server for one listener: TLS with cert, the
// timeouts and the header cap.
func NewHTTPServer(addr string, h http.Handler, tlsCfg *tls.Config, t Timeouts) *http.Server {
	return &http.Server{
		Addr: addr, Handler: h, TLSConfig: tlsCfg,
		ReadHeaderTimeout: t.ReadHeader, ReadTimeout: t.Read, IdleTimeout: t.Idle, WriteTimeout: t.Write,
		MaxHeaderBytes: MaxHeaderBytes,
	}
}

var errTooLarge = errors.New("request body too large")

// limit wraps one route's handler with its body cap and deadlines.
func (l Limits) limit(pattern string, fn http.HandlerFunc) http.HandlerFunc {
	max := l.SmallBody
	if n, ok := l.BigBody[pattern]; ok {
		max = n
	}
	stream := l.Streaming[pattern]
	write := l.Write
	if strings.HasPrefix(pattern, "GET ") || strings.HasPrefix(pattern, "HEAD ") {
		write = l.WriteGET
	}
	return func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength > max {
			w.Header().Set("Connection", "close")
			fail(w, http.StatusRequestEntityTooLarge, errTooLarge)
			return
		}
		if max > 0 && r.Body != nil {
			r.Body = http.MaxBytesReader(w, r.Body, max)
		}
		rc := http.NewResponseController(w)
		if stream {
			// The connection's read deadline (ReadTimeout) would end the
			// stream through the server's background read, and its write
			// deadline would cut it: both off for this request.
			_ = rc.SetReadDeadline(time.Time{})
			_ = rc.SetWriteDeadline(time.Time{})
		} else if write > 0 {
			_ = rc.SetWriteDeadline(time.Now().Add(write))
		}
		fn(w, r)
	}
}
