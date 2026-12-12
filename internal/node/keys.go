package node

import "strings"

// keyBytes maps the tmux key names the server's key files use (Enter,
// Escape, C-c, ...) to what a terminal sends for them. A name not listed
// is typed literally, as tmux send-keys does.
var keyBytes = map[string]string{
	"Enter": "\r", "Escape": "\x1b", "Tab": "\t", "BTab": "\x1b[Z", "BSpace": "\x7f",
	"Space": " ", "Up": "\x1b[A", "Down": "\x1b[B", "Right": "\x1b[C", "Left": "\x1b[D",
	"Home": "\x1b[H", "End": "\x1b[F", "PPage": "\x1b[5~", "NPage": "\x1b[6~",
	"DC": "\x1b[3~", "IC": "\x1b[2~",
}

// KeyBytes turns one key name into bytes.
func KeyBytes(name string) string {
	if b, ok := keyBytes[name]; ok {
		return b
	}
	if strings.HasPrefix(name, "C-") && len(name) == 3 {
		c := name[2]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c >= 'a' && c <= 'z' {
			return string(rune(c - 'a' + 1))
		}
	}
	if strings.HasPrefix(name, "M-") && len(name) > 2 {
		return "\x1b" + KeyBytes(name[2:])
	}
	return name
}
