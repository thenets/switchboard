package vocab

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"switchboard/internal/fsutil"
)

// Speech scores (docs/vocab.md, "Speech words").
const (
	// HalfLife: a word's score halves every week it is not used again.
	HalfLife = 7 * 24 * time.Hour
	// MinSpeech: under this a speech word takes no slot. A word said once
	// gets there after about four weeks; said ten times, after seven.
	MinSpeech = 0.05
	// Said is what one use of a word adds.
	Said = 1.0
	// TypedBoost is added to a word Luiz types that is not on the list:
	// typing it probably means voice failed on it.
	TypedBoost = 8.0
	// FixBoost is added to a corrected word (the meant side of a fix), so
	// it stays near the top for weeks.
	FixBoost = 20.0
)

// Retention (docs/vocab.md, "Where it lives").
const (
	maxWords   = 1500                // per project, the highest kept
	maxPairs   = 200                 // per project, the newest kept
	dropUnder  = 0.01                // a decayed word under this is forgotten
	projectTTL = 90 * 24 * time.Hour // a project unused this long is forgotten
	pairTTL    = 180 * 24 * time.Hour
)

// Fix sources, most trusted first.
const (
	SourceMachine = "machine" // the main session's heard_as
	SourceTyped   = "typed"   // a short typed message right after a misheard one
	SourceEdit    = "edit"    // a dictated draft he fixed by hand before sending
	SourceSpoken  = "spoken"  // "no, I said Tailscale"
	SourceLuiz    = "luiz"    // added by hand (CLI)
)

// Schema is the shape of vocab.json.
const Schema = 1

// Word is a speech word's score as of At.
type Word struct {
	Text  string    `json:"text"`
	Score float64   `json:"score"`
	At    time.Time `json:"at"`
}

// Pair is a known mishearing: Heard (as the recognizer writes it) is
// swapped for Meant before a transcript is sent.
type Pair struct {
	Heard  string    `json:"heard"`
	Meant  string    `json:"meant"`
	Source string    `json:"source"`
	Count  int       `json:"count"`
	At     time.Time `json:"at"`
}

// Active says whether the pair is swapped: a guessed one (typed) only
// once it was seen twice; the others at once.
func (p Pair) Active() bool {
	if p.Source == SourceTyped {
		return p.Count >= 2
	}
	return p.Count >= 1
}

// Project is one project's history.
type Project struct {
	Words map[string]*Word `json:"words"`
	Pairs map[string]*Pair `json:"pairs,omitempty"`
	Used  time.Time        `json:"used"`
}

// Store is every project's speech history and pairs, kept in one state
// file (fsutil.WriteStateFile: atomic, with a last good copy).
type Store struct {
	mu       sync.Mutex
	path     string
	projects map[string]*Project
	dirty    bool
	// Now is the store's clock (tests set it).
	Now func() time.Time
}

type file struct {
	Schema   int                 `json:"schema"`
	Projects map[string]*Project `json:"projects"`
}

// Open loads path ("" keeps the store in memory only). A missing file is
// an empty store; a file of a newer schema is refused.
func Open(path string) (*Store, error) {
	st := &Store{path: path, projects: map[string]*Project{}, Now: time.Now}
	if path == "" {
		return st, nil
	}
	data, err := fsutil.ReadStateFile(path, fsutil.ParseObject)
	if errors.Is(err, fs.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return nil, err
	}
	var f file
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if f.Schema > Schema {
		return nil, fmt.Errorf("%s has schema %d, newer than this binary's %d", path, f.Schema, Schema)
	}
	for k, p := range f.Projects {
		if p == nil {
			continue
		}
		if p.Words == nil {
			p.Words = map[string]*Word{}
		}
		if p.Pairs == nil {
			p.Pairs = map[string]*Pair{}
		}
		st.projects[k] = p
	}
	return st, nil
}

// Save writes the store when it changed, pruned first.
func (st *Store) Save() error {
	st.mu.Lock()
	defer st.mu.Unlock()
	if !st.dirty || st.path == "" {
		return nil
	}
	st.pruneLocked()
	data, err := json.Marshal(file{Schema: Schema, Projects: st.projects})
	if err != nil {
		return err
	}
	if err := fsutil.WriteStateFile(st.path, data); err != nil {
		return err
	}
	st.dirty = false
	return nil
}

