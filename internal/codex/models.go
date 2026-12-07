package codex

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
)

// ListedModels returns the models codex itself offers, read from the
// cache it keeps in $CODEX_HOME (~/.codex). Codex's model names change
// often, so they are not hard-coded. nil if the cache is missing.
func ListedModels() []string {
	dir := os.Getenv("CODEX_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil
		}
		dir = filepath.Join(home, ".codex")
	}
	return listedModels(filepath.Join(dir, "models_cache.json"))
}

func listedModels(path string) []string {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var cache struct {
		Models []struct {
			Slug       string `json:"slug"`
			Visibility string `json:"visibility"`
			Priority   int    `json:"priority"`
		} `json:"models"`
	}
	if json.Unmarshal(b, &cache) != nil {
		return nil
	}
	ms := cache.Models
	sort.SliceStable(ms, func(i, j int) bool { return ms[i].Priority < ms[j].Priority })
	var out []string
	for _, m := range ms {
		if m.Slug != "" && m.Visibility == "list" { // hidden ones are internal
			out = append(out, m.Slug)
		}
	}
	return out
}
