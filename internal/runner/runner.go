// Package runner ties the store, git and the review engines together: it creates
// reviews, runs them (in the background or foreground) and answers
// follow-up questions.
package runner

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/google/uuid"

	"github.com/aldeeyar/deez-review/internal/agent"
	"github.com/aldeeyar/deez-review/internal/engine"
	"github.com/aldeeyar/deez-review/internal/ghpr"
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

// PRRepoError means a PR link points at another repository than the one
// the review runs in.
type PRRepoError struct {
	PR     string // owner/repo of the PR
	Remote string // origin of the local repository
}

func (e *PRRepoError) Error() string {
	return fmt.Sprintf("this pull request is in %s, but origin here is %s; run deez-review inside a clone of %s", e.PR, e.Remote, e.PR)
}

// PRFetchError means the PR's head could not be fetched from origin.
type PRFetchError struct {
	Number int
	Err    error
}

func (e *PRFetchError) Error() string {
	return fmt.Sprintf("could not fetch pull request #%d from origin: %v", e.Number, e.Err)
}

func (e *PRFetchError) Unwrap() error { return e.Err }

// NewReview is the input for Create.
type NewReview struct {
	Repo        string // any directory inside the repository
	Branch      string
	Base        string // "" = origin's default branch
	Description string
	Model       string // "" = the agent's model
	Engine      string // "" = Runner.Engine
	// SetAgents makes Agents this review's agents instead of the
	// configured ones (none = the built-in reviewer, ["auto"] = picked
	// from the changed files).
	SetAgents bool
	Agents    []string
	Strategy  string // "" = Runner.Strategy
	Language  string // language name the report is written in; "" = Runner.ReportLanguage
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
	// Agents are the configured agents of Engine for new reviews (none =
	// built-in). Codex follows their instructions.
	Agents []string
	// Strategy is how several agents work: agent.StrategyMerge or
	// agent.StrategyParallel ("" = merge).
	Strategy string
	// Home is the user's home, where ~/.claude/agents is.
	Home string
	// RepoDirs are folders searched for a clone of a PR's repository
	// when the review's folder is not one (e.g. "~/go/src").
	RepoDirs []string
	// ClonesDir is where a PR's repository is cloned when no clone is
	// found ("" = never clone).
	ClonesDir string
	// Clone clones https://host/owner/repo into dest (nil = gitx.CloneGitHub).
	Clone func(host, owner, repo, dest string) error
	// CheckAgent, if set, validates the agents of a new review with
	// engine eng in repo before it is created.
	CheckAgent func(repo, eng string, names []string) error
}

// Create validates the input and saves a new running review.
// It does not start the review; call Run or StartBackground.
func (r *Runner) Create(in NewReview) (*store.Meta, error) {
	branch, base := strings.TrimSpace(in.Branch), strings.TrimSpace(in.Base)
	description := strings.TrimSpace(in.Description)
	if branch == "" {
		return nil, ErrNoBranch
	}
	var repo, prURL, prTitle string
	prText, cloned := false, false
	pr, isPR := ghpr.Parse(branch)
	if isPR {
		// Any clone of the PR's repository will do; the folder given is
		// only the first place looked at.
		located, ours, err := r.locatePRRepo(in.Repo, pr)
		if err != nil {
			return nil, err
		}
		repo, cloned = located, ours
	} else {
		top, err := gitx.Toplevel(in.Repo)
		if err != nil {
			return nil, err
		}
		repo = top
	}
	if isPR {
		info, err := fetchPR(repo, pr, cloned)
		if err != nil {
			return nil, err
		}
		branch, prURL, prTitle = pr.Branch(), pr.URL(), info.Title
		base = cmp.Or(base, info.BaseRefName)
		if description == "" {
			description, prText = info.Description(), info.Description() != ""
		}
	}
	if base == "" {
		base = gitx.DefaultBase(repo)
	}
	if err := resolveBoth(repo, branch, base, prURL != ""); err != nil {
		return nil, err
	}
	eng := engine.Or(firstNonEmpty(in.Engine, r.Engine))
	if _, err := r.engine(eng); err != nil {
		return nil, err
	}
	// The configured agent belongs to the configured engine; another
	// engine given for this review gets its built-in reviewer, unless
	// the review names its own agents.
	var agents []string
	strategy := ""
	switch {
	case in.SetAgents:
		agents = slices.Clone(in.Agents)
	case eng == engine.Or(r.Engine):
		agents = slices.Clone(r.Agents)
	}
	checkNames := slices.Clone(agents)
	auto := agent.IsAuto(agents)
	if auto {
		agents = nil // picked when the review runs, from the changed files
	}
	if len(agents) > 1 || auto {
		strategy = cmp.Or(strings.TrimSpace(in.Strategy), r.Strategy, agent.StrategyMerge)
		if !slices.Contains(agent.Strategies, strategy) {
			return nil, fmt.Errorf("unknown multi-agent strategy %q", strategy)
		}
	}
	sessionID := ""
	// Claude takes our session ID. A parallel review has one session per
	// agent; auto knows how many only when it runs, and clears it then.
	if eng == engine.Claude && (strategy != agent.StrategyParallel || auto) {
		sessionID = uuid.NewString()
	}
	if len(checkNames) > 0 && r.CheckAgent != nil {
		if err := r.CheckAgent(repo, eng, checkNames); err != nil {
			return nil, err
		}
	}
	lang := cmp.Or(strings.TrimSpace(in.Language), r.ReportLanguage, "English")

	m := &store.Meta{
		Repo:        repo,
		Branch:      branch,
		Base:        base,
		Description: description,
		PR:          prURL,
		PRTitle:     prTitle,
		PRText:      prText,
		Model:       strings.TrimSpace(in.Model),
		Language:    lang,
		Agents:      agents,
		Auto:        auto,
		Cloned:      cloned,
		Strategy:    strategy,
		Engine:      eng,
		// Codex picks its own and it is saved after the review; a parallel
		// review has one per agent, so follow-ups start a fresh session.
		SessionID: sessionID,
	}
	if err := r.Store.Create(m); err != nil {
		return nil, err
	}
	return m, nil
}

