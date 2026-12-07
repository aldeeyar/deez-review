package runner

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aldeeyar/deez-review/internal/gitx"
	"github.com/aldeeyar/deez-review/internal/store"
	"github.com/aldeeyar/deez-review/internal/testutil"
)

func repoWithFeature(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewRepo(t)
	r.Git("checkout", "-q", "-b", "feat")
	r.Commit("a.go", "package a\n")
	r.Git("push", "-q", "origin", "feat")
	return r
}

func TestCreateValidates(t *testing.T) {
	repo := repoWithFeature(t)
	tests := []struct {
		name    string
		in      NewReview
		check   error // nil: any error
		wantErr bool
	}{
		{name: "ok", in: NewReview{Repo: repo.Dir, Branch: "feat"}},
		{name: "explicit base", in: NewReview{Repo: repo.Dir, Branch: "feat", Base: "main"}},
		{name: "empty branch", in: NewReview{Repo: repo.Dir, Branch: "  "}, check: ErrNoBranch, wantErr: true},
		{name: "missing branch", in: NewReview{Repo: repo.Dir, Branch: "nope"}, wantErr: true},
		{name: "missing base", in: NewReview{Repo: repo.Dir, Branch: "feat", Base: "nope"}, wantErr: true},
		{name: "not a repo", in: NewReview{Repo: t.TempDir(), Branch: "feat"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := &Runner{Store: store.New(t.TempDir()), Claude: &fakeClaude{}, ReportLanguage: "Russian", Agent: "code-reviewer"}
			m, err := r.Create(tt.in)
			if tt.wantErr {
				if err == nil {
					t.Fatal("want error")
				}
				if tt.check != nil && !errors.Is(err, tt.check) {
					t.Fatalf("err = %v, want %v", err, tt.check)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if m.Base != "main" || m.Branch != "feat" || m.SessionID == "" ||
				m.Language != "Russian" || m.Agent != "code-reviewer" || m.Status != store.StatusRunning {
				t.Fatalf("unexpected meta: %+v", m)
			}
		})
	}
}

func TestCreateMissingBranchIsTyped(t *testing.T) {
	repo := repoWithFeature(t)
	r := &Runner{Store: store.New(t.TempDir()), Claude: &fakeClaude{}}
	_, err := r.Create(NewReview{Repo: repo.Dir, Branch: "nope"})
	var nf *gitx.BranchNotFoundError
	if !errors.As(err, &nf) {
		t.Fatalf("err = %v, want BranchNotFoundError", err)
	}
}

func TestCreateChecksAgent(t *testing.T) {
	repo := repoWithFeature(t)
	agentErr := errors.New("no such agent")
	var checkedRepo string
	r := &Runner{Store: store.New(t.TempDir()), Claude: &fakeClaude{}, CheckAgent: func(repo string) error {
		checkedRepo = repo
		return agentErr
	}}
	if _, err := r.Create(NewReview{Repo: repo.Dir, Branch: "feat"}); !errors.Is(err, agentErr) {
		t.Fatalf("err = %v, want agent error", err)
	}
	if checkedRepo == "" {
		t.Fatal("CheckAgent not called with the repo")
	}
	if got, _ := r.Store.List(); len(got) != 0 {
		t.Fatal("a review was saved despite the agent error")
	}
}

func TestRun(t *testing.T) {
	tests := []struct {
		name       string
		fake       *fakeClaude
		wantStatus store.Status
		wantReport string
		wantErrSub string
	}{
		{name: "success", fake: &fakeClaude{}, wantStatus: store.StatusDone, wantReport: "ответ-start"},
		{name: "claude fails", fake: &fakeClaude{startErr: errors.New("claude: boom")}, wantStatus: store.StatusFailed, wantErrSub: "boom"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := repoWithFeature(t)
			repo.Commit("b.go", "package a // unpushed\n") // local ahead: review the local branch
			r := &Runner{Store: store.New(t.TempDir()), Claude: tt.fake, ReportLanguage: "Russian"}
			m, err := r.Create(NewReview{Repo: repo.Dir, Branch: "feat", Description: "сделать X", Model: "haiku"})
			if err != nil {
				t.Fatal(err)
			}

			got, runErr := r.Run(context.Background(), m.ID)
			if (runErr != nil) != (tt.wantStatus == store.StatusFailed) {
				t.Fatalf("Run err = %v", runErr)
			}
			if got.Status != tt.wantStatus || got.FinishedAt.IsZero() {
				t.Fatalf("meta after run: %+v", got)
			}
			if tt.wantErrSub != "" && !strings.Contains(got.Error, tt.wantErrSub) {
				t.Fatalf("error %q lacks %q", got.Error, tt.wantErrSub)
			}
			report, _ := r.Store.Report(m.ID)
			if report != tt.wantReport {
				t.Fatalf("report = %q, want %q", report, tt.wantReport)
			}

			// The prompt reviewed the local branch (it is ahead of origin)
			// against origin's main, with the task and the language.
			for _, want := range []string{"git diff origin/main...feat", "сделать X", "in Russian"} {
				if !strings.Contains(tt.fake.lastPrompt, want) {
					t.Errorf("prompt lacks %q:\n%s", want, tt.fake.lastPrompt)
				}
			}
			if len(tt.fake.startCalls) != 1 || tt.fake.startCalls[0] != m.SessionID || tt.fake.models[0] != "haiku" {
				t.Fatalf("claude called with sessions %v models %v", tt.fake.startCalls, tt.fake.models)
			}

			// The worker lock is released, so a reload keeps the final status.
			if _, ok := r.Store.WorkerPID(m.ID); ok {
				t.Fatal("worker lock still held after Run")
			}
			again, _ := r.Store.Load(m.ID)
			if again.Status != tt.wantStatus {
				t.Fatalf("status after reload = %s", again.Status)
			}
		})
	}
}

func TestRunRejectsSecondWorker(t *testing.T) {
	repo := repoWithFeature(t)
	r := &Runner{Store: store.New(t.TempDir()), Claude: &fakeClaude{}}
	m, err := r.Create(NewReview{Repo: repo.Dir, Branch: "feat"})
	if err != nil {
		t.Fatal(err)
	}
	lock, err := r.Store.LockWorker(m.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if _, err := r.Run(context.Background(), m.ID); err == nil {
		t.Fatal("second worker for the same review must fail")
	}
}
