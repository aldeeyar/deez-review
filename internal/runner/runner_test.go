package runner

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aldeeyar/deez-review/internal/engine"
	"github.com/aldeeyar/deez-review/internal/store"
)

type fakeClaude struct {
	startCalls  []string // session IDs
	resumeCalls []string
	resumeErr   error
	startErr    error
	resumeSID   string // session_id returned by Resume ("" = same as asked)
	startSID    string // session_id returned by Start ("" = same as asked), like codex
	lastPrompt  string
	models      []string // model passed on each call
	agents      []string // agent name passed on each call
	instr       []string // instructions passed on each Start
	untrusted   []bool   // Untrusted of each Start
	startText   string   // Start's answer ("" = a fixed one)
}

func (f *fakeClaude) Start(_ context.Context, req engine.Request) (engine.Result, error) {
	sid, model, prompt := req.SessionID, req.Model, req.Prompt
	f.agents = append(f.agents, req.Agent.Name)
	f.models = append(f.models, model)
	f.startCalls = append(f.startCalls, sid)
	f.instr = append(f.instr, req.Instructions)
	f.untrusted = append(f.untrusted, req.Untrusted)
	f.lastPrompt = prompt
	if f.startErr != nil {
		return engine.Result{}, f.startErr
	}
	if f.startSID != "" {
		sid = f.startSID
	}
	return engine.Result{Text: cmpOr(f.startText, "ответ-start"), SessionID: sid}, nil
}

func (f *fakeClaude) Resume(_ context.Context, req engine.Request) (engine.Result, error) {
	sid, model, prompt := req.SessionID, req.Model, req.Prompt
	f.agents = append(f.agents, req.Agent.Name)
	f.models = append(f.models, model)
	f.resumeCalls = append(f.resumeCalls, sid)
	f.lastPrompt = prompt
	if f.resumeErr != nil {
		return engine.Result{}, f.resumeErr
	}
	out := f.resumeSID
	if out == "" {
		out = sid
	}
	return engine.Result{Text: "ответ-resume", SessionID: out}, nil
}

// only runs every review with e, registered as claude.
func only(e engine.Engine) map[string]engine.Engine {
	return map[string]engine.Engine{engine.Claude: e}
}

func newDoneReview(t *testing.T, st *store.Store) *store.Meta {
	t.Helper()
	m := &store.Meta{Repo: t.TempDir(), Branch: "feat", Base: "main", SessionID: "orig", Description: "сделать X", Model: "sonnet", Agents: []string{"code-reviewer"}}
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
			fake:       &fakeClaude{resumeErr: engine.ErrSessionNotFound},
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
			r := &Runner{Store: st, Engines: only(tt.fake)}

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
	r := &Runner{Store: st, Engines: only(f)}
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
			p := ReviewPrompt("origin/feat", "origin/main", tt.description, false, "Russian")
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

func TestAskWithoutSessionStartsFromReport(t *testing.T) {
	st := store.New(t.TempDir())
	m := newDoneReview(t, st)
	m.SessionID = "" // a codex review whose thread ID was never reported
	if err := st.Save(m); err != nil {
		t.Fatal(err)
	}
	if err := st.WriteReport(m.ID, "ОТЧЁТ"); err != nil {
		t.Fatal(err)
	}
	f := &fakeClaude{startSID: "new-thread"}
	r := &Runner{Store: st, Engines: only(f)}
	if _, err := r.Ask(context.Background(), m.ID, "почему?"); err != nil {
		t.Fatal(err)
	}
	if len(f.resumeCalls) != 0 || len(f.startCalls) != 1 {
		t.Fatalf("resume %v start %v", f.resumeCalls, f.startCalls)
	}
	if saved, _ := st.Load(m.ID); saved.SessionID != "new-thread" {
		t.Fatalf("session = %q", saved.SessionID)
	}
}

func TestAskFallbackWithoutAgentFileUsesBuiltin(t *testing.T) {
	st := store.New(t.TempDir())
	m := newDoneReview(t, st)
	m.Engine, m.Agents, m.SessionID = engine.Codex, []string{"ghost"}, ""
	if err := st.Save(m); err != nil {
		t.Fatal(err)
	}
	if err := st.WriteReport(m.ID, "ОТЧЁТ"); err != nil {
		t.Fatal(err)
	}
	f := &fakeClaude{startSID: "t"}
	r := &Runner{Store: st, Engines: map[string]engine.Engine{engine.Codex: f}, Home: t.TempDir()}
	if _, err := r.Ask(context.Background(), m.ID, "почему?"); err != nil {
		t.Fatalf("follow-up must not fail on a missing agent file: %v", err)
	}
	if len(f.instr) != 1 || f.instr[0] != "" {
		t.Fatalf("instructions %q, want built-in (\"\")", f.instr)
	}
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
