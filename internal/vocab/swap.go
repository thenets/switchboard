package vocab

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Swap replaces each pair's heard words in text with its meant words:
//
//   - whole words only ("tail" never matches inside "tailwind"), any case,
//     several heard words matching across any run of spaces;
//   - the meant side is written as saved ("Tailscale"), since its spelling
//     is the point;
//   - never inside `inline code` or a ``` fenced block;
//   - one pass: a swapped-in word is never swapped again, and where two
//     pairs overlap the longer heard phrase wins.
//
// It returns the new text and the pairs that changed it.
func Swap(text string, pairs []Pair) (string, []Pair) {
	if len(pairs) == 0 || text == "" {
		return text, nil
	}
	type match struct {
		start, end, pair int
	}
	var ms []match
	res := make([]*regexp.Regexp, len(pairs))
	for i, p := range pairs {
		parts := strings.Fields(p.Heard)
		if len(parts) == 0 {
			continue
		}
		for j, w := range parts {
			parts[j] = regexp.QuoteMeta(w)
		}
		re, err := regexp.Compile(`(?i)` + strings.Join(parts, `\s+`))
		if err != nil {
			continue
		}
		res[i] = re
	}
	for _, seg := range proseSegments(text) {
		part := text[seg[0]:seg[1]]
		for i, re := range res {
			if re == nil {
				continue
			}
			for _, m := range re.FindAllStringIndex(part, -1) {
				s, e := seg[0]+m[0], seg[0]+m[1]
				if wordEdge(text, s, e) {
					ms = append(ms, match{s, e, i})
				}
			}
		}
	}
	if len(ms) == 0 {
		return text, nil
	}
	sort.Slice(ms, func(i, j int) bool {
		if ms[i].start != ms[j].start {
			return ms[i].start < ms[j].start
		}
		return ms[i].end-ms[i].start > ms[j].end-ms[j].start
	})
	var b strings.Builder
	last := 0
	used := map[int]bool{}
	for _, m := range ms {
		if m.start < last {
			continue // overlaps one already swapped
		}
		b.WriteString(text[last:m.start])
		b.WriteString(pairs[m.pair].Meant)
		last = m.end
		used[m.pair] = true
	}
	b.WriteString(text[last:])
	var applied []Pair
	for i, p := range pairs {
		if used[i] {
			applied = append(applied, p)
		}
	}
	return b.String(), applied
}

// wordEdge: text[i:j] starts and ends on a word boundary.
func wordEdge(text string, i, j int) bool {
	if i > 0 {
		if r, _ := utf8.DecodeLastRuneInString(text[:i]); isWordRune(r) {
			return false
		}
	}
	if j < len(text) {
		if r, _ := utf8.DecodeRuneInString(text[j:]); isWordRune(r) {
			return false
		}
	}
	return true
}

// ---- guessing a fix ----

// Similar is how alike two phrases sound, 0 to 1: the best of their
// spelling and a rough sound key, compared without spaces or case, so
// "tail scale" and "Tailscale" are 1 and "pie" and "Pi" are close.
func Similar(a, b string) float64 {
	na, nb := squash(a), squash(b)
	if na == "" || nb == "" {
		return 0
	}
	s := ratio(na, nb)
	if k := ratio(soundKey(na), soundKey(nb)); k > s {
		s = k
	}
	return s
}

func squash(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// soundKey: a rough English sound key: common spellings of one sound made
// the same, vowels after the first letter dropped, doubles collapsed.
func soundKey(s string) string {
	for _, r := range [][2]string{{"ph", "f"}, {"ck", "k"}, {"qu", "kw"}, {"x", "ks"}, {"c", "k"}, {"z", "s"}, {"y", "i"}, {"w", "u"}} {
		s = strings.ReplaceAll(s, r[0], r[1])
	}
	var b strings.Builder
	var prev rune
	for i, r := range s {
		if i > 0 && strings.ContainsRune("aeiou", r) {
			continue
		}
		if r == prev {
			continue
		}
		b.WriteRune(r)
		prev = r
	}
	return b.String()
}

// ratio: 1 - edit distance / the longer length.
func ratio(a, b string) float64 {
	ra, rb := []rune(a), []rune(b)
	n := max(len(ra), len(rb))
	if n == 0 {
		return 1
	}
	return 1 - float64(levenshtein(ra, rb))/float64(n)
}

func levenshtein(a, b []rune) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}

// SimilarEnough is the least Similar for a guessed fix.
const SimilarEnough = 0.5

