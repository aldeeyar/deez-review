package codex

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestListedModels(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "models_cache.json")
	cache := `{"models":[
		{"slug":"b","visibility":"list","priority":5},
		{"slug":"hidden","visibility":"hide","priority":1},
		{"slug":"a","visibility":"list","priority":2}]}`
	if err := os.WriteFile(path, []byte(cache), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := listedModels(path); !slices.Equal(got, []string{"a", "b"}) {
		t.Fatalf("got %q", got)
	}
	if got := listedModels(filepath.Join(dir, "none.json")); got != nil {
		t.Fatalf("missing cache: %q", got)
	}

	t.Setenv("CODEX_HOME", dir)
	if got := ListedModels(); !slices.Equal(got, []string{"a", "b"}) {
		t.Fatalf("CODEX_HOME: %q", got)
	}
}
