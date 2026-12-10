package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/aldeeyar/deez-review/internal/config"
	"github.com/aldeeyar/deez-review/internal/engine"
	"github.com/aldeeyar/deez-review/internal/i18n"
	"github.com/aldeeyar/deez-review/internal/runner"
	"github.com/aldeeyar/deez-review/internal/setup"
)

func TestParseReviewArgs(t *testing.T) {
	tests := []struct {
		name      string
		args      []string
		wantModel string
		wantPos   []string
		wantErr   bool
	}{
		{name: "branch only", args: []string{"CORE-1"}, wantPos: []string{"CORE-1"}},
		{name: "branch and base", args: []string{"CORE-1", "develop"}, wantPos: []string{"CORE-1", "develop"}},
		{name: "model before", args: []string{"-m", "sonnet", "CORE-1"}, wantModel: "sonnet", wantPos: []string{"CORE-1"}},
		{name: "model after", args: []string{"CORE-1", "main", "--model", "haiku"}, wantModel: "haiku", wantPos: []string{"CORE-1", "main"}},
		{name: "model with =", args: []string{"--model=opus", "CORE-1"}, wantModel: "opus", wantPos: []string{"CORE-1"}},
		{name: "missing model value", args: []string{"CORE-1", "-m"}, wantErr: true},
		{name: "empty model", args: []string{"-m", " ", "CORE-1"}, wantErr: true},
		{name: "empty model with =", args: []string{"-m=", "CORE-1"}, wantErr: true},
		{name: "empty model quoted", args: []string{"--model", "", "CORE-1"}, wantErr: true},
		{name: "short model with =", args: []string{"-m=haiku", "CORE-1"}, wantModel: "haiku", wantPos: []string{"CORE-1"}},
		{name: "unknown flag", args: []string{"-x", "CORE-1"}, wantErr: true},
		{name: "no branch", args: []string{"-m", "opus"}, wantErr: true},
		{name: "too many", args: []string{"a", "b", "c"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			model, pos, err := parseReviewArgs(tt.args)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}
			if model != tt.wantModel || !slices.Equal(pos, tt.wantPos) {
				t.Fatalf("got %q %q, want %q %q", model, pos, tt.wantModel, tt.wantPos)
			}
		})
	}
}

func TestExtractFlag(t *testing.T) {
	tests := []struct {
		args     []string
		wantLang string
		wantRest []string
		wantErr  bool
	}{
		{args: []string{"feat"}, wantRest: []string{"feat"}},
		{args: []string{"--lang", "ru", "feat"}, wantLang: "ru", wantRest: []string{"feat"}},
		{args: []string{"doctor", "-lang=en"}, wantLang: "en", wantRest: []string{"doctor"}},
		{args: []string{"--lang", "de"}, wantErr: true},
		{args: []string{"--lang"}, wantErr: true},
	}
	for _, tt := range tests {
		lang, rest, err := extractFlag(tt.args, "lang", []string{"en", "ru"})
		if (err != nil) != tt.wantErr {
			t.Fatalf("%q: err = %v", tt.args, err)
		}
		if !tt.wantErr && (lang != tt.wantLang || !slices.Equal(rest, tt.wantRest)) {
			t.Fatalf("%q: got %q %q", tt.args, lang, rest)
		}
	}
}

func TestExtractEngineKeepsOtherFlags(t *testing.T) {
	name, rest, err := extractFlag([]string{"-m", "opus", "--engine=codex", "feat"}, "engine", []string{"claude", "codex"})
	if err != nil || name != "codex" || !slices.Equal(rest, []string{"-m", "opus", "feat"}) {
		t.Fatalf("got %q %q %v", name, rest, err)
	}
	if _, _, err := extractFlag([]string{"--engine", "gemini"}, "engine", []string{"claude", "codex"}); err == nil {
		t.Fatal("unknown engine accepted")
	}
}

func TestCheckTextCoversAllChecks(t *testing.T) {
	s := i18n.For("en")
	checks := []setup.Check{
		{ID: setup.CheckClaude, Status: setup.OK, Arg: "v1"},
		{ID: setup.CheckClaude, Status: setup.Fail},
		{ID: setup.CheckCodex, Status: setup.OK, Arg: "v2"},
		{ID: setup.CheckCodex, Status: setup.Fail},
		{ID: setup.CheckGit, Status: setup.OK},
		{ID: setup.CheckGit, Status: setup.Fail},
		{ID: setup.CheckDirs, Status: setup.OK, Arg: "/c", Arg2: "/d"},
		{ID: setup.CheckDirs, Status: setup.Fail, Arg: "boom"},
		{ID: setup.CheckMigrate, Status: setup.OK, Arg: "/old", Arg2: "/new"},
		{ID: setup.CheckConfig, Status: setup.OK, Arg: "/c.json", Created: true},
		{ID: setup.CheckConfig, Status: setup.OK, Arg: "/c.json"},
		{ID: setup.CheckConfig, Status: setup.Fail, Arg: "bad"},
		{ID: setup.CheckAgent, Status: setup.OK},
		{ID: setup.CheckAgent, Status: setup.OK, Arg: "x", Detected: true},
		{ID: setup.CheckAgent, Status: setup.OK, Arg: "x"},
		{ID: setup.CheckAgent, Status: setup.Warn, Arg: "x"},
		{ID: setup.CheckPath, Status: setup.Warn, Arg: "/bin"},
	}
	for _, c := range checks {
		got := checkText(s, c)
		if got == "" || got == string(c.ID) || strings.Contains(got, "%!") {
			t.Errorf("checkText(%+v) = %q", c, got)
		}
	}
}

func TestBuildVersion(t *testing.T) {
	old := version
	defer func() { version = old }()
	version = "v1.2.3"
	if got := buildVersion(); got != "v1.2.3" {
		t.Fatalf("buildVersion = %q", got)
	}
	version = ""
	if got := buildVersion(); got == "" {
		t.Fatal("buildVersion must never be empty")
	}
}

func TestApplyConfigChecksTheReviewsEngine(t *testing.T) {
	r := &runner.Runner{}
	applyConfig(r, config.Config{Engine: engine.Claude}, setup.Env{Home: t.TempDir()})
	// A plugin agent works only alone with Claude.
	if err := r.CheckAgent(t.TempDir(), engine.Claude, []string{"p:a"}); err != nil {
		t.Fatalf("claude with a plugin agent: %v", err)
	}
	if err := r.CheckAgent(t.TempDir(), engine.Codex, []string{"p:a"}); err == nil {
		t.Fatal("codex picked for one review must reject a plugin agent")
	}
}
