package tts

import (
	"regexp"
	"strings"
)

// Prepare operates only on the spoken copy. Keep case and word boundaries
// significant so an identifier like myAPIKey isn't silently rewritten.
var initialisms = regexp.MustCompile(`\b(API|HTTP|HTTPS|URL|CLI|SSH|CPU|GPU|SDK|DNS|TCP|IP|UI|UUID|JWT|SQL|TLS|HTML|CSS|JSON|YAML)\b`)
var statusCode = regexp.MustCompile(`\bHTTP ([1-5][0-9][0-9])\b`)

func Prepare(text, locale string) string {
	if !strings.HasPrefix(strings.ToLower(locale), "pt") {
		text = statusCode.ReplaceAllStringFunc(text, func(s string) string {
			digits := []string{"oh", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine"}
			return "HTTP " + digits[s[5]-'0'] + " " + digits[s[6]-'0'] + " " + digits[s[7]-'0']
		})
	}
	return initialisms.ReplaceAllStringFunc(text, func(s string) string {
		switch s {
		case "JSON":
			return "Jason"
		case "YAML":
			return "Yamel"
		}
		return strings.Join(strings.Split(s, ""), " ")
	})
}
