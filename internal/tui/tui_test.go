package tui

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/aldeeyar/deez-review/internal/config"
	"github.com/aldeeyar/deez-review/internal/i18n"
	"github.com/aldeeyar/deez-review/internal/runner"
	"github.com/aldeeyar/deez-review/internal/store"
	"github.com/aldeeyar/deez-review/internal/testutil"
)

func newTestModel(t *testing.T) (*Model, *store.Store) {
	t.Helper()
	stubCodexModels(t)
	stubAgents(t)
	st := store.New(t.TempDir())
	m := &Model{
		run:          &runner.Runner{Store: st},
		s:            i18n.For("ru"),
		glamourStyle: "dark",
		settings:     Settings{Config: config.Default(), Saved: config.Default(), Path: "/cfg.json"},
		spin:         spinner.New(),
		asking:       map[string]bool{},
	}
	return m, st
}

// stubCodexModels keeps tests off the real ~/.codex cache.
func stubCodexModels(t *testing.T, models ...string) {
	t.Helper()
	orig := codexModels
	codexModels = func() []string { return models }
	t.Cleanup(func() { codexModels = orig })
}

// stubAgents keeps tests off the real ~/.claude/agents.
func stubAgents(t *testing.T, names ...string) {
	t.Helper()
	orig := listAgents
	listAgents = func() []string { return names }
	t.Cleanup(func() { listAgents = orig })
}

