package setup

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/aldeeyar/deez-review/internal/config"
	"github.com/aldeeyar/deez-review/internal/store"
)

type fakeEnv struct {
	Env
	root string
}

// newEnv builds an isolated environment; tools lists binaries "in PATH".
func newEnv(t *testing.T, tools ...string) fakeEnv {
	t.Helper()
	root := t.TempDir()
	have := map[string]bool{}
	for _, tool := range tools {
		have[tool] = true
	}
	binDir := filepath.Join(root, "bin")
	return fakeEnv{root: root, Env: Env{
		LookPath: func(f string) (string, error) {
			if have[f] {
				return filepath.Join(binDir, f), nil
			}
			return "", exec.ErrNotFound
		},
		Output: func(name string, args ...string) (string, error) {
			return "2.1.337 (Claude Code)\nextra", nil
		},
		Home:          filepath.Join(root, "home"),
		PathList:      binDir,
		Exe:           filepath.Join(binDir, "deez-review"),
		ConfigPath:    filepath.Join(root, "config", "deez-review", "config.json"),
		DataDir:       filepath.Join(root, "data", "deez-review"),
		LegacyDataDir: filepath.Join(root, "data", "review"),
	}}
}

func find(checks []Check, id CheckID) *Check {
	for i := range checks {
		if checks[i].ID == id {
			return &checks[i]
		}
	}
	return nil
}

func TestDoctorFreshEnvironment(t *testing.T) {
	e := newEnv(t, "claude", "git")
	cfg, checks, ok := Doctor(e.Env)
	if !ok {
		t.Fatalf("doctor failed: %+v", checks)
	}
	if c := find(checks, CheckClaude); c == nil || c.Arg != "2.1.337 (Claude Code)" {
		t.Fatalf("claude check: %+v", c)
	}
	for _, dir := range []string{filepath.Dir(e.ConfigPath), e.DataDir} {
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
			t.Fatalf("%s not created", dir)
		}
	}
	saved, exists, err := config.Load(e.ConfigPath)
	if err != nil || !exists || !reflect.DeepEqual(saved, cfg) || len(cfg.Claude.Agents) != 0 || cfg.Language != "en" {
		t.Fatalf("config = %+v exists=%v err=%v", saved, exists, err)
	}
	if c := find(checks, CheckConfig); c == nil || !c.Created {
		t.Fatal("config not reported as created")
	}
	if find(checks, CheckPath) != nil {
		t.Fatal("binary dir is in PATH; no warning expected")
	}
}

func TestDoctorIsIdempotent(t *testing.T) {
	e := newEnv(t, "claude", "git")
	first, _, _ := Doctor(e.Env)
	second, checks, ok := Doctor(e.Env)
	if !ok || !reflect.DeepEqual(first, second) {
		t.Fatalf("second run changed config: %+v vs %+v", first, second)
	}
	if c := find(checks, CheckConfig); c == nil || c.Created {
		t.Fatal("second run must not recreate the config")
	}
}

func TestDoctorMissingTools(t *testing.T) {
	tests := []struct {
		name  string
		tools []string
		fail  CheckID
	}{
		{"no claude", []string{"git"}, CheckClaude},
		{"no git", []string{"claude"}, CheckGit},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t, tt.tools...)
			_, checks, ok := Doctor(e.Env)
			if ok {
				t.Fatal("doctor must fail")
			}
			if c := find(checks, tt.fail); c == nil || c.Status != Fail {
				t.Fatalf("%s check: %+v", tt.fail, c)
			}
		})
	}
}

func TestDoctorClaudeBroken(t *testing.T) {
	e := newEnv(t, "claude", "git")
	e.Output = func(string, ...string) (string, error) { return "", errors.New("exit status 1") }
	if _, checks, ok := Doctor(e.Env); ok || find(checks, CheckClaude).Status != Fail {
		t.Fatal("a claude that cannot report its version must fail the check")
	}
}

