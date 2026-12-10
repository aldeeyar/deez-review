// Command deez-review reviews git branches with Claude Code or Codex and
// lets you ask follow-up questions about each review.
//
//	deez-review                               open the TUI
//	deez-review [-m model] <branch|PR link> [base]   review a branch or pull request, print the report
//	deez-review ask <id> <question>           ask about a saved review
//	deez-review doctor                        check the environment
//	deez-review version                       print the version
//	deez-review worker <id>                   internal: run a review in the background
//
// Global flags: --lang en|ru and --engine claude|codex override the config
// for one run.
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"

	"golang.org/x/term"

	"github.com/aldeeyar/deez-review/internal/agent"
	"github.com/aldeeyar/deez-review/internal/claude"
	"github.com/aldeeyar/deez-review/internal/codex"
	"github.com/aldeeyar/deez-review/internal/config"
	"github.com/aldeeyar/deez-review/internal/engine"
	"github.com/aldeeyar/deez-review/internal/i18n"
	"github.com/aldeeyar/deez-review/internal/runner"
	"github.com/aldeeyar/deez-review/internal/setup"
	"github.com/aldeeyar/deez-review/internal/store"
	"github.com/aldeeyar/deez-review/internal/tui"
)

// version is set at release builds with -ldflags "-X main.version=...".
var version = ""

const usage = `usage:
  deez-review                                      open the TUI
  deez-review [-m model] <branch|PR link> [base]   review a branch or a pull request (by its link) and print the report
  deez-review ask <id> <question>                  ask a follow-up question about a saved review
  deez-review doctor                               check the environment and create the config
  deez-review version                              print the version

flags:
  -m, --model   model name, e.g. opus or sonnet for Claude
                (default: the engine's model in the config, else the agent's)
  --engine      claude or codex (default: "engine" in the config)
  --lang        en, ru or nl (default: "language" in the config)

settings: press s in the TUI, or edit %s`

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "deez-review:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	lang, args, err := extractFlag(args, "lang", config.Languages)
	if err != nil {
		return err
	}
	engineName, args, err := extractFlag(args, "engine", engine.Names)
	if err != nil {
		return err
	}
	env, err := setup.DefaultEnv()
	if err != nil {
		return err
	}
	env.Language = lang
	env.Engine = engineName

	sub := ""
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "version", "--version":
		fmt.Fprintln(stdout, buildVersion())
		return nil
	case "-h", "--help", "help":
		fmt.Fprintf(stderr, usage+"\n", env.ConfigPath)
		return nil
	case "doctor":
		_, ok := doctor(env, stdout, false)
		if !ok {
			return errors.New("environment check failed")
		}
		return nil
	}

	// First-run output goes to stderr so `deez-review x > report.md`
	// keeps a clean report.
	cfg, firstRun, err := loadConfig(env, engineName, stderr, sub)
	if err != nil {
		return err
	}
	if firstRun && sub == "" {
		waitForEnter(i18n.For(cfg.Language), stderr) // the TUI would hide the setup output
	}
	saved := cfg // what the settings screen edits, without one-off flags
	if lang != "" {
		cfg.Language = lang
	}
	if engineName != "" {
		cfg.Engine = engineName
	}
	s := i18n.For(cfg.Language)
	r := &runner.Runner{
		Store:   store.New(env.DataDir),
		Engines: map[string]engine.Engine{engine.Claude: claude.New(), engine.Codex: codex.New()},
	}
	applyConfig(r, cfg, env)

	switch sub {
	case "":
		exe, err := os.Executable()
		if err != nil {
			return fmt.Errorf("locate own binary: %w", err)
		}
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		settings := tui.Settings{
			Config: cfg,
			Saved:  saved,
			Path:   env.ConfigPath,
			Save: func(c config.Config) error {
				if err := config.Save(env.ConfigPath, c); err != nil {
					return err
				}
				applyConfig(r, c, env)
				return nil
			},
		}
		return translate(s, tui.Run(r, s, exe, cwd, settings))

	case "worker":
		if len(args) != 2 {
			return errors.New("usage: deez-review worker <id>")
		}
		// Deleting a running review in the TUI sends SIGTERM.
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		_, err := r.Run(ctx, args[1])
		return err

	case "ask":
		if len(args) != 3 {
			return errors.New("usage: deez-review ask <id> <question>")
		}
		answer, err := r.Ask(context.Background(), args[1], args[2])
		if err != nil {
			return translate(s, err)
		}
		fmt.Fprintln(stdout, answer)
		return nil

	default:
		model, pos, err := parseReviewArgs(args)
		if err != nil {
			fmt.Fprintf(stderr, usage+"\n", env.ConfigPath)
			return err
		}
		if model == "" {
			model = cfg.Model()
		}
		return translate(s, runForeground(r, s, model, pos, stdout, stderr))
	}
}

