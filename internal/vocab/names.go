package vocab

import (
	"regexp"
	"strings"
	"unicode"
)

// Names is a snapshot for one utterance. Only recent, known spellings are
// candidates for automatic phonetic repair. Learned pairs stay project-local.
type Names struct {
	Recent  []string
	Learned []Pair
}

// Hints reserves the front of the decoder's small prompt for current names,
// then confirmed corrections, then the phone's ranked vocabulary.
func (n Names) Hints(base []string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(w string) {
		k := strings.ToLower(w)
		if len(out) < Size && len(w) > 0 && len(w) <= 128 && !seen[k] && !strings.ContainsAny(w, " \t\r\n") {
			seen[k] = true
			out = append(out, w)
		}
	}
	for _, w := range n.Recent {
		add(w)
	}
	for _, p := range n.Learned {
		if len(out) >= 12 {
			break
		}
		add(p.Meant)
	}
	for _, w := range base {
		add(w)
	}
	return out
}

var (
	projectCue    = regexp.MustCompile(`(?i)\b(project|repo|repository|channel|worker|build|tests?|summary|summarize|pull request|issue|commit|branch|deploy|projeto|repositório|canal|resumo|testes?|aplicativo)\b`)
	credentialCue = regexp.MustCompile(`(?i)\b(code|codes|token|password|passcode|pin|login|log in|sign in|verify|verification|authenticator|authentication|enter|paste|copy|send|resend|expire[ds]?|expired|valid|invalid|digits?|sms|email|código|senha|rejected|account|access|verificar|enviar|copiar|expira|[0-9]{4,8})\b`)
	otpPhrase     = regexp.MustCompile(`(?i)^(?:(?:that|the|this|an|a|o|esse|aquele)\s+)?o\s*t\s*p$`)
)

// AllowSwap is the conservative guard for send-time cleanup, which has
// no confirmed scope. Ambiguous names are resolved only at recognition.
func AllowSwap(text, heard, meant string) bool {
	return !spokenFix.MatchString(text) && allowName(text, heard, meant, nil)
}

// An OTP can be a credential even when the app was just mentioned.
// Never let a saved pair turn a standalone OTP into a project name.
func allowName(text, heard, meant string, recent []string) bool {
	if !strings.HasSuffix(strings.ToUpper(meant), "OTP") || len(meant) <= 3 {
		return true
	}
	if credentialCue.MatchString(text) {
		return false
	}
	if !otpPhrase.MatchString(heard) {
		return true
	}
	if squash(heard) != "thatotp" || !projectCue.MatchString(text) {
		return false
	}
	for _, w := range recent {
		if strings.EqualFold(w, meant) {
			return true
		}
	}
	return false
}

// nameScore accepts joined spellings and exact consonant keys, never
// arbitrary near neighbours. Preserve the acronym when matching "that OTP".
func nameScore(span, name string) int {
	a, b := squash(span), squash(name)
	if len(a) < 5 || len(b) < 5 {
		return 0
	}
	if a == b {
		return 3
	}
	parts := strings.Fields(span)
	if len(parts) > 1 && (len(parts[0]) == 1 || len(parts[len(parts)-1]) == 1) && !strings.HasSuffix(a, "otp") {
		return 0
	}
	if len(parts) > 1 && (strings.HasPrefix(a, b) || strings.HasSuffix(a, b)) {
		return 0
	}
	if a == "thatotp" && strings.HasSuffix(b, "otp") && soundKey(strings.TrimSuffix(b, "otp")) == "d" {
		return 1
	}
	// Require aligned edges so a following article or pronoun cannot
	// disappear into an otherwise correct name ("Tailscale I ...").
	if a[0] == b[0] && a[len(a)-1] == b[len(b)-1] && soundKey(a) == soundKey(b) && len(soundKey(b)) >= 3 && ratio(a, b) >= 0.72 {
		return 2
	}
	return 0
}

// Resolve only edits the original token spans, never its own output or code.
// A tie between two names is left to the speaker.
func (n Names) Resolve(text string) string {
	if text == "" || len(text) > 8192 || spokenFix.MatchString(text) {
		return text
	}
	// The server will also apply saved pairs on send. Defer chains to
	// that single pass, and give explicit corrections priority over guesses.
	var pairs []Pair
	for _, p := range n.Learned {
		if allowName(text, p.Heard, p.Meant, n.Recent) {
			pairs = append(pairs, p)
		}
	}
	if fixed, used := Swap(text, pairs); len(used) > 0 {
		if again, _ := Swap(fixed, pairs); again != fixed {
			return text
		}
		return fixed
	}
	var names []string
	for _, name := range n.Recent {
		if len(name) >= 5 && len(name) <= 48 && strings.IndexFunc(name, unicode.IsUpper) >= 0 && strings.IndexFunc(name, unicode.IsLower) >= 0 {
			names = append(names, name)
		}
		if len(names) == 16 {
			break
		}
	}
	if len(names) == 0 {
		return text
	}
	var out strings.Builder
	last := 0
	for _, seg := range proseSegments(text) {
		tokens := tokensIn(text, seg[0], seg[1])
		for i := 0; i < len(tokens); i++ {
			start := tokens[i].Start
			for j := min(i+4, len(tokens)) - 1; j >= i; j-- {
				end := tokens[j].End
				span := text[start:end]
				if len(span) > 60 || strings.IndexFunc(span, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != ' ' && r != '\t' }) >= 0 {
					continue
				}
				best, score := "", 0
				for _, name := range names {
					sc := nameScore(span, name)
					if sc == 0 || !allowName(text, span, name, n.Recent) {
						continue
					}
					if sc > score {
						best, score = name, sc
					} else if sc == score && !strings.EqualFold(best, name) {
						best = ""
					}
				}
				if score == 0 {
					continue
				}
				if best != "" && best != span {
					out.WriteString(text[last:start])
					out.WriteString(best)
					last = end
				}
				i = j
				break
			}
		}
	}
	if last == 0 {
		return text
	}
	out.WriteString(text[last:])
	candidate := out.String()
	if again, _ := Swap(candidate, pairs); again != candidate {
		return text
	}
	return candidate
}
