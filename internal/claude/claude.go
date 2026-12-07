// Package claude wraps the claude CLI in print mode with a reviewing agent.
package claude

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/aldeeyar/deez-review/internal/agent"
)

// AllowedTools are the read-only tools the reviewer may use without asking.
const AllowedTools = "Read,Grep,Glob,Bash(git diff:*),Bash(git log:*),Bash(git show:*),Bash(git grep:*)"

// ErrSessionNotFound means --resume pointed at a session claude no longer has.
var ErrSessionNotFound = errors.New("claude session not found")

// Result is the part of `claude -p --output-format json` we use.
type Result struct {
	Subtype   string `json:"subtype"`
	IsError   bool   `json:"is_error"`
	Result    string `json:"result"`
	SessionID string `json:"session_id"`
}

type runFunc func(ctx context.Context, dir string, args []string) (stdout, stderr []byte, err error)

// Request is one claude call.
type Request struct {
	Dir       string     // repository; claude sessions are tied to it
	SessionID string     // new session ID for Start, existing one for Resume
	Agent     agent.Spec // reviewing agent
	Model     string     // "" keeps the agent's model
	Prompt    string
}

// Client runs claude.
type Client struct {
	run runFunc
}

// New returns a client that runs the `claude` binary from PATH.
func New() *Client {
	return &Client{run: execRun}
}

// Start runs the prompt in a new session with req.SessionID.
func (c *Client) Start(ctx context.Context, req Request) (Result, error) {
	return c.call(ctx, req, "--session-id")
}

// Resume continues session req.SessionID. It returns ErrSessionNotFound
// when claude has no such session.
func (c *Client) Resume(ctx context.Context, req Request) (Result, error) {
	return c.call(ctx, req, "--resume")
}

// Args builds the claude command line for a request.
func Args(req Request, sessionFlag string) []string {
	args := append([]string{"-p"}, req.Agent.Args()...)
	args = append(args, "--output-format", "json", "--allowedTools", AllowedTools)
	if req.Model != "" {
		args = append(args, "--model", req.Model) // overrides the agent's model
	}
	args = append(args, sessionFlag, req.SessionID)
	return append(args, "--", req.Prompt) // --allowedTools is variadic; end flags before the prompt
}

func (c *Client) call(ctx context.Context, req Request, sessionFlag string) (Result, error) {
	stdout, stderr, runErr := c.run(ctx, req.Dir, Args(req, sessionFlag))
	if runErr != nil && ctx.Err() != nil {
		return Result{}, fmt.Errorf("claude: %w", ctx.Err()) // e.g. deadline exceeded
	}
	return parse(stdout, stderr, runErr)
}

func parse(stdout, stderr []byte, runErr error) (Result, error) {
	combined := string(stdout) + string(stderr)

	var r Result
	if err := json.Unmarshal(bytes.TrimSpace(stdout), &r); err != nil {
		// Only a failed run without a JSON result can mean a missing session;
		// a successful answer may well quote this phrase.
		if runErr != nil && strings.Contains(combined, "No conversation found with session ID") {
			return Result{}, ErrSessionNotFound
		}
		msg := strings.TrimSpace(combined)
		if runErr != nil {
			return Result{}, fmt.Errorf("claude: %w: %s", runErr, msg)
		}
		return Result{}, fmt.Errorf("claude: unexpected output: %s", msg)
	}
	if r.IsError || (r.Subtype != "" && r.Subtype != "success") {
		msg := r.Result
		if msg == "" {
			msg = r.Subtype
		}
		return r, fmt.Errorf("claude: %s", msg)
	}
	if runErr != nil {
		return r, fmt.Errorf("claude: %w", runErr)
	}
	return r, nil
}

func execRun(ctx context.Context, dir string, args []string) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, "claude", args...)
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.Bytes(), stderr.Bytes(), err
}
