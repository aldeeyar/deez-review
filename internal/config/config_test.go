package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestLoadMissingGivesDefault(t *testing.T) {
	cfg, exists, err := Load(filepath.Join(t.TempDir(), "nope.json"))
	if err != nil || exists || !reflect.DeepEqual(cfg, Default()) {
		t.Fatalf("got %+v, %v, %v", cfg, exists, err)
	}
	if Default().Language != "en" || Default().Engine != "claude" || Default().MultiAgent != "merge" {
		t.Fatalf("defaults: %+v", Default())
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "config.json")
	want := Config{Language: "ru", Engine: "codex", MultiAgent: "parallel",
		Claude: EngineConfig{Agents: []string{"code-reviewer"}, Model: "sonnet"},
		Codex:  EngineConfig{Agents: []string{"ecc-go-reviewer", "wshobson-security-auditor"}, Model: "gpt-x"}}
	if err := Save(path, want); err != nil {
		t.Fatal(err)
	}
	got, exists, err := Load(path)
	if err != nil || !exists || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, %v, %v; want %+v", got, exists, err, want)
	}
}

func TestLoad(t *testing.T) {
	def := Default()
	with := func(f func(c *Config)) Config {
		c := def
		f(&c)
		return c
	}
	tests := []struct {
		name    string
		content string
		want    Config
		wantErr bool
	}{
		{name: "partial keeps defaults", content: `{"claude":{"agents":["x"]}}`, want: with(func(c *Config) { c.Claude.Agents = []string{"x"} })},
		{
			name:    "trims and dedupes",
			content: `{"language":" ru ","engine":" codex","multi_agent":" parallel ","claude":{"agents":[" a ","","a","b"],"model":" opus"},"codex":{"model":" m "}}`,
			want: Config{Language: "ru", Engine: "codex", MultiAgent: "parallel",
				Claude: EngineConfig{Agents: []string{"a", "b"}, Model: "opus"}, Codex: EngineConfig{Model: "m"}},
		},
		{
			name:    "oldest: top-level agent and model move to claude",
			content: `{"language":"ru","agent":"code-reviewer","model":"opus"}`,
			want: with(func(c *Config) {
				c.Language = "ru"
				c.Claude = EngineConfig{Agents: []string{"code-reviewer"}, Model: "opus"}
			}),
		},
		{
			name:    "one agent per engine becomes a list",
			content: `{"claude":{"agent":"a"},"codex":{"agent":"b","model":"m"}}`,
			want: with(func(c *Config) {
				c.Claude.Agents = []string{"a"}
				c.Codex = EngineConfig{Agents: []string{"b"}, Model: "m"}
			}),
		},
		{
			name:    "lists win over old fields",
			content: `{"agent":"old","claude":{"agent":"mid","agents":["new"]}}`,
			want:    with(func(c *Config) { c.Claude.Agents = []string{"new"} }),
		},
		{name: "bad language", content: `{"language":"de"}`, wantErr: true},
		{name: "bad engine", content: `{"engine":"gemini"}`, wantErr: true},
		{name: "bad strategy", content: `{"multi_agent":"vote"}`, wantErr: true},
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
			if !tt.wantErr && !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestSaveWritesNewFormOnly(t *testing.T) {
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
	codex := top["codex"].(map[string]any)
	if agents, ok := codex["agents"].([]any); !ok || len(agents) != 0 {
		t.Fatalf("empty agents must be [] not null: %s", b)
	}
	if again, _, _ := Load(path); !reflect.DeepEqual(again, cfg) {
		t.Fatalf("reload = %+v, want %+v", again, cfg)
	}
}

func TestSectionFollowsEngine(t *testing.T) {
	c := Config{Language: "en", Engine: "claude", MultiAgent: "merge",
		Claude: EngineConfig{Agents: []string{"a"}, Model: "opus"}, Codex: EngineConfig{Agents: []string{"b"}, Model: "gpt"}}
	if c.Model() != "opus" || !reflect.DeepEqual(c.Agents(), []string{"a"}) {
		t.Fatalf("claude: %q %q", c.Model(), c.Agents())
	}
	c.Engine = "codex"
	if c.Model() != "gpt" || !reflect.DeepEqual(c.Agents(), []string{"b"}) {
		t.Fatalf("codex: %q %q", c.Model(), c.Agents())
	}
}

func TestSaveRejectsInvalid(t *testing.T) {
	if err := Save(filepath.Join(t.TempDir(), "c.json"), Config{Language: "xx"}); err == nil {
		t.Fatal("invalid config saved")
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
	if err := Save(link, Config{Language: "ru", Engine: "codex", MultiAgent: "merge"}); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("symlink replaced by a file")
	}
	if got, _, _ := Load(real); got.Engine != "codex" {
		t.Fatalf("target not updated: %+v", got)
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
