package server

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
)

// The owner's profile (docs/contract.md, "Profile"): who Luiz is, what to
// call him, how his name sounds, and the language spoken lines are in. It
// lives in the registry; Luiz sets it (POST /profile, `switchboard
// profile`), the main session reads it (GET /profile) to address him, and
// the goodbye line (goodbye.go) uses it.

// Profile is what GET /profile answers; every field is filled in.
type Profile struct {
	// Name is his name ("" until set).
	Name string `json:"name"`
	// CallMe is what spoken lines call him; Name when not set.
	CallMe string `json:"call_me"`
	// Pronunciation is an optional hint for how his name sounds
	// ("LOO-eez"). Never written into a line: the main session reads it.
	Pronunciation string `json:"pronunciation,omitempty"`
	// Language is the language of spoken lines, as a name ("English",
	// "Portuguese"); English when not set.
	Language string `json:"language"`
}

// ProfileUpdate is POST /profile: a field left out keeps its value, an
// empty string clears it (back to its default).
type ProfileUpdate struct {
	Name          *string `json:"name"`
	CallMe        *string `json:"call_me"`
	Pronunciation *string `json:"pronunciation"`
	Language      *string `json:"language"`
}

const (
	defaultLanguage  = "English"
	maxProfileName   = 60
	maxPronunciation = 100
)

// Profile returns the owner's profile with its defaults filled in.
func (s *Server) Profile() Profile {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.profileLocked()
}

func (s *Server) profileLocked() Profile {
	p := s.reg.Profile
	if p.CallMe == "" {
		p.CallMe = p.Name
	}
	if p.Language == "" {
		p.Language = defaultLanguage
	}
	return p
}

// SetProfile changes the profile (owner only, in the API).
func (s *Server) SetProfile(in ProfileUpdate) (Profile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.reg.Profile // stored as set: defaults are not written back
	for _, f := range []struct {
		in    *string
		to    *string
		what  string
		limit int
	}{
		{in.Name, &p.Name, "name", maxProfileName},
		{in.CallMe, &p.CallMe, "call_me", maxProfileName},
		{in.Pronunciation, &p.Pronunciation, "pronunciation", maxPronunciation},
		{in.Language, &p.Language, "language", 40},
	} {
		if f.in == nil {
			continue
		}
		v, err := profileField(*f.in, f.what, f.limit)
		if err != nil {
			return Profile{}, err
		}
		*f.to = v
	}
	s.reg.Profile = p
	out := s.profileLocked()
	s.emit(Event{Type: "profile", Text: profileText(out)})
	s.saveLocked()
	return out, nil
}

// profileField checks one field: one line, printable, at most limit runes.
func profileField(v, what string, limit int) (string, error) {
	v = strings.Join(strings.Fields(v), " ")
	if len([]rune(v)) > limit {
		return "", fmt.Errorf("%s is longer than %d characters", what, limit)
	}
	for _, r := range v {
		if !unicode.IsPrint(r) {
			return "", errors.New(what + " has a character that can't be printed")
		}
	}
	return v, nil
}

// profileText is the profile in one line, as events and the main session
// see it.
func profileText(p Profile) string {
	if p.Name == "" && p.CallMe == "" {
		return "No name is set. Spoken lines are in " + p.Language + "."
	}
	t := "Preferred name: " + p.CallMe + "."
	if p.Name != "" {
		t = "Name: " + p.Name + ". " + t
	}
	if p.Pronunciation != "" {
		t += " His name sounds like " + p.Pronunciation + "."
	}
	return t + " Spoken lines are in " + p.Language + "."
}
