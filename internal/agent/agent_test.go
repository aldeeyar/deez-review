package agent

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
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

func TestListAndInstructions(t *testing.T) {
	home, repo := t.TempDir(), t.TempDir()
	write := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(home, ".claude", "agents", "rev.md"), "---\nname: code-reviewer\ntools: Read\n---\n\nUser reviewer.\n")
	write(filepath.Join(home, ".claude", "agents", "sub", "plain.md"), "Just a prompt.")
	write(filepath.Join(home, ".claude", "agents", "empty.md"), "---\nname: empty\n---\n  \n")
	write(filepath.Join(repo, ".claude", "agents", "r.md"), "---\nname: code-reviewer\n---\nRepo reviewer.")

	if got := List(home, repo); !slices.Equal(got, []string{"code-reviewer", "empty", "plain"}) {
		t.Fatalf("List = %q", got)
	}
	tests := []struct {
		name, repo, want string
		wantErr          error
	}{
		{name: "code-reviewer", repo: repo, want: "Repo reviewer."},
		{name: "code-reviewer", want: "User reviewer."},
		{name: "plain", want: "Just a prompt."},
		{name: "empty", wantErr: ErrEmptyAgentDef},
		{name: "ghost", wantErr: ErrNotFound},
		{name: "plug:in", wantErr: ErrPluginAgent},
	}
	for _, tt := range tests {
		got, err := Instructions(tt.name, home, tt.repo)
		if tt.wantErr != nil {
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("%s: err = %v, want %v", tt.name, err, tt.wantErr)
			}
			continue
		}
		if err != nil || got != tt.want {
			t.Errorf("%s (repo %q): got %q, %v", tt.name, tt.repo, got, err)
		}
	}
}

func TestCatalog(t *testing.T) {
	seen := map[string]bool{}
	for _, e := range Catalog {
		if seen[e.Name] || strings.Contains(e.Name, ":") {
			t.Errorf("bad or repeated name %q", e.Name)
		}
		seen[e.Name] = true
		d, err := Load(e.Name, "", "")
		if err != nil || len(d.Prompt) < 200 || strings.HasPrefix(d.Prompt, "---") {
			t.Errorf("%s: prompt %d bytes, err %v", e.Name, len(d.Prompt), err)
		}
		if lic, err := e.license(); err != nil || !strings.Contains(string(lic), "MIT License") {
			t.Errorf("%s: license missing (%v)", e.Name, err)
		}
		if !strings.HasPrefix(e.Source, "https://github.com/") {
			t.Errorf("%s: source %q", e.Name, e.Source)
		}
	}
}

func TestSpecFor(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".claude", "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".claude", "agents", "mine.md"), []byte("---\nname: mine\n---\nMy rules."), 0o644); err != nil {
		t.Fatal(err)
	}

	if s, _ := SpecFor(nil, home, ""); !s.IsBuiltin() || !strings.Contains(s.Inline, "senior engineer") {
		t.Fatalf("none: %+v", s)
	}
	if s, _ := SpecFor([]string{"mine"}, home, ""); s.Name != "mine" || s.Inline != "" {
		t.Fatalf("one file agent must run as itself: %+v", s)
	}
	if s, _ := SpecFor([]string{"plug:in"}, home, ""); s.Name != "plug:in" {
		t.Fatalf("one plugin agent must run as itself: %+v", s)
	}
	s, err := SpecFor([]string{"ecc-go-reviewer"}, home, "")
	if err != nil || s.Name != BuiltinName || !strings.Contains(s.Inline, "idiomatic Go") || strings.Contains(s.Inline, "Reviewer role") {
		t.Fatalf("one bundled agent: %+v %v", s, err)
	}
	s, err = SpecFor([]string{"mine", "ecc-go-reviewer"}, home, "")
	if err != nil || !strings.Contains(s.Inline, "Reviewer role: mine") || !strings.Contains(s.Inline, "My rules.") ||
		!strings.Contains(s.Inline, "Reviewer role: ecc-go-reviewer") {
		t.Fatalf("merged: %v %.300s", err, s.Inline)
	}
	if _, err := SpecFor([]string{"mine", "plug:in"}, home, ""); !errors.Is(err, ErrPluginAgent) {
		t.Fatalf("plugin agents cannot be merged: %v", err)
	}

	if text, _ := InstructionsFor(nil, home, ""); text != "" {
		t.Fatal("codex with no agents uses its built-in reviewer")
	}
	if text, _ := InstructionsFor([]string{"mine"}, home, ""); !strings.HasPrefix(text, "What to review") || !strings.HasSuffix(text, "\n\nMy rules.") {
		t.Fatalf("codex instructions %q", text)
	}
}

func TestCheck(t *testing.T) {
	tests := []struct {
		names     []string
		filesOnly bool
		wantBad   string
	}{
		{names: []string{"plug:in"}},
		{names: []string{"plug:in"}, filesOnly: true, wantBad: "plug:in"},
		{names: []string{"ecc-code-reviewer", "plug:in"}, wantBad: "plug:in"},
		{names: []string{"ecc-code-reviewer", "ghost"}, filesOnly: true, wantBad: "ghost"},
		{names: []string{"ghost"}, wantBad: "ghost"},
		{names: []string{"ecc-code-reviewer", "wshobson-code-reviewer"}, filesOnly: true},
	}
	for _, tt := range tests {
		bad, err := Check(tt.names, tt.filesOnly, t.TempDir(), "")
		if bad != tt.wantBad || (err != nil) != (tt.wantBad != "") {
			t.Errorf("%q filesOnly=%v: bad %q err %v", tt.names, tt.filesOnly, bad, err)
		}
	}
}
