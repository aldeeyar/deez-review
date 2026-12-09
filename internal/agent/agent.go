// Package agent decides which Claude Code agent reviews and builds the
// matching claude CLI arguments. Without a configured agent, a reviewer
// built into deez-review is passed inline with --agents, so nothing is
// written to ~/.claude.
package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// BuiltinName is the name of the inline agent.
const BuiltinName = "deez-review"

// BuiltinPrompt is the built-in reviewer's system prompt; Codex gets it at
// the start of the review prompt.
const BuiltinPrompt = `You are a senior engineer reviewing code you did not write. You never edit files, never check out branches and never run commands that change anything.

How to review:
1. Read the change with the git commands you are given (git diff, git log, git show).
2. For each changed function, open its callers and tests to judge the change in context.
3. Look for real problems: bugs, missed edge cases, error handling, concurrency issues, resource leaks, security issues, broken contracts, and changes that do not match the task description when one is given.

Report only real problems, most severe first, each as:
- **[high|medium|low]** ` + "`file:line`" + ` — what is wrong, and a concrete failure scenario

Skip style nitpicks. If you find nothing significant, say so and list what you checked. When asked follow-up questions about your review, answer them directly and check the code again if needed.`

// Spec says which agent to run.
type Spec struct {
	Name   string // value for --agent
	Inline string // JSON for --agents; "" for agents defined in files
}

// Resolve returns the configured agent, or the built-in one for "".
func Resolve(configured string) Spec {
	if configured = strings.TrimSpace(configured); configured != "" {
		return Spec{Name: configured}
	}
	return Spec{Name: BuiltinName, Inline: builtinJSON()}
}

// IsBuiltin reports whether this is the built-in agent.
func (s Spec) IsBuiltin() bool { return s.Inline != "" }

// Args are the claude CLI arguments that select this agent. They must be
// passed on every call, including --resume: inline definitions are not
// stored in the session.
func (s Spec) Args() []string {
	if s.Inline != "" {
		return []string{"--agents", s.Inline, "--agent", s.Name}
	}
	return []string{"--agent", s.Name}
}

func builtinJSON() string { return inlineJSON(BuiltinPrompt) }

// inlineJSON defines the inline reviewer with prompt. Whatever agents the
// prompt comes from, it gets only read-only tools.
func inlineJSON(prompt string) string {
	b, err := json.Marshal(map[string]any{
		BuiltinName: map[string]any{
			"description": "Reviews a git branch for real bugs, missed edge cases and mismatches with the task. Read-only.",
			"prompt":      prompt,
			"tools":       []string{"Read", "Grep", "Glob", "Bash"},
		},
	})
	if err != nil {
		panic(err) // strings only; cannot fail
	}
	return string(b)
}

// Strategies for several agents.
const (
	// StrategyMerge combines the agents into one reviewer: one run, one report.
	StrategyMerge = "merge"
	// StrategyParallel runs each agent on its own and joins their reports.
	StrategyParallel = "parallel"
)

// Strategies are the valid strategies; the first is the default.
var Strategies = []string{StrategyMerge, StrategyParallel}

// Def is an agent's name and system prompt.
type Def struct {
	Name   string
	Prompt string
}

// Load returns an agent's prompt: the built-in reviewer ("" or
// BuiltinName), a bundled one, or a file in ~/.claude/agents or the
// repository's .claude/agents. Plugin agents have no file to read.
func Load(name, home, repo string) (Def, error) {
	switch {
	case name == "" || name == BuiltinName:
		return Def{Name: BuiltinName, Prompt: BuiltinPrompt}, nil
	case IsCatalog(name):
		p, _ := catalogPrompt(name)
		return Def{Name: name, Prompt: p}, nil
	}
	p, err := Instructions(name, home, repo)
	if err != nil {
		return Def{}, err
	}
	return Def{Name: name, Prompt: p}, nil
}

