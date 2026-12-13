package vocab

import (
	"bufio"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Code words (docs/vocab.md, "Code words"): read from the project's folder
// on the machine where it lives, cheaply and with hard bounds.
type CodeLimits struct {
	MaxFiles  int           // file names looked at (3000)
	MaxDepth  int           // folder depth (8)
	MaxRead   int           // source files read for declarations (400)
	ReadBytes int64         // of each, the first (64 KiB)
	Budget    time.Duration // the whole extraction (2 s); what is found by then counts
}

// DefaultCodeLimits are the bounds the server uses.
var DefaultCodeLimits = CodeLimits{MaxFiles: 3000, MaxDepth: 8, MaxRead: 400, ReadBytes: 64 << 10, Budget: 2 * time.Second}

// Code word weights.
const (
	repoWeight    = 40.0 // the project's own name
	topDirWeight  = 3.0  // a folder at the top
	dirWeight     = 1.0  // a deeper folder
	fileWeight    = 1.0  // a file's name
	declWeight    = 1.0  // a declared class, type, function
	useWeight     = 0.25 // each use of a declared name in the files read
	depWeight     = 4.0  // a dependency
	recentFactor  = 3.0  // a name in or of a file changed lately
	maxUsesCount  = 40   // uses counted per name
	minDeclLength = 4    // shorter declared names (i, ok, err) are noise
)

// skipDirs are never walked: dependencies, builds, caches.
var skipDirs = map[string]bool{
	"node_modules": true, "vendor": true, "build": true, "dist": true, "target": true, "out": true,
	"bin": true, "obj": true, "DerivedData": true, "Pods": true, "__pycache__": true, "venv": true,
	"coverage": true, "tmp": true, "third_party": true,
}

// sourceExt: files whose declarations are read.
var sourceExt = map[string]bool{
	".go": true, ".swift": true, ".js": true, ".mjs": true, ".cjs": true, ".ts": true, ".tsx": true, ".jsx": true,
	".py": true, ".rb": true, ".rs": true, ".java": true, ".kt": true, ".c": true, ".h": true, ".cc": true,
	".cpp": true, ".hpp": true, ".m": true, ".cs": true, ".php": true, ".scala": true, ".ex": true, ".exs": true,
	".dart": true, ".lua": true, ".zig": true, ".vue": true, ".svelte": true,
}

// declRe finds declared names across languages: func/function/def/fn,
// class/struct/enum/protocol/interface/trait/type/actor/extension, with
// Go's receiver skipped.
var declRe = regexp.MustCompile(`(?m)(?:^|[\s;{(])(?:func|function|def|fn|class|struct|enum|protocol|interface|trait|type|actor|extension|module|object)\s+(?:\([^)]*\)\s*)?([A-Za-z_][A-Za-z0-9_]*)`)

var identRe = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`)

// testFile: tests and their helpers are not what Luiz talks about.
var testFile = regexp.MustCompile(`(?i)(_test\.go$|tests?\.(swift|kt|java)$|\.(test|spec)\.[a-z]+$|^test_.*\.py$|_test\.py$)`)

// testDir: folders of tests and fixtures.
var testDir = map[string]bool{"test": true, "tests": true, "Tests": true, "UITests": true, "__tests__": true,
	"testdata": true, "fixtures": true, "Fixtures": true, "spec": true}

// noiseName: declarations every project has (framework hooks, test helpers).
var noiseName = regexp.MustCompile(`^(?:[Tt]est[A-Z_0-9].*|[Ff]ake[A-Z].*|[Mm]ock[A-Z].*|setUp|tearDown|setUpWithError|tearDownWithError|init|deinit|main|ServeHTTP|String|Error|MarshalJSON|UnmarshalJSON|CodingKeys|body|render|constructor)$`)

// ExtractCode reads dir's code words. recent holds the paths (relative to
// dir, slash-separated) changed lately: names in them count recentFactor
// times. A folder that can't be read gives just its name.
func ExtractCode(dir string, recent map[string]bool, lim CodeLimits) []Scored {
	deadline := time.Now().Add(lim.Budget)
	scores := map[string]*Scored{}
	add := func(forms []string, w float64) {
		for _, f := range forms {
			w := w
			if f == strings.ToLower(f) {
				w /= 2 // "logf", "http": a plain lower-case name says less than "CallAudio"
			}
			k := strings.ToLower(f)
			if o := scores[k]; o != nil {
				o.Score += w
				if better(f, o.Text) {
					o.Text = f
				}
			} else {
				scores[k] = &Scored{Text: f, Score: w}
			}
		}
	}
	add(NameForms(filepath.Base(dir)), repoWeight)

	recentDir := map[string]bool{}
	for p := range recent {
		for d := filepath.ToSlash(filepath.Dir(p)); d != "." && d != "/" && d != ""; d = filepath.ToSlash(filepath.Dir(d)) {
			recentDir[d] = true
		}
	}

	var sources []string // relative paths, recent ones first
	files := 0
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if time.Now().After(deadline) {
			return fs.SkipAll
		}
		if err != nil {
			if d != nil && d.IsDir() && path != dir {
				return fs.SkipDir
			}
			return nil
		}
		if path == dir {
			return nil
		}
		rel, _ := filepath.Rel(dir, path)
		rel = filepath.ToSlash(rel)
		name := d.Name()
		if d.Type()&fs.ModeSymlink != 0 {
			return nil // never followed
		}
		if d.IsDir() {
			if strings.HasPrefix(name, ".") || skipDirs[name] || testDir[name] || strings.Count(rel, "/")+1 > lim.MaxDepth {
				return fs.SkipDir
			}
			w := dirWeight
			if !strings.Contains(rel, "/") {
				w = topDirWeight
			}
			if recentDir[rel] {
				w *= recentFactor
			}
			add(IdentifierForms(name), w)
			return nil
		}
		if strings.HasPrefix(name, ".") || !d.Type().IsRegular() || testFile.MatchString(name) {
			return nil
		}
		files++
		if files > lim.MaxFiles {
			return fs.SkipAll
		}
		w := fileWeight
		if recent[rel] {
			w *= recentFactor
		}
		base := strings.TrimSuffix(name, filepath.Ext(name))
		add(IdentifierForms(base), w)
		if sourceExt[strings.ToLower(filepath.Ext(name))] {
			if recent[rel] {
				sources = append([]string{rel}, sources...)
			} else {
				sources = append(sources, rel)
			}
		}
		return nil
	})

	// Declarations, and how often each declared name is used in the files read.
	declared := map[string]float64{} // name -> weight of its declarations
	uses := map[string]int{}
	var texts []string
	for i, rel := range sources {
		if i >= lim.MaxRead || time.Now().After(deadline) {
			break
		}
		text := readHead(filepath.Join(dir, filepath.FromSlash(rel)), lim.ReadBytes)
		if text == "" {
			continue
		}
		texts = append(texts, text)
		w := declWeight
		if recent[rel] {
			w *= recentFactor
		}
		for _, m := range declRe.FindAllStringSubmatch(text, -1) {
			if len(m[1]) >= minDeclLength && !noiseName.MatchString(m[1]) {
				declared[m[1]] += w
			}
		}
	}
	for _, text := range texts {
		for _, id := range identRe.FindAllString(text, -1) {
			if _, ok := declared[id]; ok && uses[id] < maxUsesCount {
				uses[id]++
			}
		}
	}
	for name, w := range declared {
		add(IdentifierForms(name), w+useWeight*float64(uses[name]))
	}

	for _, dep := range Dependencies(dir) {
		add(IdentifierForms(dep), depWeight)
	}

	out := make([]Scored, 0, len(scores))
	for _, s := range scores {
		out = append(out, *s)
	}
	return sorted(out)
}

// readHead: the first n bytes of a regular file, or "" (binary files too).
func readHead(path string, n int64) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return ""
	}
	b, _ := io.ReadAll(io.LimitReader(f, n))
	if strings.IndexByte(string(b), 0) >= 0 {
		return ""
	}
	return string(b)
}

// Dependencies lists the names a project depends on, from the manifests
// at its top: package.json, go.mod, Cargo.toml, requirements.txt,
// pyproject.toml, Package.swift, Gemfile, Podfile.
func Dependencies(dir string) []string {
	var out []string
	if b := readHead(filepath.Join(dir, "package.json"), 256<<10); b != "" {
		var pj struct {
			Name            string            `json:"name"`
			Dependencies    map[string]string `json:"dependencies"`
			DevDependencies map[string]string `json:"devDependencies"`
		}
		if json.Unmarshal([]byte(b), &pj) == nil {
			for k := range pj.Dependencies {
				out = append(out, k)
			}
			for k := range pj.DevDependencies {
				out = append(out, k)
			}
		}
	}
	lines := func(name string, fn func(line string)) {
		b := readHead(filepath.Join(dir, name), 256<<10)
		sc := bufio.NewScanner(strings.NewReader(b))
		for sc.Scan() {
			fn(strings.TrimSpace(sc.Text()))
		}
	}
	inReq := false
	lines("go.mod", func(l string) {
		switch {
		case strings.HasPrefix(l, "module "):
			out = append(out, lastElem(strings.TrimPrefix(l, "module ")))
		case strings.HasPrefix(l, "require ("):
			inReq = true
		case inReq && l == ")":
			inReq = false
		case strings.HasPrefix(l, "require "):
			out = append(out, lastElem(strings.Fields(strings.TrimPrefix(l, "require "))[0]))
		case inReq && l != "" && !strings.HasPrefix(l, "//"):
			if f := strings.Fields(l); len(f) > 0 && !strings.Contains(l, "// indirect") {
				out = append(out, lastElem(f[0]))
			}
		}
	})
	inDeps := false
	lines("Cargo.toml", func(l string) {
		if strings.HasPrefix(l, "[") {
			inDeps = strings.Contains(l, "dependencies")
			return
		}
		if k, _, ok := strings.Cut(l, "="); inDeps && ok {
			out = append(out, strings.TrimSpace(k))
		}
	})
	reqName := regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9._-]*)`)
	lines("requirements.txt", func(l string) {
		if m := reqName.FindStringSubmatch(l); m != nil {
			out = append(out, m[1])
		}
	})
	quoted := regexp.MustCompile(`"([A-Za-z0-9][A-Za-z0-9._-]*)[^"]*"`)
	inPy := false
	lines("pyproject.toml", func(l string) {
		if strings.HasPrefix(l, "dependencies") {
			inPy = true
		}
		if inPy {
			for _, m := range quoted.FindAllStringSubmatch(l, -1) {
				out = append(out, m[1])
			}
			if strings.Contains(l, "]") {
				inPy = false
			}
		}
	})
	pkgURL := regexp.MustCompile(`url:\s*"[^"]*/([^/"]+?)(?:\.git)?"`)
	lines("Package.swift", func(l string) {
		if m := pkgURL.FindStringSubmatch(l); m != nil {
			out = append(out, m[1])
		}
	})
	gem := regexp.MustCompile(`^(?:gem|pod)\s+['"]([^'"]+)['"]`)
	for _, f := range []string{"Gemfile", "Podfile"} {
		lines(f, func(l string) {
			if m := gem.FindStringSubmatch(l); m != nil {
				out = append(out, m[1])
			}
		})
	}
	return out
}

var majorRe = regexp.MustCompile(`^v[0-9]+$`)

func lastElem(p string) string {
	p = strings.TrimSpace(p)
	// github.com/x/y/v2 → y
	parts := strings.Split(p, "/")
	for i := len(parts) - 1; i >= 0; i-- {
		if !majorRe.MatchString(parts[i]) {
			return parts[i]
		}
	}
	return p
}
