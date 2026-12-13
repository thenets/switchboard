// Package redact keeps secrets out of the server log and diagnostics
// (docs/diagnostics.md, docs/security.md): device and agent tokens,
// Anthropic API keys, bearer credentials and pairing links (which carry a
// one-time code). The iPhone app does the same before it sends anything
// (ios/Sources/Diag.swift); this is the server's own line of defence.
package redact

import (
	"regexp"
	"strings"
)

// Mark replaces a secret.
const Mark = "[redacted]"

var patterns = []struct {
	re   *regexp.Regexp
	with string
}{
	{regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?(?:-----END [A-Z ]*PRIVATE KEY-----|$)`), Mark},
	{regexp.MustCompile(`(?i)switchboard://\S+`), Mark},          // a pairing link: its one-time code
	{regexp.MustCompile(`(?i)\bbearer\s+\S+`), "Bearer " + Mark}, // an Authorization header
	{regexp.MustCompile(`sbt_[A-Za-z0-9_-]+`), Mark},             // a device token
	{regexp.MustCompile(`sba_[A-Za-z0-9._-]+`), Mark},            // an agent token
	{regexp.MustCompile(`sk-ant-[A-Za-z0-9_-]+`), Mark},          // an Anthropic API key
}

// String is s with every token, key, bearer credential and pairing link
// in it replaced by Mark.
func String(s string) string {
	if !maybe(s) {
		return s
	}
	for _, p := range patterns {
		s = p.re.ReplaceAllString(s, p.with)
	}
	return s
}

// maybe is a cheap test before the expressions run.
func maybe(s string) bool {
	l := strings.ToLower(s)
	for _, w := range []string{"-----begin ", "switchboard://", "bearer", "sbt_", "sba_", "sk-ant-"} {
		if strings.Contains(l, w) {
			return true
		}
	}
	return false
}

// secretNames are field names whose value is a secret whatever it looks
// like: the name itself, or a name ending in _<it> (api_key, pair_code).
var secretNames = []string{"token", "key", "secret", "password", "authorization", "link", "pairing", "pair_code"}

// Key says whether a field named k holds a secret.
func Key(k string) bool {
	k = strings.ToLower(k)
	for _, n := range secretNames {
		if k == n || strings.HasSuffix(k, "_"+n) {
			return true
		}
	}
	return false
}

// Value redacts a decoded JSON value: a field named like a secret becomes
// Mark, and every string is passed through String. Maps and slices are
// copied, never changed in place.
func Value(v any) any {
	switch x := v.(type) {
	case string:
		return String(x)
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			k = String(k)
			if Key(k) {
				out[k] = Mark
			} else {
				out[k] = Value(e)
			}
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = Value(e)
		}
		return out
	}
	return v
}

// Stream handles terminal output split across reads. Keep only a possible
// marker prefix, never the secret. Suppress the rest of a sensitive line,
// or a whole PEM block, even if the log rotates in the middle.
type Stream struct {
	pending string
	until   string
}

func (s *Stream) Filter(chunk string) string {
	// A partial marker is safe to emit immediately. Match it again
	// on the next read without duplicating those bytes.
	written := len(s.pending)
	chunk = s.pending + chunk
	s.pending = ""
	var out strings.Builder
	for chunk != "" {
		if s.until != "" {
			_, rest, found := strings.Cut(chunk, s.until)
			if !found {
				s.pending = partial(chunk, s.until)
				break
			}
			if s.until == "\n" {
				out.WriteByte('\n')
				s.until = ""
			} else {
				s.until = "\n"
			}
			written = 0
			chunk = rest
			continue
		}
		match := streamStart.FindStringIndex(chunk)
		if match == nil {
			for _, m := range streamMarkers {
				if tail := partial(chunk, m); len(tail) > len(s.pending) {
					s.pending = tail
				}
			}
			out.WriteString(chunk[written:])
			break
		}
		if match[0] > written {
			out.WriteString(chunk[written:match[0]])
		}
		written = 0
		marker := chunk[match[0]:match[1]]
		out.WriteString(Mark)
		chunk = chunk[match[1]:]
		s.until = "\n"
		if strings.EqualFold(marker, "-----begin ") {
			s.until = "-----END "
		}
	}
	return out.String()
}

var streamMarkers = []string{"switchboard://", "bearer ", "bearer\t", "sbt_", "sba_", "sk-ant-", "-----begin "}

var streamStart = regexp.MustCompile("(?i)" + strings.Join(streamMarkers, "|"))

func partial(text, marker string) string {
	for n := min(len(text), len(marker)-1); n > 0; n-- {
		if tail := text[len(text)-n:]; strings.EqualFold(tail, marker[:n]) {
			return tail
		}
	}
	return ""
}