func addReview(t *testing.T, st *store.Store, status store.Status, report string) *store.Meta {
	t.Helper()
	r := &store.Meta{Repo: "/tmp/flow", Branch: "CORE-1", Base: "main", Description: "сделать ручку", SessionID: "s"}
	if err := st.Create(r); err != nil {
		t.Fatal(err)
	}
	lock, err := st.LockWorker(r.ID) // hold the lock so "running" stays running
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lock.Close() })
	r.Status = status
	if status == store.StatusFailed {
		r.Error = "boom"
	}
	if err := st.Save(r); err != nil {
		t.Fatal(err)
	}
	if report != "" {
		if err := st.WriteReport(r.ID, report); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func send(m *Model, msgs ...tea.Msg) {
	for _, msg := range msgs {
		m.Update(msg)
	}
}

func key(s string) tea.KeyMsg {
	switch s {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

// Every screen must render without panicking at any terminal size.
func TestScreensRenderAtAllSizes(t *testing.T) {
	sizes := [][2]int{{1, 1}, {10, 3}, {40, 10}, {120, 40}}
	for _, status := range []store.Status{store.StatusRunning, store.StatusDone, store.StatusFailed} {
		for _, sz := range sizes {
			m, st := newTestModel(t)
			r := addReview(t, st, status, "## Отчёт\n\n- **[high]** `a.go:1` — плохо")
			if err := st.AppendChat(r.ID, store.ChatEntry{Role: store.RoleUser, Text: "почему?"}); err != nil {
				t.Fatal(err)
			}

			send(m, tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
			reviews, _ := st.List()
			send(m, listMsg{reviews: reviews})
			_ = m.View()

			send(m, key("enter")) // open detail
			if m.screen != screenDetail {
				t.Fatalf("%s %v: enter did not open detail", status, sz)
			}
			_ = m.View()
			send(m, tea.WindowSizeMsg{Width: sz[0] + 5, Height: sz[1] + 5})
			_ = m.View()

			send(m, key("esc"))
			send(m, key("n")) // open form
			if m.screen != screenForm {
				t.Fatalf("%s %v: n did not open form", status, sz)
			}
			_ = m.View()
		}
	}
}

func TestDetailShowsReportAndChat(t *testing.T) {
	m, st := newTestModel(t)
	r := addReview(t, st, store.StatusDone, "Уникальная-строка-отчёта")
	if err := st.AppendChat(r.ID, store.ChatEntry{Role: store.RoleAssistant, Text: "Уникальный-ответ"}); err != nil {
		t.Fatal(err)
	}
	send(m, tea.WindowSizeMsg{Width: 100, Height: 40})
	m.openDetail(r.ID)

	content := m.detail.vp.View()
	full := ansi.Strip(m.detail.render(m))
	for _, want := range []string{"Уникальная-строка-отчёта", "Уникальный-ответ", "сделать ручку"} {
		if !strings.Contains(full, want) {
			t.Errorf("render lacks %q", want)
		}
	}
	if content == "" {
		t.Error("viewport is empty")
	}
	if !m.detail.canAsk() || !m.detail.focusInput {
		t.Error("done review must accept questions with input focused")
	}
}

func TestRunningReviewHasNoInput(t *testing.T) {
	m, st := newTestModel(t)
	r := addReview(t, st, store.StatusRunning, "")
	send(m, tea.WindowSizeMsg{Width: 100, Height: 40})
	m.openDetail(r.ID)
	if m.detail.canAsk() {
		t.Fatal("running review must not accept questions")
	}
	if strings.Contains(m.View(), "enter спросить") {
		t.Fatal("help must not offer asking for a running review")
	}
}

func TestListDeleteNeedsConfirmation(t *testing.T) {
	m, st := newTestModel(t)
	addReview(t, st, store.StatusDone, "x")
	send(m, tea.WindowSizeMsg{Width: 100, Height: 40})
	reviews, _ := st.List()
	send(m, listMsg{reviews: reviews})

	send(m, key("d"), key("n")) // declined
	if got, _ := st.List(); len(got) != 1 {
		t.Fatal("review deleted without confirmation")
	}
	m.updateList(key("d"))
	m.updateList(key("y"))
	if got, _ := st.List(); len(got) != 0 {
		t.Fatal("review not deleted after confirmation")
	}
}

func TestFormRequiresBranch(t *testing.T) {
	m, _ := newTestModel(t)
	send(m, tea.WindowSizeMsg{Width: 100, Height: 40})
	m.openForm()
	cmd := m.submitForm()
	if m.form.err == "" || m.form.busy {
		t.Fatalf("empty branch accepted: err=%q busy=%v cmd=%v", m.form.err, m.form.busy, cmd != nil)
	}
}

func TestQuitConfirmsWhileAsking(t *testing.T) {
	m, st := newTestModel(t)
	r := addReview(t, st, store.StatusDone, "x")
	send(m, tea.WindowSizeMsg{Width: 100, Height: 40})
	m.asking[r.ID] = true

	if cmd := m.quit(); cmd != nil || !m.quitPending {
		t.Fatal("first quit must ask for confirmation")
	}
	send(m, key("n"))
	if m.quitPending {
		t.Fatal("n must cancel quitting")
	}

	m.quit()
	_, cmd := m.Update(key("y"))
	if cmd == nil {
		t.Fatal("y must quit")
	}
	chat, _ := st.Chat(r.ID)
	if len(chat) != 1 || chat[0].Role != store.RoleError {
		t.Fatalf("interrupted question must be recorded as an error, chat = %+v", chat)
	}
}

func TestQuitWithoutPendingQuestionsIsImmediate(t *testing.T) {
	m, _ := newTestModel(t)
	if m.quit() == nil {
		t.Fatal("quit must return tea.Quit when nothing is pending")
	}
}

func TestFormModelChoice(t *testing.T) {
	m, st := newTestModel(t)
	r := addReview(t, st, store.StatusDone, "x")
	r.Model = "sonnet"
	if err := st.Save(r); err != nil {
		t.Fatal(err)
	}
	send(m, tea.WindowSizeMsg{Width: 120, Height: 40})
	reviews, _ := st.List()
	send(m, listMsg{reviews: reviews})

	send(m, key("n"))
	if got := m.form.opts.models.value(); got != "sonnet" {
		t.Fatalf("form model = %q, want last used sonnet", got)
	}

	focusOption(m, setModel)
	send(m, tea.KeyMsg{Type: tea.KeyRight})
	if got := m.form.opts.models.value(); got != "haiku" {
		t.Fatalf("after → model = %q, want haiku", got)
	}
	send(m, tea.KeyMsg{Type: tea.KeyLeft}, tea.KeyMsg{Type: tea.KeyLeft}, tea.KeyMsg{Type: tea.KeyLeft})
	if got := m.form.opts.models.value(); got != "" {
		t.Fatalf("after ←←← model = %q, want agent default", got)
	}
	send(m, tea.KeyMsg{Type: tea.KeyLeft}) // wraps around
	if got := m.form.opts.models.value(); got != customChoice {
		t.Fatalf("wrap-around model = %q", got)
	}
	if !strings.Contains(ansi.Strip(m.View()), "из агента") {
		t.Fatal("form must show the agent-default choice")
	}
}

// focusOption shows the advanced fields and focuses option i of them.
func focusOption(m *Model, i int) {
	m.form.focus = fieldAdvanced
	if !m.form.advanced {
		send(m, key("enter"))
	}
	m.form.focus = fieldOptions + i
	m.form.focusCmd()
}

func TestFormKeysAndSubmittedModel(t *testing.T) {
	m, _ := newTestModel(t)
	send(m, tea.WindowSizeMsg{Width: 120, Height: 40})
	m.openForm() // no repo: focus starts on the repo field

	send(m, key("tab")) // → branch
	if m.form.focus != fieldBranch {
		t.Fatalf("focus = %d, want branch", m.form.focus)
	}
	send(m, key("h"), key("l"), key(" "), key("x"))
	if got := m.form.inputs[fieldBranch].Value(); got != "hl x" {
		t.Fatalf("branch = %q: h/l/space must type in text fields", got)
	}
	if m.form.opts.models.idx != 0 {
		t.Fatal("typing in a text field changed the model")
	}

	send(m, key("tab"), key("tab"), key("tab")) // → base → description → advanced
	if m.form.focus != fieldAdvanced || m.form.advanced {
		t.Fatalf("focus = %d, want the hidden advanced settings", m.form.focus)
	}
	send(m, key("tab")) // hidden: wraps to the repo
	if m.form.focus != fieldRepo {
		t.Fatalf("focus = %d, want repo", m.form.focus)
	}
	send(m, key("shift+tab"), key(" ")) // back to advanced, show
	if !m.form.advanced {
		t.Fatal("space must show the advanced settings")
	}
	for range setModel + 1 {
		send(m, key("tab"))
	}
	if m.form.focus != fieldOptions+setModel {
		t.Fatalf("focus = %d, want model", m.form.focus)
	}
	send(m, key("l"), key("l")) // "" → opus → sonnet
	if got := m.form.input().Model; got != "sonnet" {
		t.Fatalf("submitted model = %q, want sonnet", got)
	}
}

func TestFormKeepsCustomLastModel(t *testing.T) {
	cfg := config.Config{Engine: "claude"}
	f := newForm(i18n.For("en"), "", cfg, "claude-opus-4-1")
	if got := f.input().Model; got != "claude-opus-4-1" {
		t.Fatalf("model = %q, want the custom last-used model", got)
	}
	f = newForm(i18n.For("en"), "", cfg, "")
	if got := f.input().Model; got != "" {
		t.Fatalf("model = %q, want agent default", got)
	}
	if len(f.opts.models.choices) != len(modelChoices)+1 { // and custom…
		t.Fatal("standard choices must not get extra entries")
	}
}

func TestEnglishInterface(t *testing.T) {
	m, st := newTestModel(t)
	m.s = i18n.For("en")
	r := addReview(t, st, store.StatusDone, "report")
	send(m, tea.WindowSizeMsg{Width: 120, Height: 40})
	reviews, _ := st.List()
	send(m, listMsg{reviews: reviews})

	list := ansi.Strip(m.View())
	for _, want := range []string{"Reviews", "n new", "agent's"} {
		if !strings.Contains(list, want) {
			t.Errorf("list lacks %q", want)
		}
	}
	m.openDetail(r.ID)
	detail := ansi.Strip(m.View())
	for _, want := range []string{"enter ask", "model: agent's", "done"} {
		if !strings.Contains(detail, want) {
			t.Errorf("detail lacks %q:\n%s", want, detail)
		}
	}
	// The review's own description is Russian; everything else must not be.
	ui := strings.ReplaceAll(list+detail, "сделать ручку", "")
	if i := strings.IndexFunc(ui, func(r rune) bool { return unicode.Is(unicode.Cyrillic, r) }); i >= 0 {
		t.Errorf("English interface shows Cyrillic text near %q", ui[max(i-20, 0):min(i+40, len(ui))])
	}
}

func TestFormPrefersConfiguredModel(t *testing.T) {
	m, st := newTestModel(t)
	r := addReview(t, st, store.StatusDone, "x")
	r.Model = "sonnet"
	if err := st.Save(r); err != nil {
		t.Fatal(err)
	}
	m.settings.Config.Claude.Model = "opus"
	send(m, tea.WindowSizeMsg{Width: 120, Height: 40})
	reviews, _ := st.List()
	send(m, listMsg{reviews: reviews})
	send(m, key("n"))
	if got := m.form.input().Model; got != "opus" {
		t.Fatalf("form model = %q, want the configured opus", got)
	}
}

func TestSettingsSaveAndApply(t *testing.T) {
	m, st := newTestModel(t)
	m.s = i18n.For("en")
	m.settings.Saved = config.Config{Language: "en", Engine: "claude", Claude: config.EngineConfig{Agents: []string{"code-reviewer"}, Model: "opus"}}
	m.settings.Config = m.settings.Saved
	var saved []config.Config
	m.settings.Save = func(c config.Config) error {
		saved = append(saved, c)
		return nil
	}
	send(m, tea.WindowSizeMsg{Width: 120, Height: 40})
	send(m, key("s"))
	if m.screen != screenSettings {
		t.Fatal("s must open the settings")
	}
	if !strings.Contains(ansi.Strip(m.View()), "Review with") {
		t.Fatal("settings screen not shown")
	}

	// Engine → codex; the model field now shows codex's (empty) model,
	// and claude's opus is kept.
	send(m, tea.KeyMsg{Type: tea.KeyRight})
	if m.set.engineName() != "codex" || m.set.models.value() != "" || len(m.set.agents) != 0 {
		t.Fatalf("engine %q agents %q model %q", m.set.engineName(), m.set.agents, m.set.models.value())
	}
	if !strings.Contains(ansi.Strip(m.View()), "Codex has no agents") {
		t.Fatal("codex agent note missing")
	}
	stubCodexModels(t, "gpt-a", "gpt-x")
	stubAgents(t, "code-reviewer", "strict")
	send(m, tea.KeyMsg{Type: tea.KeyLeft}, tea.KeyMsg{Type: tea.KeyRight}) // reload codex choices with the stubs
	send(m, key("down"), tea.KeyMsg{Type: tea.KeyRight})                   // language → ru
	right := tea.KeyMsg{Type: tea.KeyRight}
	send(m, key("down"), key("enter"), key("j"), key(" "), key("j"), key(" ")) // agents: skip auto, check code-reviewer and strict
	view := ansi.Strip(m.View())
	for _, want := range []string{"[x] code-reviewer", "[x] strict"} {
		if !strings.Contains(view, want) {
			t.Fatalf("agent picker lacks %q:\n%s", want, view)
		}
	}
	send(m, key("enter"))
	send(m, key("down"), right)        // strategy: merge → parallel
	send(m, key("down"), right, right) // model: default → gpt-a → gpt-x
	view = ansi.Strip(m.View())
	for _, want := range []string{"gpt-a", "code-reviewer + strict"} {
		if !strings.Contains(view, want) {
			t.Fatalf("settings lack %q:\n%s", want, view)
		}
	}
	if !strings.Contains(ansi.Strip(m.View()), "gpt-a") {
		t.Fatal("codex models not offered")
	}
	send(m, key("enter"))

	want := config.Config{Language: "ru", Engine: "codex", MultiAgent: "parallel",
		Claude: config.EngineConfig{Agents: []string{"code-reviewer"}, Model: "opus"},
		Codex:  config.EngineConfig{Agents: []string{"code-reviewer", "strict"}, Model: "gpt-x"}}
	if len(saved) != 1 || !reflect.DeepEqual(saved[0], want) {
		t.Fatalf("saved %+v, want %+v", saved, want)
	}
	if m.screen != screenList || m.s != i18n.For("ru") || !reflect.DeepEqual(m.settings.Config, want) {
		t.Fatalf("after save: screen %d, cfg %+v", m.screen, m.settings.Config)
	}
	if !strings.Contains(ansi.Strip(m.View()), "настройки сохранены") {
		t.Fatal("list must confirm the save in the new language")
	}

	// New reviews use codex with its model.
	addReview(t, st, store.StatusDone, "x")
	reviews, _ := st.List()
	send(m, listMsg{reviews: reviews}, key("n"))
	if in := m.form.input(); in.Engine != "codex" || in.Model != "gpt-x" {
		t.Fatalf("form input %+v", in)
	}
}

func TestSettingsEscKeepsConfig(t *testing.T) {
	m, _ := newTestModel(t)
	called := false
	m.settings.Save = func(config.Config) error { called = true; return nil }
	send(m, tea.WindowSizeMsg{Width: 120, Height: 40}, key("s"), tea.KeyMsg{Type: tea.KeyRight}, key("esc"))
	if called || m.screen != screenList || m.settings.Config.Engine != "claude" {
		t.Fatalf("esc must discard: saved=%v screen=%d cfg=%+v", called, m.screen, m.settings.Config)
	}
}

func TestFormIgnoresLastModelOfOtherEngine(t *testing.T) {
	m, st := newTestModel(t)
	r := addReview(t, st, store.StatusDone, "x")
	r.Model = "sonnet" // a claude review
	if err := st.Save(r); err != nil {
		t.Fatal(err)
	}
	m.settings.Config.Engine = "codex"
	send(m, tea.WindowSizeMsg{Width: 120, Height: 40})
	reviews, _ := st.List()
	send(m, listMsg{reviews: reviews}, key("n"))
	if in := m.form.input(); in.Engine != "codex" || in.Model != "" {
		t.Fatalf("form input %+v, want codex with its default model", in)
	}
	if !strings.Contains(ansi.Strip(m.View()), "по умолчанию") {
		t.Fatal("codex default model label missing")
	}
}

func TestSettingsModelSelectorKeepsCustomAndPerEngine(t *testing.T) {
	m, _ := newTestModel(t)
	m.settings.Saved = config.Config{Language: "en", Engine: "claude", Claude: config.EngineConfig{Model: "claude-opus-4-1"}}
	send(m, tea.WindowSizeMsg{Width: 160, Height: 40}, key("s"))
	if got := m.set.models.value(); got != "claude-opus-4-1" {
		t.Fatalf("custom model not selected: %q of %q", got, m.set.models.choices)
	}
	m.set.focus = setModel
	send(m, tea.KeyMsg{Type: tea.KeyRight}, tea.KeyMsg{Type: tea.KeyRight}) // custom… then wraps to the default
	m.set.focus = setEngine
	send(m, tea.KeyMsg{Type: tea.KeyRight}, tea.KeyMsg{Type: tea.KeyRight}) // codex and back
	if got := m.set.models.value(); got != "" {
		t.Fatalf("claude choice lost across engine switch: %q", got)
	}
	if cfg := m.set.config(m.settings.Saved); cfg.Claude.Model != "" {
		t.Fatalf("saved claude model %q", cfg.Claude.Model)
	}
}

func TestSettingsKeepsUnlistedAgent(t *testing.T) {
	m, _ := newTestModel(t)
	m.s = i18n.For("en")
	stubAgents(t, "code-reviewer")
	m.settings.Saved = config.Config{Language: "en", Engine: "claude", Claude: config.EngineConfig{Agents: []string{"plug:rev"}}}
	send(m, tea.WindowSizeMsg{Width: 160, Height: 40}, key("s"))
	m.set.focus = setAgents
	send(m, key("enter"))
	if !slices.Contains(m.set.pick.options, "plug:rev") || m.set.pick.current() != "plug:rev" {
		t.Fatalf("plugin agent not offered: %q", m.set.pick.options)
	}
	if view := ansi.Strip(m.View()); !strings.Contains(view, "[x] plug:rev") || !strings.Contains(view, "plugin") {
		t.Fatalf("picker:\n%s", view)
	}
	send(m, key("esc"))
	if cfg := m.set.config(m.settings.Saved); !slices.Equal(cfg.Claude.Agents, []string{"plug:rev"}) {
		t.Fatalf("saved agents %q", cfg.Claude.Agents)
	}
}

func TestSettingsCustomValue(t *testing.T) {
	m, _ := newTestModel(t)
	m.s = i18n.For("en")
	saved := config.Config{}
	m.settings.Save = func(c config.Config) error { saved = c; return nil }
	send(m, tea.WindowSizeMsg{Width: 160, Height: 40}, key("s"))
	m.set.focus = setAgents
	send(m, key("enter"), key("G")) // the picker, on custom…
	if !strings.Contains(ansi.Strip(m.View()), "custom…") || m.set.pick.current() != customChoice {
		t.Fatal("custom option missing")
	}
	send(m, key("enter")) // types a name instead of closing
	if !m.set.pick.typing || !m.set.pick.active {
		t.Fatal("enter on custom… must open the input")
	}
	for _, r := range "plug:rev" {
		send(m, key(string(r)))
	}
	send(m, key("enter"))
	if m.set.pick.typing || !slices.Equal(m.set.pick.checked, []string{"plug:rev"}) || m.set.pick.current() != "plug:rev" {
		t.Fatalf("custom agent not checked: %q", m.set.pick.checked)
	}
	send(m, key(" ")) // unchecks it again
	if len(m.set.pick.checked) != 0 {
		t.Fatalf("space must uncheck: %q", m.set.pick.checked)
	}
	send(m, key(" "), key("enter"))
	if m.set.pick.active || !slices.Equal(m.set.agents, []string{"plug:rev"}) {
		t.Fatalf("enter must take the choice: %q", m.set.agents)
	}

	// Esc in the picker drops its changes.
	send(m, key("enter"), key(" "), key("esc"))
	if m.set.pick.active || m.screen != screenSettings || !slices.Equal(m.set.agents, []string{"plug:rev"}) {
		t.Fatalf("esc must cancel the picker only: %q", m.set.agents)
	}

	// Esc while typing cancels only the input.
	m.set.focus = setModel
	send(m, tea.KeyMsg{Type: tea.KeyLeft}, key("enter"), key("x"), key("esc"))
	if m.set.editing || m.screen != screenSettings {
		t.Fatal("esc must close the input, not the screen")
	}
	// Saving with custom… selected keeps the previous model.
	send(m, key("ctrl+s"))
	if !slices.Equal(saved.Claude.Agents, []string{"plug:rev"}) || saved.Claude.Model != "" {
		t.Fatalf("saved %+v", saved)
	}
}

func TestSettingsAutoIsExclusive(t *testing.T) {
	m, _ := newTestModel(t)
	m.s = i18n.For("en")
	stubAgents(t, "code-reviewer", "strict")
	saved := config.Config{}
	m.settings.Save = func(c config.Config) error { saved = c; return nil }
	send(m, tea.WindowSizeMsg{Width: 160, Height: 40}, key("s"))
	m.set.focus = setAgents
	send(m, key(" "))                               // space opens the picker too
	send(m, key("j"), key(" "), key("j"), key(" ")) // code-reviewer, strict
	send(m, key("g"), key(" "))                     // auto
	if !slices.Equal(m.set.pick.checked, []string{"auto"}) {
		t.Fatalf("auto must uncheck the rest: %q", m.set.pick.checked)
	}
	if !strings.Contains(ansi.Strip(m.View()), "[x] auto (by changed files)") {
		t.Fatal("auto not shown as checked")
	}
	send(m, key("j"), key(" ")) // code-reviewer unchecks auto
	if !slices.Equal(m.set.pick.checked, []string{"code-reviewer"}) {
		t.Fatalf("another agent must uncheck auto: %q", m.set.pick.checked)
	}
	send(m, key("k"), key(" "), key("enter"), key("ctrl+s"))
	if !slices.Equal(saved.Claude.Agents, []string{"auto"}) {
		t.Fatalf("saved %q", saved.Claude.Agents)
	}
}

func TestAgentPickerFilterAndSources(t *testing.T) {
	m, _ := newTestModel(t)
	m.s = i18n.For("en")
	stubAgents(t, "ecc-go-reviewer", "code-reviewer", "strict")
	send(m, tea.WindowSizeMsg{Width: 100, Height: 30}, key("s"))
	m.set.focus = setAgents
	send(m, key("enter"))
	view := ansi.Strip(m.View())
	for _, want := range []string{"╭", "bundled · go", "~/.claude", "/ filter"} {
		if !strings.Contains(view, want) {
			t.Fatalf("picker lacks %q:\n%s", want, view)
		}
	}
	if got := lipgloss.Height(m.View()); got > 30 {
		t.Fatalf("picker screen is %d lines", got)
	}

	send(m, key("/"), key("s"), key("t"), key("r")) // j/k/space type while filtering
	if got := m.set.pick.shown(); !slices.Equal(got, []string{"strict", customChoice}) {
		t.Fatalf("filtered %q", got)
	}
	send(m, key("enter"), key(" ")) // stop filtering, check strict
	if !slices.Equal(m.set.pick.checked, []string{"strict"}) {
		t.Fatalf("checked %q", m.set.pick.checked)
	}
	send(m, key("/"), key("z"), key("z"))
	if !strings.Contains(ansi.Strip(m.View()), "nothing found") {
		t.Fatal("no-match note missing")
	}
	send(m, key("esc")) // clears the filter, keeps the picker
	if !m.set.pick.active || len(m.set.pick.shown()) != 5 {
		t.Fatalf("esc must clear the filter: %q", m.set.pick.shown())
	}
}

func TestFormAdvancedOptionsApplyToThisReviewOnly(t *testing.T) {
	m, _ := newTestModel(t)
	m.s = i18n.For("en")
	stubAgents(t, "code-reviewer", "strict")
	cfg := config.Config{Language: "en", Engine: "claude", MultiAgent: "merge", Claude: config.EngineConfig{Agents: []string{"code-reviewer"}, Model: "haiku"}}
	m.settings.Saved, m.settings.Config = cfg, cfg
	send(m, tea.WindowSizeMsg{Width: 120, Height: 30})
	m.openForm()

	view := ansi.Strip(m.View())
	if !strings.Contains(view, "▸ Advanced settings") || !strings.Contains(view, "claude · haiku · en · code-reviewer") {
		t.Fatalf("hidden advanced settings must show a summary:\n%s", view)
	}
	if in := m.form.input(); !in.SetAgents || !slices.Equal(in.Agents, []string{"code-reviewer"}) || in.Model != "haiku" || in.Language != "English" {
		t.Fatalf("defaults %+v", in)
	}

	focusOption(m, setAgents)
	send(m, key("enter"), key("g"), key(" "), key("enter")) // auto
	focusOption(m, setStrategy)
	send(m, key("l"))
	focusOption(m, setLanguage)
	send(m, key("l"))
	view = ansi.Strip(m.View())
	for _, want := range []string{"▾ Advanced settings", "Report language", "auto (by changed files)"} {
		if !strings.Contains(view, want) {
			t.Fatalf("form lacks %q:\n%s", want, view)
		}
	}
	if got := lipgloss.Height(m.View()); got > 30 {
		t.Fatalf("form is %d lines on a 30-line screen:\n%s", got, view)
	}
	in := m.form.input()
	if !slices.Equal(in.Agents, []string{"auto"}) || in.Strategy != "parallel" || in.Language != i18n.For("ru").ReportLanguage || in.Engine != "claude" {
		t.Fatalf("input %+v", in)
	}
	if !reflect.DeepEqual(m.settings.Saved, cfg) || !reflect.DeepEqual(m.settings.Config, cfg) {
		t.Fatal("the form must not change the settings")
	}

	// Another engine gets its own agents and models.
	focusOption(m, setEngine)
	send(m, key("l"))
	if in := m.form.input(); in.Engine != "codex" || len(in.Agents) != 0 || in.Model != "" {
		t.Fatalf("codex input %+v", in)
	}
}

// metas builds reviews newest first: repo/branch pairs.
func metas(pairs ...string) []*store.Meta {
	var out []*store.Meta
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, &store.Meta{ID: fmt.Sprint(i / 2), Repo: pairs[i], Branch: pairs[i+1], Base: "main", Status: store.StatusDone})
	}
	return out
}

func TestGroupRepos(t *testing.T) {
	got := groupRepos(metas("/r/b", "x", "/r/a", "y", "/r/b", "z"))
	want := []repoGroup{{"/r/b", 2}, {"/r/a", 1}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("groups %+v", got)
	}
}

func TestCardGridMoves(t *testing.T) {
	l := &listState{items: metas("/r", "0", "/r", "1", "/r", "2", "/r", "3", "/r", "4")} // 3 columns: 0 1 2 / 3 4
	steps := []struct {
		dir      string
		want     int
		wantLeft bool
	}{
		{"right", 1, false}, {"right", 2, false}, {"right", 2, false}, // end of row
		{"down", 4, false},                    // no card under 2: the last one
		{"left", 3, false}, {"left", 3, true}, // first column: leave the grid
		{"up", 0, false}, {"up", 0, false},
		{"down", 3, false}, {"down", 3, false},
		{"last", 4, false}, {"first", 0, false},
	}
	for i, s := range steps {
		left := l.moveCard(s.dir, 3)
		if l.cursor != s.want || left != s.wantLeft {
			t.Fatalf("step %d %s: cursor %d left %v, want %d %v", i, s.dir, l.cursor, left, s.want, s.wantLeft)
		}
	}
}

func TestListSidebarFiltersCards(t *testing.T) {
	m, _ := newTestModel(t)
	m.s = i18n.For("en")
	m.curRepo = "/r/a"
	items := metas("/r/b", "b-new", "/r/a", "a-1", "/r/b", "b-old", "/r/a", "a-2")
	send(m, tea.WindowSizeMsg{Width: 120, Height: 40}, listMsg{reviews: items})

	// Starts on the repository it was launched in.
	if m.list.repo != "/r/a" || len(m.list.visible()) != 2 || m.list.selected().Branch != "a-1" {
		t.Fatalf("start: repo %q selected %+v", m.list.repo, m.list.selected())
	}
	view := ansi.Strip(m.View())
	for _, want := range []string{"╭", "╰", "All", "a-1", "a-2"} {
		if !strings.Contains(view, want) {
			t.Fatalf("view lacks %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "b-new") {
		t.Fatal("another repository's review shown")
	}

	// h from the first column goes to the sidebar: All, b (newest), a.
	send(m, key("h"))
	if !m.list.side {
		t.Fatal("h must focus the sidebar")
	}
	send(m, key("k"), key("k"))
	if m.list.repo != "" || len(m.list.visible()) != 4 {
		t.Fatalf("All: repo %q", m.list.repo)
	}
	send(m, key("k"), key("j"), key("j")) // wraps to a, then All, then b
	if m.list.repo != "/r/b" {
		t.Fatalf("repo %q", m.list.repo)
	}
	send(m, key("l"), key("l"))
	if m.list.side || m.list.selected().Branch != "b-old" {
		t.Fatalf("cards: side %v selected %+v", m.list.side, m.list.selected())
	}

	// Refresh keeps the selection; a new review elsewhere doesn't move it.
	more := append(metas("/r/c", "c-1"), items...)
	more[0].ID = "new"
	send(m, listMsg{reviews: more})
	if m.list.repo != "/r/b" || m.list.selected().Branch != "b-old" {
		t.Fatalf("after refresh: repo %q selected %+v", m.list.repo, m.list.selected())
	}

	// The form starts in the selected repository.
	send(m, key("n"))
	if got := m.form.input().Repo; got != "/r/b" {
		t.Fatalf("form repo %q", got)
	}
}

func TestListNarrowHidesSidebar(t *testing.T) {
	m, _ := newTestModel(t)
	m.s = i18n.For("en")
	send(m, tea.WindowSizeMsg{Width: 50, Height: 30}, listMsg{reviews: metas("/r/a", "a-1", "/r/b", "b-1")})
	view := ansi.Strip(m.View())
	if strings.Contains(view, "All ") && strings.Contains(view, " 2 ") || !strings.Contains(view, "Reviews  All") {
		t.Fatalf("narrow view:\n%s", view)
	}
	if gridCols(50) != 1 || gridCols(120) != 3 {
		t.Fatalf("cols %d %d", gridCols(50), gridCols(120))
	}
	send(m, key("h"))
	if m.list.side {
		t.Fatal("no sidebar to focus")
	}
	send(m, key("]"))
	if m.list.repo != "/r/a" || !strings.Contains(ansi.Strip(m.View()), "Reviews  a") {
		t.Fatalf("] must pick the next repository: %q", m.list.repo)
	}
}

func TestListDeleteConfirmsTheShownReview(t *testing.T) {
	m, st := newTestModel(t)
	m.s = i18n.For("en")
	a := addReview(t, st, store.StatusDone, "a")
	b := addReview(t, st, store.StatusDone, "b")
	reviews, _ := st.List()
	send(m, tea.WindowSizeMsg{Width: 120, Height: 40}, listMsg{reviews: reviews})
	target := m.list.selected().ID
	other := a.ID
	if target == a.ID {
		other = b.ID
	}
	send(m, key("d"))
	// A refresh in which the shown review is gone moves the cursor.
	var rest []*store.Meta
	for _, r := range reviews {
		if r.ID != target {
			rest = append(rest, r)
		}
	}
	send(m, listMsg{reviews: rest}, key("y"))
	if _, err := st.Load(other); err != nil {
		t.Fatalf("deleted the wrong review: %v", err)
	}
	if _, err := st.Load(target); err == nil {
		t.Fatal("the confirmed review was not deleted")
	}

	send(m, key("d"), key("n"))
	if _, err := st.Load(other); err != nil {
		t.Fatal("n must keep the review")
	}
}

func TestListSidebarScrollsAndWideTitles(t *testing.T) {
	m, _ := newTestModel(t)
	m.s = i18n.For("en")
	var pairs []string
	for i := range 12 {
		pairs = append(pairs, fmt.Sprintf("/r/repo%02d", i), "fix-🐛-crash-in-the-parser-module-again")
	}
	send(m, tea.WindowSizeMsg{Width: 100, Height: 15}, listMsg{reviews: metas(pairs...)})
	for range 11 {
		send(m, key("]"))
	}
	view := ansi.Strip(m.View())
	if !strings.Contains(view, "repo10") || !strings.Contains(view, "╰") {
		t.Fatalf("selected repository or border not visible:\n%s", view)
	}
	if got := lipgloss.Height(m.View()); got != 15 {
		t.Fatalf("view is %d lines, want 15:\n%s", got, view)
	}
	for _, line := range strings.Split(m.View(), "\n") {
		if w := lipgloss.Width(line); w > 100 {
			t.Fatalf("line %d cells wide: %q", w, ansi.Strip(line))
		}
	}
}

func TestOverlayKeepsWideLinesInWidth(t *testing.T) {
	bg := strings.Repeat("界", 10) // 20 cells
	for x := range 4 {
		fg := strings.Repeat("x", 3+x)
		for _, line := range strings.Split(overlay(bg, fg, 20, 1), "\n") {
			if w := ansi.StringWidth(line); w > 20 {
				t.Fatalf("box %d wide: line is %d cells: %q", len(fg), w, line)
			}
		}
	}
}

func TestFormPRLinkMakesRepositoryOptional(t *testing.T) {
	m, _ := newTestModel(t)
	m.s = i18n.For("en")
	send(m, tea.WindowSizeMsg{Width: 120, Height: 40})
	m.openForm() // no current repository
	m.form.inputs[fieldBranch].SetValue("https://github.com/acme/app/pull/5")
	if !strings.Contains(ansi.Strip(m.View()), "found or cloned automatically") {
		t.Fatal("the repository field must say it is optional for a PR link")
	}
	if in := m.form.input(); in.Repo != "" || in.Branch != "https://github.com/acme/app/pull/5" {
		t.Fatalf("input %+v", in)
	}
}

// reviewWithFindings is a finished review of branch feat (on origin only)
// in a real repository, with saved findings.
func reviewWithFindings(t *testing.T, st *store.Store) (*store.Meta, *testutil.Repo) {
	t.Helper()
	repo := testutil.NewRepo(t)
	repo.Git("checkout", "-q", "-b", "feat")
	repo.Commit("f.go", "package f\n")
	repo.Git("push", "-q", "origin", "feat")
	repo.Git("checkout", "-q", "main")
	repo.Git("branch", "-q", "-D", "feat")
	m := &store.Meta{Repo: repo.Dir, Branch: "feat", Base: "main", Engine: "claude"}
	if err := st.Create(m); err != nil {
		t.Fatal(err)
	}
	m.Status = store.StatusDone
	if err := st.Save(m); err != nil {
		t.Fatal(err)
	}
	if err := st.WriteReport(m.ID, "report"); err != nil {
		t.Fatal(err)
	}
	if err := st.WriteFindings(m.ID, []store.Finding{
		{Severity: "critical", Title: "Nil map write in handler", File: "f.go", Line: 3, Problem: "The map is never made, so the first request panics.", Fix: "make(map[string]int) in New."},
		{Severity: "nit", Title: "Typo in comment", File: "f.go", Problem: "recieve", Fix: "receive"},
		{Severity: "major", Title: "Body not closed", File: "c.go", Line: 9, Problem: "leaks connections", Fix: "defer resp.Body.Close()"},
	}); err != nil {
		t.Fatal(err)
	}
	return m, repo
}

func TestFindingsCardsCopyAndOpen(t *testing.T) {
	m, st := newTestModel(t)
	m.s = i18n.For("en")
	meta, _ := reviewWithFindings(t, st)
	var copied []string
	orig := copyToClipboard
	copyToClipboard = func(s string) error { copied = append(copied, s); return nil }
	t.Cleanup(func() { copyToClipboard = orig })

	send(m, tea.WindowSizeMsg{Width: 130, Height: 30})
	m.openDetail(meta.ID)
	send(m, key("tab"), key("f")) // f from the text
	if m.screen != screenFindings || len(m.findings.items) != 3 || m.findings.loading {
		t.Fatalf("screen %d, items %d", m.screen, len(m.findings.items))
	}
	view := ansi.Strip(m.View())
	for _, want := range []string{"Suggestions", "● critical", "Nil map write in handler", "f.go:3", "○ nit", "● major", "╭"} {
		if !strings.Contains(view, want) {
			t.Fatalf("cards lack %q:\n%s", want, view)
		}
	}
	if got := lipgloss.Height(m.View()); got > 30 {
		t.Fatalf("%d lines", got)
	}

	send(m, key("c"))
	if len(copied) != 1 || !strings.Contains(copied[0], "[critical] Nil map write in handler") || strings.Contains(copied[0], "Typo") {
		t.Fatalf("copied %q", copied)
	}
	send(m, key("l"), key(" "), key("l"), key(" "), key("c")) // pick nit and major
	if len(copied) != 2 || !strings.Contains(copied[1], "these 2 changes") || strings.Contains(copied[1], "Nil map") {
		t.Fatalf("copied %q", copied[1])
	}
	if !strings.Contains(ansi.Strip(m.View()), "copied") {
		t.Fatal("no copy confirmation")
	}

	send(m, key("h"), key("enter"))
	view = ansi.Strip(m.View())
	for _, want := range []string{"Typo in comment", "Problem", "recieve", "Prompt for an agent", "Do not commit"} {
		if !strings.Contains(view, want) {
			t.Fatalf("card lacks %q:\n%s", want, view)
		}
	}
	send(m, key("esc"), key("esc"))
	if m.screen != screenDetail {
		t.Fatal("esc must go back to the review")
	}
}

// sendRun sends msg and then what its command returns, until a step
// returns nothing (commands that are not batches).
func sendRun(m *Model, msg tea.Msg) {
	for msg != nil {
		_, cmd := m.Update(msg)
		msg = nil
		if cmd != nil {
			msg = cmd()
		}
	}
}

// stubAgentRun runs agents as `true` and records their engine, folder and
// prompt; git commands handed to the terminal run for real.
func stubAgentRun(t *testing.T) *[]string {
	t.Helper()
	var ran []string
	origCmd, origExec := agentCommand, execProcess
	agentCommand = func(eng, dir, prompt string, untrusted bool) *exec.Cmd {
		ran = append(ran, eng, dir, prompt)
		return exec.Command("true")
	}
	execProcess = func(c *exec.Cmd, fn tea.ExecCallback) tea.Cmd {
		return func() tea.Msg { return fn(c.Run()) }
	}
	t.Cleanup(func() { agentCommand, execProcess = origCmd, origExec })
	return &ran
}

func TestFindingsRunAgentStashesAndSwitches(t *testing.T) {
	m, st := newTestModel(t)
	m.s = i18n.For("en")
	meta, repo := reviewWithFindings(t, st)
	for name, text := range map[string]string{"README.md": "mine\n", "notes.txt": "untracked"} {
		if err := os.WriteFile(filepath.Join(repo.Dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ran := stubAgentRun(t)

	send(m, tea.WindowSizeMsg{Width: 130, Height: 30})
	m.openDetail(meta.ID)
	send(m, key("ctrl+f"))
	sendRun(m, key("a"))
	view := ansi.Strip(m.View())
	for _, want := range []string{"Run claude to fix", "main → feat", "1 uncommitted changes", "README.md", "untracked files stay in the folder: 1", "s git stash"} {
		if !strings.Contains(view, want) {
			t.Fatalf("confirmation lacks %q:\n%s", want, view)
		}
	}
	send(m, key("enter")) // changes: enter does nothing
	if m.findings.fix == nil || len(*ran) != 0 {
		t.Fatal("must not run with uncommitted changes")
	}
	sendRun(m, key("s"))
	if m.findings.fix != nil || len(*ran) != 3 {
		t.Fatalf("agent not started: %q, msg %q", *ran, m.findings.msg)
	}
	if b := repo.Git("rev-parse", "--abbrev-ref", "HEAD"); b != "feat" {
		t.Fatalf("on %q", b)
	}
	if !strings.Contains(repo.Git("stash", "list"), "before fixing feat") {
		t.Fatal("changes not stashed")
	}
	if (*ran)[0] != "claude" || (*ran)[1] != repo.Dir || !strings.Contains((*ran)[2], "Nil map write") {
		t.Fatalf("agent %q", *ran)
	}
	items, _, _ := st.Findings(meta.ID)
	if items[0].AgentRuns != 1 || items[1].AgentRuns != 0 {
		t.Fatalf("runs %+v", items)
	}
	view = ansi.Strip(m.View())
	for _, want := range []string{"agent finished", "git switch main && git stash pop", "agent ×1"} {
		if !strings.Contains(view, want) {
			t.Fatalf("after the agent, view lacks %q:\n%s", want, view)
		}
	}
}

func TestFindingsRunAgentCommitsFirst(t *testing.T) {
	m, st := newTestModel(t)
	m.s = i18n.For("en")
	meta, repo := reviewWithFindings(t, st)
	if err := os.WriteFile(filepath.Join(repo.Dir, "README.md"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ran := stubAgentRun(t)

	send(m, tea.WindowSizeMsg{Width: 130, Height: 30})
	m.openDetail(meta.ID)
	send(m, key("ctrl+f"))
	sendRun(m, key("a"))
	send(m, key("c"))
	for _, r := range "wip" {
		send(m, key(string(r)))
	}
	sendRun(m, key("enter"))
	if len(*ran) != 3 || repo.Git("log", "-1", "--format=%s", "main") != "wip" || repo.Git("rev-parse", "--abbrev-ref", "HEAD") != "feat" {
		t.Fatalf("ran %q, main %q, msg %q", *ran, repo.Git("log", "-1", "--format=%s", "main"), m.findings.msg)
	}

	// esc cancels without touching anything.
	m.openDetail(meta.ID)
	send(m, key("ctrl+f"))
	sendRun(m, key("a"))
	send(m, key("esc"))
	if m.findings.fix != nil || m.screen != screenFindings {
		t.Fatal("esc must close the confirmation only")
	}
}

func TestFindingsFixChecksBeforeTouchingAnything(t *testing.T) {
	m, st := newTestModel(t)
	m.s = i18n.For("en")
	meta, repo := reviewWithFindings(t, st)
	meta.Branch = "gone" // e.g. deleted since the review
	if err := st.Save(meta); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo.Dir, "README.md"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ran := stubAgentRun(t)
	send(m, tea.WindowSizeMsg{Width: 130, Height: 30})
	m.openDetail(meta.ID)
	send(m, key("ctrl+f"))
	sendRun(m, key("a"))
	sendRun(m, key("s"))
	sendRun(m, key("enter"))
	if len(*ran) != 0 || repo.Git("stash", "list") != "" {
		t.Fatalf("stashed or ran although the branch is missing: %q", *ran)
	}
	if !strings.Contains(ansi.Strip(m.View()), "gone") {
		t.Fatalf("no error shown:\n%s", ansi.Strip(m.View()))
	}
}

func TestFindingsLateResultDoesNotSwapCards(t *testing.T) {
	m, st := newTestModel(t)
	m.s = i18n.For("en")
	meta, _ := reviewWithFindings(t, st)
	send(m, tea.WindowSizeMsg{Width: 130, Height: 30})
	m.openDetail(meta.ID)
	send(m, key("ctrl+f"), key("G"))
	send(m, findingsMsg{id: meta.ID, items: []store.Finding{{Severity: "nit", Title: "only one"}}})
	if len(m.findings.items) != 3 || m.findings.cursor != 2 {
		t.Fatalf("cards swapped: %d items, cursor %d", len(m.findings.items), m.findings.cursor)
	}
}

// clickOn clicks the nth (from 0) place where text is on screen.
func clickOn(t *testing.T, m *Model, text string, nth ...int) {
	t.Helper()
	want := 0
	if len(nth) > 0 {
		want = nth[0]
	}
	screen := strings.Split(ansi.Strip(m.View()), "\n")
	if over := len(screen) - m.height; over > 0 {
		screen = screen[over:] // the terminal shows the bottom of a tall view
	}
	for y, line := range screen {
		for off := 0; ; {
			i := strings.Index(line[off:], text)
			if i < 0 {
				break
			}
			if want == 0 {
				x := ansi.StringWidth(line[:off+i])
				send(m, tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
				m.View() // as the program does after each update
				return
			}
			want--
			off += i + len(text)
		}
	}
	t.Fatalf("%q not on screen:\n%s", text, ansi.Strip(m.View()))
}

func wheel(m *Model, x, y int, down bool) {
	b := tea.MouseButtonWheelUp
	if down {
		b = tea.MouseButtonWheelDown
	}
	m.View()
	send(m, tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: b})
}

func TestMouseList(t *testing.T) {
	m, _ := newTestModel(t)
	m.s = i18n.For("en")
	items := metas("/r/b", "b-new", "/r/a", "a-1", "/r/b", "b-old", "/r/a", "a-2")
	send(m, tea.WindowSizeMsg{Width: 120, Height: 40}, listMsg{reviews: items})
	m.View()

	clickOn(t, m, "b-old")
	if m.screen != screenList || m.list.selected().Branch != "b-old" {
		t.Fatalf("first click must select: %+v", m.list.selected())
	}
	clickOn(t, m, "a ") // the sidebar row of /r/a
	if m.list.repo != "/r/a" || m.list.side {
		t.Fatalf("repo %q side %v", m.list.repo, m.list.side)
	}
	clickOn(t, m, "All")
	if m.list.repo != "" {
		t.Fatalf("repo %q", m.list.repo)
	}
	wheel(m, 60, 5, true) // a row down: a-2, the 4th of 3 per row
	if m.list.selected().Branch != "a-2" {
		t.Fatalf("wheel: %+v", m.list.selected())
	}
	clickOn(t, m, "a-2") // already selected: opens
	if m.screen != screenDetail || m.detail.id != m.list.selected().ID {
		t.Fatalf("second click must open: screen %d", m.screen)
	}
	clickOn(t, m, "esc back")
	clickOn(t, m, "n new")
	if m.screen != screenForm {
		t.Fatal("a hint must press its key")
	}
	clickOn(t, m, "Compare with")
	if m.form.focus != fieldBase {
		t.Fatalf("focus %d", m.form.focus)
	}
	clickOn(t, m, "Advanced settings")
	if !m.form.advanced || m.form.focus != fieldAdvanced {
		t.Fatal("clicking the header must open the advanced settings")
	}
	clickOn(t, m, "codex")
	if m.form.opts.engineName() != "codex" || m.form.focus != fieldOptions+setEngine {
		t.Fatalf("engine %q", m.form.opts.engineName())
	}
}

func TestMouseSettingsAndPicker(t *testing.T) {
	m, _ := newTestModel(t)
	m.s = i18n.For("en")
	stubAgents(t, "go-reviewer", "sec-reviewer")
	send(m, tea.WindowSizeMsg{Width: 100, Height: 40})
	m.openSettings()
	clickOn(t, m, "nl")
	if config.Languages[m.set.language] != "nl" || m.set.focus != setLanguage {
		t.Fatalf("language %d", m.set.language)
	}
	clickOn(t, m, "built-in") // the agents row opens the picker
	if !m.set.pick.active {
		t.Fatalf("picker not open:\n%s", ansi.Strip(m.View()))
	}
	clickOn(t, m, "Language") // behind the modal: nothing
	if !m.set.pick.active || m.set.focus != setAgents {
		t.Fatal("a click behind the modal must do nothing")
	}
	clickOn(t, m, "sec-reviewer")
	if !slices.Contains(m.set.pick.checked, "sec-reviewer") {
		t.Fatalf("checked %q", m.set.pick.checked)
	}
	clickOn(t, m, "enter done")
	if m.set.pick.active || !slices.Contains(m.set.agents, "sec-reviewer") {
		t.Fatalf("agents %q", m.set.agents)
	}
}

func TestMouseDetailAndFindings(t *testing.T) {
	m, st := newTestModel(t)
	m.s = i18n.For("en")
	meta, _ := reviewWithFindings(t, st)
	if err := st.WriteReport(meta.ID, strings.Repeat("line\n\n", 80)); err != nil {
		t.Fatal(err)
	}
	send(m, tea.WindowSizeMsg{Width: 130, Height: 30})
	m.openDetail(meta.ID)
	if !m.detail.focusInput {
		t.Fatal("a done review starts in the question box")
	}
	send(m, tea.KeyMsg{Type: tea.KeyDown})
	if m.detail.vp.YOffset == 0 {
		t.Fatal("down must scroll while the question is one line")
	}
	wheel(m, 10, 5, true)
	wheel(m, 10, 5, true)
	if m.detail.vp.YOffset < 4 {
		t.Fatalf("wheel did not scroll: %d", m.detail.vp.YOffset)
	}
	clickOn(t, m, "line")
	if m.detail.focusInput {
		t.Fatal("a click on the text must leave the question box")
	}
	clickOn(t, m, "ctrl+f suggestions")
	if m.screen != screenFindings {
		t.Fatalf("screen %d", m.screen)
	}
	clickOn(t, m, "Body not closed")
	if m.findings.cursor != 2 || m.findings.card {
		t.Fatalf("cursor %d", m.findings.cursor)
	}
	clickOn(t, m, "Body not closed")
	if !m.findings.card {
		t.Fatal("second click must open the card")
	}
	clickOn(t, m, "esc back")
	clickOn(t, m, "space pick")
	if !m.findings.picked[2] {
		t.Fatal("hint space must pick")
	}
}

func TestMouseWhileTypingCustomModel(t *testing.T) {
	m, _ := newTestModel(t)
	m.s = i18n.For("en")
	send(m, tea.WindowSizeMsg{Width: 120, Height: 40})
	m.openSettings()
	clickOn(t, m, "custom…")
	if !m.set.editing {
		t.Fatal("custom… must start typing")
	}
	clickOn(t, m, "codex")
	if m.set.engineName() != "claude" || !m.set.editing || m.set.focus != setModel {
		t.Fatalf("a click must not leave the custom input: engine %s", m.set.engineName())
	}
}

func TestHelpKeysSkipWrappedWords(t *testing.T) {
	m := &Model{}
	help := "enter open · space pick · c copy prompt"
	m.helpKeys("enter open · space\npick · c copy prompt", help, 0, 0)
	for _, z := range m.zones {
		if z.key == "c" && (z.y != 1 || z.x != 7) {
			t.Fatalf("c zone at %d,%d", z.x, z.y)
		}
	}
	if len(m.zones) != 3 {
		t.Fatalf("zones %+v", m.zones)
	}
}

func TestZonesFollowATallView(t *testing.T) {
	m, _ := newTestModel(t)
	m.s = i18n.For("en")
	send(m, tea.WindowSizeMsg{Width: 120, Height: 16}, key("n"))
	clickOn(t, m, "Advanced settings")
	if !m.form.advanced {
		t.Fatal("not opened")
	}
	clickOn(t, m, "codex") // the form is now taller than the screen
	if m.form.opts.engineName() != "codex" {
		t.Fatalf("engine %s", m.form.opts.engineName())
	}
}

func TestListDeleteModal(t *testing.T) {
	m, st := newTestModel(t)
	m.s = i18n.For("en")
	r := addReview(t, st, store.StatusRunning, "")
	reviews, _ := st.List()
	send(m, tea.WindowSizeMsg{Width: 120, Height: 40}, listMsg{reviews: reviews}, key("d"))
	view := ansi.Strip(m.View())
	for _, want := range []string{"still running. Stop and delete it?", "CORE-1", "→ main", "сделать ручку", "y delete", "╭"} {
		if !strings.Contains(view, want) {
			t.Fatalf("modal lacks %q:\n%s", want, view)
		}
	}
	if lipgloss.Height(m.View()) > 40 {
		t.Fatal("too tall")
	}
	clickOn(t, m, "All") // beside the modal: cancels
	if m.list.confirm != nil {
		t.Fatal("a click beside the modal must cancel")
	}
	send(m, key("d"))
	clickOn(t, m, "n/esc cancel")
	if m.list.confirm != nil {
		t.Fatal("cancel hint")
	}
	send(m, key("d"))
	clickOn(t, m, "y delete")
	if _, err := st.Load(r.ID); err == nil {
		t.Fatalf("not deleted: %q", m.list.msg)
	}
}

func TestListDeleteModalWideSpinnerAndShortScreen(t *testing.T) {
	for _, h := range []int{40, 12} {
		m, st := newTestModel(t)
		m.s = i18n.For("en")
		m.spin.Spinner = spinner.Dot // two cells wide
		r := addReview(t, st, store.StatusRunning, "")
		r.PR, r.PRTitle = "https://github.com/o/r/pull/7", strings.Repeat("A long pull request title ", 4)
		if err := st.Save(r); err != nil {
			t.Fatal(err)
		}
		reviews, _ := st.List()
		send(m, tea.WindowSizeMsg{Width: 80, Height: h}, listMsg{reviews: reviews}, key("d"))
		screen := strings.Split(ansi.Strip(m.View()), "\n")
		if len(screen) > h {
			screen = screen[len(screen)-h:]
		}
		if !strings.Contains(strings.Join(screen, "\n"), "Stop and delete") {
			t.Fatalf("height %d: the question is off screen:\n%s", h, strings.Join(screen, "\n"))
		}
		clickOn(t, m, "y delete")
		if _, err := st.Load(r.ID); err == nil {
			t.Fatalf("height %d: not deleted", h)
		}
	}
}
