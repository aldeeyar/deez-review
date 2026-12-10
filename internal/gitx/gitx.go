// Package gitx holds the few git helpers review needs.
package gitx

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	cmdTimeout   = 10 * time.Second
	fetchTimeout = 30 * time.Second
)

// BranchNotFoundError means a branch exists neither locally nor on origin.
type BranchNotFoundError struct{ Name string }

func (e *BranchNotFoundError) Error() string {
	return fmt.Sprintf("branch %q not found locally or on origin", e.Name)
}

// Toplevel returns the root of the git work tree containing dir.
func Toplevel(dir string) (string, error) {
	out, err := run(dir, cmdTimeout, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", fmt.Errorf("%s is not inside a git repository", dir)
	}
	return out, nil
}

// DefaultBase returns origin's default branch name, falling back to main.
func DefaultBase(dir string) string {
	out, err := run(dir, cmdTimeout, "symbolic-ref", "--short", "refs/remotes/origin/HEAD")
	if err != nil || out == "" {
		return "main"
	}
	return strings.TrimPrefix(out, "origin/")
}

// Fetch refreshes the given branches from origin, never prompting for
// credentials. Callers ignore errors on purpose (offline, local-only branches).
func Fetch(dir string, branches ...string) error {
	_, err := run(dir, fetchTimeout, append([]string{"fetch", "-q", "origin"}, branches...)...)
	return err
}

// FetchPR fetches a GitHub pull request's head (refs/pull/<n>/head, which
// GitHub and GitHub Enterprise publish for every PR, forks included) into
// refs/remotes/origin/pr/<n>. Nothing is checked out.
func FetchPR(dir string, number int) error {
	spec := fmt.Sprintf("+refs/pull/%d/head:refs/remotes/origin/pr/%d", number, number)
	_, err := run(dir, fetchTimeout, "fetch", "-q", "origin", spec)
	var exit *exec.ExitError
	if errors.As(err, &exit) && len(exit.Stderr) > 0 {
		return errors.New(strings.TrimSpace(string(exit.Stderr)))
	}
	return err
}

// ExpandedRemoteURL returns origin's URL with url.*.insteadOf applied:
// the address git actually fetches from.
func ExpandedRemoteURL(dir string) (string, error) {
	return run(dir, cmdTimeout, "ls-remote", "--get-url", "origin")
}

// Change is a changed file and its added+deleted line count (1 for a
// binary file).
type Change struct {
	Path  string
	Lines int
}

// Changes lists the files changed on branch since it forked from base.
func Changes(dir, base, branch string) ([]Change, error) {
	// -z: paths come unquoted, whatever characters they hold.
	out, err := run(dir, cmdTimeout, "diff", "--numstat", "-z", "--no-renames", base+"..."+branch)
	if err != nil {
		return nil, err
	}
	var changes []Change
	for _, line := range strings.Split(out, "\x00") {
		f := strings.SplitN(line, "\t", 3)
		if len(f) != 3 {
			continue
		}
		added, errA := strconv.Atoi(f[0])
		deleted, errD := strconv.Atoi(f[1])
		lines := added + deleted
		if errA != nil || errD != nil {
			lines = 1 // binary: "-\t-"
		}
		changes = append(changes, Change{Path: f[2], Lines: lines})
	}
	return changes, nil
}

// RemoteURL returns origin's URL as configured (url.*.insteadOf rewrites
// are not applied, so it names the repository the user cloned).
func RemoteURL(dir string) (string, error) {
	return run(dir, cmdTimeout, "config", "--get", "remote.origin.url")
}

// ResolveRef prefers origin/<name>, then the local <name>. Use it for the
// base branch, whose local copy is often stale.
func ResolveRef(dir, name string) (string, error) {
	for _, ref := range []string{"origin/" + name, name} {
		if exists(dir, ref) {
			return ref, nil
		}
	}
	return "", &BranchNotFoundError{Name: name}
}

// ResolveBranch picks the ref to review: the local branch when it has
// everything origin has (so unpushed commits are reviewed too), otherwise
// origin/<name>.
func ResolveBranch(dir, name string) (string, error) {
	local, remote := exists(dir, name), exists(dir, "origin/"+name)
	switch {
	case local && !remote:
		return name, nil
	case local && remote:
		if _, err := run(dir, cmdTimeout, "merge-base", "--is-ancestor", "origin/"+name, name); err == nil {
			return name, nil
		}
		return "origin/" + name, nil
	case remote:
		return "origin/" + name, nil
	}
	return "", &BranchNotFoundError{Name: name}
}

func exists(dir, ref string) bool {
	_, err := run(dir, cmdTimeout, "rev-parse", "-q", "--verify", ref+"^{commit}")
	return err == nil
}