// GuessHeard finds what in prev (an earlier transcript) meant was a fix
// of: the run of 1 to 3 words of prev most like meant, if it is
// SimilarEnough, differs from meant, and is a pair PairOK accepts. "" if
// none: meant is then just a word he typed.
func GuessHeard(prev, meant string) string {
	meant = clean(meant)
	mw := strings.Fields(meant)
	if len(mw) == 0 || len(mw) > 3 {
		return ""
	}
	toks := Tokens(prev)
	best, bestScore := "", 0.0
	for i := range toks {
		for n := 1; n <= 3 && i+n <= len(toks); n++ {
			span := prev[toks[i].Start:toks[i+n-1].End]
			span = clean(span)
			if strings.EqualFold(span, meant) {
				return "" // it was heard right: nothing to fix
			}
			sc := Similar(span, meant)
			// Ties go to the shorter span: "tail scale" over "the tail scale".
			if sc > bestScore {
				best, bestScore = span, sc
			}
		}
	}
	if bestScore < SimilarEnough || PairOK(best, meant) != nil || !Namey(meant) {
		return ""
	}
	return best
}

// Namey says whether a phrase has a name or term in it: a word that is not
// common nor a plain dictionary word, or has a capital mid-sentence.
// Guessed fixes need one: "deployed" typed after "deploy" is an edit, not
// a mishearing worth swapping.
func Namey(phrase string) bool {
	for _, t := range Tokens(phrase) {
		if Interesting(Token{Text: t.Text}) != "" {
			return true
		}
	}
	return false
}

// fixPrefix: what a typed fix may start with ("I meant Tailscale",
// "*Tailscale").
var fixPrefix = regexp.MustCompile(`(?i)^\s*(?:\*|i\s+meant\s+|meant\s+|no[,.!]?\s+|it'?s\s+|eu\s+quis\s+dizer\s+)+`)

// TypedFix reads a short typed message as a fix of the transcript just
// before it: "Tailscale", "*Tailscale", "I meant Tailscale". It returns the
// heard and meant sides, or "", "" when it doesn't look like one (more than
// three words after the prefix, or nothing in prev close enough).
func TypedFix(prev, typed string) (heard, meant string) {
	t := strings.TrimSpace(typed)
	t = fixPrefix.ReplaceAllString(t, "")
	t = strings.Trim(t, " .!\"'`“”*")
	if t == "" || len(strings.Fields(t)) > 3 || len(t) > maxFixLen {
		return "", ""
	}
	if h := GuessHeard(prev, t); h != "" {
		return h, t
	}
	return "", ""
}

// spokenFix: "no, I said Tailscale", "I said Tailscale, not tail scale",
// "não, eu disse Tailscale".
var spokenFix = regexp.MustCompile(`(?i)^\s*(?:no[,.!]?\s+|não[,.!]?\s+)?(?:i\s+said|eu\s+disse|i\s+meant)\s+(.{1,60}?)(?:[,;]?\s+(?:not|e\s+não|não)\s+(.{1,60}?))?\s*[.!]?\s*$`)

// SpokenFix reads a spoken correction. With "not X" the heard side is X;
// otherwise it is guessed from prev (the turn before). "", "" if it is not
// one.
func SpokenFix(prev, said string) (heard, meant string) {
	m := spokenFix.FindStringSubmatch(said)
	if m == nil {
		return "", ""
	}
	meant = strings.Trim(clean(m[1]), " ,.!\"'“”")
	if len(strings.Fields(meant)) > 3 {
		return "", ""
	}
	if m[2] != "" {
		heard = strings.Trim(clean(m[2]), " ,.!\"'“”")
		if PairOK(heard, meant) != nil {
			return "", ""
		}
		return heard, meant
	}
	if h := GuessHeard(prev, meant); h != "" {
		return h, meant
	}
	return "", ""
}

// EditFixes compares a dictated transcript with what Luiz sent after
// fixing it by hand: each replaced run of 1 to 3 words by 1 to 3 words that
// sound alike is a fix (heard, meant). Added or removed words alone are
// edits, not fixes.
func EditFixes(heard, sent string) [][2]string {
	a, b := Tokens(heard), Tokens(sent)
	la, lb := make([]string, len(a)), make([]string, len(b))
	for i, t := range a {
		la[i] = strings.ToLower(t.Text)
	}
	for i, t := range b {
		lb[i] = strings.ToLower(t.Text)
	}
	// LCS table.
	dp := make([][]int, len(a)+1)
	for i := range dp {
		dp[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if la[i] == lb[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else {
				dp[i][j] = max(dp[i+1][j], dp[i][j+1])
			}
		}
	}
	var out [][2]string
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		if i < len(a) && j < len(b) && la[i] == lb[j] {
			i, j = i+1, j+1
			continue
		}
		si, sj := i, j
		for (i < len(a) || j < len(b)) && !(i < len(a) && j < len(b) && la[i] == lb[j]) {
			if j >= len(b) || (i < len(a) && dp[i+1][j] >= dp[i][j+1]) {
				i++
			} else {
				j++
			}
		}
		ni, nj := i-si, j-sj
		if ni >= 1 && ni <= 3 && nj >= 1 && nj <= 3 {
			h := clean(heard[a[si].Start:a[i-1].End])
			m := clean(sent[b[sj].Start:b[j-1].End])
			if Similar(h, m) >= SimilarEnough && PairOK(h, m) == nil && !strings.EqualFold(h, m) && Namey(m) {
				out = append(out, [2]string{h, m})
			}
		}
	}
	return out
}
