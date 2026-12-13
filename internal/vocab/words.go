package vocab

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Token is one word of a text, with where it is.
type Token struct {
	Text       string
	Start, End int  // byte offsets in the text
	Initial    bool // the first word of a sentence: its capital says nothing
}

// Tokens splits text into words: runs of letters and digits, joined by a
// single inner '-', '_', '.' or '\” when a letter or digit follows
// ("go.mod", "sb-node", "don't"). Code spans and fenced blocks are skipped.
func Tokens(text string) []Token {
	var out []Token
	for _, seg := range proseSegments(text) {
		out = append(out, tokensIn(text, seg[0], seg[1])...)
	}
	return out
}

func tokensIn(text string, from, to int) []Token {
	var out []Token
	initial := true
	i := from
	for i < to {
		r, n := utf8.DecodeRuneInString(text[i:to])
		if !isWordRune(r) {
			if r == '.' || r == '!' || r == '?' || r == '\n' || r == ':' {
				initial = true
			}
			i += n
			continue
		}
		start := i
		for i < to {
			r, n := utf8.DecodeRuneInString(text[i:to])
			if isWordRune(r) {
				i += n
				continue
			}
			if r == '-' || r == '_' || r == '.' || r == '\'' || r == '’' {
				if next, _ := utf8.DecodeRuneInString(text[i+n : to]); i+n < to && isWordRune(next) {
					i += n
					continue
				}
			}
			break
		}
		out = append(out, Token{Text: text[start:i], Start: start, End: i, Initial: initial})
		initial = false
	}
	return out
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// proseSegments: the byte ranges of text outside ``` fenced blocks and
// `inline code` (an unclosed fence or backtick runs to the end).
func proseSegments(text string) [][2]int {
	var segs [][2]int
	i, start := 0, 0
	for i < len(text) {
		if strings.HasPrefix(text[i:], "```") {
			if i > start {
				segs = append(segs, [2]int{start, i})
			}
			end := strings.Index(text[i+3:], "```")
			if end < 0 {
				return segs
			}
			i = i + 3 + end + 3
			start = i
			continue
		}
		if text[i] == '`' {
			if i > start {
				segs = append(segs, [2]int{start, i})
			}
			end := strings.IndexByte(text[i+1:], '`')
			if end < 0 {
				return segs
			}
			i = i + 1 + end + 1
			start = i
			continue
		}
		i++
	}
	if start < len(text) {
		segs = append(segs, [2]int{start, len(text)})
	}
	return segs
}

// Interesting is the list form of a word said or typed, or "" when it
// takes no slot: shorter than 3 letters (unless it has a capital mid-
// sentence, like "Pi"), only digits, longer than 40, or a common word.
func Interesting(t Token) string {
	w := strings.Trim(t.Text, "-_.'’")
	n := utf8.RuneCountInString(w)
	if n == 0 || n > 40 || !hasLetter(w) || IsCommon(w) {
		return ""
	}
	if n < 3 && (t.Initial || !hasUpper(w)) {
		return ""
	}
	if t.Initial && !innerUpper(w) {
		// "Build it": the capital is the sentence's, not the word's.
		w = strings.ToLower(w)
	}
	// A plain dictionary word is known to the recognizer, unless a capital
	// mid-sentence marks it as a name ("ask Vita").
	if !hasUpper(w) && InDictionary(w) {
		return ""
	}
	return w
}

func hasLetter(w string) bool {
	for _, r := range w {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

func hasUpper(w string) bool {
	for _, r := range w {
		if unicode.IsUpper(r) {
			return true
		}
	}
	return false
}

// innerUpper: a capital after the first letter ("CallAudio", "iPhone").
func innerUpper(w string) bool {
	for i, r := range w {
		if i > 0 && unicode.IsUpper(r) {
			return true
		}
	}
	return false
}

// better says whether form a should be shown instead of b for the same
// word: the one with more capitals ("Tailscale" over "tailscale"), since a
// capital the speller chose is information.
func better(a, b string) bool { return upperCount(a) > upperCount(b) }

func upperCount(w string) int {
	n := 0
	for _, r := range w {
		if unicode.IsUpper(r) {
			n++
		}
	}
	return n
}

// IdentifierForms turns a code identifier into what goes on the list:
//
//   - a CamelCase or mixedCase name stays whole ("CallAudio",
//     "SwiftUI", "contextualStrings"): the recognizer, hinted, writes it
//     as one word, and the parts alone say less;
//   - snake_case, kebab-case and dotted names split into their parts
//     ("wait_for_result" gives nothing new: every part is common;
//     "anthropic-sdk-go" gives "anthropic" and "sdk");
//   - a plain word stays ("tmux").
//
// Common words, too-short parts and pure numbers are dropped.
func IdentifierForms(id string) []string { return identifierForms(id, true) }

// NameForms is IdentifierForms for a name that matters whatever it is (a
// project's own folder): dictionary words are kept.
func NameForms(id string) []string { return identifierForms(id, false) }

func identifierForms(id string, dictionary bool) []string {
	id = strings.Trim(id, "-_.@/")
	if id == "" {
		return nil
	}
	if strings.ContainsAny(id, "_-./@") {
		var out []string
		for _, p := range strings.FieldsFunc(id, func(r rune) bool { return r == '_' || r == '-' || r == '.' || r == '/' || r == '@' }) {
			out = append(out, identifierForms(p, dictionary)...)
		}
		return out
	}
	n := utf8.RuneCountInString(id)
	if n < 3 || n > 40 || !hasLetter(id) || IsCommon(id) {
		return nil
	}
	if isAllUpper(id) && n > 4 {
		id = strings.ToLower(id) // a constant's part: SANDBOX → sandbox
	}
	// "Sessions", "flush": one plain word the recognizer knows. A name
	// with a capital inside ("CallAudio") is kept whole.
	if dictionary && !innerUpper(id) && InDictionary(id) {
		return nil
	}
	return []string{id}
}

func isAllUpper(w string) bool {
	for _, r := range w {
		if unicode.IsLower(r) {
			return false
		}
	}
	return true
}