func TestDoctorDetectsCodeReviewer(t *testing.T) {
	e := newEnv(t, "claude", "git")
	agentFile := filepath.Join(e.Home, ".claude", "agents", "code-reviewer.md")
	if err := os.MkdirAll(filepath.Dir(agentFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(agentFile, []byte("---\nname: code-reviewer\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.Language = "ru"
	cfg, checks, ok := Doctor(e.Env)
	if !ok || !slices.Equal(cfg.Claude.Agents, []string{DetectedAgent}) || cfg.Language != "ru" {
		t.Fatalf("cfg = %+v ok=%v", cfg, ok)
	}
	if c := find(checks, CheckAgent); c == nil || !c.Detected {
		t.Fatalf("agent check: %+v", c)
	}
}

func TestDoctorWarnsOnMissingConfiguredAgent(t *testing.T) {
	e := newEnv(t, "claude", "git")
	if err := config.Save(e.ConfigPath, config.Config{Language: "en", Engine: "claude", Claude: config.EngineConfig{Agents: []string{"ghost"}}}); err != nil {
		t.Fatal(err)
	}
	_, checks, ok := Doctor(e.Env)
	if !ok {
		t.Fatal("a missing agent is a warning, not a failure (it may come from a plugin or repo)")
	}
	if c := find(checks, CheckAgent); c == nil || c.Status != Warn || c.Arg != "ghost" {
		t.Fatalf("agent check: %+v", c)
	}
}

func TestDoctorMigratesLegacyHistory(t *testing.T) {
	e := newEnv(t, "claude", "git")
	old := filepath.Join(e.LegacyDataDir, "20260101-000000-abc", "meta.json")
	if err := os.MkdirAll(filepath.Dir(old), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, checks, _ := Doctor(e.Env)
	if c := find(checks, CheckMigrate); c == nil || c.Status != OK {
		t.Fatalf("migrate check: %+v", c)
	}
	if _, err := os.Stat(filepath.Join(e.DataDir, "20260101-000000-abc", "meta.json")); err != nil {
		t.Fatal("history not moved")
	}
	if _, err := os.Stat(e.LegacyDataDir); !os.IsNotExist(err) {
		t.Fatal("old dir still there")
	}
}

func TestDoctorKeepsBothDirsIfNewExists(t *testing.T) {
	e := newEnv(t, "claude", "git")
	for _, d := range []string{e.LegacyDataDir, e.DataDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	_, checks, _ := Doctor(e.Env)
	if find(checks, CheckMigrate) != nil {
		t.Fatal("must not migrate over an existing data dir")
	}
	if _, err := os.Stat(e.LegacyDataDir); err != nil {
		t.Fatal("old dir removed")
	}
}

func TestDoctorWarnsWhenBinaryNotInPath(t *testing.T) {
	e := newEnv(t, "claude", "git")
	e.PathList = "/usr/bin"
	_, checks, ok := Doctor(e.Env)
	if !ok {
		t.Fatal("PATH is only a warning")
	}
	if c := find(checks, CheckPath); c == nil || c.Status != Warn {
		t.Fatalf("path check: %+v", c)
	}
}

func TestEngineAvailable(t *testing.T) {
	e := newEnv(t, "codex").Env
	if EngineAvailable(e, "claude") || EngineAvailable(e, "") {
		t.Fatal("claude reported available without the binary")
	}
	if !EngineAvailable(e, "codex") {
		t.Fatal("codex not found")
	}
}

func TestDoctorPicksCodexWhenOnlyCodex(t *testing.T) {
	e := newEnv(t, "codex", "git")
	if err := os.MkdirAll(filepath.Join(e.Home, ".claude", "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.Home, ".claude", "agents", "code-reviewer.md"), []byte("---\nname: code-reviewer\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, checks, ok := Doctor(e.Env)
	if !ok || cfg.Engine != "codex" || len(cfg.Claude.Agents) != 0 {
		t.Fatalf("ok=%v cfg=%+v checks=%+v", ok, cfg, checks)
	}
	if c := find(checks, CheckCodex); c == nil || c.Status != OK {
		t.Fatalf("codex check: %+v", c)
	}
	if find(checks, CheckClaude) != nil {
		t.Fatal("missing claude must not be reported when codex is selected")
	}
}

func TestDoctorSelectedEngineMissing(t *testing.T) {
	e := newEnv(t, "claude", "git")
	if err := config.Save(e.ConfigPath, config.Config{Language: "en", Engine: "codex"}); err != nil {
		t.Fatal(err)
	}
	_, checks, ok := Doctor(e.Env)
	if ok {
		t.Fatal("doctor must fail without the selected engine")
	}
	if c := find(checks, CheckCodex); c == nil || c.Status != Fail {
		t.Fatalf("codex check: %+v", c)
	}
	if c := find(checks, CheckClaude); c == nil || c.Status != OK {
		t.Fatalf("installed claude should be listed: %+v", c)
	}
}

func TestDoctorDoesNotWriteConfigOnFailure(t *testing.T) {
	e := newEnv(t, "claude") // no git
	if _, _, ok := Doctor(e.Env); ok {
		t.Fatal("doctor must fail without git")
	}
	if _, err := os.Stat(e.ConfigPath); !os.IsNotExist(err) {
		t.Fatal("config written although a check failed; the next start would skip the checks")
	}
}

func TestMigrationRefusesForeignOrBusyDirs(t *testing.T) {
	tests := []struct {
		name    string
		prepare func(t *testing.T, legacy string)
	}{
		{"foreign file", func(t *testing.T, legacy string) {
			if err := os.WriteFile(filepath.Join(legacy, "data.db"), []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
		}},
		{"dir without meta.json", func(t *testing.T, legacy string) {
			if err := os.MkdirAll(filepath.Join(legacy, "cache"), 0o700); err != nil {
				t.Fatal(err)
			}
		}},
		{"running review", func(t *testing.T, legacy string) {
			st := store.New(legacy)
			m := &store.Meta{Branch: "b"}
			if err := st.Create(m); err != nil {
				t.Fatal(err)
			}
			lock, err := st.LockWorker(m.ID)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { lock.Close() })
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t, "claude", "git")
			if err := os.MkdirAll(e.LegacyDataDir, 0o700); err != nil {
				t.Fatal(err)
			}
			tt.prepare(t, e.LegacyDataDir)
			_, checks, ok := Doctor(e.Env)
			if !ok {
				t.Fatal("a skipped migration is a warning, not a failure")
			}
			if c := find(checks, CheckMigrate); c == nil || c.Status != Warn {
				t.Fatalf("migrate check: %+v", c)
			}
			if _, err := os.Stat(e.LegacyDataDir); err != nil {
				t.Fatal("old dir must stay in place")
			}
		})
	}
}

func TestBinaryReachableThroughSymlink(t *testing.T) {
	e := newEnv(t, "claude", "git")
	realDir := filepath.Join(e.root, "src", "bin")
	if err := os.MkdirAll(realDir, 0o755); err != nil {
		t.Fatal(err)
	}
	realExe := filepath.Join(realDir, "deez-review")
	if err := os.WriteFile(realExe, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	linkDir := filepath.Join(e.root, "local-bin")
	if err := os.MkdirAll(linkDir, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(linkDir, "deez-review")
	if err := os.Symlink(realExe, link); err != nil {
		t.Fatal(err)
	}
	e.Exe = realExe // os.Executable resolves symlinks on Linux
	e.PathList = linkDir
	e.LookPath = func(f string) (string, error) {
		if f == "deez-review" {
			return link, nil
		}
		return filepath.Join(linkDir, f), nil
	}
	if _, checks, _ := Doctor(e.Env); find(checks, CheckPath) != nil {
		t.Fatal("binary reachable through a PATH symlink must not warn")
	}
}

func TestDoctorEngineFlag(t *testing.T) {
	e := newEnv(t, "claude", "codex", "git")
	e.Engine = "codex"
	cfg, checks, ok := Doctor(e.Env)
	if !ok || cfg.Engine != "codex" || checks[0].ID != CheckCodex {
		t.Fatalf("first run with --engine codex: ok=%v cfg=%+v first=%+v", ok, cfg, checks[0])
	}

	// An existing config is checked against the flag but not changed.
	e2 := newEnv(t, "claude", "git")
	if err := config.Save(e2.ConfigPath, config.Config{Language: "en", Engine: "claude"}); err != nil {
		t.Fatal(err)
	}
	e2.Engine = "codex"
	if _, _, ok := Doctor(e2.Env); ok {
		t.Fatal("--engine codex without codex must fail")
	}
	if saved, _, _ := config.Load(e2.ConfigPath); saved.Engine != "claude" {
		t.Fatalf("config changed to %q", saved.Engine)
	}
}
