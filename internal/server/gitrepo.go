package server

import "switchboard/internal/gitsafe"

// The git safety rules live in internal/gitsafe, shared with sb-node on
// remote machines (docs/machines.md §7). These names keep the server's
// call sites short.
var (
	git            = gitsafe.Git
	isGitRepo      = gitsafe.IsRepo
	cloneChannel   = gitsafe.Clone
	cloneRemovable = gitsafe.Removable
	mergeChannel   = gitsafe.Merge
	safeGitDir     = gitsafe.SafeGitDir
	gitIn          = gitsafe.GitIn
)
