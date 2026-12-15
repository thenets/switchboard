package server

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"switchboard/internal/vocab"
)

// The word list for the iPhone's recognizer (docs/vocab.md): per project,
// the server ranks code words and the words Luiz says, pushes a "vocab"
// event when the list changes, and swaps known mishearings in a spoken
// transcript before it is sent. Everything stays on this server and the
// phone: nothing here calls out.

// VocabDebounce is the quiet time before a project's list is rebuilt: a
// burst of changes (a channel created, its first turn) sends one update.
const VocabDebounce = 3 * time.Second

// vocabMain is the main session's project: Luiz talks to it about all of
// them.
const vocabMain = "main"

// Code words of a project are read again at most this often (or when a
// channel on it is created).
const codeFresh = 10 * time.Minute

// lastVoiceFor: a typed or spoken fix only looks at a transcript this recent.
const lastVoiceFor = 3 * time.Minute

// Score of names that are not read from the code.
const (
	ownChannelWeight   = 30 // the project's own channel
	otherChannelWeight = 5  // every other channel ("channel names count too")
	mainChannelWeight  = 30 // channels, for the main session
	termWeight         = 10 // glossaryTerms and agent names, for the main session
	mainPerProject     = 8  // the main session's code words from each project
	mainExtractMax     = 5  // projects read for the main session per rebuild
)

// VocabList is a project's list as the phone gets it.
type VocabList struct {
	Project string    `json:"project"`
	Version int       `json:"version"`
	Words   []string  `json:"words"`
	Built   time.Time `json:"built"`
	// Pairs: the known mishearings, swapped on the server (for the screen).
	Pairs []vocab.Pair `json:"pairs,omitempty"`
}

type codeEntry struct {
	words []vocab.Scored
	at    time.Time
}

type lastVoice struct {
	heard string // as the recognizer wrote it
	at    time.Time
}

// vocabState is the server's part, set up by initVocab.
type vocabState struct {
	store *vocab.Store
	deb   *vocab.Debouncer
	build sync.Mutex           // one rebuild at a time; before s.mu
	code  map[string]codeEntry // by project, under build
	// Under s.mu:
	lists map[string]*VocabList
	stale map[string]bool // code to read again
	last  map[string]lastVoice
}

func (s *Server) initVocab() error {
	st, err := vocab.Open(filepath.Join(s.cfg.StateDir, "vocab.json"))
	if err != nil {
		return fmt.Errorf("vocab: %w", err)
	}
	st.Now = s.now
	d := s.cfg.VocabDebounce
	if d <= 0 {
		d = VocabDebounce
	}
	s.voc = &vocabState{store: st, code: map[string]codeEntry{}, lists: map[string]*VocabList{},
		stale: map[string]bool{}, last: map[string]lastVoice{}}
	s.voc.deb = vocab.NewDebouncer(d, s.rebuildVocab)
	return nil
}

// StopVocab cancels the rebuilds waiting, waits for one in progress, and
// saves the history. The server calls it on its way out; tests too.
func (s *Server) StopVocab() {
	if s.voc == nil {
		return
	}
	s.voc.deb.Stop()
	if err := s.voc.store.Save(); err != nil {
		s.dlog("srv.vocab.save", map[string]any{"err": err.Error()})
	}
}

// projectKey: a folder's project, with its machine when remote.
func projectKey(machine, dir string) string {
	if dir == "" {
		return ""
	}
	dir = filepath.Clean(dir)
	if machine != "" {
		return machine + ":" + dir
	}
	return dir
}

// vocabKeyLocked is the project a message to session or channel belongs
// to: the main session's own; a channel's repo; a worker's folder.
func (s *Server) vocabKeyLocked(session, channel string) string {
	if channel != "" {
		if ch, err := s.findChannelLocked(channel); err == nil {
			return projectKey(ch.Machine, ch.Repo)
		}
		return ""
	}
	sess, err := s.findLocked(session)
	if err != nil {
		return ""
	}
	if s.isMainLocked(sess.ID) {
		return vocabMain
	}
	if sess.Channel != "" {
		return s.vocabKeyLocked("", sess.Channel)
	}
	return projectKey(sess.Machine, sess.Dir)
}