// decayed is a score s set at t, as of now.
func decayed(s float64, t, now time.Time) float64 {
	age := now.Sub(t)
	if age <= 0 {
		return s
	}
	return s * math.Exp2(-float64(age)/float64(HalfLife))
}

func (st *Store) projectLocked(key string) *Project {
	p := st.projects[key]
	if p == nil {
		p = &Project{Words: map[string]*Word{}, Pairs: map[string]*Pair{}}
		st.projects[key] = p
	}
	p.Used = st.Now()
	return p
}

// addLocked adds w to a word's decayed score.
func (st *Store) addLocked(p *Project, text string, w float64) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	now := st.Now()
	k := strings.ToLower(text)
	o := p.Words[k]
	if o == nil {
		p.Words[k] = &Word{Text: text, Score: w, At: now}
	} else {
		o.Score = decayed(o.Score, o.At, now) + w
		o.At = now
		if better(text, o.Text) {
			o.Text = text
		}
	}
	st.dirty = true
}

// Heard records a text Luiz said (or typed) to a project: each
// interesting word gets one use. It returns the words counted.
func (st *Store) Heard(key, text string) []string {
	st.mu.Lock()
	defer st.mu.Unlock()
	p := st.projectLocked(key)
	var out []string
	for _, t := range Tokens(text) {
		if w := Interesting(t); w != "" {
			st.addLocked(p, w, Said)
			out = append(out, w)
		}
	}
	return out
}

// Typed records a text Luiz typed: like Heard, and every word that is
// not on onList gets TypedBoost too. It returns the boosted words.
func (st *Store) Typed(key, text string, onList func(string) bool) []string {
	st.mu.Lock()
	defer st.mu.Unlock()
	p := st.projectLocked(key)
	var boosted []string
	for _, t := range Tokens(text) {
		w := Interesting(t)
		if w == "" {
			continue
		}
		st.addLocked(p, w, Said)
		if onList == nil || !onList(w) {
			st.addLocked(p, w, TypedBoost)
			boosted = append(boosted, w)
		}
	}
	return boosted
}

// Boost adds w to a word directly (a corrected word: FixBoost).
func (st *Store) Boost(key, word string, w float64) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.addLocked(st.projectLocked(key), word, w)
}

// Fix saves a pair (heard, meant) and boosts every interesting word of
// meant. A pair that fails PairOK is refused. A heard phrase already
// saved with another meaning takes the new one when its source is at least
// as trusted, else it is ignored.
func (st *Store) Fix(key, heard, meant, source string) error {
	heard, meant = clean(heard), clean(meant)
	if err := PairOK(heard, meant); err != nil {
		return err
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	p := st.projectLocked(key)
	now := st.Now()
	k := strings.ToLower(heard)
	o := p.Pairs[k]
	switch {
	case o == nil:
		p.Pairs[k] = &Pair{Heard: heard, Meant: meant, Source: source, Count: 1, At: now}
	case strings.EqualFold(o.Meant, meant):
		o.Count++
		o.At = now
		if rank(source) < rank(o.Source) {
			o.Source = source
		}
		if better(meant, o.Meant) {
			o.Meant = meant
		}
	case rank(source) <= rank(o.Source):
		*o = Pair{Heard: heard, Meant: meant, Source: source, Count: 1, At: now}
	default:
		return fmt.Errorf("%q is already fixed as %q (by %s)", heard, o.Meant, o.Source)
	}
	for _, t := range Tokens(meant) {
		if w := Interesting(Token{Text: t.Text}); w != "" {
			st.addLocked(p, w, FixBoost)
		}
	}
	if strings.Contains(meant, " ") {
		st.addLocked(p, meant, FixBoost) // the phrase itself ("Claude Code") is a hint too
	}
	st.dirty = true
	return nil
}

// Forget drops a pair (any case); true if there was one.
func (st *Store) Forget(key, heard string) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	p := st.projects[key]
	k := strings.ToLower(clean(heard))
	if p == nil || p.Pairs[k] == nil {
		return false
	}
	delete(p.Pairs, k)
	st.dirty = true
	return true
}

