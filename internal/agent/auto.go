package agent

import (
	"path"
	"slices"
	"strings"
)

// Auto, as the only configured agent, picks bundled language reviewers
// for each review from the files it changes.
const Auto = "auto"

// IsAuto reports whether names asks for the automatic pick.
func IsAuto(names []string) bool { return len(names) == 1 && names[0] == Auto }

// FileChange is one changed file and how many lines changed in it.
type FileChange struct {
	Path  string
	Lines int
}

const (
	autoMinShare  = 0.10 // a language needs this share of the changed lines
	autoMaxAgents = 3
)

// skipped are paths that are not the author's code: vendored or generated.
var (
	skippedDirs     = []string{"vendor/", "node_modules/", "third_party/"}
	skippedSuffixes = []string{".pb.go", "_gen.go", ".gen.go", "_generated.go", ".min.js", ".d.ts", ".lock"}
	// Lock files can dwarf the code change they come with.
	skippedFiles = []string{"go.sum", "package-lock.json", "npm-shrinkwrap.json", "pnpm-lock.yaml", "yarn.lock", "Cargo.lock",
		"composer.lock", "Gemfile.lock", "poetry.lock", "Pipfile.lock", "uv.lock", "Podfile.lock", "pubspec.lock", "packages.lock.json"}
)

// Pick chooses the bundled language reviewers for a change: those whose
// languages have at least 10% of the changed lines, most changed first, at
// most three. None (only docs, configs…) means the built-in reviewer.
func Pick(changes []FileChange) []string {
	byAgent := map[string]int{}
	total := 0
	for _, c := range changes {
		if c.Lines <= 0 || skippedPath(c.Path) {
			continue
		}
		total += c.Lines
		if name := reviewerFor(c.Path); name != "" {
			byAgent[name] += c.Lines
		}
	}
	var picked []string
	for name, lines := range byAgent {
		if float64(lines) >= autoMinShare*float64(total) {
			picked = append(picked, name)
		}
	}
	slices.SortFunc(picked, func(a, b string) int {
		if byAgent[a] != byAgent[b] {
			return byAgent[b] - byAgent[a]
		}
		return strings.Compare(a, b)
	})
	return picked[:min(len(picked), autoMaxAgents)]
}

func skippedPath(p string) bool {
	for _, d := range skippedDirs {
		if strings.HasPrefix(p, d) || strings.Contains(p, "/"+d) {
			return true
		}
	}
	if slices.Contains(skippedFiles, path.Base(p)) {
		return true
	}
	for _, s := range skippedSuffixes {
		if strings.HasSuffix(p, s) {
			return true
		}
	}
	return false
}

// reviewerFor returns the bundled reviewer for a file's language.
func reviewerFor(p string) string {
	ext := strings.ToLower(path.Ext(p))
	if ext == "" {
		return ""
	}
	for _, e := range Catalog {
		if slices.Contains(e.Exts, ext) {
			return e.Name
		}
	}
	return ""
}
