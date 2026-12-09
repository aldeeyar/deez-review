package agent

import (
	"slices"
	"testing"
)

func TestPick(t *testing.T) {
	tests := []struct {
		name    string
		changes []FileChange
		want    []string
	}{
		{"go only", []FileChange{{"main.go", 40}, {"README.md", 5}}, []string{"ecc-go-reviewer"}},
		{"go and sql, biggest first", []FileChange{{"a.go", 30}, {"db/1.sql", 70}}, []string{"ecc-database-reviewer", "ecc-go-reviewer"}},
		{"small sql dropped", []FileChange{{"a.go", 200}, {"db/1.sql", 5}}, []string{"ecc-go-reviewer"}},
		{"c header is cpp", []FileChange{{"src/x.h", 10}, {"src/x.c", 10}}, []string{"ecc-cpp-reviewer"}},
		{"js is typescript", []FileChange{{"web/app.JSX", 10}}, []string{"ecc-typescript-reviewer"}},
		{"vendored and generated skipped", []FileChange{{"vendor/x/y.go", 900}, {"api/x.pb.go", 900}, {"app/node_modules/a.js", 900}, {"m.py", 3}}, []string{"ecc-python-reviewer"}},
		{"lock files don't count", []FileChange{{"web/a.ts", 150}, {"package-lock.json", 4000}, {"go.sum", 300}, {"web/yarn.lock", 900}}, []string{"ecc-typescript-reviewer"}},
		{"docs only", []FileChange{{"README.md", 50}, {"Dockerfile", 5}}, nil},
		{"at most three", []FileChange{{"a.go", 10}, {"a.py", 11}, {"a.rs", 12}, {"a.rb", 13}}, []string{"ecc-ruby-reviewer", "ecc-rust-reviewer", "ecc-python-reviewer"}},
		{"nothing", nil, nil},
	}
	for _, tt := range tests {
		if got := Pick(tt.changes); !slices.Equal(got, tt.want) {
			t.Errorf("%s: Pick = %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestCatalogExtsUnique(t *testing.T) {
	seen := map[string]string{}
	for _, e := range Catalog {
		for _, ext := range e.Exts {
			if other, ok := seen[ext]; ok {
				t.Errorf("%s is claimed by %s and %s", ext, other, e.Name)
			}
			seen[ext] = e.Name
		}
	}
	if len(seen) < 25 {
		t.Fatalf("only %d extensions mapped", len(seen))
	}
}

func TestCheckAcceptsAuto(t *testing.T) {
	if bad, err := Check([]string{Auto}, true, t.TempDir(), ""); err != nil {
		t.Fatalf("auto rejected: %s %v", bad, err)
	}
}
