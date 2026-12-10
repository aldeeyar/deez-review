package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/aldeeyar/deez-review/internal/engine"
	"github.com/aldeeyar/deez-review/internal/store"
)

// Severities of findings, most severe first.
var Severities = []string{"critical", "major", "minor", "nit"}

// ErrNoFindings means the engine's answer held no findings list.
var ErrNoFindings = errors.New("the answer has no findings list")

// Findings returns the changes review id asks for. They are taken from the
// report once, by the review's engine and model, and saved; refresh takes
// them again.
func (r *Runner) Findings(ctx context.Context, id string, refresh bool) ([]store.Finding, error) {
	if !refresh {
		if f, ok, err := r.Store.Findings(id); err != nil || ok {
			return f, err
		}
	}
	m, err := r.Store.Load(id)
	if err != nil {
		return nil, err
	}
	if m.Status != store.StatusDone {
		return nil, ErrNotDone
	}
	report, err := r.Store.Report(id)
	if err != nil {
		return nil, err
	}
	eng, err := r.engine(engine.Or(m.Engine))
	if err != nil {
		return nil, err
	}
	req, _ := r.request(m, "", FindingsPrompt(report, m.Language), nil) // the built-in agent; it reads, not reviews
	if engine.Or(m.Engine) == engine.Claude {
		req.SessionID = uuid.NewString()
	}
	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()
	res, err := eng.Start(ctx, req)
	if err != nil {
		return nil, err
	}
	found, err := ParseFindings(res.Text)
	if err != nil {
		return nil, err
	}
	if err := r.Store.WriteFindings(id, found); err != nil {
		return nil, err
	}
	return found, nil
}

// FindingsPrompt asks to split a report into the changes it asks for.
func FindingsPrompt(report, language string) string {
	return `Below is a code review report. Split it into the separate changes it asks for. Do not use any tools and do not review anything yourself: use only the report.

Answer with a JSON array only, no prose and no code fences. One object per change:
{"severity": "critical" | "major" | "minor" | "nit", "title": "<short title, at most 80 characters>", "file": "<path relative to the repository, or empty>", "line": <line number, or 0>, "problem": "<what is wrong, 1-3 sentences>", "fix": "<what to change, 1-3 sentences; a short code snippet is fine>"}

Keep the report's order. Skip praise, summaries and points that ask for no change. If the report asks for no change, answer [].
Write title, problem and fix in ` + languageOr(language) + ` (keep code, identifiers and paths as is).

<report>
` + report + `
</report>`
}

// rawFinding is a finding as engines write it: the line may be a string.
type rawFinding struct {
	store.Finding
	Line json.RawMessage `json:"line"`
}

// ParseFindings reads the JSON array of findings from an engine's answer,
// which may have text (and brackets) around it.
func ParseFindings(text string) ([]store.Finding, error) {
	// The first non-empty array; an empty one (e.g. "[]string" in prose)
	// counts only if there is no other.
	var raw []rawFinding
	found := false
	for i := 0; i < len(text) && len(raw) == 0; i++ {
		if text[i] != '[' {
			continue
		}
		var try []rawFinding
		if err := json.NewDecoder(strings.NewReader(text[i:])).Decode(&try); err == nil {
			raw, found = try, true
		}
	}
	if !found {
		return nil, ErrNoFindings
	}
	out := make([]store.Finding, 0, len(raw))
	for _, r := range raw {
		f := r.Finding
		f.Title, f.Problem, f.Fix = strings.TrimSpace(f.Title), strings.TrimSpace(f.Problem), strings.TrimSpace(f.Fix)
		if f.Title == "" && f.Problem == "" {
			continue
		}
		f.Severity = strings.ToLower(strings.TrimSpace(f.Severity))
		if !slices.Contains(Severities, f.Severity) {
			f.Severity = "minor"
		}
		f.File = strings.TrimPrefix(strings.TrimSpace(f.File), "./")
		f.Line = 0
		if n, err := strconv.Atoi(strings.Trim(string(r.Line), `" `)); err == nil && n > 0 {
			f.Line = n
		}
		f.AgentRuns = 0
		out = append(out, f)
	}
	return out, nil
}

// FixPrompt is the task for a coding agent fixing findings of review m in
// its repository, on the reviewed branch.
func FixPrompt(m *store.Meta, findings []store.Finding) string {
	var b strings.Builder
	where := "branch " + m.Branch
	if m.PR != "" {
		where = "pull request " + m.PR + " (checked out as branch " + m.Branch + ")"
	}
	fmt.Fprintf(&b, "A code review of %s against %s asks for ", where, m.Base)
	if len(findings) == 1 {
		b.WriteString("this change. Make it.\n")
	} else {
		fmt.Fprintf(&b, "these %d changes. Make them.\n", len(findings))
	}
	for i, f := range findings {
		b.WriteString("\n")
		if len(findings) > 1 {
			fmt.Fprintf(&b, "%d. ", i+1)
		}
		fmt.Fprintf(&b, "[%s] %s\n", f.Severity, f.Title)
		if f.File != "" {
			loc := f.File
			if f.Line > 0 {
				loc += fmt.Sprintf(":%d", f.Line)
			}
			b.WriteString("Where: " + loc + "\n")
		}
		if f.Problem != "" {
			b.WriteString("Problem: " + f.Problem + "\n")
		}
		if f.Fix != "" {
			b.WriteString("Suggested fix: " + f.Fix + "\n")
		}
	}
	b.WriteString("\nFirst check that the problem is real in the current code; if it is not, say so and change nothing. Keep the change minimal and in the code's style, and add or update tests where the project has them. Run the relevant tests. Do not commit or push.")
	return b.String()
}
