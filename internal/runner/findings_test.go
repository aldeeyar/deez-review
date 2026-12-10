package runner

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aldeeyar/deez-review/internal/store"
)

func TestParseFindings(t *testing.T) {
	text := "Here they are:\n```json\n[{\"severity\":\"MAJOR\",\"title\":\" Close the body \",\"file\":\"./a/b.go\",\"line\":12,\"problem\":\"leak\",\"fix\":\"defer Close\",\"agent_runs\":3}," +
		"{\"severity\":\"blocker\",\"title\":\"t\",\"problem\":\"p\"},{\"title\":\"\",\"problem\":\"\"},{\"severity\":\"nit\",\"title\":\"x\",\"line\":-1}]\n```"
	got, err := ParseFindings(text)
	if err != nil {
		t.Fatal(err)
	}
	want := []store.Finding{
		{Severity: "major", Title: "Close the body", File: "a/b.go", Line: 12, Problem: "leak", Fix: "defer Close"},
		{Severity: "minor", Title: "t", Problem: "p"},
		{Severity: "nit", Title: "x"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%d: got %+v, want %+v", i, got[i], want[i])
		}
	}
	// Brackets in the prose around it, a line as a string.
	got, err = ParseFindings("It returns []string. The [critical] one first:\n[{\"severity\":\"critical\",\"title\":\"A\",\"line\":\"12\"}]\nSee a[i] and [1].")
	if err != nil || len(got) != 1 || got[0].Title != "A" || got[0].Line != 12 {
		t.Fatalf("with brackets around: %+v, %v", got, err)
	}
	if got, err := ParseFindings("[]"); err != nil || len(got) != 0 {
		t.Fatalf("empty: %v %v", got, err)
	}
	for _, bad := range []string{"no list here", "[{oops"} {
		if _, err := ParseFindings(bad); !errors.Is(err, ErrNoFindings) {
			t.Fatalf("%q: err = %v", bad, err)
		}
	}
}

func TestFindingsTakenOnceAndCached(t *testing.T) {
	repo := repoWithFeature(t)
	fake := &fakeClaude{startText: `[{"severity":"critical","title":"Nil map","file":"a.go","line":3,"problem":"panics","fix":"make it"}]`}
	r := &Runner{Store: store.New(t.TempDir()), Engines: only(fake)}
	m, err := r.Create(NewReview{Repo: repo.Dir, Branch: "feat"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Findings(context.Background(), m.ID, false); !errors.Is(err, ErrNotDone) {
		t.Fatalf("running review: err = %v", err)
	}
	m.Status = store.StatusDone
	m.Language = "Russian"
	if err := r.Store.Save(m); err != nil {
		t.Fatal(err)
	}
	if err := r.Store.WriteReport(m.ID, "**[critical] Nil map** in a.go:3"); err != nil {
		t.Fatal(err)
	}
	got, err := r.Findings(context.Background(), m.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Title != "Nil map" || len(fake.startCalls) != 1 {
		t.Fatalf("findings %+v, calls %d", got, len(fake.startCalls))
	}
	if !strings.Contains(fake.lastPrompt, "**[critical] Nil map** in a.go:3") || !strings.Contains(fake.lastPrompt, "in Russian") || fake.startCalls[0] == "" {
		t.Fatalf("prompt:\n%s\nsession %q", fake.lastPrompt, fake.startCalls[0])
	}
	if _, err := r.Findings(context.Background(), m.ID, false); err != nil || len(fake.startCalls) != 1 {
		t.Fatalf("not cached: calls %d, err %v", len(fake.startCalls), err)
	}
	if _, err := r.Findings(context.Background(), m.ID, true); err != nil || len(fake.startCalls) != 2 {
		t.Fatalf("refresh: calls %d, err %v", len(fake.startCalls), err)
	}
}

func TestFixPrompt(t *testing.T) {
	m := &store.Meta{Branch: "pr/7", Base: "main", PR: "https://github.com/acme/app/pull/7"}
	one := FixPrompt(m, []store.Finding{{Severity: "major", Title: "Close body", File: "a.go", Line: 4, Problem: "leak", Fix: "defer"}})
	for _, want := range []string{"pull request https://github.com/acme/app/pull/7", "branch pr/7", "against main", "[major] Close body", "Where: a.go:4", "Problem: leak", "Suggested fix: defer", "Do not commit"} {
		if !strings.Contains(one, want) {
			t.Fatalf("prompt lacks %q:\n%s", want, one)
		}
	}
	two := FixPrompt(&store.Meta{Branch: "feat", Base: "main"}, []store.Finding{{Severity: "nit", Title: "a"}, {Severity: "minor", Title: "b", File: "x.go"}})
	for _, want := range []string{"branch feat", "these 2 changes", "1. [nit] a", "2. [minor] b", "Where: x.go\n"} {
		if !strings.Contains(two, want) {
			t.Fatalf("prompt lacks %q:\n%s", want, two)
		}
	}
}
