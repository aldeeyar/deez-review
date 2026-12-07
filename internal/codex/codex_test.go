package codex

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/aldeeyar/deez-review/internal/agent"
	"github.com/aldeeyar/deez-review/internal/engine"
)

const okEvents = `{"type":"thread.started","thread_id":"t-1"}
{"type":"turn.started"}
{"type":"item.completed","item":{"id":"item_0","type":"reasoning","text":"thinking"}}
{"type":"item.completed","item":{"id":"item_1","type":"agent_message","text":"first"}}
{"type":"item.completed","item":{"id":"item_2","type":"agent_message","text":"report"}}
{"type":"turn.completed","usage":{"input_tokens":1}}
`

func TestParse(t *testing.T) {
	exit1 := errors.New("exit status 1")
	tests := []struct {
		name     string
		stdout   string
		stderr   string
		runErr   error
		wantText string
		wantSID  string
		wantErr  error  // errors.Is target
		wantSub  string // substring of the error
	}{
		{name: "last agent message wins", stdout: okEvents, wantText: "report", wantSID: "t-1"},
		{name: "noise lines are skipped", stdout: "Reading additional input\n" + okEvents, wantText: "report", wantSID: "t-1"},
		{
			name:    "missing session",
			stderr:  "Error: thread/resume: thread/resume failed: no rollout found for thread id x (code -32600)",
			runErr:  exit1,
			wantErr: engine.ErrSessionNotFound,
		},
		{
			name:     "phrase in a successful answer is not a missing session",
			stdout:   `{"type":"item.completed","item":{"type":"agent_message","text":"no rollout found"}}`,
			stderr:   "no rollout found",
			wantText: "no rollout found",
		},
		{
			name: "turn failed",
			stdout: `{"type":"thread.started","thread_id":"t-2"}
{"type":"item.completed","item":{"type":"error","message":"Model metadata not found"}}
{"type":"error","message":"model not supported"}
{"type":"turn.failed","error":{"message":"The 'x' model is not supported"}}`,
			runErr:  exit1,
			wantSub: "The 'x' model is not supported",
		},
		{
			name: "retried error then success",
			stdout: `{"type":"thread.started","thread_id":"t-4"}
{"type":"error","message":"Reconnecting... 1/5"}
{"type":"item.completed","item":{"type":"agent_message","text":"report"}}
{"type":"turn.completed","usage":{}}`,
			wantText: "report",
			wantSID:  "t-4",
		},
		{name: "crash keeps stderr", stderr: "line1\nboom", runErr: exit1, wantSub: "boom"},
		{name: "no answer", stdout: `{"type":"thread.started","thread_id":"t-3"}`, wantSub: "no answer"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, err := parse([]byte(tt.stdout), []byte(tt.stderr), tt.runErr)
			switch {
			case tt.wantErr != nil:
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
				return
			case tt.wantSub != "":
				if err == nil || !strings.Contains(err.Error(), tt.wantSub) {
					t.Fatalf("err = %v, want it to contain %q", err, tt.wantSub)
				}
				return
			case err != nil:
				t.Fatal(err)
			}
			if res.Text != tt.wantText || res.SessionID != tt.wantSID {
				t.Fatalf("got %+v", res)
			}
		})
	}
}

func TestArgs(t *testing.T) {
	start := StartArgs(engine.Request{Model: "gpt-x", Prompt: "-review this"})
	if !slices.Equal(start[:6], []string{"exec", "--json", "-s", "read-only", "-m", "gpt-x"}) || start[6] != "--" {
		t.Fatalf("start args: %q", start[:7])
	}
	if p := start[7]; !strings.HasPrefix(p, agent.BuiltinPrompt) || !strings.HasSuffix(p, "-review this") {
		t.Fatalf("start prompt must be the reviewer instructions then the prompt: %q", p)
	}

	custom := StartArgs(engine.Request{Instructions: "My reviewer.", Prompt: "go"})
	if p := custom[len(custom)-1]; !strings.HasPrefix(p, "My reviewer.") || strings.Contains(p, agent.BuiltinPrompt) {
		t.Fatalf("custom instructions not used: %q", p)
	}

	resume := ResumeArgs(engine.Request{SessionID: "t-1", Prompt: "why?"})
	want := []string{"exec", "resume", "--json", "-c", `sandbox_mode="read-only"`, "--", "t-1", "why?"}
	if !slices.Equal(resume, want) {
		t.Fatalf("resume args = %q, want %q", resume, want)
	}
}

func TestClientRunsInRepoAndWrapsTimeout(t *testing.T) {
	var gotDir string
	var gotArgs []string
	c := &Client{run: func(_ context.Context, dir string, args []string) ([]byte, []byte, error) {
		gotDir, gotArgs = dir, args
		return []byte(okEvents), nil, nil
	}}
	res, err := c.Resume(context.Background(), engine.Request{Dir: "/repo", SessionID: "t-1", Prompt: "q"})
	if err != nil || res.Text != "report" || gotDir != "/repo" || gotArgs[1] != "resume" {
		t.Fatalf("res %+v err %v dir %q args %q", res, err, gotDir, gotArgs)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c.run = func(context.Context, string, []string) ([]byte, []byte, error) {
		return nil, nil, errors.New("signal: killed")
	}
	if _, err := c.Start(ctx, engine.Request{Prompt: "q"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}
