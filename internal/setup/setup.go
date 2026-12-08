// Package setup checks the environment and prepares directories and the
// config. It runs on the first start (no config file yet) and on
// `deez-review doctor`; it is idempotent.
package setup

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/aldeeyar/deez-review/internal/agent"
	"github.com/aldeeyar/deez-review/internal/config"
	"github.com/aldeeyar/deez-review/internal/engine"
	"github.com/aldeeyar/deez-review/internal/store"
)

// Status of one check.
type Status int

const (
	OK Status = iota
	Warn
	Fail
)

// CheckID names a check; the UI turns it into text.
type CheckID string

const (
	CheckClaude  CheckID = "claude"
	CheckCodex   CheckID = "codex"
	CheckGit     CheckID = "git"
	CheckGH      CheckID = "gh"
	CheckDirs    CheckID = "dirs"
	CheckMigrate CheckID = "migrate"
	CheckConfig  CheckID = "config"
	CheckAgent   CheckID = "agent"
	CheckPath    CheckID = "path"
)

// DetectedAgent is picked up automatically on first run if it exists.
const DetectedAgent = "code-reviewer"

// Check is one result line. Arg is the detail for the message
// (a version, a path, an error text...).
type Check struct {
	ID     CheckID
	Status Status
	Arg    string
	Arg2   string
	// Created/Detected refine the config and agent messages.
	Created  bool
	Detected bool
}

// Env is everything setup touches, replaceable in tests.
type Env struct {
	LookPath      func(file string) (string, error)
	Output        func(name string, args ...string) (string, error)
	Home          string
	PathList      string // $PATH
	Exe           string // this binary
	ConfigPath    string
	DataDir       string
	LegacyDataDir string // pre-rename history (~/.local/share/review)
	Language      string // used when creating the config; "" = default
	Engine        string // --engine: the CLI to require, and the new config's engine
}

// DefaultEnv is the real environment.
func DefaultEnv() (Env, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Env{}, err
	}
	cfgPath, err := config.Path()
	if err != nil {
		return Env{}, err
	}
	data, err := config.DataDir()
	if err != nil {
		return Env{}, err
	}
	legacy := filepath.Join(filepath.Dir(data), "review")
	exe, _ := os.Executable()
	return Env{
		LookPath: exec.LookPath,
		Output: func(name string, args ...string) (string, error) {
			out, err := exec.Command(name, args...).Output()
			return strings.TrimSpace(string(out)), err
		},
		Home:          home,
		PathList:      os.Getenv("PATH"),
		Exe:           exe,
		ConfigPath:    cfgPath,
		DataDir:       data,
		LegacyDataDir: legacy,
	}, nil
}

// EngineAvailable is the quick check done on every start: is the CLI of
// engine name (its binary has the same name) in PATH?
func EngineAvailable(env Env, name string) bool {
	_, err := env.LookPath(engine.Or(name))
	return err == nil
}

// checkIDs maps an engine to its check.
var checkIDs = map[string]CheckID{engine.Claude: CheckClaude, engine.Codex: CheckCodex}

// engineCheck runs `<engine> --version`.
func engineCheck(env Env, name string) Check {
	id := checkIDs[name]
	if _, err := env.LookPath(name); err != nil {
		return Check{ID: id, Status: Fail}
	}
	v, err := env.Output(name, "--version")
	if err != nil {
		return Check{ID: id, Status: Fail, Arg: err.Error()}
	}
	return Check{ID: id, Status: OK, Arg: firstLine(v)}
}