// pickAgents chooses the reviewers for an auto review from the changed
// files and saves them, so the header and follow-up questions use them.
func (r *Runner) pickAgents(m *store.Meta, baseRef, branchRef string) error {
	changes, err := gitx.Changes(m.Repo, baseRef, branchRef)
	if err != nil {
		return fmt.Errorf("list changed files: %w", err)
	}
	files := make([]agent.FileChange, len(changes))
	for i, c := range changes {
		files[i] = agent.FileChange{Path: c.Path, Lines: c.Lines}
	}
	m.Agents = agent.Pick(files)
	switch {
	case len(m.Agents) < 2:
		m.Strategy = ""
	case m.Strategy == agent.StrategyParallel:
		m.SessionID = "" // one session per agent; follow-ups start a new one
	}
	return r.Store.Save(m)
}

// fetchPR checks that the PR belongs to repo's origin and fetches its head;
// gh, when it is there, adds the base branch, title and description.
// ours: repo is our clone of pr's repository, whose origin may carry a
// newer name after a rename.
func fetchPR(repo string, pr ghpr.PR, ours bool) (ghpr.Info, error) {
	remote, err := gitx.RemoteURL(repo)
	if !ours && (err != nil || !ghpr.SameRepo(remote, pr) && !sameRepoResolved(repo, remote, pr)) {
		return ghpr.Info{}, &PRRepoError{PR: pr.Owner + "/" + pr.Repo, Remote: cmp.Or(ghpr.Redact(remote), "-")}
	}
	if err := gitx.FetchPR(repo, pr.Number); err != nil {
		return ghpr.Info{}, &PRFetchError{Number: pr.Number, Err: err}
	}
	info, _ := ghpr.View(pr) // optional
	return info, nil
}

// sameRepoResolved retries the origin check through aliases: url.insteadOf
// rewrites and ssh host aliases (Host github-work → HostName github.com).
func sameRepoResolved(repo, remote string, pr ghpr.PR) bool {
	if expanded, err := gitx.ExpandedRemoteURL(repo); err == nil && ghpr.SameRepo(expanded, pr) {
		return true
	}
	return ghpr.SameRepoViaSSH(remote, pr, ghpr.SSHHostname)
}

// resolveBoth checks that both refs exist, fetching once if needed. A PR's
// head was just fetched; only its base may still be missing.
func resolveBoth(repo, branch, base string, isPR bool) error {
	check := func() error {
		if _, err := resolveBranch(repo, branch, isPR); err != nil {
			return err
		}
		_, err := gitx.ResolveRef(repo, base)
		return err
	}
	if check() == nil {
		return nil
	}
	if isPR {
		_ = gitx.Fetch(repo, base) // best effort
	} else {
		_ = gitx.Fetch(repo, branch, base)
	}
	return check()
}

