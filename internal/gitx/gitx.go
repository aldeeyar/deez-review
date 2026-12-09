// Package gitx holds the few git helpers review needs.
package gitx

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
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
