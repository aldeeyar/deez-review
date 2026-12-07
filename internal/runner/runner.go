// Package runner ties the store, git and the review engines together: it creates
// reviews, runs them (in the background or foreground) and answers
// follow-up questions.
package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"

	"github.com/aldeeyar/deez-review/internal/agent"
	"github.com/aldeeyar/deez-review/internal/engine"
	"github.com/aldeeyar/deez-review/internal/gitx"
	"github.com/aldeeyar/deez-review/internal/store"
)

const (
	reviewTimeout = time.Hour
	askTimeout    = 20 * time.Minute
)

// Errors the UI translates.
var (
	ErrNoBranch      = errors.New("enter a branch")
	ErrNotDone       = errors.New("you can ask questions only about a finished review")
	ErrEmptyQuestion = errors.New("empty question")
)

// ErrUnknownEngine means a review names an engine this build cannot run.
var ErrUnknownEngine = errors.New("unknown engine")

// NewReview is the input for Create.
type NewReview struct {
	Repo        string // any directory inside the repository
	Branch      string
	Base        string // "" = origin's default branch
	Description string
	Model       string // "" = the agent's model
	Engine      string // "" = Runner.Engine
}

// Runner runs reviews.
type Runner struct {
	Store *store.Store
	// Engines run reviews, by name (engine.Claude, engine.Codex).
	Engines map[string]engine.Engine
	// Engine is the engine for new reviews ("" = engine.Claude).
	Engine string
	// ReportLanguage is the language name new reviews are written in
	// ("" = English).
	ReportLanguage string
	// Agent is the configured Claude agent for new reviews ("" = built-in).
	// Codex reviews always use the built-in reviewer.
	Agent string
	// CheckAgent, if set, validates the Claude agent for a repository
	// before a Claude review is created.
	CheckAgent func(repo string) error
}

// Create validates the input and saves a new running review.
// It does not start the review; call Run or StartBackground.
func (r *Runner) Create(in NewReview) (*store.Meta, error) {
	branch, base := strings.TrimSpace(in.Branch), strings.TrimSpace(in.Base)
	if branch == "" {
		return nil, ErrNoBranch
	}
	repo, err := gitx.Toplevel(in.Repo)
	if err != nil {
		return nil, err
	}
	if base == "" {
		base = gitx.DefaultBase(repo)
	}
	if err := resolveBoth(repo, branch, base); err != nil {
		return nil, err
	}
	eng := engine.Or(firstNonEmpty(in.Engine, r.Engine))
	if _, err := r.engine(eng); err != nil {
		return nil, err
	}
	agentName, sessionID := "", ""
	if eng == engine.Claude {
		agentName, sessionID = r.Agent, uuid.NewString() // claude takes our session ID
	}
	if eng == engine.Claude && r.CheckAgent != nil {
		if err := r.CheckAgent(repo); err != nil {
			return nil, err
		}
	}
	lang := r.ReportLanguage
	if lang == "" {
		lang = "English"
	}

	m := &store.Meta{
		Repo:        repo,
		Branch:      branch,
		Base:        base,
		Description: strings.TrimSpace(in.Description),
		Model:       strings.TrimSpace(in.Model),
		Language:    lang,
		Agent:       agentName,
		Engine:      eng,
		SessionID:   sessionID, // codex picks its own; saved after the review
	}
	if err := r.Store.Create(m); err != nil {
		return nil, err
	}
	return m, nil
}

// resolveBoth checks that both refs exist, fetching once if needed.
func resolveBoth(repo, branch, base string) error {
	check := func() error {
		if _, err := gitx.ResolveBranch(repo, branch); err != nil {
			return err
		}
		_, err := gitx.ResolveRef(repo, base)
		return err
	}
	if check() == nil {
		return nil
	}
	_ = gitx.Fetch(repo, branch, base) // best effort
	return check()
}

// StartBackground launches `<exe> worker <id>` detached from the terminal,
// so the review keeps going after the TUI exits.
func (r *Runner) StartBackground(exe, id string) error {
	logf, err := os.OpenFile(r.Store.LogPath(id), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("open worker log: %w", err)
	}
	defer logf.Close()

	cmd := exec.Command(exe, "worker", id)
	cmd.Stdout = logf
	cmd.Stderr = logf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start worker: %w", err)
	}
	// Reap the worker if it exits while we are still running, so it does
	// not linger as a zombie. If we exit first, init adopts it.
	go func() { _ = cmd.Wait() }()
	return nil
}

// Cancel stops a running review's worker and everything it started
// (the worker is a session leader, so signal its whole process group).
func (r *Runner) Cancel(id string) error {
	pid, ok := r.Store.WorkerPID(id)
	if !ok {
		return nil
	}
	if err := syscall.Kill(-pid, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
		return fmt.Errorf("stop worker %d: %w", pid, err)
	}
	return nil
}

