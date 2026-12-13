// Package vocab builds, for each project, the word list the iPhone's
// recognizer gets as hints (docs/vocab.md): code words from the project's
// folder, words Luiz says with a one-week half-life, and the corrections
// he and the main session make, saved as (heard, meant) pairs that are
// swapped in a transcript before it is sent.
package vocab

import (
	"math"
	"sort"
	"strings"
)

// The list's shape (docs/vocab.md, "Ranking").
const (
	// Size: Apple's hints help for about the top hundred words.
	Size = 100
	// CodeShare of the slots go to code words, the rest to speech.
	CodeShare = 0.25
)

// Scored is a candidate word and its score.
type Scored struct {
	Text  string  `json:"text"`
	Score float64 `json:"score"`
}

// Split is how many of size slots go to code and to speech.
func Split(size int, codeShare float64) (code, speech int) {
	code = int(math.Round(float64(size) * codeShare))
	return code, size - code
}

// Rank picks the list: up to the speech share from speech (highest score
// first), up to the code share from code; a side with too few candidates
// leaves its empty slots to the other ("spillover": a new project with no
// speech history still gets a full list of code words). A word on both
// sides counts once, as speech. Speech words come first, then code words.
func Rank(speech, code []Scored, size int, codeShare float64) []string {
	codeSlots, speechSlots := Split(size, codeShare)
	sp := sorted(speech)
	cd := sorted(code)
	seen := map[string]bool{}
	var spTaken, cdTaken []string

	// What each side can fill, not counting words the other has.
	spAvail := len(sp)
	cdAvail := 0
	spSet := map[string]bool{}
	for _, w := range sp {
		spSet[strings.ToLower(w.Text)] = true
	}
	for _, w := range cd {
		if !spSet[strings.ToLower(w.Text)] {
			cdAvail++
		}
	}
	wantSp, wantCd := speechSlots, codeSlots
	if spAvail < wantSp {
		wantCd += wantSp - spAvail
		wantSp = spAvail
	}
	if cdAvail < wantCd {
		wantSp = min(spAvail, wantSp+wantCd-cdAvail)
		wantCd = cdAvail
	}
	for _, w := range sp {
		if len(spTaken) >= wantSp {
			break
		}
		k := strings.ToLower(w.Text)
		if seen[k] {
			continue
		}
		seen[k] = true
		spTaken = append(spTaken, w.Text)
	}
	for _, w := range cd {
		if len(cdTaken) >= wantCd {
			break
		}
		k := strings.ToLower(w.Text)
		if seen[k] || spSet[k] {
			continue
		}
		seen[k] = true
		cdTaken = append(cdTaken, w.Text)
	}
	return append(spTaken, cdTaken...)
}

// sorted: score high to low, then by text, without empty or non-positive
// entries, merged case-insensitively (the scores add, the form with more
// capitals is kept).
func sorted(in []Scored) []Scored {
	byKey := map[string]*Scored{}
	var keys []string
	for _, w := range in {
		w.Text = strings.TrimSpace(w.Text)
		if w.Text == "" || w.Score <= 0 {
			continue
		}
		k := strings.ToLower(w.Text)
		if o, ok := byKey[k]; ok {
			o.Score += w.Score
			if better(w.Text, o.Text) {
				o.Text = w.Text
			}
			continue
		}
		c := w
		byKey[k] = &c
		keys = append(keys, k)
	}
	out := make([]Scored, 0, len(keys))
	for _, k := range keys {
		out = append(out, *byKey[k])
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].Text < out[j].Text
	})
	return out
}
