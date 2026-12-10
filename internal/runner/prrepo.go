package runner

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/aldeeyar/deez-review/internal/ghpr"
	"github.com/aldeeyar/deez-review/internal/gitx"
)

// PRCloneError is returned when a PR's repository is not cloned anywhere
// and cloning it failed.
type PRCloneError struct {
	Repo string // owner/repo
	Err  error
}

func (e *PRCloneError) Error() string {
	return fmt.Sprintf("clone %s: %v", e.Repo, e.Err)
}

func (e *PRCloneError) Unwrap() error { return e.Err }

// repoScanDepth is how deep RepoDirs are searched for clones.
const repoScanDepth = 3

// cloneMarker, inside .git of our clones, names the repository cloned
// there (host/owner/repo): its origin may differ after a rename.
const cloneMarker = "deez-review-clone"

// locatePRRepo finds a clone of pr's repository: dir (the folder given or
// the current one), a repository reviewed before, one under RepoDirs or
// an earlier clone of ours. Without any, it clones the repository into
// ClonesDir. ours reports a clone of ours: code the user never chose to
// clone, so it is not trusted.
func (r *Runner) locatePRRepo(dir string, pr ghpr.PR) (repo string, ours bool, err error) {
	matches := func(dir string) bool {
		remote, err := gitx.RemoteURL(dir)
		return err == nil && (ghpr.SameRepo(remote, pr) || sameRepoResolved(dir, remote, pr))
	}
	found := func(dir string) (string, bool, error) { return dir, r.inClones(dir), nil }
	if dir != "" {
		if top, err := gitx.Toplevel(dir); err == nil && matches(top) {
			return found(top)
		}
	}
	if r.Store != nil {
		reviews, _ := r.Store.List()
		seen := map[string]bool{}
		for _, m := range reviews { // newest first
			if seen[m.Repo] {
				continue
			}
			seen[m.Repo] = true
			if isDir(m.Repo) && matches(m.Repo) {
				return found(m.Repo)
			}
		}
	}
	for _, root := range r.RepoDirs {
		if dir := findClone(root, repoScanDepth, matches); dir != "" {
			return found(dir)
		}
	}
	name := pr.Owner + "/" + pr.Repo
	if r.ClonesDir == "" {
		return "", false, &PRCloneError{Repo: name, Err: errors.New("no folder for clones")}
	}
	target := filepath.Join(r.ClonesDir, pr.Host, pr.Owner, pr.Repo)
	if rel, err := filepath.Rel(r.ClonesDir, target); err != nil || len(strings.Split(rel, string(filepath.Separator))) != 3 || strings.HasPrefix(rel, "..") {
		return "", false, &PRCloneError{Repo: name, Err: fmt.Errorf("bad repository name %q", name)}
	}
	if isDir(filepath.Join(target, ".git")) {
		// Never removed: another review may be reading it.
		if marker, _ := os.ReadFile(filepath.Join(target, ".git", cloneMarker)); strings.TrimSpace(string(marker)) == pr.Host+"/"+name || matches(target) {
			return target, true, nil
		}
		return "", false, &PRCloneError{Repo: name, Err: fmt.Errorf("%s holds another repository", target)}
	}
	if err := r.cloneInto(pr, target); err != nil {
		return "", false, &PRCloneError{Repo: name, Err: err}
	}
	return target, true, nil
}

// inClones reports whether dir is inside ClonesDir.
func (r *Runner) inClones(dir string) bool {
	if r.ClonesDir == "" {
		return false
	}
	rel, err := filepath.Rel(r.ClonesDir, dir)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// staleClone is how old an unfinished clone's folder must be to be removed.
const staleClone = 2 * time.Hour

// cloneInto clones pr's repository to target, which holds no repository,
// through a temporary folder, so a failed clone leaves nothing behind and
// a concurrent one wins.
func (r *Runner) cloneInto(pr ghpr.PR, target string) error {
	parent := filepath.Dir(target)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return err
	}
	if err := os.RemoveAll(target); err != nil { // a leftover that is no repository
		return err
	}
	prefix := "." + pr.Repo + "-"
	if entries, err := os.ReadDir(parent); err == nil { // clones cut short by a killed process
		for _, e := range entries {
			if info, err := e.Info(); err == nil && e.IsDir() && strings.HasPrefix(e.Name(), prefix) && time.Since(info.ModTime()) > staleClone {
				_ = os.RemoveAll(filepath.Join(parent, e.Name()))
			}
		}
	}
	tmp, err := os.MkdirTemp(parent, prefix)
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	dest := filepath.Join(tmp, pr.Repo)
	clone := r.Clone
	if clone == nil {
		clone = gitx.CloneGitHub
	}
	if err := clone(pr.Host, pr.Owner, pr.Repo, dest); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dest, ".git", cloneMarker), []byte(pr.Host+"/"+pr.Owner+"/"+pr.Repo+"\n"), 0o600); err != nil {
		return err
	}
	if err := os.Rename(dest, target); err != nil && !isDir(filepath.Join(target, ".git")) {
		return err
	}
	return nil
}

// findClone walks root up to depth levels for a git repository matching;
// it does not descend into repositories, hidden folders or dependencies.
func findClone(root string, depth int, matches func(string) bool) string {
	root = expandHome(root)
	if isDir(filepath.Join(root, ".git")) || isFile(filepath.Join(root, ".git")) {
		if matches(root) {
			return root
		}
		return ""
	}
	if depth == 0 {
		return ""
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() || strings.HasPrefix(name, ".") || slices.Contains([]string{"node_modules", "vendor", "third_party"}, name) {
			continue
		}
		if found := findClone(filepath.Join(root, name), depth-1, matches); found != "" {
			return found
		}
	}
	return ""
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
	return p
}

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

func isFile(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular()
}
