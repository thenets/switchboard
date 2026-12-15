package server

import (
	"net/http"
	"strings"
	"time"

	"switchboard/internal/vocab"
)

// The phone identifies the destination, never supplies conversation history.
// Take one snapshot so a reply arriving during decoding cannot change a turn.
func (s *Server) recognize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	names := s.recognitionNames(q.Get("session"), q.Get("channel"), q.Get("plan"))
	s.asr.ServeWithNames(w, r, names)
}

func (s *Server) recognitionNames(session, channel, plan string) vocab.Names {
	if s.voc == nil || (session == "") == (channel == "") {
		return vocab.Names{}
	}
	s.mu.Lock()
	key := s.vocabKeyLocked(session, channel)
	if key == "" {
		s.mu.Unlock()
		return vocab.Names{}
	}
	var target []string
	if session != "" {
		sess, _ := s.findLocked(session)
		session = sess.ID
		if key != vocabMain {
			target = append(target, lastPart(sess.Dir))
		}
	} else {
		ch, _ := s.findChannelLocked(channel)
		channel = ch.ID
		target = append(target, lastPart(ch.Repo), ch.Name)
	}
	known := s.vocabGlossaryLocked(key)
	for _, ch := range s.reg.Channels {
		if !ch.Archived {
			known = append(known, ch.Name, lastPart(ch.Repo))
		}
	}
	var turns []string
	cutoff := s.now().Add(-10 * time.Minute)
	for i := len(s.reg.Tasks) - 1; i >= 0 && len(turns) < 2*recentTurns; i-- {
		t := s.reg.Tasks[i]
		if t.ProjectJob != nil || t.Plan != plan {
			continue
		}
		if session != "" && t.Session != session || channel != "" && t.Channel != channel {
			continue
		}
		if t.Created.Before(cutoff) && (t.Ended == nil || t.Ended.Before(cutoff)) {
			continue
		}
		turns = append(turns, clip(firstNonEmpty(t.Reply, t.Note), 512), clip(t.Text, 512))
	}
	s.mu.Unlock()

	names := vocab.Names{Learned: s.voc.store.Pairs(key, false)}
	candidates := map[string]string{}
	for _, w := range append(known, target...) {
		if len(w) >= 3 && len(w) <= 48 {
			k := strings.ToLower(w)
			if candidates[k] == "" || w != k {
				candidates[k] = w
			}
		}
	}
	for _, p := range names.Learned {
		candidates[strings.ToLower(p.Meant)] = p.Meant
	}
	add := func(w string) {
		k := strings.ToLower(w)
		if name, ok := candidates[k]; ok {
			names.Recent = append(names.Recent, name)
			delete(candidates, k)
		}
	}
	for _, w := range target {
		add(w)
	}
	for _, turn := range turns {
		for _, t := range vocab.Tokens(turn) {
			add(t.Text)
		}
	}
	return names
}
