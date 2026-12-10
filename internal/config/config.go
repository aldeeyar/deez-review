// Package config loads and saves ~/.config/deez-review/config.json.
package config

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/aldeeyar/deez-review/internal/agent"
	"github.com/aldeeyar/deez-review/internal/engine"
)

// AppName names the config and data directories.
const AppName = "deez-review"

// Languages are the supported interface/report languages.
var Languages = []string{"en", "ru", "nl"}

// Config is the user configuration.
type Config struct {
	// Language of the interface and of the review report: "en", "ru" or "nl".
	Language string `json:"language"`
	// Engine reviews new branches: "claude" or "codex".
	Engine string `json:"engine"`
	// MultiAgent is how several agents work together: "merge" (one
	// reviewer) or "parallel" (each on its own, reports joined).
	MultiAgent string       `json:"multi_agent"`
	Claude     EngineConfig `json:"claude"`
	Codex      EngineConfig `json:"codex"`
	// RepoDirs are folders searched (3 levels deep) for a clone of a pull
	// request's repository, e.g. ["~/go/src"]. Folders of earlier reviews
	// are always searched; without a clone, it is cloned.
	RepoDirs []string `json:"repo_dirs,omitempty"`
}

// EngineConfig are one engine's settings.
type EngineConfig struct {
	// Agents review; none means the reviewer built into deez-review.
	// A name is a bundled agent (agent.Catalog), an agent from
	// ~/.claude/agents or the repository's .claude/agents, or, for a
	// single Claude agent, a plugin agent ("plugin:agent"). Codex follows
	// the agents' instructions, as it has no agents of its own.
	Agents []string `json:"agents"`
	// Model is the default model; "" keeps the agent's or the CLI's own.
	Model string `json:"model"`
}

// Default returns the configuration used when there is no file.
func Default() Config {
	return Config{Language: "en", Engine: engine.Claude, MultiAgent: agent.StrategyMerge}
}

// Section is the selected engine's settings.
func (c Config) Section() EngineConfig {
	if c.Engine == engine.Codex {
		return c.Codex
	}
	return c.Claude
}

// Model is the default model of the selected engine.
func (c Config) Model() string { return c.Section().Model }

// Agents are the reviewing agents of the selected engine (none = built-in).
func (c Config) Agents() []string { return c.Section().Agents }

// Validate reports invalid values.
func (c Config) Validate() error {
	if !slices.Contains(Languages, c.Language) {
		return fmt.Errorf("language %q is not supported (use one of %v)", c.Language, Languages)
	}
	if !engine.Valid(c.Engine) {
		return fmt.Errorf("engine %q is not supported (use one of %v)", c.Engine, engine.Names)
	}
	if c.MultiAgent != "" && !slices.Contains(agent.Strategies, c.MultiAgent) { // "" = merge
		return fmt.Errorf("multi_agent %q is not supported (use one of %v)", c.MultiAgent, agent.Strategies)
	}
	return nil
}

// Dir is $XDG_CONFIG_HOME/deez-review or ~/.config/deez-review.
func Dir() (string, error) {
	return xdgDir("XDG_CONFIG_HOME", ".config")
}

// DataDir is $XDG_DATA_HOME/deez-review or ~/.local/share/deez-review.
func DataDir() (string, error) {
	return xdgDir("XDG_DATA_HOME", filepath.Join(".local", "share"))
}

func xdgDir(env, homeRel string) (string, error) {
	if d := os.Getenv(env); d != "" {
		return filepath.Join(d, AppName), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("home dir: %w", err)
	}
	return filepath.Join(home, homeRel, AppName), nil
}

// Path is the config file path.
func Path() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

// file is the config as stored, including older forms: a top-level
// agent and model (they belonged to Claude) and one agent per engine.
type file struct {
	Language   string      `json:"language"`
	Engine     string      `json:"engine"`
	MultiAgent string      `json:"multi_agent"`
	Claude     sectionFile `json:"claude"`
	Codex      sectionFile `json:"codex"`
	Agent      *string     `json:"agent"`
	Model      *string     `json:"model"`
}

type sectionFile struct {
	Agents []string `json:"agents"`
	Agent  string   `json:"agent"` // before several agents
	Model  string   `json:"model"`
}

func (s sectionFile) config() EngineConfig {
	agents := s.Agents
	if len(agents) == 0 && s.Agent != "" {
		agents = []string{s.Agent}
	}
	return EngineConfig{Agents: CleanAgents(agents), Model: strings.TrimSpace(s.Model)}
}

// CleanAgents trims names and drops empty and repeated ones.
func CleanAgents(names []string) []string {
	if slices.Contains(names, agent.Auto) {
		return []string{agent.Auto} // auto picks on its own
	}
	var out []string
	for _, n := range names {
		if n = strings.TrimSpace(n); n != "" && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

// Load reads the config at path. A missing file yields Default and
// exists=false; missing fields keep their defaults.
func Load(path string) (cfg Config, exists bool, err error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Default(), false, nil
	}
	if err != nil {
		return Default(), false, fmt.Errorf("read config: %w", err)
	}
	var f file
	if err := json.Unmarshal(b, &f); err != nil {
		return Default(), true, fmt.Errorf("parse %s: %w", path, err)
	}
	if f.Agent != nil && len(f.Claude.Agents) == 0 && f.Claude.Agent == "" {
		f.Claude.Agent = *f.Agent
	}
	if f.Model != nil && f.Claude.Model == "" {
		f.Claude.Model = *f.Model
	}
	def := Default()
	cfg = Config{
		Language:   cmp.Or(strings.TrimSpace(f.Language), def.Language),
		Engine:     cmp.Or(strings.TrimSpace(f.Engine), def.Engine),
		MultiAgent: cmp.Or(strings.TrimSpace(f.MultiAgent), def.MultiAgent),
		Claude:     f.Claude.config(),
		Codex:      f.Codex.config(),
	}
	if err := cfg.Validate(); err != nil {
		return Default(), true, fmt.Errorf("%s: %w", path, err)
	}
	return cfg, true, nil
}

// Save writes the config, creating its directory.
func Save(path string, cfg Config) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	cfg.MultiAgent = cmp.Or(cfg.MultiAgent, Default().MultiAgent)
	for _, sec := range []*EngineConfig{&cfg.Claude, &cfg.Codex} {
		if sec.Agents == nil {
			sec.Agents = []string{} // "agents": [] rather than null
		}
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(path, append(b, '\n'))
}

// atomicWrite replaces path in one step, so a crash or a concurrent reader
// never sees a half-written config.
func atomicWrite(path string, b []byte) error {
	// Write through a symlink (e.g. into a dotfiles repo) instead of
	// replacing it.
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
