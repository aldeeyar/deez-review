// Package codex wraps `codex exec` in a read-only sandbox. Codex has no
// agents, so the reviewer's instructions (the built-in ones or a Claude Code
// agent file's body) go at the start of the first prompt; resumed sessions
// already have them.
package codex

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"

	"github.com/aldeeyar/deez-review/internal/agent"
	"github.com/aldeeyar/deez-review/internal/engine"
)

type runFunc func(ctx context.Context, dir string, args []string) (stdout, stderr []byte, err error)

// Client runs codex.
type Client struct {
	run runFunc
}

// New returns a client that runs the `codex` binary from PATH.
func New() *Client {
	return &Client{run: execRun}
}

// Start runs the prompt in a new session; codex picks the session ID.
func (c *Client) Start(ctx context.Context, req engine.Request) (engine.Result, error) {
	return c.call(ctx, req, StartArgs(req))
}

// Resume continues session req.SessionID.
func (c *Client) Resume(ctx context.Context, req engine.Request) (engine.Result, error) {
	return c.call(ctx, req, ResumeArgs(req))
}

// StartArgs builds `codex exec` arguments for a new session.
func StartArgs(req engine.Request) []string {
	args := []string{"exec", "--json", "-s", "read-only"}
	if req.Model != "" {
		args = append(args, "-m", req.Model)
	}
	instructions := req.Instructions
	if instructions == "" {
		instructions = agent.BuiltinPrompt
	}
	return append(args, "--", instructions+"\n\n---\n\n"+req.Prompt)
}

// ResumeArgs builds `codex exec resume` arguments. resume has no -s flag,
// so the sandbox is set through config.
func ResumeArgs(req engine.Request) []string {
	args := []string{"exec", "resume", "--json", "-c", `sandbox_mode="read-only"`}
	if req.Model != "" {
		args = append(args, "-m", req.Model)
	}
	return append(args, "--", req.SessionID, req.Prompt)
}

func (c *Client) call(ctx context.Context, req engine.Request, args []string) (engine.Result, error) {
	stdout, stderr, runErr := c.run(ctx, req.Dir, args)
	if runErr != nil && ctx.Err() != nil {
		return engine.Result{}, fmt.Errorf("codex: %w", ctx.Err())
	}
	return parse(stdout, stderr, runErr)
}

// event is the part of a `codex exec --json` line we use.
type event struct {
	Type     string `json:"type"`
	ThreadID string `json:"thread_id"`
	Message  string `json:"message"`
	Item     struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"item"`
	Error struct {
		Message string `json:"message"`
	} `json:"error"`
}

func parse(stdout, stderr []byte, runErr error) (engine.Result, error) {
	var res engine.Result
	var failure string
	completed := false
	sc := bufio.NewScanner(bytes.NewReader(stdout))
	sc.Buffer(make([]byte, 0, 64*1024), 64*1024*1024)
	for sc.Scan() {
		var e event
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			continue // not an event line
		}
		switch e.Type {
		case "thread.started":
			res.SessionID = e.ThreadID
		case "item.completed":
			if e.Item.Type == "agent_message" {
				res.Text = e.Item.Text // the last message is the answer
			}
		case "turn.completed":
			completed = true
		case "turn.failed":
			failure = e.Error.Message
		case "error":
			// Also retries ("Reconnecting... 1/5"); fatal only if the turn
			// does not complete.
			if failure == "" {
				failure = e.Message
			}
		}
	}
	if err := sc.Err(); err != nil {
		return res, fmt.Errorf("codex: read events: %w", err)
	}
	if completed && runErr == nil && res.Text != "" {
		failure = "" // the turn recovered from earlier errors
	}

	errText := strings.TrimSpace(string(stderr))
	switch {
	case runErr != nil && strings.Contains(errText, "no rollout found"):
		return engine.Result{}, engine.ErrSessionNotFound
	case failure != "":
		return res, fmt.Errorf("codex: %s", failure)
	case runErr != nil:
		return res, fmt.Errorf("codex: %w: %s", runErr, lastLines(errText, 5))
	case res.Text == "":
		return res, fmt.Errorf("codex: no answer: %s", lastLines(errText, 5))
	}
	return res, nil
}

// lastLines keeps the end of codex's stderr, where the error is.
func lastLines(s string, n int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

func execRun(ctx context.Context, dir string, args []string) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, "codex", args...)
	cmd.Dir = dir
	// stdin stays empty (/dev/null): codex would otherwise wait for input.
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.Bytes(), stderr.Bytes(), err
}
