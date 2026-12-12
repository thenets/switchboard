package update

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"
)

// Policies: what the server does when the feed has a newer build.
const (
	// PolicyNotify (the default) checks and tells the app; only the owner
	// applies, with a tap on Update.
	PolicyNotify = "notify"
	// PolicyAuto also applies by itself what notify would offer. Off
	// unless update.json says "auto".
	PolicyAuto = "auto"
	// PolicyOff never checks by itself (a check on demand still works).
	PolicyOff = "off"
)

// Defaults.
const (
	DefaultFeed     = "https://dist.thenets.org"
	DefaultChannel  = "stable"
	DefaultInterval = 6 * time.Hour
	App             = "switchboard"
	// SiteKey is dist.thenets.org's public key (dist's keys/dist.pub):
	// every manifest and file must be signed by it.
	SiteKey = "FG5kMIDC+tiXCxkFTXstDAQJ3dPLgtPej5C5drvM7z8="
)

// Config is ~/.config/switchboard/update.json; every field is optional.
type Config struct {
	Channel  string `json:"channel,omitempty"`  // stable (default) or beta
	Policy   string `json:"policy,omitempty"`   // notify (default), auto, off
	Feed     string `json:"feed,omitempty"`     // the site root (default https://dist.thenets.org)
	Interval string `json:"interval,omitempty"` // between checks, a Go duration (default 6h, at least 10m)
	// SelftestServe: run the staged build's serve on a throwaway port,
	// over a copy of the registry, before swapping (default true).
	SelftestServe *bool `json:"selftest_serve,omitempty"`
}

// LoadConfig reads path; a missing file is the defaults.
func LoadConfig(path string) (Config, error) {
	var c Config
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return c.withDefaults(), nil
	}
	if err != nil {
		return c.withDefaults(), err
	}
	if err := json.Unmarshal(data, &c); err != nil {
		return Config{}.withDefaults(), fmt.Errorf("%s: %w", path, err)
	}
	switch c.Policy {
	case "", PolicyNotify, PolicyAuto, PolicyOff:
	default:
		return Config{}.withDefaults(), fmt.Errorf("%s: policy %q: want notify, auto or off", path, c.Policy)
	}
	if c.Interval != "" {
		d, err := time.ParseDuration(c.Interval)
		if err != nil || d < 10*time.Minute {
			return Config{}.withDefaults(), fmt.Errorf("%s: interval %q: want a duration of at least 10m", path, c.Interval)
		}
	}
	return c.withDefaults(), nil
}

func (c Config) withDefaults() Config {
	if c.Channel == "" {
		c.Channel = DefaultChannel
	}
	if c.Policy == "" {
		c.Policy = PolicyNotify
	}
	if c.Feed == "" {
		c.Feed = DefaultFeed
	}
	if c.Interval == "" {
		c.Interval = DefaultInterval.String()
	}
	return c
}

// interval is Interval as a duration.
func (c Config) interval() time.Duration {
	d, err := time.ParseDuration(c.Interval)
	if err != nil || d <= 0 {
		return DefaultInterval
	}
	return d
}

// selftestServe is SelftestServe with its default.
func (c Config) selftestServe() bool { return c.SelftestServe == nil || *c.SelftestServe }