// vocabTriggerLocked schedules a rebuild of key (debounced).
func (s *Server) vocabTriggerLocked(key string) {
	if s.voc != nil && key != "" {
		s.voc.deb.Trigger(key)
	}
}

// vocabEventLocked: the events that change a list. A task ending (a turn
// finished) rebuilds its project; a channel created, renamed, archived or
// back rebuilds its project (its code read again) and the main session's.
func (s *Server) vocabEventLocked(e Event) {
	if s.voc == nil {
		return
	}
	switch e.Type {
	case "task.done", "task.failed", "task.lost":
		key := ""
		if t := s.findTaskLocked(e.Task); t != nil {
			key = s.vocabKeyLocked(t.Session, t.Channel)
		}
		s.vocabTriggerLocked(key)
	case "channel.created", "channel.renamed", "channel.archived", "channel.unarchived", "channel.deleted":
		if key := s.vocabKeyLocked("", e.Channel); key != "" {
			s.voc.stale[key] = true
			s.vocabTriggerLocked(key)
		}
		s.vocabTriggerLocked(vocabMain)
	}
}

// vocabSource is what a rebuild needs to know of a project, read under s.mu.
type vocabSource struct {
	key   string
	dir   string // a local folder to read code from ("" none)
	names []vocab.Scored
	subs  []vocabSource // the main session: every project
	stale bool
}

func (s *Server) vocabSourceLocked(key string) vocabSource {
	src := s.vocabSourceOfLocked(key)
	delete(s.voc.stale, key) // its own rebuild reads the code again; a sub's flag waits for its own
	return src
}

func (s *Server) vocabSourceOfLocked(key string) vocabSource {
	src := vocabSource{key: key, stale: s.voc.stale[key]}
	if key == vocabMain {
		for _, w := range glossaryTerms {
			src.names = append(src.names, vocab.Scored{Text: w, Score: termWeight})
		}
		for n, d := range s.cfg.Agents {
			if !d.IsMain() {
				src.names = append(src.names, vocab.Scored{Text: n, Score: termWeight})
			}
		}
		seen := map[string]bool{}
		addSub := func(k string) {
			if k != "" && k != vocabMain && !seen[k] {
				seen[k] = true
				sub := s.vocabSourceOfLocked(k)
				sub.subs = nil
				src.subs = append(src.subs, sub)
			}
		}
		for _, ch := range s.reg.Channels {
			if !ch.Archived && !ch.Pending {
				src.names = append(src.names, vocab.Scored{Text: ch.Name, Score: mainChannelWeight})
				addSub(projectKey(ch.Machine, ch.Repo))
			}
		}
		for _, sess := range s.reg.Sessions {
			if sess.live() && !sess.PendingStart && sess.Channel == "" && !s.isMainLocked(sess.ID) {
				src.names = append(src.names, vocab.Scored{Text: sess.Name, Score: termWeight})
				addSub(projectKey(sess.Machine, sess.Dir))
			}
		}
		return src
	}
	for _, ch := range s.reg.Channels {
		if ch.Archived || ch.Pending {
			continue
		}
		if projectKey(ch.Machine, ch.Repo) == key {
			src.names = append(src.names, vocab.Scored{Text: ch.Name, Score: ownChannelWeight})
			if ch.Machine == "" && src.dir == "" {
				src.dir = ch.Dir // its clone: where the work is, recent changes and all
			}
		} else {
			src.names = append(src.names, vocab.Scored{Text: ch.Name, Score: otherChannelWeight})
		}
	}
	if src.dir == "" {
		for _, sess := range s.reg.Sessions {
			if sess.Machine == "" && projectKey(sess.Machine, sess.Dir) == key {
				src.dir = sess.Dir
				break
			}
		}
	}
	if src.dir == "" && filepath.IsAbs(key) {
		src.dir = key // a project with history but no session now
	}
	// A remote machine's folder isn't read (its node has no way to list
	// files yet): the channel names and the folder's name still count.
	if src.dir == "" && strings.Contains(key, ":/") {
		for _, f := range vocab.NameForms(filepath.Base(key[strings.Index(key, ":")+1:])) {
			src.names = append(src.names, vocab.Scored{Text: f, Score: 40})
		}
	}
	return src
}

