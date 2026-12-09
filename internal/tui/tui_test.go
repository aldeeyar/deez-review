package tui

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/aldeeyar/deez-review/internal/config"
	"github.com/aldeeyar/deez-review/internal/i18n"
	"github.com/aldeeyar/deez-review/internal/runner"
	"github.com/aldeeyar/deez-review/internal/store"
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
	if got := m.form.choices[m.form.model]; got != "sonnet" {
		t.Fatalf("form model = %q, want last used sonnet", got)
	}

	m.form.focus = fieldModel
	send(m, tea.KeyMsg{Type: tea.KeyRight})
	if got := m.form.choices[m.form.model]; got != "haiku" {
		t.Fatalf("after → model = %q, want haiku", got)
	}
	send(m, tea.KeyMsg{Type: tea.KeyLeft}, tea.KeyMsg{Type: tea.KeyLeft}, tea.KeyMsg{Type: tea.KeyLeft})
	if got := m.form.choices[m.form.model]; got != "" {
		t.Fatalf("after ←←← model = %q, want agent default", got)
	}
	send(m, tea.KeyMsg{Type: tea.KeyLeft}) // wraps around
	if got := m.form.choices[m.form.model]; got != modelChoices[len(modelChoices)-1] {
		t.Fatalf("wrap-around model = %q", got)
	}
	if !strings.Contains(ansi.Strip(m.View()), "из агента") {
		t.Fatal("form must show the agent-default choice")
	}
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
	if m.form.model != 0 {
		t.Fatal("typing in a text field changed the model")
	}

	send(m, key("tab"), key("tab")) // → base → model
	if m.form.focus != fieldModel {
		t.Fatalf("focus = %d, want model", m.form.focus)
	}
	send(m, key("l"), key("l")) // "" → opus → sonnet
	if got := m.form.input().Model; got != "sonnet" {
		t.Fatalf("submitted model = %q, want sonnet", got)
	}
}

func TestFormKeepsCustomLastModel(t *testing.T) {
	f := newForm(i18n.For("en"), "", "claude", "claude-opus-4-1")
	if got := f.input().Model; got != "claude-opus-4-1" {
		t.Fatalf("model = %q, want the custom last-used model", got)
	}
	f = newForm(i18n.For("en"), "", "claude", "")
	if got := f.input().Model; got != "" {
		t.Fatalf("model = %q, want agent default", got)
	}
	if len(f.choices) != len(modelChoices) {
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
	if m.set.engineName() != "codex" || m.set.models.value() != "" || len(m.set.agents.checked) != 0 {
		t.Fatalf("engine %q agents %q model %q", m.set.engineName(), m.set.agents.checked, m.set.models.value())
	}
	if !strings.Contains(ansi.Strip(m.View()), "Codex has no agents") {
		t.Fatal("codex agent note missing")
	}
	stubCodexModels(t, "gpt-a", "gpt-x")
	stubAgents(t, "code-reviewer", "strict")
	send(m, tea.KeyMsg{Type: tea.KeyLeft}, tea.KeyMsg{Type: tea.KeyRight}) // reload codex choices with the stubs
	send(m, key("down"), tea.KeyMsg{Type: tea.KeyRight})                   // language → ru
	right := tea.KeyMsg{Type: tea.KeyRight}
	send(m, key("down"), right, key(" "), right, key(" ")) // agents: skip auto, check code-reviewer and strict
	send(m, key("down"), right)                            // strategy: merge → parallel
	send(m, key("down"), right, right)                     // model: default → gpt-a → gpt-x
	view := ansi.Strip(m.View())
	for _, want := range []string{"gpt-a", "[x] code-reviewer", "[x] strict", "code-reviewer + strict"} {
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
	stubAgents(t, "code-reviewer")
	m.settings.Saved = config.Config{Language: "en", Engine: "claude", Claude: config.EngineConfig{Agents: []string{"plug:rev"}}}
	send(m, tea.WindowSizeMsg{Width: 160, Height: 40}, key("s"))
	if !slices.Contains(m.set.agents.options, "plug:rev") || !slices.Equal(m.set.agents.checked, []string{"plug:rev"}) {
		t.Fatalf("plugin agent not kept: %q of %q", m.set.agents.checked, m.set.agents.options)
	}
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
	send(m, tea.KeyMsg{Type: tea.KeyLeft}) // first option → wraps to custom…
	if !strings.Contains(ansi.Strip(m.View()), "custom…") || m.set.agents.current() != customChoice {
		t.Fatal("custom option missing")
	}
	send(m, key("enter")) // opens the input instead of saving
	if !m.set.editing || m.screen != screenSettings {
		t.Fatal("enter on custom… must open the input")
	}
	for _, r := range "plug:rev" {
		send(m, key(string(r)))
	}
	send(m, key("enter"))
	if m.set.editing || !slices.Equal(m.set.agents.checked, []string{"plug:rev"}) || m.set.agents.current() != "plug:rev" {
		t.Fatalf("custom agent not checked: %q", m.set.agents.checked)
	}
	send(m, key(" ")) // unchecks it again
	if len(m.set.agents.checked) != 0 {
		t.Fatalf("space must uncheck: %q", m.set.agents.checked)
	}
	send(m, key(" "))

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
	right := tea.KeyMsg{Type: tea.KeyRight}
	send(m, right, key(" "), right, key(" "))                                       // code-reviewer, strict
	send(m, tea.KeyMsg{Type: tea.KeyLeft}, tea.KeyMsg{Type: tea.KeyLeft}, key(" ")) // auto
	if !slices.Equal(m.set.agents.checked, []string{"auto"}) {
		t.Fatalf("auto must uncheck the rest: %q", m.set.agents.checked)
	}
	if !strings.Contains(ansi.Strip(m.View()), "[x] auto (by changed files)") {
		t.Fatal("auto not shown as checked")
	}
	send(m, right, key(" ")) // code-reviewer unchecks auto
	if !slices.Equal(m.set.agents.checked, []string{"code-reviewer"}) {
		t.Fatalf("another agent must uncheck auto: %q", m.set.agents.checked)
	}
	send(m, tea.KeyMsg{Type: tea.KeyLeft}, key(" "), key("ctrl+s"))
	if !slices.Equal(saved.Claude.Agents, []string{"auto"}) {
		t.Fatalf("saved %q", saved.Claude.Agents)
	}
}
