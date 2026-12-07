// Package agent decides which Claude Code agent reviews and builds the
// matching claude CLI arguments. Without a configured agent, a reviewer
// built into deez-review is passed inline with --agents, so nothing is
// written to ~/.claude.
package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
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

func builtinJSON() string {
	b, err := json.Marshal(map[string]any{
		BuiltinName: map[string]any{
			"description": "Reviews a git branch for real bugs, missed edge cases and mismatches with the task. Read-only.",
			"prompt":      BuiltinPrompt,
			"tools":       []string{"Read", "Grep", "Glob", "Bash"},
		},
	})
	if err != nil {
		panic(err) // static data; cannot fail
	}
	return string(b)
}

// Exists reports whether a file-defined agent can be found: in the user's
// ~/.claude/agents or in the repository's .claude/agents (subdirectories
// included). An agent matches by its frontmatter `name:` or, failing that,
// by file name. Plugin agents ("plugin:agent") cannot be checked and are
// assumed to exist.
func Exists(name, home, repo string) bool {
	if strings.Contains(name, ":") {
		return true
	}
	var dirs []string
	if home != "" {
		dirs = append(dirs, filepath.Join(home, ".claude", "agents"))
	}
	if repo != "" {
		dirs = append(dirs, filepath.Join(repo, ".claude", "agents"))
	}
	for _, d := range dirs {
		if findAgent(d, name, 0) {
			return true
		}
	}
	return false
}

// maxDepth bounds the search and stops symlink loops.
const maxDepth = 8

// findAgent searches dir and its subdirectories, following symlinks (dotfile
// managers often make ~/.claude/agents or its entries symlinks).
func findAgent(dir, name string, depth int) bool {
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
			if findAgent(path, name, depth+1) {
				return true
			}
			continue
		}
		if filepath.Ext(path) == ".md" && agentName(path) == name {
			return true
		}
	}
	return false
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
