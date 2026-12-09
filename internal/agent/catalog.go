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
	Name   string   // name to select it by, e.g. "ecc-go-reviewer"
	Source string   // repository it comes from
	Exts   []string // file extensions of the language it reviews; none = any code
	file   string   // path inside catalogFS
}

const ecc = "https://github.com/affaan-m/ECC"

// Catalog lists the bundled agents.
var Catalog = []CatalogEntry{
	{Name: "ecc-code-reviewer", Source: ecc, file: "catalog/ecc/code-reviewer.md"},
	{Name: "ecc-go-reviewer", Source: ecc, Exts: []string{".go"}, file: "catalog/ecc/go-reviewer.md"},
	{Name: "ecc-python-reviewer", Source: ecc, Exts: []string{".py", ".pyi"}, file: "catalog/ecc/python-reviewer.md"},
	{Name: "ecc-typescript-reviewer", Source: ecc, Exts: []string{".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs"}, file: "catalog/ecc/typescript-reviewer.md"},
	{Name: "ecc-java-reviewer", Source: ecc, Exts: []string{".java"}, file: "catalog/ecc/java-reviewer.md"},
	{Name: "ecc-kotlin-reviewer", Source: ecc, Exts: []string{".kt", ".kts"}, file: "catalog/ecc/kotlin-reviewer.md"},
	{Name: "ecc-csharp-reviewer", Source: ecc, Exts: []string{".cs"}, file: "catalog/ecc/csharp-reviewer.md"},
	{Name: "ecc-cpp-reviewer", Source: ecc, Exts: []string{".c", ".h", ".cc", ".cpp", ".cxx", ".hpp", ".hh", ".hxx"}, file: "catalog/ecc/cpp-reviewer.md"},
	{Name: "ecc-rust-reviewer", Source: ecc, Exts: []string{".rs"}, file: "catalog/ecc/rust-reviewer.md"},
	{Name: "ecc-php-reviewer", Source: ecc, Exts: []string{".php"}, file: "catalog/ecc/php-reviewer.md"},
	{Name: "ecc-ruby-reviewer", Source: ecc, Exts: []string{".rb", ".rake"}, file: "catalog/ecc/ruby-reviewer.md"},
	{Name: "ecc-swift-reviewer", Source: ecc, Exts: []string{".swift"}, file: "catalog/ecc/swift-reviewer.md"},
	{Name: "ecc-flutter-reviewer", Source: ecc, Exts: []string{".dart"}, file: "catalog/ecc/flutter-reviewer.md"},
	{Name: "ecc-database-reviewer", Source: ecc, Exts: []string{".sql"}, file: "catalog/ecc/database-reviewer.md"},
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