// scopeNote keeps third-party prompts to the change being reviewed: their
// own workflows ask for "git diff" of the working tree, linters or tests.
const scopeNote = "What to review and how to get the diff come from the user's message: review exactly that change, " +
	"and ignore any instructions below about which diff to read, which commands to run or fixing code. " +
	"Only reading files and git diff, git log, git show and git grep are available: skip any step that builds, lints, tests or uses other tools, " +
	"and do not mention that you skipped it. Other agents, skills, rules or commands the instructions below refer to are not available; " +
	"do the review yourself. " +
	"You never edit files, never check out branches and never run commands that change anything."

// Merge joins agents' prompts into one reviewer's prompt. The built-in
// reviewer's prompt is used as is; any other gets a note on scope.
func Merge(defs []Def) string {
	if len(defs) == 1 && defs[0].Name == BuiltinName {
		return defs[0].Prompt
	}
	var b strings.Builder
	if len(defs) == 1 {
		return scopeNote + "\n\n" + defs[0].Prompt
	}
	b.WriteString("You are a code reviewer who combines the roles of the reviewers below. ")
	b.WriteString("Apply each role's checklist to the change, but write a single report: merge duplicate findings and order them by severity. ")
	b.WriteString(scopeNote)
	for _, d := range defs {
		fmt.Fprintf(&b, "\n\n=== Reviewer role: %s ===\n\n%s", d.Name, d.Prompt)
	}
	return b.String()
}

// LoadAll loads every agent in names ("" for none = the built-in one).
func LoadAll(names []string, home, repo string) ([]Def, error) {
	if len(names) == 0 {
		names = []string{""}
	}
	defs := make([]Def, 0, len(names))
	for _, n := range names {
		d, err := Load(n, home, repo)
		if err != nil {
			return nil, err
		}
		defs = append(defs, d)
	}
	return defs, nil
}

// SpecFor is the claude agent for names. A single agent defined in a file
// or a plugin runs as itself (--agent name, with its own tools); anything
// else (none, bundled ones, several merged) runs as the inline reviewer.
func SpecFor(names []string, home, repo string) (Spec, error) {
	if len(names) == 1 && names[0] != BuiltinName && !IsCatalog(names[0]) {
		return Spec{Name: names[0]}, nil
	}
	defs, err := LoadAll(names, home, repo)
	if err != nil {
		return Resolve(""), err
	}
	return Spec{Name: BuiltinName, Inline: inlineJSON(Merge(defs))}, nil
}

// InstructionsFor is the reviewer prompt for engines without agents
// (codex): the merged prompts of names, "" for the built-in reviewer.
func InstructionsFor(names []string, home, repo string) (string, error) {
	if len(names) == 0 {
		return "", nil
	}
	defs, err := LoadAll(names, home, repo)
	if err != nil {
		return "", err
	}
	return Merge(defs), nil
}

// Check reports the first agent in names that cannot be used. With
// filesOnly (codex, or several agents merged) every agent must be
// readable; a single claude agent may also be a plugin.
func Check(names []string, filesOnly bool, home, repo string) (bad string, err error) {
	if IsAuto(names) {
		return "", nil // picks bundled agents only
	}
	if !filesOnly && len(names) == 1 {
		if Exists(names[0], home, repo) || IsCatalog(names[0]) || names[0] == BuiltinName {
			return "", nil
		}
		return names[0], fmt.Errorf("%w: %s", ErrNotFound, names[0])
	}
	for _, n := range names {
		if _, err := Load(n, home, repo); err != nil {
			return n, err
		}
	}
	return "", nil
}

// Exists reports whether a file-defined agent can be found: in the user's
// ~/.claude/agents or in the repository's .claude/agents (subdirectories
// included). An agent matches by its frontmatter `name:` or, failing that,
// by file name. Plugin agents ("plugin:agent") cannot be checked and are
// assumed to exist.
func Exists(name, home, repo string) bool {
	if IsPlugin(name) {
		return true
	}
	_, ok := find(name, home, repo)
	return ok
}

// IsPlugin reports whether name is a plugin agent ("plugin:agent"),
// which has no file to read.
func IsPlugin(name string) bool { return strings.Contains(name, ":") }

