// Package ghpr turns a GitHub pull request link into what a review needs:
// the PR's head fetched as a local ref and, when the gh CLI is available,
// its base branch, title and description. It only reads: nothing is ever
// written to GitHub.
package ghpr

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// PR identifies a pull request.
type PR struct {
	Host, Owner, Repo string
	Number            int
}

// URL is the PR's canonical link.
func (p PR) URL() string {
	return fmt.Sprintf("https://%s/%s/%s/pull/%d", p.Host, p.Owner, p.Repo, p.Number)
}

// Branch is the name the PR's head is reviewed under: its ref is
// refs/remotes/origin/pr/<n>, so it resolves as origin/pr/<n>.
func (p PR) Branch() string { return "pr/" + strconv.Itoa(p.Number) }

// Parse recognizes https://<host>/<owner>/<repo>/pull/<n>, with anything
// after the number (/files, #discussion…, ?query) ignored.
func Parse(s string) (PR, bool) {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return PR{}, false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 4 || parts[2] != "pull" || parts[0] == "" || parts[1] == "" {
		return PR{}, false
	}
	n, err := strconv.Atoi(parts[3])
	if err != nil || n <= 0 {
		return PR{}, false
	}
	p := PR{Host: strings.ToLower(u.Hostname()), Owner: parts[0], Repo: strings.TrimSuffix(parts[1], ".git"), Number: n}
	// They become folder names and command arguments: only what GitHub
	// allows in names, never "..", "." or a leading "-".
	if !validName(p.Host) || !validName(p.Owner) || !validName(p.Repo) {
		return PR{}, false
	}
	return p, true
}

// validName reports whether s is a plain host, owner or repository name.
func validName(s string) bool {
	if s == "" || s == "." || s == ".." || strings.HasPrefix(s, "-") || strings.HasPrefix(s, ".") {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

// SameRepo reports whether a git remote URL (scp-like git@host:o/r.git,
// ssh://, https://) points at the PR's repository.
func SameRepo(remote string, p PR) bool {
	host, path, ok := splitRemote(strings.TrimSpace(remote))
	if !ok {
		return false
	}
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	return strings.EqualFold(host, p.Host) && strings.EqualFold(path, p.Owner+"/"+p.Repo)
}

// SameRepoViaSSH is SameRepo for a remote whose host is an ssh alias
// (Host github-work / HostName github.com in ~/.ssh/config): hostname
// resolves the alias, as `ssh -G` does.
func SameRepoViaSSH(remote string, p PR, hostname func(alias string) (string, bool)) bool {
	host, path, ok := splitRemote(strings.TrimSpace(remote))
	if !ok || host == "" || strings.EqualFold(host, p.Host) {
		return false
	}
	real, ok := hostname(host)
	if !ok {
		return false
	}
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	return strings.EqualFold(real, p.Host) && strings.EqualFold(path, p.Owner+"/"+p.Repo)
}

// SSHHostname resolves an ssh host alias with `ssh -G` (reads the config
// only, connects nowhere).
func SSHHostname(alias string) (string, bool) {
	if strings.HasPrefix(alias, "-") {
		return "", false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ssh", "-G", "--", alias).Output()
	if err != nil {
		return "", false
	}
	for _, line := range strings.Split(string(out), "\n") {
		if v, ok := strings.CutPrefix(line, "hostname "); ok {
			return strings.TrimSpace(v), true
		}
	}
	return "", false
}

// Redact drops credentials from a remote URL before it is shown.
func Redact(remote string) string {
	if u, err := url.Parse(remote); err == nil && u.User != nil && strings.Contains(remote, "://") {
		u.User = nil
		return u.String()
	}
	return remote
}

func splitRemote(remote string) (host, path string, ok bool) {
	if strings.Contains(remote, "://") {
		u, err := url.Parse(remote)
		if err != nil {
			return "", "", false
		}
		return u.Hostname(), u.Path, true
	}
	// scp-like: [user@]host:path
	at := strings.LastIndex(remote, "@")
	colon := strings.Index(remote, ":")
	if colon < 0 || colon < at {
		return "", "", false
	}
	return remote[at+1 : colon], remote[colon+1:], true
}

// Info is what gh tells about a PR.
type Info struct {
	Title       string `json:"title"`
	Body        string `json:"body"`
	BaseRefName string `json:"baseRefName"`
	HeadRefName string `json:"headRefName"`
}

// Description is the PR's title and body as a task description.
func (i Info) Description() string {
	return strings.TrimSpace(i.Title + "\n\n" + strings.TrimSpace(i.Body))
}

// ghTimeout bounds the gh call; ghPath is replaceable in tests.
var (
	ghTimeout = 20 * time.Second
	ghPath    = "gh"
)

// View asks gh about the PR. ok is false when gh is not installed, not
// logged in to the PR's host, or fails otherwise: the caller then goes on
// without the metadata. gh never prompts here.
func View(p PR) (info Info, ok bool) {
	bin, err := exec.LookPath(ghPath)
	if err != nil {
		return Info{}, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), ghTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "pr", "view", strconv.Itoa(p.Number),
		"--repo", p.Host+"/"+p.Owner+"/"+p.Repo,
		"--json", "title,body,baseRefName,headRefName")
	cmd.Env = append(os.Environ(), "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "NO_COLOR=1")
	out, err := cmd.Output()
	if err != nil || json.Unmarshal(out, &info) != nil {
		return Info{}, false
	}
	return info, true
}
