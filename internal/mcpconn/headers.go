package mcpconn

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type toolHeader struct {
	name string
	path []string
	kind string
}

var headerName = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]{1,128}$")

func extractToolHeaders(schema map[string]any) ([]toolHeader, bool) {
	var headers []toolHeader
	seen := make(map[string]bool)
	var walk func(any, []string, bool) bool
	walk = func(node any, path []string, reachable bool) bool {
		switch obj := node.(type) {
		case map[string]any:
			if raw, found := obj["x-mcp-header"]; found {
				name, ok := raw.(string)
				kind, _ := obj["type"].(string)
				lower := strings.ToLower(name)
				if !reachable || len(path) == 0 || !ok || !headerName.MatchString(name) ||
					seen[lower] || len(headers) >= 64 || (kind != "string" && kind != "integer" && kind != "boolean") {
					return false
				}
				seen[lower] = true
				headers = append(headers, toolHeader{name: "Mcp-Param-" + name, path: slices.Clone(path), kind: kind})
			}
			for key, value := range obj {
				if props, ok := value.(map[string]any); key == "properties" && reachable && ok {
					for prop, child := range props {
						if !walk(child, append(path, prop), true) {
							return false
						}
					}
				} else if !walk(value, nil, false) {
					return false
				}
			}
		case []any:
			for _, item := range obj {
				if !walk(item, nil, false) {
					return false
				}
			}
		}
		return true
	}
	valid := walk(schema, nil, true)
	return headers, valid
}

func callHeaders(headers []toolHeader, arguments map[string]any) (http.Header, error) {
	mirrored := make(http.Header, len(headers))
	size := 0
	for _, header := range headers {
		var value any = arguments
		for _, key := range header.path {
			object, _ := value.(map[string]any)
			value = object[key]
		}
		if value == nil {
			continue
		}
		text, ok := headerValue(header.kind, value)
		if !ok {
			return nil, fmt.Errorf("%w: argument does not match its MCP header type", ErrInvalid)
		}
		text = encodeHeader(text)
		size += len(header.name) + len(text)
		if size > 32<<10 {
			return nil, fmt.Errorf("%w: mirrored MCP headers exceed the size limit", ErrInvalid)
		}
		mirrored.Set(header.name, text)
	}
	return mirrored, nil
}

func headerValue(kind string, value any) (string, bool) {
	switch kind {
	case "string":
		text, ok := value.(string)
		return text, ok
	case "boolean":
		b, ok := value.(bool)
		return strconv.FormatBool(b), ok
	case "integer":
		n, ok := value.(json.Number)
		if !ok {
			return "", false
		}
		f, err := n.Float64()
		const maxSafeInt = 1<<53 - 1
		if err != nil || f > maxSafeInt || f < -maxSafeInt || float64(int64(f)) != f {
			return "", false
		}
		return strconv.FormatInt(int64(f), 10), true
	}
	return "", false
}

func encodeHeader(value string) string {
	const prefix, suffix = "=?base64?", "?="
	special := strings.HasPrefix(value, prefix) && strings.HasSuffix(value, suffix)
	if special || strings.Trim(value, " \t") != value || strings.ContainsFunc(value, func(ch rune) bool {
		return (ch < ' ' && ch != '\t') || ch > '~'
	}) {
		return prefix + base64.StdEncoding.EncodeToString([]byte(value)) + suffix
	}
	return value
}

func redactResult(data json.RawMessage, token Token) (json.RawMessage, error) {
	var result map[string]any
	if err := decodeJSON(data, &result); err != nil || result == nil {
		return nil, fmt.Errorf("expected a JSON-RPC result object")
	}
	return json.Marshal(redactValue(result, token.secrets()))
}

func (token Token) secrets() []string {
	secrets := []string{token.AccessToken, token.RefreshToken, token.ClientSecret}
	slices.SortFunc(secrets, func(a, b string) int { return len(b) - len(a) })
	return secrets
}

func redactValue(value any, secrets []string) any {
	switch v := value.(type) {
	case map[string]any:
		redacted := make(map[string]any, len(v))
		for key, item := range v {
			redacted[redactString(key, secrets)] = redactValue(item, secrets)
		}
		return redacted
	case []any:
		for i, item := range v {
			v[i] = redactValue(item, secrets)
		}
	case string:
		return redactString(v, secrets)
	case json.Number:
		for _, secret := range secrets {
			if secret != "" && strings.Contains(v.String(), secret) {
				return "[redacted]"
			}
		}
	}
	return value
}

func redactString(value string, secrets []string) string {
	for _, secret := range secrets {
		if secret != "" {
			value = strings.ReplaceAll(value, secret, "[redacted]")
		}
	}
	return value
}
