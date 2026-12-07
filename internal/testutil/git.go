// Package testutil builds throwaway git repositories for tests.
package testutil

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Repo is a clone of a bare "origin", both in t.TempDir().
type Repo struct {
	t      *testing.T
	Dir    string // working clone
	Origin string // bare remote
}

// NewRepo creates origin with a main branch holding one commit, and a clone.
func NewRepo(t *testing.T) *Repo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	root := t.TempDir()
	r := &Repo{t: t, Dir: filepath.Join(root, "work"), Origin: filepath.Join(root, "origin.git")}
	r.git(root, "init", "-q", "--bare", "-b", "main", r.Origin)
	r.git(root, "clone", "-q", r.Origin, r.Dir)
	r.Commit("README.md", "hello\n")
	r.Git("push", "-q", "origin", "main")
	r.git(r.Origin, "symbolic-ref", "HEAD", "refs/heads/main")
	r.Git("remote", "set-head", "origin", "main")
	return r
}

// Git runs git in the clone and returns trimmed stdout.
func (r *Repo) Git(args ...string) string {
	r.t.Helper()
	return r.git(r.Dir, args...)
}

// Commit writes a file and commits it on the current branch.
func (r *Repo) Commit(name, content string) {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(r.Dir, name), []byte(content), 0o644); err != nil {
		r.t.Fatal(err)
	}
	r.Git("add", name)
	r.Git("commit", "-q", "-m", "change "+name)
}

func (r *Repo) git(dir string, args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}