func rank(source string) int {
	switch source {
	case SourceLuiz:
		return 0
	case SourceMachine:
		return 1
	case SourceEdit, SourceSpoken:
		return 2
	default:
		return 3
	}
}

func clean(s string) string { return strings.Join(strings.Fields(s), " ") }

// Pair limits: a fix is a few words, never a sentence.
const (
	maxFixWords = 4
	maxFixLen   = 60
)

// PairOK checks a fix: both sides 1 to 4 words and at most 60 characters,
// not the same text, and a single heard word is never a common one ("code"
// => "Claude" would rewrite every "code").
func PairOK(heard, meant string) error {
	h, m := strings.Fields(heard), strings.Fields(meant)
	switch {
	case len(h) == 0 || len(m) == 0:
		return errors.New("a fix needs both what was heard and what was meant")
	case len(h) > maxFixWords || len(m) > maxFixWords || len(heard) > maxFixLen || len(meant) > maxFixLen:
		return fmt.Errorf("a fix is at most %d words and %d characters a side", maxFixWords, maxFixLen)
	case heard == meant:
		return errors.New("what was heard and what was meant are the same")
	case len(h) == 1 && IsCommon(h[0]):
		return fmt.Errorf("%q is a common word: swapping it everywhere would do harm", heard)
	}
	for _, w := range h {
		if !hasLetter(w) {
			return fmt.Errorf("%q has a part with no letters", heard)
		}
	}
	return nil
}

// Speech is a project's speech words as of now, with their decayed scores.
func (st *Store) Speech(key string) []Scored {
	st.mu.Lock()
	defer st.mu.Unlock()
	p := st.projects[key]
	if p == nil {
		return nil
	}
	now := st.Now()
	out := make([]Scored, 0, len(p.Words))
	for _, w := range p.Words {
		if s := decayed(w.Score, w.At, now); s >= MinSpeech {
			out = append(out, Scored{Text: w.Text, Score: s})
		}
	}
	return out
}

// Pairs is a project's pairs, active ones only unless all, newest first.
func (st *Store) Pairs(key string, all bool) []Pair {
	st.mu.Lock()
	defer st.mu.Unlock()
	p := st.projects[key]
	if p == nil {
		return nil
	}
	var out []Pair
	for _, x := range p.Pairs {
		if all || x.Active() {
			out = append(out, *x)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].At.Equal(out[j].At) {
			return out[i].At.After(out[j].At)
		}
		return out[i].Heard < out[j].Heard
	})
	return out
}

// pruneLocked: retention. Forgotten words (decayed under dropUnder), the
// lowest past maxWords, the oldest pairs past maxPairs or pairTTL, and
// projects unused for projectTTL.
func (st *Store) pruneLocked() {
	now := st.Now()
	for k, p := range st.projects {
		if now.Sub(p.Used) > projectTTL {
			delete(st.projects, k)
			continue
		}
		type kv struct {
			k string
			s float64
		}
		var ws []kv
		for wk, w := range p.Words {
			s := decayed(w.Score, w.At, now)
			if s < dropUnder {
				delete(p.Words, wk)
				continue
			}
			ws = append(ws, kv{wk, s})
		}
		if len(ws) > maxWords {
			sort.Slice(ws, func(i, j int) bool { return ws[i].s > ws[j].s })
			for _, x := range ws[maxWords:] {
				delete(p.Words, x.k)
			}
		}
		var ps []*Pair
		for pk, x := range p.Pairs {
			if now.Sub(x.At) > pairTTL {
				delete(p.Pairs, pk)
				continue
			}
			ps = append(ps, x)
		}
		if len(ps) > maxPairs {
			sort.Slice(ps, func(i, j int) bool { return ps[i].At.After(ps[j].At) })
			for _, x := range ps[maxPairs:] {
				delete(p.Pairs, strings.ToLower(x.Heard))
			}
		}
	}
}

// Projects lists the keys with history.
func (st *Store) Projects() []string {
	st.mu.Lock()
	defer st.mu.Unlock()
	var out []string
	for k := range st.projects {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Prune runs retention now (tests; Save does it too).
func (st *Store) Prune() {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.pruneLocked()
	st.dirty = true
}