// codeWords: a project's code words, from the cache while fresh. Under
// s.voc.build, s.mu NOT held: reading a folder takes up to its budget.
func (s *Server) codeWords(src vocabSource) []vocab.Scored {
	if src.dir == "" {
		return nil
	}
	now := time.Now()
	if c, ok := s.voc.code[src.key]; ok && !src.stale && now.Sub(c.at) < codeFresh {
		return c.words
	}
	if fi, err := os.Stat(src.dir); err != nil || !fi.IsDir() {
		return nil
	}
	recent := map[string]bool{}
	for _, f := range folderChanges(recentFolder{dir: src.dir}, now) {
		recent[filepath.ToSlash(f.Rel)] = true
	}
	start := time.Now()
	words := vocab.ExtractCode(src.dir, recent, vocab.DefaultCodeLimits)
	s.dlog("srv.vocab.code", map[string]any{"project": src.key, "words": len(words), "recent": len(recent),
		"ms": time.Since(start).Milliseconds()})
	s.voc.code[src.key] = codeEntry{words: words, at: now}
	return words
}

// rebuildVocab ranks key's list again and, if it changed, keeps it and
// emits "vocab" (the debouncer's run; also GET /vocab for a first list).
func (s *Server) rebuildVocab(key string) {
	if s.voc == nil {
		return
	}
	s.voc.build.Lock()
	defer s.voc.build.Unlock()
	s.mu.Lock()
	src := s.vocabSourceLocked(key)
	s.mu.Unlock()

	code := append([]vocab.Scored(nil), src.names...)
	code = append(code, s.codeWords(src)...)
	extracted := 0
	for _, sub := range src.subs {
		words := s.voc.code[sub.key].words
		if _, ok := s.voc.code[sub.key]; (!ok || sub.stale) && extracted < mainExtractMax {
			words = s.codeWords(sub)
			extracted++
		}
		for i, w := range words {
			if i >= mainPerProject {
				break
			}
			code = append(code, vocab.Scored{Text: w.Text, Score: w.Score / 10})
		}
	}
	words := vocab.Rank(s.voc.store.Speech(key), code, vocab.Size, vocab.CodeShare)

	s.mu.Lock()
	old := s.voc.lists[key]
	if old == nil || !slices.Equal(old.Words, words) {
		l := &VocabList{Project: key, Words: words, Built: s.now()}
		if old != nil {
			l.Version = old.Version
		}
		l.Version++
		s.voc.lists[key] = l
		e := Event{Type: "vocab", Text: key, Data: map[string]any{"version": l.Version, "words": len(words)}}
		if key == vocabMain {
			for _, sess := range s.reg.Sessions {
				if sess.live() && s.isMainLocked(sess.ID) {
					e.Session = sess.ID
				}
			}
		}
		for _, ch := range s.reg.Channels {
			if !ch.Archived && projectKey(ch.Machine, ch.Repo) == key {
				e.Channel = ch.ID
				break
			}
		}
		s.emit(e)
		s.dlog("srv.vocab.list", map[string]any{"project": key, "version": l.Version, "words": len(words)})
	}
	s.mu.Unlock()
	if err := s.voc.store.Save(); err != nil {
		s.dlog("srv.vocab.save", map[string]any{"err": err.Error()})
	}
}

// onListLocked: whether w is on key's current list (any case).
func (s *Server) onListLocked(key string) func(string) bool {
	l := s.voc.lists[key]
	return func(w string) bool {
		if l == nil {
			return false
		}
		for _, x := range l.Words {
			if strings.EqualFold(x, w) {
				return true
			}
		}
		return false
	}
}

// vocabSwapLocked swaps key's known mishearings in a transcript.
func (s *Server) vocabSwapLocked(key, text string) string {
	if s.voc == nil || key == "" {
		return text
	}
	pairs := s.voc.store.Pairs(key, false)
	pairs = slices.DeleteFunc(pairs, func(p vocab.Pair) bool { return !vocab.AllowSwap(text, p.Heard, p.Meant) })
	out, applied := vocab.Swap(text, pairs)
	if len(applied) > 0 {
		s.dlog("srv.vocab.swap", map[string]any{"project": key, "swaps": len(applied)})
	}
	return out
}

