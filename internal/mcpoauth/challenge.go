package mcpoauth

import (
	"errors"
	"strings"
)

func bearerChallenge(headers []string) (metadata, scope string, err error) {
	var fallbackScope string
	for _, header := range headers {
		var bearer bool
		seen := make(map[string]string)
		for _, field := range challengeFields(header) {
			field = strings.TrimSpace(field)
			name := field[:tokenLength(field)]
			tail := strings.TrimLeft(field[len(name):], " \t")
			if name == "" {
				continue
			}
			if !strings.HasPrefix(tail, "=") {
				if bearer {
					if seen["resource_metadata"] != "" {
						return seen["resource_metadata"], seen["scope"], nil
					}
					if fallbackScope == "" {
						fallbackScope = seen["scope"]
					}
					clear(seen)
				}
				bearer = strings.EqualFold(name, "Bearer")
				if !bearer || tail == "" {
					continue
				}
				name = tail[:tokenLength(tail)]
				tail = strings.TrimLeft(tail[len(name):], " \t")
				if !strings.HasPrefix(tail, "=") {
					continue
				}
			}
			if !bearer {
				continue
			}
			name = strings.ToLower(name)
			if name != "resource_metadata" && name != "scope" {
				continue
			}
			value, valid := challengeValue(strings.TrimSpace(tail[1:]))
			if _, duplicate := seen[name]; duplicate || !valid || (name == "resource_metadata" && value == "") {
				return "", "", errors.New("invalid OAuth Bearer challenge")
			}
			seen[name] = value
		}
		if seen["resource_metadata"] != "" {
			return seen["resource_metadata"], seen["scope"], nil
		}
		if fallbackScope == "" {
			fallbackScope = seen["scope"]
		}
	}
	return "", fallbackScope, nil
}

// Commas delimit fields except inside quoted auth parameters.
func challengeFields(header string) []string {
	var fields []string
	start := 0
	quoted := false
	for i := 0; i < len(header); i++ {
		switch header[i] {
		case '\\':
			if quoted {
				i++
			}
		case '"':
			quoted = !quoted
		case ',':
			if !quoted {
				fields = append(fields, header[start:i])
				start = i + 1
			}
		}
	}
	return append(fields, header[start:])
}

func tokenLength(value string) int {
	for i := 0; i < len(value); i++ {
		c := value[i]
		if (c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || strings.IndexByte("!#$%&'*+-.^`_|~", c) >= 0 {
			continue
		}
		return i
	}
	return len(value)
}

func challengeValue(value string) (string, bool) {
	if value == "" {
		return "", false
	}
	if value[0] != '"' {
		return value, tokenLength(value) == len(value)
	}
	var decoded strings.Builder
	for i := 1; i < len(value); i++ {
		switch value[i] {
		case '\\':
			i++
			if i == len(value) {
				return "", false
			}
		case '"':
			return decoded.String(), i == len(value)-1
		}
		decoded.WriteByte(value[i])
	}
	return "", false
}
