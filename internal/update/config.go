package update

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"time"

	"switchboard/internal/distupdate"
	"switchboard/internal/version"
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

// Sources: where the signed manifest comes from.
const (
	// SourceGitHub reads the manifest the release workflow
	// uploads to the latest GitHub release of Repo:
	// <github>/<repo>/releases/latest/download/manifest.json (and .sig).
	// It has one channel, stable: GitHub's "latest" release.
	SourceGitHub = "github"
	// SourceDist reads dist's layout under Feed:
	// <feed>/switchboard/<channel>/manifest.json, with stable and beta.
	SourceDist = "dist"
)

// ErrNoFeed: this build names no GitHub repository to update from.
var ErrNoFeed = errors.New("no release feed: this build names no GitHub repository (RELEASE_REPO), and update.json sets no \"repo\" or \"feed\"")

// Defaults.
const (
	DefaultGitHub   = "https://github.com"
	DefaultFeed     = "https://dist.thenets.org"
	DefaultChannel  = "stable"
	DefaultInterval = 6 * time.Hour
	App             = "switchboard"
	// ReleaseKey verifies Switchboard releases from GitHub and dist.thenets.org.
	// The private key lives in the GitHub secret SWITCHBOARD_SIGNING_KEY.
	// The infra repository holds a backup encrypted with SOPS.
	ReleaseKey = "5qwAL3M/hXG51lEkH3pl/jr3fP/c+K5ClHgVBJbnDMY="
)

// Config is ~/.config/switchboard/update.json; every field is optional.
type Config struct {
	Channel string `json:"channel,omitempty"` // stable (default), or beta on dist
	Policy  string `json:"policy,omitempty"`  // notify (default), auto, off
	// Source defaults to dist. A legacy explicit Repo or GitHub address
	// with no Feed still selects GitHub.
	Source string `json:"source,omitempty"`
	// Repo is the GitHub repository, "owner/name" (default: the build's
	// version.ReleaseRepo).
	Repo string `json:"repo,omitempty"`
	// GitHub is GitHub's address (default https://github.com; tests).
	GitHub   string `json:"github,omitempty"`
	Feed     string `json:"feed,omitempty"`     // dist's site root (default https://dist.thenets.org)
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
	switch c.Source {
	case "", SourceGitHub, SourceDist:
	default:
		return Config{}.withDefaults(), fmt.Errorf("%s: source %q: want github or dist", path, c.Source)
	}
	if c.Repo != "" && !version.ReleaseRepoSet(c.Repo) {
		return Config{}.withDefaults(), fmt.Errorf("%s: repo %q: want a GitHub repository, owner/name", path, c.Repo)
	}
	if d := c.withDefaults(); d.Source == SourceGitHub && d.Channel != DefaultChannel {
		return Config{}.withDefaults(), fmt.Errorf("%s: channel %q: GitHub Releases has only stable (its latest release); beta is on dist: add \"source\": \"dist\"", path, c.Channel)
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
	if c.Source == "" {
		c.Source = SourceDist
		if c.Feed == "" && (c.Repo != "" || c.GitHub != "") {
			c.Source = SourceGitHub
		}
	}
	if c.Source == SourceDist && c.Feed == "" {
		c.Feed = DefaultFeed
	}
	if c.Repo == "" {
		c.Repo = version.ReleaseRepo
	}
	if c.GitHub == "" {
		c.GitHub = DefaultGitHub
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

// ManifestURL is where the channel's signed manifest is (its signature is
// the same URL plus ".sig"). ErrNoFeed when the source is GitHub and no
// repository is named.
func (c Config) ManifestURL() (string, error) {
	if c.Source == SourceDist {
		return distupdate.ManifestURL(c.Feed, App, c.Channel), nil
	}
	if !version.ReleaseRepoSet(c.Repo) {
		return "", ErrNoFeed
	}
	return strings.TrimRight(c.GitHub, "/") + "/" + c.Repo + "/releases/latest/download/manifest.json", nil
}