// vocabSpoken learns from a voice message that went out: heard is the
// transcript as the recognizer wrote it, swapped after the known pairs,
// and sent what the agent got (after the cleanup). Every word of it counts
// as said; words the cleanup put in get half a fix's boost (a guess, so
// no pair); a spoken correction ("no, I said Tailscale") saves a pair.
func (s *Server) vocabSpoken(key, heard, swapped, sent string) {
	if s.voc == nil || key == "" {
		return
	}
	st := s.voc.store
	st.Heard(key, sent)
	if sent != swapped {
		before := map[string]bool{}
		for _, t := range vocab.Tokens(swapped) {
			before[strings.ToLower(t.Text)] = true
		}
		for _, t := range vocab.Tokens(sent) {
			if w := vocab.Interesting(vocab.Token{Text: t.Text}); w != "" && !before[strings.ToLower(t.Text)] {
				st.Boost(key, w, vocab.FixBoost/2)
			}
		}
	}
	s.mu.Lock()
	prev := s.voc.last[key]
	s.voc.last[key] = lastVoice{heard: heard, at: s.now()}
	s.mu.Unlock()
	if prev.heard != "" && s.now().Sub(prev.at) <= lastVoiceFor {
		if h, m := vocab.SpokenFix(prev.heard, sent); h != "" {
			s.vocabFix(key, h, m, vocab.SourceSpoken)
		}
	}
}

// vocabTyped learns from a message Luiz typed: every word counts, a word
// not on the list gets the big boost, and a short message right after a
// voice one that sounds like part of it is saved as a guessed pair.
func (s *Server) vocabTyped(key, text string) {
	if s.voc == nil || key == "" {
		return
	}
	s.mu.Lock()
	onList := s.onListLocked(key)
	prev := s.voc.last[key]
	s.mu.Unlock()
	boosted := s.voc.store.Typed(key, text, onList)
	if len(boosted) > 0 {
		s.dlog("srv.vocab.typed", map[string]any{"project": key, "boosted": len(boosted)})
	}
	if prev.heard != "" && s.now().Sub(prev.at) <= lastVoiceFor {
		if h, m := vocab.TypedFix(prev.heard, text); h != "" {
			s.vocabFix(key, h, m, vocab.SourceTyped)
		}
	}
	s.mu.Lock()
	s.vocabTriggerLocked(key)
	s.mu.Unlock()
}

// vocabLearn: a message Luiz sent from his phone or CLI went out. Typed,
// its words are learnt (vocabTyped); dictated and then fixed by hand
// (heard set), the fixes are (vocabEdited). The voice path itself learns
// in SendSpoken. A turn the server answered itself (goodbye, allow) is
// skipped: it has no task status queued.
func (s *Server) vocabLearn(session, channel, text string, voice bool, heard, status string) {
	if s.voc == nil || status != TaskQueued {
		return
	}
	s.mu.Lock()
	key := s.vocabKeyLocked(session, channel)
	s.mu.Unlock()
	if !voice {
		s.vocabTyped(key, text)
		return
	}
	if heard != "" {
		s.vocabEdited(key, heard, text)
	}
}

// vocabEdited learns from a dictated draft Luiz fixed by hand before
// sending: heard is the dictation, sent what he sent.
func (s *Server) vocabEdited(key, heard, sent string) {
	if s.voc == nil || key == "" || strings.TrimSpace(heard) == "" {
		return
	}
	for _, f := range vocab.EditFixes(heard, sent) {
		s.vocabFix(key, f[0], f[1], vocab.SourceEdit)
	}
}

// vocabFix saves a pair and schedules the list.
func (s *Server) vocabFix(key, heard, meant, source string) error {
	if s.voc == nil || key == "" {
		return errors.New("no project")
	}
	if err := s.voc.store.Fix(key, heard, meant, source); err != nil {
		s.dlog("srv.vocab.fix", map[string]any{"project": key, "source": source, "err": err.Error()})
		return err
	}
	s.dlog("srv.vocab.fix", map[string]any{"project": key, "source": source})
	s.mu.Lock()
	s.vocabTriggerLocked(key)
	s.mu.Unlock()
	return nil
}

