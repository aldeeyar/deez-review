package ghpr

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParse(t *testing.T) {
	tests := []struct {
		in   string
		want PR
		ok   bool
	}{
		{"https://github.com/acme/app/pull/42", PR{"github.com", "acme", "app", 42}, true},
		{" https://GitHub.com/acme/app/pull/42/files ", PR{"github.com", "acme", "app", 42}, true},
		{"https://github.kolesa-team.org/telephony/flow/pull/7#discussion_r1", PR{"github.kolesa-team.org", "telephony", "flow", 7}, true},
		{"https://github.com/acme/app/pull/42/", PR{"github.com", "acme", "app", 42}, true},
		{"feature/login", PR{}, false},
		{"https://github.com/acme/app/issues/42", PR{}, false},
		{"https://github.com/acme/app/pull/x", PR{}, false},
		{"https://github.com/acme/app/pull/0", PR{}, false},
		{"git@github.com:acme/app.git", PR{}, false},
		// Names become folder names and arguments.
		{"https://github.com/%2e%2e/%2e%2e/pull/1", PR{}, false},
		{"https://github.com/acme/../pull/1", PR{}, false},
		{"https://github.com/acme/.git/pull/1", PR{}, false},
		{"https://github.com/-x/app/pull/1", PR{}, false},
		{"https://github.com/acme/a%2Fb/pull/1", PR{}, false},
		{"https://../acme/app/pull/1", PR{}, false},
		{"https://github.com/acme/my.app_v-2/pull/3", PR{"github.com", "acme", "my.app_v-2", 3}, true},
	}
	for _, tt := range tests {
		got, ok := Parse(tt.in)
		if ok != tt.ok || got != tt.want {
			t.Errorf("Parse(%q) = %+v, %v; want %+v, %v", tt.in, got, ok, tt.want, tt.ok)
		}
	}
	if p, _ := Parse("https://github.com/acme/app/pull/42"); p.URL() != "https://github.com/acme/app/pull/42" || p.Branch() != "pr/42" {
		t.Fatalf("URL %q Branch %q", p.URL(), p.Branch())
	}
}

func TestSameRepo(t *testing.T) {
	pr := PR{"github.kolesa-team.org", "telephony", "flow", 7}
	for remote, want := range map[string]bool{
		"git@github.kolesa-team.org:telephony/flow.git":       true,
		"git@github.kolesa-team.org:Telephony/Flow":           true,
		"ssh://git@github.kolesa-team.org/telephony/flow.git": true,
		"https://github.kolesa-team.org/telephony/flow.git":   true,
		"https://github.kolesa-team.org/telephony/flow/":      true,
		"git@github.com:telephony/flow.git":                   false,
		"git@github.kolesa-team.org:telephony/other.git":      false,
		"/tmp/origin.git": false,
		"":                false,
	} {
		if got := SameRepo(remote, pr); got != want {
			t.Errorf("SameRepo(%q) = %v", remote, got)
		}
	}
}

func fakeGH(t *testing.T, script string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "gh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	orig := ghPath
	ghPath = path
	t.Cleanup(func() { ghPath = orig })
}

func TestView(t *testing.T) {
	pr := PR{"github.com", "acme", "app", 42}
	fakeGH(t, `[ "$1 $2 $3 $4 $5" = "pr view 42 --repo github.com/acme/app" ] || exit 2
printf '%s' '{"title":"Add login","body":"Users can log in.\n","baseRefName":"develop","headRefName":"feat/login"}'`)
	info, ok := View(pr)
	if !ok || info.BaseRefName != "develop" || info.Description() != "Add login\n\nUsers can log in." {
		t.Fatalf("View = %+v, %v", info, ok)
	}

	fakeGH(t, "echo 'not logged in' >&2; exit 1")
	if _, ok := View(pr); ok {
		t.Fatal("a failing gh must give no metadata")
	}
	ghPath = filepath.Join(t.TempDir(), "no-gh")
	if _, ok := View(pr); ok {
		t.Fatal("a missing gh must give no metadata")
	}
}

func TestSameRepoViaSSHAndRedact(t *testing.T) {
	pr := PR{"github.com", "acme", "app", 7}
	aliases := func(alias string) (string, bool) {
		if alias == "github-work" {
			return "github.com", true
		}
		return alias, true
	}
	for remote, want := range map[string]bool{
		"git@github-work:acme/app.git":          true,
		"ssh://git@github-work:22/acme/app.git": true,
		"git@github-work:acme/other.git":        false,
		"git@gitlab.com:acme/app.git":           false,
		"git@github.com:acme/app.git":           false, // matched by SameRepo already
	} {
		if got := SameRepoViaSSH(remote, pr, aliases); got != want {
			t.Errorf("SameRepoViaSSH(%q) = %v", remote, got)
		}
	}
	if got := Redact("https://x-access-token:secret@github.com/acme/app.git"); got != "https://github.com/acme/app.git" {
		t.Errorf("Redact = %q", got)
	}
	if got := Redact("git@github.com:acme/app.git"); got != "git@github.com:acme/app.git" {
		t.Errorf("Redact scp = %q", got)
	}
}