// Doctor runs all checks, creating directories and the config as needed.
// ok is false if any check failed.
func Doctor(env Env) (cfg config.Config, checks []Check, ok bool) {
	add := func(c Check) { checks = append(checks, c) }

	cfg, exists, cfgErr := config.Load(env.ConfigPath)

	// 1. CLIs. The selected engine's is required; the other one is only
	// reported when installed. A new config picks codex if it is the
	// only one installed.
	results := map[string]Check{}
	for _, name := range engine.Names {
		results[name] = engineCheck(env, name)
	}
	required := cfg.Engine
	switch {
	case env.Engine != "":
		required = env.Engine
		if !exists && cfgErr == nil {
			cfg.Engine = env.Engine
		}
	case !exists && cfgErr == nil && results[engine.Claude].Status != OK && results[engine.Codex].Status == OK:
		cfg.Engine, required = engine.Codex, engine.Codex
	}
	add(results[required])
	for _, name := range engine.Names {
		if name != required && results[name].Status == OK {
			add(results[name])
		}
	}

	// 2. git.
	if _, err := env.LookPath("git"); err != nil {
		add(Check{ID: CheckGit, Status: Fail})
	} else {
		add(Check{ID: CheckGit, Status: OK})
	}

	// gh is optional: it adds a PR's base branch and description.
	if _, err := env.LookPath("gh"); err != nil {
		add(Check{ID: CheckGH, Status: Warn})
	} else if v, err := env.Output("gh", "--version"); err == nil {
		add(Check{ID: CheckGH, Status: OK, Arg: firstLine(v)})
	} else {
		add(Check{ID: CheckGH, Status: Warn})
	}

	// 3. Directories, moving the history from the old name first.
	if moved, err := migrate(env.LegacyDataDir, env.DataDir); err != nil {
		add(Check{ID: CheckMigrate, Status: Warn, Arg: err.Error()})
	} else if moved {
		add(Check{ID: CheckMigrate, Status: OK, Arg: env.LegacyDataDir, Arg2: env.DataDir})
	}
	cfgDir := filepath.Dir(env.ConfigPath)
	if err := errors.Join(os.MkdirAll(cfgDir, 0o755), os.MkdirAll(env.DataDir, 0o700)); err != nil {
		add(Check{ID: CheckDirs, Status: Fail, Arg: err.Error()})
	} else {
		add(Check{ID: CheckDirs, Status: OK, Arg: cfgDir, Arg2: env.DataDir})
	}

	// 4. Config. It is written only when everything above passed: its
	// absence is what makes the next start run these checks again.
	failed := slices.ContainsFunc(checks, func(c Check) bool { return c.Status == Fail })
	switch {
	case cfgErr != nil:
		add(Check{ID: CheckConfig, Status: Fail, Arg: cfgErr.Error()})
	case exists:
		add(Check{ID: CheckConfig, Status: OK, Arg: env.ConfigPath})
	case failed:
		if env.Language != "" {
			cfg.Language = env.Language
		}
	default:
		detected := false
		if env.Language != "" {
			cfg.Language = env.Language
		}
		if cfg.Engine == engine.Claude && agent.Exists(DetectedAgent, env.Home, "") {
			cfg.Claude.Agents, detected = []string{DetectedAgent}, true
		}
		if err := config.Save(env.ConfigPath, cfg); err != nil {
			add(Check{ID: CheckConfig, Status: Fail, Arg: err.Error()})
		} else {
			add(Check{ID: CheckConfig, Status: OK, Arg: env.ConfigPath, Created: true})
			if detected {
				add(Check{ID: CheckAgent, Status: OK, Arg: DetectedAgent, Detected: true})
			}
		}
	}

	// 5. Agents (unless just detected above). Codex and merged agents
	// read agent files, so a plugin agent works only alone with Claude.
	if !slices.ContainsFunc(checks, func(c Check) bool { return c.ID == CheckAgent }) {
		names := cfg.Agents()
		filesOnly := cfg.Engine == engine.Codex || len(names) > 1
		switch bad, _ := agent.Check(names, filesOnly, env.Home, ""); {
		case len(names) == 0:
			add(Check{ID: CheckAgent, Status: OK})
		case bad != "":
			add(Check{ID: CheckAgent, Status: Warn, Arg: bad})
		default:
			add(Check{ID: CheckAgent, Status: OK, Arg: strings.Join(names, ", ")})
		}
	}

	// 6. Is this binary reachable from PATH?
	if env.Exe != "" && !isTempBuild(env.Exe) && !reachable(env) {
		add(Check{ID: CheckPath, Status: Warn, Arg: filepath.Dir(env.Exe)})
	}

	ok = !slices.ContainsFunc(checks, func(c Check) bool { return c.Status == Fail })
	return cfg, checks, ok
}

// migrate renames the old data dir to the new one if only the old exists,
// it holds nothing but reviews, and none of them is still running.
func migrate(from, to string) (bool, error) {
	if from == "" || from == to {
		return false, nil
	}
	if _, err := os.Stat(from); err != nil {
		return false, nil // nothing to move
	}
	if _, err := os.Stat(to); err == nil {
		return false, nil // new dir already in use; leave both alone
	}
	if err := checkLegacyHistory(from); err != nil {
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return false, err
	}
	if err := os.Rename(from, to); err != nil {
		return false, fmt.Errorf("move %s to %s: %w", from, to, err)
	}
	return true, nil
}

// checkLegacyHistory makes sure dir is the old tool's history: only review
// directories with meta.json ("review" is a generic name another tool may
// use), and no review whose worker still writes there.
func checkLegacyHistory(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	st := store.New(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue // .DS_Store and the like
		}
		if !e.IsDir() {
			return fmt.Errorf("%s does not look like review history (unexpected %s)", dir, e.Name())
		}
		if _, err := os.Stat(filepath.Join(dir, e.Name(), "meta.json")); err != nil {
			return fmt.Errorf("%s does not look like review history (%s has no meta.json)", dir, e.Name())
		}
		if _, running := st.WorkerPID(e.Name()); running {
			return fmt.Errorf("review %s is still running; run deez-review doctor again when it finishes", e.Name())
		}
	}
	return nil
}

// reachable reports whether running this binary's name from PATH finds
// this binary (directly or through a symlink).
func reachable(env Env) bool {
	if inPath(filepath.Dir(env.Exe), env.PathList) {
		return true
	}
	found, err := env.LookPath(filepath.Base(env.Exe))
	if err != nil {
		return false
	}
	a, errA := filepath.EvalSymlinks(found)
	b, errB := filepath.EvalSymlinks(env.Exe)
	return errA == nil && errB == nil && a == b
}

func inPath(dir, pathList string) bool {
	clean := filepath.Clean(dir)
	for _, p := range filepath.SplitList(pathList) {
		if p != "" && filepath.Clean(p) == clean {
			return true
		}
	}
	return false
}

// isTempBuild is true for `go run` binaries, which are never in PATH.
func isTempBuild(exe string) bool {
	return strings.Contains(exe, string(filepath.Separator)+"go-build")
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	return strings.TrimSpace(s)
}
