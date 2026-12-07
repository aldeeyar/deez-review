package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestResolve(t *testing.T) {
	b := Resolve("")
	if !b.IsBuiltin() || b.Name != BuiltinName {
		t.Fatalf("Resolve(\"\") = %+v", b)
	}
	var defs map[string]struct {
		Description string   `json:"description"`
		Prompt      string   `json:"prompt"`
		Tools       []string `json:"tools"`
	}
	if err := json.Unmarshal([]byte(b.Inline), &defs); err != nil {
		t.Fatalf("inline agent is not valid JSON: %v", err)
	}
	d, ok := defs[BuiltinName]
	if !ok || d.Prompt == "" || d.Description == "" {
		t.Fatalf("inline agent incomplete: %+v", defs)
	}
	for _, forbidden := range []string{"Edit", "Write"} {
		if slices.Contains(d.Tools, forbidden) {
			t.Errorf("built-in reviewer must be read-only, has %s", forbidden)
		}
	}
	if args := b.Args(); !slices.Equal(args, []string{"--agents", b.Inline, "--agent", BuiltinName}) {
		t.Fatalf("Args = %q", args)
	}

	n := Resolve("  code-reviewer ")
	if n.IsBuiltin() || n.Name != "code-reviewer" || !slices.Equal(n.Args(), []string{"--agent", "code-reviewer"}) {
		t.Fatalf("named agent = %+v / %q", n, n.Args())
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestExists(t *testing.T) {
	home, repo := t.TempDir(), t.TempDir()
	write(t, filepath.Join(home, ".claude", "agents", "code-reviewer.md"), "---\nname: code-reviewer\n---\nbody")
	write(t, filepath.Join(home, ".claude", "agents", "team", "file-name.md"), "---\ndescription: x\nname: \"named-in-frontmatter\"\n---\n")
	write(t, filepath.Join(repo, ".claude", "agents", "repo-agent.md"), "no frontmatter")

	tests := []struct {
		name string
		want bool
	}{
		{"code-reviewer", true},
		{"named-in-frontmatter", true}, // frontmatter name wins over the file name
		{"file-name", false},
		{"repo-agent", true}, // file name fallback, repository level
		{"plugin:any", true}, // plugins cannot be checked
		{"missing", false},
	}
	for _, tt := range tests {
		if got := Exists(tt.name, home, repo); got != tt.want {
			t.Errorf("Exists(%q) = %v, want %v", tt.name, got, tt.want)
		}
	}
	if Exists("repo-agent", home, "") {
		t.Error("repository agent found without a repository")
	}
}

func TestExistsFollowsSymlinksAndParsesEdgeCases(t *testing.T) {
	home := t.TempDir()
	real := filepath.Join(t.TempDir(), "dotfiles-agents")
	write(t, filepath.Join(real, "code-reviewer.md"), "---\nname: code-reviewer\n---\n")
	write(t, filepath.Join(real, "bom.md"), "\uFEFF---\nname: with-bom\n---\n")
	write(t, filepath.Join(real, "nested.md"), "---\nmeta:\n  name: inner\nname: outer\n---\n")
	write(t, filepath.Join(real, "crlf.md"), "---\r\nname: crlf-agent\r\n---\r\n")
	linkedSub := filepath.Join(t.TempDir(), "team")
	write(t, filepath.Join(linkedSub, "team-agent.md"), "---\nname: team-agent\n---\n")
	if err := os.Symlink(linkedSub, filepath.Join(real, "team")); err != nil {
		t.Fatal(err)
	}
	// ~/.claude/agents itself is a symlink, as with stow/chezmoi.
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(home, ".claude", "agents")); err != nil {
		t.Fatal(err)
	}
	// A symlink loop must not hang.
	if err := os.Symlink(real, filepath.Join(real, "loop")); err != nil {
		t.Fatal(err)
	}

	for name, want := range map[string]bool{
		"code-reviewer": true,
		"with-bom":      true,
		"outer":         true,
		"inner":         false,
		"crlf-agent":    true,
		"team-agent":    true,
		"missing":       false,
	} {
		if got := Exists(name, home, ""); got != want {
			t.Errorf("Exists(%q) = %v, want %v", name, got, want)
		}
	}
}
