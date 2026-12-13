// Package version says which build this is and which protocols it speaks.
//
// The build stamps Version, Commit and the build number with -ldflags
// (Makefile, LDFLAGS):
//
//	-X switchboard/internal/version.Version=1.4.0
//	-X switchboard/internal/version.Commit=<full hash>
//	-X switchboard/internal/version.build=<git rev-list --count HEAD>
//
// An unstamped build (go run, go test) is "dev" with build 0. The server,
// the CLI, sb-node and sb-relay all carry it (docs/production.md, step 1a).
package version

import (
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"time"
)

// Set by the linker. Version is a semver ("1.4.0") for a release, or
// "dev-" plus `git describe --always --dirty` for anything else; it only
// uses [A-Za-z0-9._+-], so it can name a folder (node.SafeVersion).
var (
	Version = "dev"
	Commit  = ""
	build   = "0" // a string: -X only sets strings
	// ReleaseRepo is the GitHub repository ("owner/name") whose releases
	// this build installs and updates from: the Makefile's RELEASE_REPO,
	// and the repository itself in the release workflow. Unstamped, or
	// still the placeholder, there is no release feed (ReleaseRepoSet).
	ReleaseRepo = ""
)

// ReleaseRepoPlaceholder is RELEASE_REPO until the owner names the GitHub
// repository (docs/install.md, "For the maintainer").
const ReleaseRepoPlaceholder = "CHANGEME/switchboard"

// ReleaseRepoSet says whether repo names a real GitHub repository: not
// empty, not the placeholder, "owner/name".
func ReleaseRepoSet(repo string) bool {
	owner, name, ok := strings.Cut(repo, "/")
	if !ok || owner == "" || name == "" || strings.Contains(name, "/") || owner == "CHANGEME" {
		return false
	}
	for _, r := range repo {
		if !(r == '/' || r == '-' || r == '_' || r == '.' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			return false
		}
	}
	return true
}

// Build is the build number: `git rev-list --count HEAD`, so a later
// commit on main always has a larger one. 0: unstamped.
var Build = parseBuild(build)

// Started is when this process started (near enough: when the package was
// initialised).
var Started = time.Now()

func init() {
	if Commit == "" { // unstamped: the commit go build recorded, if any
		Commit = vcsCommit()
	}
}

func vcsCommit() string {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	var rev, dirty string
	for _, s := range bi.Settings {
		switch {
		case s.Key == "vcs.revision":
			rev = s.Value
		case s.Key == "vcs.modified" && s.Value == "true":
			dirty = "-dirty"
		}
	}
	if rev == "" {
		return ""
	}
	return rev + dirty
}

func parseBuild(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// Compatibility numbers, all in one place. Bump one when a change breaks
// the other side; GET /version reports them so an updater (and the app)
// can tell whether two builds can talk.
const (
	// API is the HTTP API's version (docs/contract.md). Additive changes
	// keep it; a removed or changed route or field bumps it.
	API = 1
	// NodeProto is the sb-node frame protocol (internal/node): the server
	// drives NodeProto and MinNodeProto fully, and attaches an older
	// daemon read-only (docs/machines.md §5.3).
	NodeProto    = 1
	MinNodeProto = NodeProto - 1
	// RelayProto is what an agent image's org.thenets.switchboard.relay
	// label must say for the server to run it structured
	// (internal/server/structured.go, containers/opencode/Dockerfile).
	RelayProto = 1
	// MinAppBuild is the oldest iPhone app build (its CFBundleVersion)
	// this server works with; 0: any. A release's compat.json carries it
	// (docs/production.md, "Step 6"), so the updater can hold an update
	// back until the app is new enough.
	MinAppBuild = 0
	// MinFromBuild is the oldest installed server build that may update
	// straight to this one (its state migrations reach back that far);
	// 0: any. MinFromVersion is the same release's version, for people.
	MinFromBuild   = 0
	MinFromVersion = "0.0.0"
	// The registry's schema is server.RegistrySchema
	// (internal/server/registry.go), kept beside its migrations; Info
	// carries it when the server package fills it in.
)

// Info is one build's identity and compatibility (GET /version,
// `switchboard version --json`).
type Info struct {
	Version   string    `json:"version"`
	Build     int       `json:"build"`
	Commit    string    `json:"commit"`
	Go        string    `json:"go"`
	OS        string    `json:"os"`
	Arch      string    `json:"arch"`
	Started   time.Time `json:"started"`
	UptimeSec float64   `json:"uptime_s"`

	API            int `json:"api"`
	NodeProto      int `json:"node_proto"`
	MinNodeProto   int `json:"min_node_proto"`
	RelayProto     int `json:"relay_proto"`
	RegistrySchema int `json:"registry_schema"` // 0 here: the server package fills it in

	// For the release channel and the self-updater (docs/production.md
	// steps 2 and 3): empty until they exist.
	Channel string `json:"channel"`
	Update  any    `json:"update"`
}

// Get returns this build's Info, its uptime counted to now.
func Get() Info {
	return Info{
		Version: Version, Build: Build, Commit: Commit,
		Go: runtime.Version(), OS: runtime.GOOS, Arch: runtime.GOARCH,
		Started: Started, UptimeSec: time.Since(Started).Round(time.Millisecond).Seconds(),
		API: API, NodeProto: NodeProto, MinNodeProto: MinNodeProto,
		RelayProto: RelayProto,
	}
}

// String is the one-line form: "1.4.0 (build 812, 4da7c9d)".
func String() string {
	c, dirty := strings.CutSuffix(Commit, "-dirty")
	if len(c) > 12 {
		c = c[:12]
	}
	if dirty {
		c += "-dirty"
	}
	if c == "" {
		c = "no commit"
	}
	return Version + " (build " + strconv.Itoa(Build) + ", " + c + ")"
}
