package gitx_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/aldeeyar/deez-review/internal/gitx"
	"github.com/aldeeyar/deez-review/internal/testutil"
)

func TestToplevel(t *testing.T) {
	r := testutil.NewRepo(t)
	sub := filepath.Join(r.Dir, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := gitx.Toplevel(sub)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.EvalSymlinks(r.Dir) // macOS /var -> /private/var
	if got != want {
		t.Fatalf("Toplevel = %q, want %q", got, want)
	}
	if _, err := gitx.Toplevel(t.TempDir()); err == nil {
		t.Fatal("Toplevel outside a repo must fail")
	}
}

func TestDefaultBase(t *testing.T) {
	r := testutil.NewRepo(t)
	if got := gitx.DefaultBase(r.Dir); got != "main" {
		t.Fatalf("DefaultBase = %q, want main", got)
	}
	r.Git("remote", "set-head", "origin", "--delete")
	if got := gitx.DefaultBase(r.Dir); got != "main" {
		t.Fatalf("DefaultBase without origin/HEAD = %q, want fallback main", got)
	}
}

func TestResolveBranch(t *testing.T) {
	tests := []struct {
		name    string
		prepare func(r *testutil.Repo)
		want    string
		wantErr bool
	}{
		{
			name: "local only",
			prepare: func(r *testutil.Repo) {
				r.Git("checkout", "-q", "-b", "feat")
				r.Commit("a.go", "a")
			},
			want: "feat",
		},
		{
			name: "origin only",
			prepare: func(r *testutil.Repo) {
				r.Git("checkout", "-q", "-b", "feat")
				r.Commit("a.go", "a")
				r.Git("push", "-q", "origin", "feat")
				r.Git("checkout", "-q", "main")
				r.Git("branch", "-q", "-D", "feat")
			},
			want: "origin/feat",
		},
		{
			name: "local ahead of origin: review unpushed commits",
			prepare: func(r *testutil.Repo) {
				r.Git("checkout", "-q", "-b", "feat")
				r.Commit("a.go", "a")
				r.Git("push", "-q", "origin", "feat")
				r.Commit("b.go", "b")
			},
			want: "feat",
		},
		{
			name: "local equal to origin",
			prepare: func(r *testutil.Repo) {
				r.Git("checkout", "-q", "-b", "feat")
				r.Commit("a.go", "a")
				r.Git("push", "-q", "origin", "feat")
			},
			want: "feat",
		},
		{
			name: "local behind origin: review origin",
			prepare: func(r *testutil.Repo) {
				r.Git("checkout", "-q", "-b", "feat")
				r.Commit("a.go", "a")
				r.Git("push", "-q", "origin", "feat")
				r.Commit("b.go", "b")
				r.Git("push", "-q", "origin", "feat")
				r.Git("reset", "-q", "--hard", "HEAD~1")
			},
			want: "origin/feat",
		},
		{
			name:    "missing",
			prepare: func(*testutil.Repo) {},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := testutil.NewRepo(t)
			tt.prepare(r)
			got, err := gitx.ResolveBranch(r.Dir, "feat")
			if tt.wantErr {
				var nf *gitx.BranchNotFoundError
				if !errors.As(err, &nf) || nf.Name != "feat" {
					t.Fatalf("err = %v, want BranchNotFoundError{feat}", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Fatalf("ResolveBranch = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestResolveRefPrefersOrigin(t *testing.T) {
	r := testutil.NewRepo(t)
	r.Commit("local.txt", "unpushed") // local main is ahead, but the base should be origin's
	got, err := gitx.ResolveRef(r.Dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	if got != "origin/main" {
		t.Fatalf("ResolveRef = %q, want origin/main", got)
	}
	if _, err := gitx.ResolveRef(r.Dir, "nope"); err == nil {
		t.Fatal("missing ref must fail")
	}
}

func TestFetchUpdatesOrigin(t *testing.T) {
	r := testutil.NewRepo(t)
	// Another clone pushes a branch; ours sees it only after Fetch.
	other := testutil.NewRepo(t)
	other.Git("remote", "set-url", "origin", r.Origin)
	other.Git("fetch", "-q", "origin")
	other.Git("checkout", "-q", "-b", "feat", "origin/main")
	other.Commit("x.go", "x")
	other.Git("push", "-q", "origin", "feat")

	if _, err := gitx.ResolveBranch(r.Dir, "feat"); err == nil {
		t.Fatal("branch visible before fetch")
	}
	if err := gitx.Fetch(r.Dir, "feat"); err != nil {
		t.Fatal(err)
	}
	if got, err := gitx.ResolveBranch(r.Dir, "feat"); err != nil || got != "origin/feat" {
		t.Fatalf("after fetch: %q, %v", got, err)
	}
}

func TestChangesUnusualPaths(t *testing.T) {
	r := testutil.NewRepo(t)
	r.Git("checkout", "-q", "-b", "feat")
	r.Commit("файл.go", "package a\nvar x = 1\n")
	r.Commit("a b.py", "x = 1\n")
	changes, err := gitx.Changes(r.Dir, "main", "feat")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"файл.go": 2, "a b.py": 1}
	if len(changes) != len(want) {
		t.Fatalf("changes %+v", changes)
	}
	for _, c := range changes {
		if want[c.Path] != c.Lines {
			t.Errorf("change %+v", c)
		}
	}
}