// resolveBranch picks the ref to review. A PR is always its fetched head,
// origin/pr/<n>, never a local branch that happens to share the name.
func resolveBranch(repo, branch string, isPR bool) (string, error) {
	if isPR {
		return gitx.ResolveRef(repo, "origin/"+branch)
	}
	return gitx.ResolveBranch(repo, branch)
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
	// Best effort: offline, or a local-only branch.
	if pr, ok := ghpr.Parse(m.PR); ok {
		_ = gitx.FetchPR(m.Repo, pr.Number)
		_ = gitx.Fetch(m.Repo, m.Base)
	} else {
		_ = gitx.Fetch(m.Repo, m.Branch, m.Base)
	}
	branchRef, err := resolveBranch(m.Repo, m.Branch, m.PR != "")
	if err != nil {
		return err
	}
	baseRef, err := gitx.ResolveRef(m.Repo, m.Base)
	if err != nil {
		return err
	}

	if m.Auto && len(m.Agents) == 0 {
		if err := r.pickAgents(m, baseRef, branchRef); err != nil {
			return err
		}
	}

	ctx, cancel := context.WithTimeout(ctx, reviewTimeout)
	defer cancel()
	eng, err := r.engine(m.Engine)
	if err != nil {
		return err
	}
	prompt := ReviewPrompt(branchRef, baseRef, m.Description, m.PRText, m.Language)
	if m.Strategy == agent.StrategyParallel && len(m.Agents) > 1 {
		report, err := r.reviewParallel(ctx, eng, m, prompt)
		if err != nil {
			return err
		}
		return r.Store.WriteReport(m.ID, report)
	}
	req, err := r.request(m, m.SessionID, prompt, m.Agents)
	if err != nil {
		return err
	}
	res, err := eng.Start(ctx, req)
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

// reviewParallel runs each agent in its own session at the same time and
// joins their reports, one section per agent. It fails only if every
// agent failed.
func (r *Runner) reviewParallel(ctx context.Context, eng engine.Engine, m *store.Meta, prompt string) (string, error) {
	type out struct {
		text string
		err  error
	}
	outs := make([]out, len(m.Agents))
	var wg sync.WaitGroup
	for i, name := range m.Agents {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sid := ""
			if engine.Or(m.Engine) == engine.Claude {
				sid = uuid.NewString()
			}
			req, err := r.request(m, sid, prompt, []string{name})
			if err == nil {
				var res engine.Result
				res, err = eng.Start(ctx, req)
				outs[i] = out{text: res.Text, err: err}
				return
			}
			outs[i] = out{err: err}
		}()
	}
	wg.Wait()

	var b strings.Builder
	var errs []error
	for i, name := range m.Agents {
		if i > 0 {
			b.WriteString("\n\n")
		}
		fmt.Fprintf(&b, "## %s\n\n", name)
		if outs[i].err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, outs[i].err))
			fmt.Fprintf(&b, "**Error:** %s", outs[i].err)
			continue
		}
		b.WriteString(strings.TrimSpace(outs[i].text))
	}
	if len(errs) == len(m.Agents) {
		return "", errors.Join(errs...)
	}
	return b.String(), nil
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
		// A parallel review has no single session, and codex may not
		// have reported its one.
		err = engine.ErrSessionNotFound
	} else {
		// Inline agents are not stored in the claude session: pass them
		// again. If an agent file is gone, the built-in one stands in.
		req, _ := r.request(m, m.SessionID, question, m.Agents)
		res, err = eng.Resume(ctx, req)
	}
	if errors.Is(err, engine.ErrSessionNotFound) {
		// A plain "git fetch" with fetch.prune drops origin/pr/<n>.
		if pr, ok := ghpr.Parse(m.PR); ok {
			_ = gitx.FetchPR(m.Repo, pr.Number) // best effort
		}
		report, rerr := r.Store.Report(m.ID)
		if rerr != nil {
			return "", rerr
		}
		// All agents merged, so the new session knows every role; if an
		// agent file is gone, the built-in reviewer answers rather than
		// nobody: the report carries the findings.
		req, _ := r.request(m, uuid.NewString(), FollowupPrompt(m, report, question), m.Agents)
		res, err = eng.Start(ctx, req)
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

// request is a call for review m with agents (merged if several) and the
// review's model, so follow-ups match the original review. Claude gets an
// agent; codex gets the agents' instructions. On error the request is
// still usable, with the built-in reviewer.
func (r *Runner) request(m *store.Meta, sessionID, prompt string, agents []string) (engine.Request, error) {
	req := engine.Request{
		Dir:       m.Repo,
		Untrusted: m.Cloned,
		SessionID: sessionID,
		Agent:     agent.Resolve(""),
		Model:     m.Model,
		Prompt:    prompt,
	}
	var err error
	if engine.Or(m.Engine) == engine.Codex {
		req.Instructions, err = agent.InstructionsFor(agents, r.Home, m.Repo)
	} else {
		req.Agent, err = agent.SpecFor(agents, r.Home, m.Repo)
	}
	return req, err
}
