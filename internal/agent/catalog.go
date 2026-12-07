package agent

import (
	"embed"
	"fmt"
	"path"
	"slices"
	"strings"
)

// The catalog holds popular open-source review agents, embedded as
// published (MIT; each repository's LICENSE is next to its files).
//
//go:embed catalog
var catalogFS embed.FS

// CatalogEntry is a bundled agent.
type CatalogEntry struct {
	Name   string // name to select it by, e.g. "ecc-go-reviewer"
	Source string // repository it comes from
	file   string // path inside catalogFS
}

// Catalog lists the bundled agents.
var Catalog = []CatalogEntry{
	{Name: "ecc-code-reviewer", Source: "https://github.com/affaan-m/ECC", file: "catalog/ecc/code-reviewer.md"},
	{Name: "ecc-go-reviewer", Source: "https://github.com/affaan-m/ECC", file: "catalog/ecc/go-reviewer.md"},
	{Name: "wshobson-code-reviewer", Source: "https://github.com/wshobson/agents", file: "catalog/wshobson/code-reviewer.md"},
	{Name: "wshobson-security-auditor", Source: "https://github.com/wshobson/agents", file: "catalog/wshobson/security-auditor.md"},
	{Name: "wshobson-architect-review", Source: "https://github.com/wshobson/agents", file: "catalog/wshobson/architect-review.md"},
	{Name: "voltagent-code-reviewer", Source: "https://github.com/VoltAgent/awesome-claude-code-subagents", file: "catalog/voltagent/code-reviewer.md"},
}

// CatalogNames are the bundled agents' names.
func CatalogNames() []string {
	names := make([]string, len(Catalog))
	for i, e := range Catalog {
		names[i] = e.Name
	}
	return names
}

// IsCatalog reports whether name is a bundled agent.
func IsCatalog(name string) bool {
	return slices.ContainsFunc(Catalog, func(e CatalogEntry) bool { return e.Name == name })
}

func catalogPrompt(name string) (string, bool) {
	for _, e := range Catalog {
		if e.Name != name {
			continue
		}
		b, err := catalogFS.ReadFile(e.file)
		if err != nil {
			panic(fmt.Sprintf("catalog agent %s: %v", name, err)) // embedded; cannot happen
		}
		return strings.TrimSpace(stripFrontmatter(string(b))), true
	}
	return "", false
}

// license returns the LICENSE text next to a catalog entry.
func (e CatalogEntry) license() ([]byte, error) {
	return catalogFS.ReadFile(path.Join(path.Dir(e.file), "LICENSE"))
}