// List returns the names of the file-defined agents, sorted and without
// duplicates (a repository agent may shadow a user one).
func List(home, repo string) []string {
	seen := map[string]bool{}
	var names []string
	for _, d := range dirs(home, repo) {
		walk(d, 0, func(_, name string) bool {
			if !seen[name] {
				seen[name] = true
				names = append(names, name)
			}
			return false
		})
	}
	slices.Sort(names)
	return names
}

// Errors from Instructions.
var (
	ErrNotFound      = errors.New("agent not found")
	ErrPluginAgent   = errors.New("plugin agents have no file to read")
	ErrEmptyAgentDef = errors.New("agent file has no instructions")
)

// Instructions returns an agent file's body (its system prompt) without
// the frontmatter. Engines without agents (Codex) use it as the reviewer's
// instructions. The repository's agent wins over the user's one.
func Instructions(name, home, repo string) (string, error) {
	if IsPlugin(name) {
		return "", fmt.Errorf("%w: %s", ErrPluginAgent, name)
	}
	path, ok := find(name, home, repo)
	if !ok {
		return "", fmt.Errorf("%w: %s", ErrNotFound, name)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	body := strings.TrimSpace(stripFrontmatter(string(b)))
	if body == "" {
		return "", fmt.Errorf("%w: %s", ErrEmptyAgentDef, path)
	}
	return body, nil
}

// dirs are the agent directories, the repository's first.
func dirs(home, repo string) []string {
	var ds []string
	if repo != "" {
		ds = append(ds, filepath.Join(repo, ".claude", "agents"))
	}
	if home != "" {
		ds = append(ds, filepath.Join(home, ".claude", "agents"))
	}
	return ds
}

func find(name, home, repo string) (string, bool) {
	var found string
	for _, d := range dirs(home, repo) {
		if walk(d, 0, func(path, n string) bool {
			if n == name {
				found = path
				return true
			}
			return false
		}) {
			return found, true
		}
	}
	return "", false
}

// maxDepth bounds the search and stops symlink loops.
const maxDepth = 8

// walk calls fn for every agent file in dir and its subdirectories,
// following symlinks (dotfile managers often make ~/.claude/agents or its
// entries symlinks). It stops and returns true when fn returns true.
func walk(dir string, depth int, fn func(path, name string) bool) bool {
	if depth > maxDepth {
		return false
	}
	entries, err := os.ReadDir(dir) // follows a symlinked dir itself
	if err != nil {
		return false
	}
	for _, e := range entries {
		path := filepath.Join(dir, e.Name())
		info, err := os.Stat(path) // follows symlinked entries
		if err != nil {
			continue
		}
		if info.IsDir() {
			if walk(path, depth+1, fn) {
				return true
			}
			continue
		}
		if filepath.Ext(path) == ".md" && fn(path, agentName(path)) {
			return true
		}
	}
	return false
}

// stripFrontmatter drops a leading YAML block between "---" lines.
func stripFrontmatter(text string) string {
	text = strings.TrimPrefix(text, "\uFEFF")
	lines := strings.Split(text, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return text
	}
	for i, l := range lines[1:] {
		if strings.TrimRight(l, " \t\r") == "---" {
			return strings.Join(lines[i+2:], "\n")
		}
	}
	return text // unterminated: not frontmatter
}

// agentName reads `name:` from the file's YAML frontmatter, falling back
// to the file name without extension.
func agentName(path string) string {
	fallback := strings.TrimSuffix(filepath.Base(path), ".md")
	b, err := os.ReadFile(path)
	if err != nil {
		return fallback
	}
	text := strings.TrimPrefix(string(b), "\uFEFF") // UTF-8 BOM
	lines := strings.Split(text, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return fallback
	}
	for _, l := range lines[1:] {
		l = strings.TrimRight(l, " \t\r")
		if l == "---" {
			break
		}
		// Top-level key only: an indented name: belongs to a nested map.
		if v, ok := strings.CutPrefix(l, "name:"); ok {
			if v = strings.Trim(strings.TrimSpace(v), `"'`); v != "" {
				return v
			}
		}
	}
	return fallback
}
