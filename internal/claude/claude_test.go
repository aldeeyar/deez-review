package claude

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/aldeeyar/deez-review/internal/agent"
)

func TestParse(t *testing.T) {
	exitErr := errors.New("exit status 1")

	tests := []struct {
		name     string
		stdout   string
		stderr   string
		runErr   error
		wantText string
		wantSID  string
		wantErr  error // sentinel to check with errors.Is; nil = any error is fine if wantFail
		wantFail bool
	}{
		{
			name:     "success",
			stdout:   `{"type":"result","subtype":"success","is_error":false,"result":"отчёт","session_id":"s1"}`,
			wantText: "отчёт",
			wantSID:  "s1",
		},
		{
			name:     "missing session",
			stderr:   "No conversation found with session ID: abc",
			runErr:   exitErr,
			wantErr:  ErrSessionNotFound,
			wantFail: true,
		},
		{
			name:     "answer quoting the missing-session phrase is not an error",
			stdout:   `{"subtype":"success","is_error":false,"result":"grep for \"No conversation found with session ID\"","session_id":"s1"}`,
			wantText: "grep for \"No conversation found with session ID\"",
			wantSID:  "s1",
		},
		{
			name:     "is_error",
			stdout:   `{"subtype":"success","is_error":true,"result":"API Error","session_id":"s1"}`,
			wantFail: true,
		},
		{
			name:     "max turns",
			stdout:   `{"subtype":"error_max_turns","is_error":false,"session_id":"s1"}`,
			wantFail: true,
		},
		{
			name:     "not json",
			stderr:   "boom",
			runErr:   exitErr,
			wantFail: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := parse([]byte(tt.stdout), []byte(tt.stderr), tt.runErr)
			if tt.wantFail {
				if err == nil {
					t.Fatal("want error, got nil")
				}
				if tt.wantErr != nil && !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if r.Result != tt.wantText || r.SessionID != tt.wantSID {
				t.Fatalf("got %+v", r)
			}
		})
	}
}

func TestCallArgs(t *testing.T) {
	var gotArgs []string
	var gotDir string
	c := &Client{run: func(_ context.Context, dir string, args []string) ([]byte, []byte, error) {
		gotDir, gotArgs = dir, args
		return []byte(`{"subtype":"success","result":"ok","session_id":"s"}`), nil, nil
	}}

	named := agent.Resolve("code-reviewer")
	if _, err := c.Resume(context.Background(), Request{Dir: "/repo", SessionID: "sid", Agent: named, Model: "sonnet", Prompt: "--вопрос"}); err != nil {
		t.Fatal(err)
	}
	if gotDir != "/repo" {
		t.Fatalf("dir = %q", gotDir)
	}
	// The prompt must come after "--" so --allowedTools does not swallow it.
	n := len(gotArgs)
	if n < 2 || gotArgs[n-2] != "--" || gotArgs[n-1] != "--вопрос" {
		t.Fatalf("prompt not after --: %q", gotArgs)
	}
	i := slices.Index(gotArgs, "--resume")
	if i < 0 || gotArgs[i+1] != "sid" {
		t.Fatalf("missing --resume sid: %q", gotArgs)
	}
	if !slices.Contains(gotArgs, "code-reviewer") {
		t.Fatalf("missing agent: %q", gotArgs)
	}
	if i := slices.Index(gotArgs, "--model"); i < 0 || gotArgs[i+1] != "sonnet" {
		t.Fatalf("missing --model sonnet: %q", gotArgs)
	}

	// No model: no --model flag, so the agent's model applies.
	if _, err := c.Start(context.Background(), Request{Dir: "/repo", SessionID: "sid", Agent: named, Prompt: "q"}); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(gotArgs, "--model") {
		t.Fatalf("unexpected --model: %q", gotArgs)
	}
}

func TestBuiltinAgentArgsOnEveryCall(t *testing.T) {
	var calls [][]string
	builtin := agent.Resolve("")
	c := &Client{run: func(_ context.Context, _ string, args []string) ([]byte, []byte, error) {
		calls = append(calls, args)
		return []byte(`{"subtype":"success","result":"ok","session_id":"s"}`), nil, nil
	}}
	ctx := context.Background()
	if _, err := c.Start(ctx, Request{Dir: "/r", SessionID: "sid", Agent: builtin, Prompt: "review"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Resume(ctx, Request{Dir: "/r", SessionID: "sid", Agent: builtin, Prompt: "question"}); err != nil {
		t.Fatal(err)
	}
	for i, args := range calls {
		j := slices.Index(args, "--agents")
		if j < 0 || !strings.Contains(args[j+1], agent.BuiltinName) {
			t.Fatalf("call %d: inline agent definition missing: %q", i, args)
		}
		k := slices.Index(args, "--agent")
		if k < 0 || args[k+1] != agent.BuiltinName {
			t.Fatalf("call %d: --agent %s missing: %q", i, agent.BuiltinName, args)
		}
		if args[len(args)-2] != "--" {
			t.Fatalf("call %d: prompt not after --: %q", i, args)
		}
	}
}

func TestUntrustedRepoLoadsOnlyUserSettings(t *testing.T) {
	has := func(args []string) bool {
		i := slices.Index(args, "--setting-sources")
		return i >= 0 && i+1 < len(args) && args[i+1] == "user"
	}
	if args := Args(Request{SessionID: "s", Prompt: "p", Untrusted: true}, "--session-id"); !has(args) {
		t.Fatalf("untrusted args %q", args)
	}
	if args := Args(Request{SessionID: "s", Prompt: "p"}, "--session-id"); has(args) {
		t.Fatalf("trusted args %q", args)
	}
}
