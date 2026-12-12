// release-compat prints the compat.json of a release (docs/production.md,
// "Step 6"): the compatibility numbers this source tree builds with, so the
// self-updater can tell, before it swaps binaries, whether the new build
// can run against the installed state, sb-node daemons, agent images and
// iPhone app. make release runs it with the same LDFLAGS as the binaries,
// so version, build and commit are the release's.
package main

import (
	"encoding/json"
	"os"

	"switchboard/internal/server"
	"switchboard/internal/version"
)

// Compat is compat.json. Format 1; fields are only ever added.
type Compat struct {
	Format         int    `json:"format"`           // 1
	Version        string `json:"version"`          // the release's version, X.Y.Z
	Build          int    `json:"build"`            // its build number (git rev-list --count)
	Commit         string `json:"commit"`           // its full commit hash
	API            int    `json:"api"`              // version.API: the HTTP API the app speaks
	NodeProto      int    `json:"node_proto"`       // version.NodeProto: the sb-node frame protocol
	MinNodeProto   int    `json:"min_node_proto"`   // the oldest sb-node protocol it still drives (read-only)
	RelayProto     int    `json:"relay_proto"`      // version.RelayProto: what an agent image's relay label must say
	Schema         int    `json:"schema"`           // server.RegistrySchema: the state files' schema
	MinAppBuild    int    `json:"min_app_build"`    // the oldest iPhone app build it works with; 0: any
	MinFromVersion string `json:"min_from_version"` // the oldest installed version that may update straight to it
	MinFromBuild   int    `json:"min_from_build"`   // the same, as a build number: compare this one
}

func main() {
	v := server.VersionInfo()
	c := Compat{
		Format: 1, Version: v.Version, Build: v.Build, Commit: v.Commit,
		API: v.API, NodeProto: v.NodeProto, MinNodeProto: v.MinNodeProto, RelayProto: v.RelayProto,
		Schema:      v.RegistrySchema,
		MinAppBuild: version.MinAppBuild, MinFromVersion: version.MinFromVersion, MinFromBuild: version.MinFromBuild,
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(c); err != nil {
		os.Exit(1)
	}
}
