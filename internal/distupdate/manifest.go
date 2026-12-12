package distupdate

// From dist's pkg/manifest (the channel manifest; dist's docs/manifest.md
// is its spec). The site index types are left out.

import (
	"fmt"
	"regexp"
	"time"
)

// Schema is the manifest schema number. It changes only on a breaking change
// (a field removed, renamed or given a new meaning); new optional fields do
// not bump it, and clients ignore fields they do not know.
const Schema = 1

// Manifest is /<app>/<channel>/manifest.json.
type Manifest struct {
	Schema    int       `json:"schema"`
	App       string    `json:"app"`
	Name      string    `json:"name"`
	Channel   string    `json:"channel"`
	Version   string    `json:"version"`
	Build     int64     `json:"build"`
	Published time.Time `json:"published"`
	Notes     string    `json:"notes,omitempty"`
	NotesURL  string    `json:"notes_url,omitempty"`
	// Commit is the git commit every artifact was built from, when they all
	// share one; otherwise each artifact may carry its own.
	Commit    string     `json:"commit,omitempty"`
	Artifacts []Artifact `json:"artifacts"`
}

// Artifact is one downloadable file of a release.
type Artifact struct {
	Platform  string        `json:"platform"`
	Arch      string        `json:"arch"`
	Kind      string        `json:"kind"`
	Name      string        `json:"name"`
	URL       string        `json:"url"`
	Size      int64         `json:"size"`
	SHA256    string        `json:"sha256"`
	Signature string        `json:"signature"`
	Commit    string        `json:"commit,omitempty"` // the git commit it was built from, when not the manifest's
	MacOS     *MacOSExtra   `json:"macos,omitempty"`
	Android   *AndroidExtra `json:"android,omitempty"`
}

// MacOSExtra is set on macOS artifacts.
type MacOSExtra struct {
	MinimumSystemVersion string `json:"minimum_system_version,omitempty"`
}

// AndroidExtra is set on Android artifacts.
type AndroidExtra struct {
	Package     string `json:"package"`
	VersionCode int64  `json:"version_code"`
}

// Platforms and architectures the manifest uses. Arch names are fixed so
// clients compare one vocabulary: "arm64" (aarch64), "x86_64" (amd64/x64),
// "universal" (one file for every arch: a fat macOS app, a multi-ABI APK).
var (
	Platforms = []string{"macos", "windows", "linux", "android"}
	Arches    = []string{"arm64", "x86_64", "universal"}
)

var (
	idRe      = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	kindRe    = regexp.MustCompile(`^[a-z0-9][a-z0-9.]*$`)
	versionRe = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+_-]*$`)
	sha256Re  = regexp.MustCompile(`^[0-9a-f]{64}$`)
	commitRe  = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)
)

// ValidCommit reports whether s is a full git commit id: 40 (SHA-1) or 64
// (SHA-256) lower-case hex digits.
func ValidCommit(s string) bool { return commitRe.MatchString(s) }

// ValidID reports whether s is a valid app id or channel name: lower case
// letters, digits and dashes (it becomes a URL path segment).
func ValidID(s string) bool { return idRe.MatchString(s) && len(s) <= 64 }

// ValidVersion reports whether s is usable as a version (a path segment).
func ValidVersion(s string) bool { return versionRe.MatchString(s) && len(s) <= 64 }

// ValidKind reports whether s is a valid artifact kind.
func ValidKind(s string) bool { return kindRe.MatchString(s) }

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// ValidPlatform reports whether s is a known platform.
func ValidPlatform(s string) bool { return contains(Platforms, s) }

// ValidArch reports whether s is a known arch.
func ValidArch(s string) bool { return contains(Arches, s) }

// Validate checks the fields a client relies on.
func (m *Manifest) Validate() error {
	if m.Schema != Schema {
		return fmt.Errorf("schema %d, this tool reads %d", m.Schema, Schema)
	}
	if !ValidID(m.App) || !ValidID(m.Channel) || !ValidVersion(m.Version) {
		return fmt.Errorf("bad app/channel/version %q/%q/%q", m.App, m.Channel, m.Version)
	}
	if m.Build < 0 {
		return fmt.Errorf("negative build %d", m.Build)
	}
	if m.Commit != "" && !ValidCommit(m.Commit) {
		return fmt.Errorf("bad commit %q", m.Commit)
	}
	for i, a := range m.Artifacts {
		if err := a.Validate(); err != nil {
			return fmt.Errorf("artifact %d (%s): %w", i, a.Name, err)
		}
	}
	return nil
}

// Validate checks one artifact.
func (a *Artifact) Validate() error {
	switch {
	case !ValidPlatform(a.Platform):
		return fmt.Errorf("unknown platform %q", a.Platform)
	case !ValidArch(a.Arch):
		return fmt.Errorf("unknown arch %q", a.Arch)
	case !ValidKind(a.Kind):
		return fmt.Errorf("bad kind %q", a.Kind)
	case a.URL == "":
		return fmt.Errorf("no url")
	case a.Size < 0:
		return fmt.Errorf("negative size")
	case !sha256Re.MatchString(a.SHA256):
		return fmt.Errorf("bad sha256 %q", a.SHA256)
	case a.Signature == "":
		return fmt.Errorf("no signature")
	case a.Commit != "" && !ValidCommit(a.Commit):
		return fmt.Errorf("bad commit %q", a.Commit)
	case a.Platform == "android" && a.Android == nil:
		return fmt.Errorf("android artifact without package/version_code")
	}
	return nil
}