// heardAsLocked is the main session's heard_as (its outbox): it
// understood a word the transcript got wrong. s.mu held.
func (s *Server) heardAsLocked(sess *Session, heard, meant string) {
	key := s.vocabKeyLocked(sess.ID, "")
	if s.voc == nil || key == "" {
		return
	}
	err := s.voc.store.Fix(key, heard, meant, vocab.SourceMachine)
	f := map[string]any{"project": key, "source": vocab.SourceMachine}
	if err != nil {
		f["err"] = err.Error()
	}
	s.dlog("srv.vocab.fix", f)
	if err == nil {
		s.vocabTriggerLocked(key)
	}
}

// knownProjectLocked: key is main, has a list or history, or is the
// project of a channel or session. A key from a request must be one, so a
// request can't point the code walk at any folder.
func (s *Server) knownProjectLocked(key string) bool {
	if key == vocabMain || s.voc.lists[key] != nil {
		return true
	}
	for _, k := range s.voc.store.Projects() {
		if k == key {
			return true
		}
	}
	for _, ch := range s.reg.Channels {
		if projectKey(ch.Machine, ch.Repo) == key {
			return true
		}
	}
	for _, sess := range s.reg.Sessions {
		if projectKey(sess.Machine, sess.Dir) == key {
			return true
		}
	}
	return false
}

// VocabFor is GET /vocab: the list for a session, a channel or a project
// key. A project's first list is built now; after that the cached one is
// returned at once and a rebuild is scheduled (the phone moved to it).
func (s *Server) VocabFor(session, channel, project string) (VocabList, error) {
	if s.voc == nil {
		return VocabList{}, errors.New("no word list on this server")
	}
	s.mu.Lock()
	key := project
	if key == "" {
		key = s.vocabKeyLocked(session, channel)
	} else if !s.knownProjectLocked(key) {
		key = ""
	}
	if key == "" {
		s.mu.Unlock()
		return VocabList{}, fmt.Errorf("no such session, channel or project")
	}
	l := s.voc.lists[key]
	if l != nil {
		s.vocabTriggerLocked(key)
	}
	s.mu.Unlock()
	if l == nil {
		s.rebuildVocab(key)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := VocabList{Project: key}
	if l := s.voc.lists[key]; l != nil {
		out = *l
		out.Words = append([]string(nil), l.Words...)
	}
	out.Pairs = s.voc.store.Pairs(key, true)
	return out, nil
}

// serveVocab: GET /vocab?session=ID|channel=ID|project=KEY.
func (s *Server) serveVocab(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	l, err := s.VocabFor(q.Get("session"), q.Get("channel"), q.Get("project"))
	reply(w, l, err)
}

// serveVocabFix: POST /vocab/fixes {session|channel|project, heard, meant}
// adds a pair by hand; DELETE /vocab/fixes?…&heard=… drops one.
func (s *Server) serveVocabFix(w http.ResponseWriter, r *http.Request) {
	var in struct{ Session, Channel, Project, Heard, Meant string }
	if r.Method == http.MethodDelete {
		q := r.URL.Query()
		in.Session, in.Channel, in.Project, in.Heard = q.Get("session"), q.Get("channel"), q.Get("project"), q.Get("heard")
	} else if !decode(w, r, &in) {
		return
	}
	s.mu.Lock()
	key := in.Project
	if key == "" {
		key = s.vocabKeyLocked(in.Session, in.Channel)
	} else if !s.knownProjectLocked(key) {
		key = ""
	}
	s.mu.Unlock()
	if key == "" || s.voc == nil {
		reply(w, nil, errors.New("no such session, channel or project"))
		return
	}
	if r.Method == http.MethodDelete {
		if !s.voc.store.Forget(key, in.Heard) {
			reply(w, nil, fmt.Errorf("no fix for %q", in.Heard))
			return
		}
		s.mu.Lock()
		s.vocabTriggerLocked(key)
		s.mu.Unlock()
		reply(w, ok(), nil)
		return
	}
	reply(w, ok(), s.vocabFix(key, in.Heard, in.Meant, vocab.SourceLuiz))
}

// vocabGlossaryLocked: key's list words, for the voice cleanup's glossary.
func (s *Server) vocabGlossaryLocked(key string) []string {
	if s.voc == nil {
		return nil
	}
	l := s.voc.lists[key]
	if l == nil {
		return nil
	}
	return append([]string(nil), l.Words...)
}
