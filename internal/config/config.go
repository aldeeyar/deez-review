// Package config loads and saves ~/.config/deez-review/config.json.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/aldeeyar/deez-review/internal/engine"
)

// AppName names the config and data directories.
const AppName = "deez-review"

// Languages are the supported interface/report languages.
var Languages = []string{"en", "ru"}

// Config is the user configuration.
type Config struct {
	// Language of the interface and of the review report: "en" or "ru".
	Language string `json:"language"`
	// Engine reviews new branches: "claude" or "codex".
	Engine string       `json:"engine"`
	Claude ClaudeConfig `json:"claude"`
	Codex  CodexConfig  `json:"codex"`
}

// ClaudeConfig are the Claude Code settings.
type ClaudeConfig struct {
	// Agent is the Claude Code agent that reviews. "" uses the agent built
	// into deez-review; a name uses that agent from ~/.claude/agents,
	// the repository's .claude/agents, or a plugin ("plugin:agent").
	Agent string `json:"agent"`
	// Model is the default model; "" keeps the agent's own model.
	Model string `json:"model"`
}

// CodexConfig are the Codex CLI settings.
type CodexConfig struct {
	// Model is the default model; "" keeps codex's configured model.
	Model string `json:"model"`
}

// Default returns the configuration used when there is no file.
func Default() Config {
	return Config{Language: "en", Engine: engine.Claude}
}

// Model is the default model of the selected engine.
func (c Config) Model() string {
	if c.Engine == engine.Codex {
		return c.Codex.Model
	}
	return c.Claude.Model
}

// Agent is the configured Claude Code agent; Codex always uses the
// built-in reviewer.
func (c Config) Agent() string {
	if c.Engine == engine.Codex {
		return ""
	}
	return c.Claude.Agent
}

// Validate reports invalid values.
func (c Config) Validate() error {
	if !slices.Contains(Languages, c.Language) {
		return fmt.Errorf("language %q is not supported (use one of %v)", c.Language, Languages)
	}
	if !engine.Valid(c.Engine) {
		return fmt.Errorf("engine %q is not supported (use one of %v)", c.Engine, engine.Names)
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

// file is the config as stored, including the pre-engine top-level
// agent and model, which now belong to Claude.
type file struct {
	Config
	LegacyAgent *string `json:"agent,omitempty"`
	LegacyModel *string `json:"model,omitempty"`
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
	f := file{Config: Default()}
	if err := json.Unmarshal(b, &f); err != nil {
		return Default(), true, fmt.Errorf("parse %s: %w", path, err)
	}
	cfg = f.Config
	if f.LegacyAgent != nil && cfg.Claude.Agent == "" {
		cfg.Claude.Agent = *f.LegacyAgent
	}
	if f.LegacyModel != nil && cfg.Claude.Model == "" {
		cfg.Claude.Model = *f.LegacyModel
	}
	cfg.Language = strings.TrimSpace(cfg.Language)
	cfg.Engine = strings.TrimSpace(cfg.Engine)
	cfg.Claude.Agent = strings.TrimSpace(cfg.Claude.Agent)
	cfg.Claude.Model = strings.TrimSpace(cfg.Claude.Model)
	cfg.Codex.Model = strings.TrimSpace(cfg.Codex.Model)
	if cfg.Language == "" {
		cfg.Language = Default().Language
	}
	if cfg.Engine == "" {
		cfg.Engine = Default().Engine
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
