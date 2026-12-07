package runner

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aldeeyar/deez-review/internal/claude"
	"github.com/aldeeyar/deez-review/internal/store"
)

type fakeClaude struct {
	startCalls  []string // session IDs
	resumeCalls []string
	resumeErr   error
	startErr    error
	resumeSID   string // session_id returned by Resume ("" = same as asked)
	lastPrompt  string
	models      []string // model passed on each call
	agents      []string // agent name passed on each call
}

func (f *fakeClaude) Start(_ context.Context, req claude.Request) (claude.Result, error) {
	sid, model, prompt := req.SessionID, req.Model, req.Prompt
	f.agents = append(f.agents, req.Agent.Name)
	f.models = append(f.models, model)
	f.startCalls = append(f.startCalls, sid)
	f.lastPrompt = prompt
	if f.startErr != nil {
		return claude.Result{}, f.startErr
	}
	return claude.Result{Result: "ответ-start", SessionID: sid}, nil
}

func (f *fakeClaude) Resume(_ context.Context, req claude.Request) (claude.Result, error) {
	sid, model, prompt := req.SessionID, req.Model, req.Prompt
	f.agents = append(f.agents, req.Agent.Name)
	f.models = append(f.models, model)
	f.resumeCalls = append(f.resumeCalls, sid)
	f.lastPrompt = prompt
	if f.resumeErr != nil {
		return claude.Result{}, f.resumeErr
	}
	out := f.resumeSID
	if out == "" {
		out = sid
	}
	return claude.Result{Result: "ответ-resume", SessionID: out}, nil
}

func newDoneReview(t *testing.T, st *store.Store) *store.Meta {
	t.Helper()
	m := &store.Meta{Repo: t.TempDir(), Branch: "feat", Base: "main", SessionID: "orig", Description: "сделать X", Model: "sonnet", Agent: "code-reviewer"}
	if err := st.Create(m); err != nil {
		t.Fatal(err)
	}
	m.Status = store.StatusDone
	if err := st.Save(m); err != nil {
		t.Fatal(err)
	}
	if err := st.WriteReport(m.ID, "ОТЧЁТ"); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestAsk(t *testing.T) {
	tests := []struct {
		name       string
		fake       *fakeClaude
		wantAnswer string
		wantSID    string
		wantStart  bool
		wantErr    bool
	}{
		{
			name:       "resumes same session",
			fake:       &fakeClaude{},
			wantAnswer: "ответ-resume",
			wantSID:    "orig",
		},
		{
			name:       "resume returns copied session",
			fake:       &fakeClaude{resumeSID: "copy"},
			wantAnswer: "ответ-resume",
			wantSID:    "copy",
		},
		{
			name:       "missing session falls back to new one",
			fake:       &fakeClaude{resumeErr: claude.ErrSessionNotFound},
			wantAnswer: "ответ-start",
			wantStart:  true,
		},
		{
			name:    "other errors do not fall back",
			fake:    &fakeClaude{resumeErr: errors.New("network")},
			wantSID: "orig",
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := store.New(t.TempDir())
			m := newDoneReview(t, st)
			r := &Runner{Store: st, Claude: tt.fake}

			got, err := r.Ask(context.Background(), m.ID, "  почему?  ")
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if got != tt.wantAnswer {
				t.Fatalf("answer = %q, want %q", got, tt.wantAnswer)
			}

			saved, err := st.Load(m.ID)
			if err != nil {
				t.Fatal(err)
			}
			if tt.wantStart {
				if len(tt.fake.startCalls) != 1 || saved.SessionID != tt.fake.startCalls[0] || saved.SessionID == "orig" {
					t.Fatalf("fallback session not saved: saved=%s starts=%v", saved.SessionID, tt.fake.startCalls)
				}
				if !strings.Contains(tt.fake.lastPrompt, "ОТЧЁТ") || !strings.Contains(tt.fake.lastPrompt, "почему?") {
					t.Fatalf("fallback prompt lacks report or question: %s", tt.fake.lastPrompt)
				}
			} else if saved.SessionID != tt.wantSID {
				t.Fatalf("session = %s, want %s", saved.SessionID, tt.wantSID)
			}

			for _, a := range tt.fake.agents {
				if a != "code-reviewer" {
					t.Fatalf("claude called with agent %q, want the review's agent", a)
				}
			}
			for _, model := range tt.fake.models {
				if model != "sonnet" {
					t.Fatalf("claude called with model %q, want the review's model sonnet", model)
				}
			}

			chat, err := st.Chat(m.ID)
			if err != nil {
				t.Fatal(err)
			}
			if len(chat) != 2 || chat[0].Role != store.RoleUser || chat[0].Text != "почему?" {
				t.Fatalf("chat = %+v", chat)
			}
			wantRole := store.RoleAssistant
			if tt.wantErr {
				wantRole = store.RoleError
			}
			if chat[1].Role != wantRole {
				t.Fatalf("second chat role = %s, want %s", chat[1].Role, wantRole)
			}
		})
	}
}

func TestAskRejectsUnfinishedReview(t *testing.T) {
	st := store.New(t.TempDir())
	m := &store.Meta{Repo: t.TempDir(), Branch: "b", SessionID: "s"}
	if err := st.Create(m); err != nil {
		t.Fatal(err)
	}
	f := &fakeClaude{}
	r := &Runner{Store: st, Claude: f}
	if _, err := r.Ask(context.Background(), m.ID, "q"); err == nil {
		t.Fatal("want error for running review")
	}
	if len(f.resumeCalls)+len(f.startCalls) != 0 {
		t.Fatal("claude must not be called")
	}
}

func TestReviewPrompt(t *testing.T) {
	tests := []struct {
		name        string
		description string
		wantTask    bool
	}{
		{name: "without description"},
		{name: "with description", description: "добавить ручку", wantTask: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := ReviewPrompt("origin/feat", "origin/main", tt.description, "Russian")
			for _, want := range []string{"git diff origin/main...origin/feat", "git show origin/feat:<path>", "in Russian"} {
				if !strings.Contains(p, want) {
					t.Errorf("prompt lacks %q", want)
				}
			}
			if got := strings.Contains(p, "<task>"); got != tt.wantTask {
				t.Errorf("task block present = %v, want %v", got, tt.wantTask)
			}
			if tt.wantTask && !strings.Contains(p, tt.description) {
				t.Error("description missing")
			}
		})
	}
}
