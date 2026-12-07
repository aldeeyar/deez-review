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
)

// AppName names the config and data directories.
const AppName = "deez-review"

// Languages are the supported interface/report languages.
var Languages = []string{"en", "ru"}

// Config is the user configuration.
type Config struct {
	// Language of the interface and of the review report: "en" or "ru".
	Language string `json:"language"`
	// Agent is the Claude Code agent that reviews. "" uses the agent built
	// into deez-review; a name uses that agent from ~/.claude/agents,
	// the repository's .claude/agents, or a plugin ("plugin:agent").
	Agent string `json:"agent"`
	// Model is the default model; "" keeps the agent's own model.
	Model string `json:"model"`
}

// Default returns the configuration used when there is no file.
func Default() Config {
	return Config{Language: "en"}
}

// Validate reports invalid values.
func (c Config) Validate() error {
	if !slices.Contains(Languages, c.Language) {
		return fmt.Errorf("language %q is not supported (use one of %v)", c.Language, Languages)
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

// Load reads the config at path. A missing file yields Default and
// exists=false; missing fields keep their defaults.
func Load(path string) (cfg Config, exists bool, err error) {
	cfg = Default()
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return cfg, false, nil
	}
	if err != nil {
		return cfg, false, fmt.Errorf("read config: %w", err)
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		return Default(), true, fmt.Errorf("parse %s: %w", path, err)
	}
	cfg.Language = strings.TrimSpace(cfg.Language)
	cfg.Agent = strings.TrimSpace(cfg.Agent)
	cfg.Model = strings.TrimSpace(cfg.Model)
	if cfg.Language == "" {
		cfg.Language = Default().Language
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
	return os.WriteFile(path, append(b, '\n'), 0o644)
}
