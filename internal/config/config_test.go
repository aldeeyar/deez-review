package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadMissingGivesDefault(t *testing.T) {
	cfg, exists, err := Load(filepath.Join(t.TempDir(), "nope.json"))
	if err != nil || exists || cfg != Default() {
		t.Fatalf("got %+v, %v, %v", cfg, exists, err)
	}
	if Default().Language != "en" {
		t.Fatal("default language must be English")
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "config.json")
	want := Config{Language: "ru", Engine: "codex", Claude: ClaudeConfig{Agent: "code-reviewer", Model: "sonnet"}, Codex: CodexConfig{Model: "gpt-x"}}
	if err := Save(path, want); err != nil {
		t.Fatal(err)
	}
	got, exists, err := Load(path)
	if err != nil || !exists || got != want {
		t.Fatalf("got %+v, %v, %v; want %+v", got, exists, err, want)
	}
}

func TestLoad(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    Config
		wantErr bool
	}{
		{name: "partial keeps defaults", content: `{"claude":{"agent":"x"}}`, want: Config{Language: "en", Engine: "claude", Claude: ClaudeConfig{Agent: "x"}}},
		{name: "trims values", content: `{"language":" ru ","engine":" codex","claude":{"agent":"code-reviewer ","model":" opus"},"codex":{"model":" m "}}`, want: Config{Language: "ru", Engine: "codex", Claude: ClaudeConfig{Agent: "code-reviewer", Model: "opus"}, Codex: CodexConfig{Model: "m"}}},
		{name: "old top-level agent and model move to claude", content: `{"language":"ru","agent":"code-reviewer","model":"opus"}`, want: Config{Language: "ru", Engine: "claude", Claude: ClaudeConfig{Agent: "code-reviewer", Model: "opus"}}},
		{name: "claude section wins over old fields", content: `{"agent":"old","claude":{"agent":"new"}}`, want: Config{Language: "en", Engine: "claude", Claude: ClaudeConfig{Agent: "new"}}},
		{name: "bad language", content: `{"language":"de"}`, wantErr: true},
		{name: "bad engine", content: `{"engine":"gemini"}`, wantErr: true},
		{name: "bad json", content: `{`, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(path, []byte(tt.content), 0o644); err != nil {
				t.Fatal(err)
			}
			got, _, err := Load(path)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if !tt.wantErr && got != tt.want {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestSaveDropsOldFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"agent":"code-reviewer","model":"opus"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	var top map[string]any
	if err := json.Unmarshal(b, &top); err != nil {
		t.Fatal(err)
	}
	if _, ok := top["agent"]; ok {
		t.Fatalf("old top-level agent kept: %s", b)
	}
	if again, _, _ := Load(path); again != cfg {
		t.Fatalf("reload = %+v, want %+v", again, cfg)
	}
}

func TestModelAndAgentFollowEngine(t *testing.T) {
	c := Config{Language: "en", Engine: "claude", Claude: ClaudeConfig{Agent: "a", Model: "opus"}, Codex: CodexConfig{Model: "gpt"}}
	if c.Model() != "opus" || c.Agent() != "a" {
		t.Fatalf("claude: %q %q", c.Model(), c.Agent())
	}
	c.Engine = "codex"
	if c.Model() != "gpt" || c.Agent() != "" {
		t.Fatalf("codex: %q %q", c.Model(), c.Agent())
	}
}

func TestSaveRejectsInvalid(t *testing.T) {
	if err := Save(filepath.Join(t.TempDir(), "c.json"), Config{Language: "xx"}); err == nil {
		t.Fatal("invalid config saved")
	}
}

func TestXDGDirs(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/cfg")
	t.Setenv("XDG_DATA_HOME", "/data")
	if d, _ := Dir(); d != "/cfg/deez-review" {
		t.Fatalf("Dir = %q", d)
	}
	if d, _ := DataDir(); d != "/data/deez-review" {
		t.Fatalf("DataDir = %q", d)
	}
	if p, _ := Path(); p != "/cfg/deez-review/config.json" {
		t.Fatalf("Path = %q", p)
	}

	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("HOME", "/home/u")
	if d, _ := Dir(); d != "/home/u/.config/deez-review" {
		t.Fatalf("Dir without XDG = %q", d)
	}
	if d, _ := DataDir(); d != "/home/u/.local/share/deez-review" {
		t.Fatalf("DataDir without XDG = %q", d)
	}
}

func TestSaveKeepsSymlink(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "dotfiles.json")
	link := filepath.Join(dir, "config.json")
	if err := os.WriteFile(real, []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if err := Save(link, Config{Language: "ru", Engine: "codex"}); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("symlink replaced by a file")
	}
	if got, _, _ := Load(real); got.Engine != "codex" {
		t.Fatalf("target not updated: %+v", got)
	}
}
