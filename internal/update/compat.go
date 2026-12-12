package update

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Compat is a release's compat.json (docs/production.md, "Step 6"; written
// by tools/release-compat). Format 1; fields are only ever added.
type Compat struct {
	Format         int    `json:"format"`
	Version        string `json:"version"`
	Build          int    `json:"build"`
	Commit         string `json:"commit"`
	API            int    `json:"api"`
	NodeProto      int    `json:"node_proto"`
	MinNodeProto   int    `json:"min_node_proto"`
	RelayProto     int    `json:"relay_proto"`
	Schema         int    `json:"schema"`
	MinAppBuild    int    `json:"min_app_build"`
	MinFromVersion string `json:"min_from_version"`
	MinFromBuild   int    `json:"min_from_build"`
}

// Running is what the running server is and speaks, to check a release's
// Compat against (filled from internal/version and server.RegistrySchema).
type Running struct {
	Version      string
	Build        int
	Commit       string
	API          int
	NodeProto    int
	MinNodeProto int
	RelayProto   int
	Schema       int
	MinAppBuild  int
}

// readCompat reads <dir>/compat.json.
func readCompat(dir string) (Compat, error) {
	var c Compat
	data, err := os.ReadFile(filepath.Join(dir, "compat.json"))
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(data, &c); err != nil {
		return c, fmt.Errorf("compat.json: %w", err)
	}
	return c, nil
}

// Evaluate checks a release's compat.json against the running server. A
// non-empty blocked says, for people, why it must not be applied;
// warnings are what applying it means, said before it is done.
func Evaluate(c Compat, r Running) (blocked string, warnings []string) {
	switch {
	case c.Format != 1:
		return fmt.Sprintf("its compat.json is format %d; this server reads format 1", c.Format), nil
	case c.MinFromBuild > r.Build:
		from := ""
		if c.MinFromVersion != "" {
			from = " (" + c.MinFromVersion + ")"
		}
		return fmt.Sprintf("%s needs build %d%s or newer to update from, and this server is build %d (%s): install an intermediate release first",
			c.Version, c.MinFromBuild, from, r.Build, r.Version), nil
	case c.Schema < r.Schema:
		return fmt.Sprintf("%s reads state schema %d, older than this server's %d: it could not read the state", c.Version, c.Schema, r.Schema), nil
	case r.NodeProto > c.NodeProto:
		return fmt.Sprintf("%s speaks sb-node protocol up to %d, and the remote machines run %d", c.Version, c.NodeProto, r.NodeProto), nil
	case r.NodeProto < c.MinNodeProto:
		return fmt.Sprintf("%s needs sb-node protocol %d or newer, and the remote machines run %d: their sessions would lose control", c.Version, c.MinNodeProto, r.NodeProto), nil
	}
	if c.Schema > r.Schema {
		warnings = append(warnings, fmt.Sprintf("migrates the state from schema %d to %d (a snapshot is taken first, and a rollback puts it back)", r.Schema, c.Schema))
	}
	if c.API != r.API {
		warnings = append(warnings, fmt.Sprintf("the HTTP API changes from %d to %d: the iPhone app may need an update too", r.API, c.API))
	}
	if c.RelayProto != r.RelayProto {
		warnings = append(warnings, fmt.Sprintf("the agent relay protocol changes from %d to %d: rebuild the agent images (make agent-images)", r.RelayProto, c.RelayProto))
	}
	if c.MinAppBuild > 0 {
		warnings = append(warnings, fmt.Sprintf("needs iPhone app build %d or newer", c.MinAppBuild))
	}
	return "", warnings
}