func run(dir string, timeout time.Duration, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	// Never block on a password/passphrase prompt: the TUI owns the terminal.
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_SSH_COMMAND=ssh -o BatchMode=yes")
	cmd.Stdin = nil
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

// cloneTimeout bounds cloning a whole repository.
const cloneTimeout = 15 * time.Minute

// CloneGitHub clones https://host/owner/repo into dest, never prompting.
// It uses the gh CLI when it is installed (its login reaches private
// repositories, and later fetches in the clone use it too), else git.
func CloneGitHub(host, owner, repo, dest string) error {
	url := fmt.Sprintf("https://%s/%s/%s", host, owner, repo)
	env := append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GH_PROMPT_DISABLED=1", "GIT_SSH_COMMAND=ssh -o BatchMode=yes")
	var ghErr error
	if gh, err := exec.LookPath("gh"); err == nil {
		if ghErr = runCmd(env, cloneTimeout, gh, "repo", "clone", url, dest, "--", "-q"); ghErr == nil {
			// Only this clone's https fetches ask gh for the token, as
			// `gh auth setup-git` would do globally.
			key := "credential.https://" + host + ".helper"
			_, _ = run(dest, cmdTimeout, "config", "--local", key, "")
			_, _ = run(dest, cmdTimeout, "config", "--local", "--add", key, "!'"+gh+"' auth git-credential")
			return nil
		}
		_ = os.RemoveAll(dest)
	}
	err := runCmd(env, cloneTimeout, "git", "clone", "-q", url+".git", dest)
	if err != nil && ghErr != nil {
		return fmt.Errorf("gh: %v; git: %w", ghErr, err)
	}
	return err
}

// runCmd runs a command, returning its stderr as the error.
func runCmd(env []string, timeout time.Duration, name string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		if msg := strings.TrimSpace(string(out)); msg != "" {
			return fmt.Errorf("%w: %s", err, msg)
		}
	}
	return err
}

// CurrentBranch is the branch checked out in dir ("" when detached).
func CurrentBranch(dir string) (string, error) {
	out, err := run(dir, cmdTimeout, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		if _, headErr := run(dir, cmdTimeout, "rev-parse", "--verify", "HEAD"); headErr == nil {
			return "", nil // detached
		}
		return "", fmt.Errorf("%s: no checked-out commit", dir)
	}
	return out, nil
}

// Changed lists the uncommitted changes in dir, untracked files included,
// as `git status --porcelain` lines.
func Changed(dir string) ([]string, error) {
	out, err := run(dir, cmdTimeout, "status", "--porcelain")
	if err != nil {
		return nil, gitErr("status", err)
	}
	if out == "" {
		return nil, nil
	}
	return strings.Split(out, "\n"), nil
}

// Stash puts the uncommitted changes, untracked files included, into a
// new stash entry.
func Stash(dir, message string) error {
	_, err := run(dir, fetchTimeout, "stash", "push", "--include-untracked", "-m", message)
	return gitErr("stash", err)
}

// Switch checks out branch. A missing local branch is created at start
// (e.g. origin/<branch>); an existing one is fast-forwarded to start when
// it can be.
func Switch(dir, branch, start string) error {
	if exists(dir, "refs/heads/"+branch) {
		if _, err := run(dir, fetchTimeout, "switch", "-q", branch); err != nil {
			return gitErr("switch", err)
		}
		if start != "" {
			_, _ = run(dir, fetchTimeout, "merge", "-q", "--ff-only", start) // best effort: local commits win
		}
		return nil
	}
	_, err := run(dir, fetchTimeout, "switch", "-q", "-c", branch, start)
	return gitErr("switch", err)
}

// gitErr adds git's message to a failed command's error.
func gitErr(what string, err error) error {
	if err == nil {
		return nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && len(exit.Stderr) > 0 {
		return fmt.Errorf("git %s: %s", what, strings.TrimSpace(string(exit.Stderr)))
	}
	return fmt.Errorf("git %s: %w", what, err)
}

// ErrNotBranch means a name cannot be checked out as a branch.
var ErrNotBranch = errors.New("not a branch")

// SwitchCheck is what switching to a branch would do.
type SwitchCheck struct {
	// Diverged: the local branch and start both have commits the other
	// lacks, so the local branch stays as it is.
	Diverged bool
}

// CheckSwitch reports whether Switch(dir, branch, start) can work, before
// anything in the folder is changed.
func CheckSwitch(dir, branch, start string) (SwitchCheck, error) {
	if _, err := run(dir, cmdTimeout, "check-ref-format", "--branch", branch); err != nil || strings.HasPrefix(branch, "-") {
		return SwitchCheck{}, fmt.Errorf("%q: %w", branch, ErrNotBranch)
	}
	local := exists(dir, "refs/heads/"+branch)
	hasStart := start != "" && exists(dir, start)
	if !local && !hasStart {
		return SwitchCheck{}, &BranchNotFoundError{Name: branch}
	}
	if local {
		if other := worktreeOf(dir, branch); other != "" {
			return SwitchCheck{}, fmt.Errorf("branch %s is checked out in another worktree: %s", branch, other)
		}
	}
	var c SwitchCheck
	if local && hasStart {
		c.Diverged = !ancestor(dir, "refs/heads/"+branch, start) && !ancestor(dir, start, "refs/heads/"+branch)
	}
	return c, nil
}

// worktreeOf is another worktree of dir's repository with branch checked
// out, or "".
func worktreeOf(dir, branch string) string {
	out, err := run(dir, cmdTimeout, "worktree", "list", "--porcelain")
	if err != nil {
		return ""
	}
	self, _ := Toplevel(dir)
	path := ""
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(line, "worktree "):
			path = strings.TrimPrefix(line, "worktree ")
		case line == "branch refs/heads/"+branch && !samePath(path, self):
			return path
		}
	}
	return ""
}

func samePath(a, b string) bool {
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	return errA == nil && errB == nil && ra == rb
}

func ancestor(dir, a, b string) bool {
	_, err := run(dir, cmdTimeout, "merge-base", "--is-ancestor", a, b)
	return err == nil
}

// CommitTrackedCmd commits the changes of tracked files (`git commit -a`);
// untracked files stay as they are. It is a command so that hooks and
// signing can use the terminal.
func CommitTrackedCmd(dir, message string) *exec.Cmd {
	cmd := exec.Command("git", "commit", "-q", "-a", "-m", message)
	cmd.Dir = dir
	return cmd
}
