package redact

import (
	"strings"
	"testing"
)

func TestStringHidesSecretsAndKeepsTheRest(t *testing.T) {
	for _, c := range []struct{ in, secret string }{
		{"Authorization: Bearer sbt_AbC-12_x", "sbt_AbC-12_x"},
		{"claim failed for sbt_AbCdEf0123456789", "sbt_AbCdEf0123456789"},
		{"agent sba_s123456.0a1b2c3d4e5f said", "sba_s123456.0a1b2c3d4e5f"},
		{"key sk-ant-api03-AAAA_bbbb-CCCC in env", "sk-ant-api03-AAAA_bbbb-CCCC"},
		{"scan switchboard://pair?url=https%3A%2F%2F10.0.0.2&pin=x&code=ABCD2345 now", "code=ABCD2345"},
		{"header bearer opaque-thing.xyz", "opaque-thing.xyz"},
	} {
		got := String(c.in)
		if strings.Contains(got, c.secret) {
			t.Errorf("String(%q) = %q: still has %q", c.in, got, c.secret)
		}
		if !strings.Contains(got, Mark) {
			t.Errorf("String(%q) = %q: no %s", c.in, got, Mark)
		}
	}
	if got := String("listening on https://10.0.0.2:7317, 3 devices"); got != "listening on https://10.0.0.2:7317, 3 devices" {
		t.Errorf("a harmless line changed: %q", got)
	}
}

func TestKeyNamesASecret(t *testing.T) {
	for _, k := range []string{"token", "Token", "api_key", "key", "secret", "password", "authorization", "pair_code", "link", "pairing", "device_token"} {
		if !Key(k) {
			t.Errorf("Key(%q) = false", k)
		}
	}
	for _, k := range []string{"tokens_used", "keyboard", "session", "text", "len", "monkey", "url", "addr"} {
		if Key(k) {
			t.Errorf("Key(%q) = true", k)
		}
	}
}

func TestValueWalksJSON(t *testing.T) {
	in := map[string]any{
		"ev":    "x",
		"token": "anything",
		"inner": map[string]any{"api_key": "k", "note": "Bearer sbt_zzzzzzzz"},
		"list":  []any{"sk-ant-abc123", 3.0},
	}
	out := Value(in).(map[string]any)
	if out["token"] != Mark || out["ev"] != "x" {
		t.Fatalf("top: %v", out)
	}
	inner := out["inner"].(map[string]any)
	if inner["api_key"] != Mark || strings.Contains(inner["note"].(string), "sbt_zzzzzzzz") {
		t.Fatalf("inner: %v", inner)
	}
	if l := out["list"].([]any); strings.Contains(l[0].(string), "abc123") || l[1] != 3.0 {
		t.Fatalf("list: %v", l)
	}
}