// Run performs the review and records the outcome. It is the worker body
// and is also used directly by the non-interactive CLI mode.
func (r *Runner) Run(ctx context.Context, id string) (*store.Meta, error) {
	lock, err := r.Store.LockWorker(id)
	if err != nil {
		return nil, err
	}
	defer lock.Close() // released only after the final status is saved
	m, err := r.Store.Load(id)
	if err != nil {
		return nil, err
	}

	runErr := r.review(ctx, m)

	// Reload so we do not overwrite anything written meanwhile.
	if fresh, err := r.Store.Load(id); err == nil {
		m = fresh
	}
	m.FinishedAt = time.Now()
	if runErr != nil {
		m.Status = store.StatusFailed
		m.Error = runErr.Error()
	} else {
		m.Status = store.StatusDone
		m.Error = ""
	}
	if err := r.Store.Save(m); err != nil {
		return m, err
	}
	return m, runErr
}

func (r *Runner) review(ctx context.Context, m *store.Meta) error {
	_ = gitx.Fetch(m.Repo, m.Branch, m.Base) // best effort
	branchRef, err := gitx.ResolveBranch(m.Repo, m.Branch)
	if err != nil {
		return err
	}
	baseRef, err := gitx.ResolveRef(m.Repo, m.Base)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(ctx, reviewTimeout)
	defer cancel()
	eng, err := r.engine(m.Engine)
	if err != nil {
		return err
	}
	res, err := eng.Start(ctx, request(m, m.SessionID, ReviewPrompt(branchRef, baseRef, m.Description, m.Language)))
	if err != nil {
		return err
	}
	if res.SessionID != "" && res.SessionID != m.SessionID {
		m.SessionID = res.SessionID
		if err := r.Store.Save(m); err != nil {
			return err
		}
	}
	return r.Store.WriteReport(m.ID, res.Text)
}

// engine returns the engine that runs review m (or a new review).
func (r *Runner) engine(name string) (engine.Engine, error) {
	name = engine.Or(name)
	if e, ok := r.Engines[name]; ok && e != nil {
		return e, nil
	}
	return nil, fmt.Errorf("%w %q", ErrUnknownEngine, name)
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

// Ask sends a follow-up question in the review's session and records both
// the question and the answer. If the session is gone, it starts a new one
// seeded with the report and remembers its ID.
func (r *Runner) Ask(ctx context.Context, id, question string) (string, error) {
	question = strings.TrimSpace(question)
	if question == "" {
		return "", ErrEmptyQuestion
	}
	m, err := r.Store.Load(id)
	if err != nil {
		return "", err
	}
	if m.Status != store.StatusDone {
		return "", ErrNotDone
	}
	if err := r.Store.AppendChat(id, store.ChatEntry{Role: store.RoleUser, Text: question}); err != nil {
		return "", err
	}

	answer, err := r.ask(ctx, m, question)
	if err != nil {
		_ = r.Store.AppendChat(id, store.ChatEntry{Role: store.RoleError, Text: err.Error()})
		return "", err
	}
	if err := r.Store.AppendChat(id, store.ChatEntry{Role: store.RoleAssistant, Text: answer}); err != nil {
		return "", err
	}
	return answer, nil
}

func (r *Runner) ask(ctx context.Context, m *store.Meta, question string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()

	eng, err := r.engine(m.Engine)
	if err != nil {
		return "", err
	}
	var res engine.Result
	if m.SessionID == "" {
		err = engine.ErrSessionNotFound // codex never reported its session
	} else {
		res, err = eng.Resume(ctx, request(m, m.SessionID, question))
	}
	if errors.Is(err, engine.ErrSessionNotFound) {
		report, rerr := r.Store.Report(m.ID)
		if rerr != nil {
			return "", rerr
		}
		res, err = eng.Start(ctx, request(m, uuid.NewString(), FollowupPrompt(m, report, question)))
	}
	if err != nil {
		return "", err
	}
	if res.SessionID != "" && res.SessionID != m.SessionID {
		m.SessionID = res.SessionID
		if err := r.Store.Save(m); err != nil {
			// Keep the answer; only the next question may lose context.
			fmt.Fprintf(os.Stderr, "deez-review: save session id: %v\n", err)
		}
	}
	return res.Text, nil
}

// request is an engine call for review m, with the review's own agent and
// model so follow-ups match the original review.
func request(m *store.Meta, sessionID, prompt string) engine.Request {
	return engine.Request{
		Dir:       m.Repo,
		SessionID: sessionID,
		Agent:     agent.Resolve(m.Agent),
		Model:     m.Model,
		Prompt:    prompt,
	}
}