// loadConfig runs the first-run setup when there is no config yet, and
// otherwise checks that the engine's CLI is installed (engineName overrides
// the configured engine). The config is returned as stored: one-off flags
// are applied by the caller.
func loadConfig(env setup.Env, engineName string, out io.Writer, sub string) (cfg config.Config, firstRun bool, err error) {
	cfg, exists, err := config.Load(env.ConfigPath)
	if err != nil {
		return cfg, false, err
	}
	if !exists && sub != "worker" {
		cfg, ok := doctor(env, out, true)
		if !ok {
			return cfg, true, errors.New("environment check failed")
		}
		return cfg, true, nil
	}
	if sub == "worker" || sub == "ask" {
		// These continue a saved review with its own engine, which may
		// differ from the configured one; a missing CLI fails when run.
		return cfg, false, nil
	}
	name := cfg.Engine
	if engineName != "" {
		name = engineName
	}
	if !setup.EngineAvailable(env, name) {
		s := i18n.For(cfg.Language)
		missing := s.ClaudeMissing
		if name == engine.Codex {
			missing = s.CodexMissing
		}
		return cfg, false, fmt.Errorf("%s (%s)", missing, s.ClaudeMissingRunHint)
	}
	return cfg, false, nil
}

// waitForEnter pauses before the TUI takes over the screen, if a person is
// at the terminal.
func waitForEnter(s *i18n.Strings, out io.Writer) {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return
	}
	fmt.Fprint(out, s.PressEnter)
	_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
}

// applyConfig sets what new reviews use; the TUI calls it again when the
// settings change.
func applyConfig(r *runner.Runner, cfg config.Config, env setup.Env) {
	s := i18n.For(cfg.Language)
	names := cfg.Agents()
	r.Engine = cfg.Engine
	r.ReportLanguage = s.ReportLanguage
	r.Agents = names
	r.Strategy = cfg.MultiAgent
	r.RepoDirs = cfg.RepoDirs
	r.ClonesDir = filepath.Join(env.DataDir, "repos")
	r.Home = env.Home
	r.CheckAgent = func(repo, eng string, names []string) error {
		// Codex and merged agents read agent files; a plugin agent has
		// none and works only alone with Claude.
		filesOnly := engine.Or(eng) == engine.Codex || len(names) > 1
		bad, err := agent.Check(names, filesOnly, env.Home, repo)
		switch {
		case errors.Is(err, agent.ErrNotFound):
			return fmt.Errorf(s.AgentMissingRunErrF, bad, repo, env.ConfigPath)
		case errors.Is(err, agent.ErrPluginAgent):
			return fmt.Errorf(s.AgentUnusableF, bad, err)
		case err != nil:
			return fmt.Errorf("%s: %w", bad, err)
		}
		return nil
	}
}

// doctor prints the environment checks and returns the resulting config.
func doctor(env setup.Env, out io.Writer, firstRun bool) (config.Config, bool) {
	cfg, checks, ok := setup.Doctor(env)
	lang := cfg.Language
	if env.Language != "" {
		lang = env.Language
	}
	s := i18n.For(lang)
	if firstRun {
		fmt.Fprintln(out, s.DoctorFirstRun)
	}
	for _, c := range checks {
		mark := "✓"
		switch c.Status {
		case setup.Warn:
			mark = "!"
		case setup.Fail:
			mark = "✗"
		}
		fmt.Fprintf(out, "  %s %s\n", mark, checkText(s, c))
	}
	if ok {
		fmt.Fprintln(out, s.DoctorOK)
	} else {
		fmt.Fprintln(out, s.DoctorFailed)
	}
	if firstRun {
		fmt.Fprintln(out)
	}
	return cfg, ok
}

