// Package engine is what the runner needs from a coding agent CLI
// (Claude Code or Codex): start a review session and continue it.
package engine

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/aldeeyar/deez-review/internal/agent"
)

// Engine names.
const (
	Claude = "claude"
	Codex  = "codex"
)

// Names are the supported engines; the first is the default.
var Names = []string{Claude, Codex}

// ErrSessionNotFound means Resume pointed at a session the CLI no longer has.
var ErrSessionNotFound = errors.New("session not found")

// Request is one call.
type Request struct {
	Dir       string     // repository; sessions are tied to it
	SessionID string     // new session ID for Start (claude), existing one for Resume
	Agent     agent.Spec // reviewing agent (claude)
	// Instructions are the reviewer's system prompt for engines without
	// agents (codex): an agent file's body; "" = the built-in reviewer.
	Instructions string
	Model        string // "" keeps the default model
	Prompt       string
	// Untrusted means Dir is a repository the user did not clone (a PR's
	// repository deez-review cloned): its project settings and hooks must
	// not be loaded.
	Untrusted bool
}

// Result is the answer and the session it belongs to.
type Result struct {
	Text      string
	SessionID string
}

// Engine runs prompts in resumable sessions.
type Engine interface {
	Start(ctx context.Context, req Request) (Result, error)
	// Resume continues req.SessionID; ErrSessionNotFound if it is gone.
	Resume(ctx context.Context, req Request) (Result, error)
}

// Valid reports whether name is a supported engine.
func Valid(name string) bool { return slices.Contains(Names, name) }

// Or returns name, or the default engine for "".
func Or(name string) string {
	if name = strings.TrimSpace(name); name != "" {
		return name
	}
	return Names[0]
}