func checkText(s *i18n.Strings, c setup.Check) string {
	switch c.ID {
	case setup.CheckClaude:
		if c.Status == setup.OK {
			return fmt.Sprintf(s.ClaudeOKF, c.Arg)
		}
		if c.Arg != "" {
			return s.ClaudeMissing + " (" + c.Arg + ")"
		}
		return s.ClaudeMissing
	case setup.CheckCodex:
		if c.Status == setup.OK {
			return fmt.Sprintf(s.CodexOKF, c.Arg)
		}
		if c.Arg != "" {
			return s.CodexMissing + " (" + c.Arg + ")"
		}
		return s.CodexMissing
	case setup.CheckGH:
		if c.Status == setup.OK {
			return fmt.Sprintf(s.GHOKF, c.Arg)
		}
		return s.GHMissing
	case setup.CheckGit:
		if c.Status == setup.OK {
			return s.GitOK
		}
		return s.GitMissing
	case setup.CheckDirs:
		if c.Status == setup.OK {
			return fmt.Sprintf(s.DirsOKF, c.Arg, c.Arg2)
		}
		return fmt.Sprintf(s.DirsErrF, c.Arg)
	case setup.CheckMigrate:
		if c.Status == setup.OK {
			return fmt.Sprintf(s.MigratedF, c.Arg, c.Arg2)
		}
		return fmt.Sprintf(s.MigrateSkippedF, c.Arg)
	case setup.CheckConfig:
		switch {
		case c.Status != setup.OK:
			return fmt.Sprintf(s.ConfigErrF, c.Arg)
		case c.Created:
			return fmt.Sprintf(s.ConfigCreatedF, c.Arg)
		default:
			return fmt.Sprintf(s.ConfigExistsF, c.Arg)
		}
	case setup.CheckAgent:
		switch {
		case c.Detected:
			return fmt.Sprintf(s.AgentDetectedF, c.Arg)
		case c.Status != setup.OK:
			return fmt.Sprintf(s.AgentMissingF, c.Arg)
		case c.Arg == "":
			return s.AgentBuiltin
		default:
			return fmt.Sprintf(s.AgentOKF, c.Arg)
		}
	case setup.CheckPath:
		return fmt.Sprintf(s.PathWarnF, c.Arg)
	}
	return string(c.ID)
}

func runForeground(r *runner.Runner, s *i18n.Strings, model string, args []string, stdout, stderr io.Writer) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	base := ""
	if len(args) == 2 {
		base = args[1]
	}
	m, err := r.Create(runner.NewReview{Repo: cwd, Branch: args[0], Base: base, Model: model})
	if err != nil {
		return err
	}
	modelName := m.Model
	switch {
	case modelName != "":
	case m.Engine == engine.Codex:
		modelName = s.ModelDefault
	default:
		modelName = s.ModelFromAgent
	}
	fmt.Fprintf(stderr, s.CLIStartingF, m.Branch, m.Base, m.Engine, modelName, m.ID)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if _, err := r.Run(ctx, m.ID); err != nil {
		return err
	}
	report, err := r.Store.Report(m.ID)
	if err != nil {
		return err
	}
	fmt.Fprintln(stdout, report)
	return nil
}

func translate(s *i18n.Strings, err error) error {
	if err == nil {
		return nil
	}
	return errors.New(s.Error(err))
}

// extractFlag pulls --name/-name (anywhere) out of args and checks its
// value against allowed.
func extractFlag(args []string, name string, allowed []string) (string, []string, error) {
	var value string
	rest := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-"+name || a == "--"+name:
			if i+1 >= len(args) {
				return "", nil, fmt.Errorf("%s needs a value (%s)", a, strings.Join(allowed, ", "))
			}
			i++
			value = args[i]
		case strings.HasPrefix(a, "-"+name+"=") || strings.HasPrefix(a, "--"+name+"="):
			_, value, _ = strings.Cut(a, "=")
		default:
			rest = append(rest, a)
			continue
		}
		if !slices.Contains(allowed, value) {
			return "", nil, fmt.Errorf("%s %q is not supported (use %s)", name, value, strings.Join(allowed, ", "))
		}
	}
	return value, rest, nil
}

// parseReviewArgs pulls -m/--model (before or after the branch) out of args
// and returns the model and the positional arguments: branch [base].
func parseReviewArgs(args []string) (model string, pos []string, err error) {
	seen := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-m" || a == "-model" || a == "--model":
			if i+1 >= len(args) {
				return "", nil, fmt.Errorf("%s needs a model name", a)
			}
			i++
			model, seen = args[i], true
		case strings.HasPrefix(a, "-m=") || strings.HasPrefix(a, "-model=") || strings.HasPrefix(a, "--model="):
			_, model, _ = strings.Cut(a, "=")
			seen = true
		case strings.HasPrefix(a, "-"):
			return "", nil, fmt.Errorf("unknown flag %s", a)
		default:
			pos = append(pos, a)
		}
	}
	if len(pos) == 0 || len(pos) > 2 {
		return "", nil, errors.New("need <branch|PR link> [base]")
	}
	if seen && strings.TrimSpace(model) == "" {
		return "", nil, errors.New("empty model name")
	}
	return model, pos, nil
}

// buildVersion prefers the release version, then the module version
// recorded by `go install ...@vX`, then "dev".
func buildVersion() string {
	if version != "" {
		return version
	}
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		return bi.Main.Version
	}
	return "dev"
}
