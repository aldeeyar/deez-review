package tui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/aldeeyar/deez-review/internal/agent"
	"github.com/aldeeyar/deez-review/internal/codex"
	"github.com/aldeeyar/deez-review/internal/config"
	"github.com/aldeeyar/deez-review/internal/engine"
	"github.com/aldeeyar/deez-review/internal/ghpr"
	"github.com/aldeeyar/deez-review/internal/gitx"
	"github.com/aldeeyar/deez-review/internal/i18n"
	"github.com/aldeeyar/deez-review/internal/runner"
	"github.com/aldeeyar/deez-review/internal/store"
)

const (
	fieldRepo = iota
	fieldBranch
	fieldBase
	fieldDesc
	fieldAdvanced // shows or hides the fields below
	// fieldOptions is the first advanced field; they follow in the order
	// of the settings screen (setEngine … setModel).
	fieldOptions
	fieldCount = fieldOptions + setCount
)

func fieldLabels(s *i18n.Strings) [fieldDesc + 1]string {
	return [...]string{s.FieldRepo, s.FieldBranch, s.FieldBase, s.FieldDesc}
}

func optionLabels(s *i18n.Strings) [setCount]string {
	return [setCount]string{s.FieldEngine, s.FieldReportLang, s.FieldAgents, s.FieldStrategy, s.FieldModel}
}

// modelChoices are the Claude models offered in the form; "" keeps the
// model set in the reviewing agent's definition.
var modelChoices = []string{"", "opus", "sonnet", "haiku", "fable"}

// codexModels lists the models codex offers (from its own cache);
// replaceable in tests.
var codexModels = codex.ListedModels

// modelChoicesFor returns the models offered for an engine, "" (the
// default) first. The result is a fresh slice.
func modelChoicesFor(eng string) []string {
	if eng == engine.Codex {
		return append([]string{""}, codexModels()...)
	}
	return slices.Clone(modelChoices)
}

// withChoice returns choices and the index of current, appending it if it
// is not offered (e.g. a full model name from the config or `-m`).
func withChoice(choices []string, current string) ([]string, int) {
	if i := slices.Index(choices, current); i >= 0 {
		return choices, i
	}
	return append(choices, current), len(choices)
}

type formState struct {
	inputs   [fieldDesc]textinput.Model // text fields: repo, branch, base
	desc     textarea.Model
	advanced bool // the advanced fields are shown
	// opts are this review's engine, report language, agents, strategy
	// and model, starting from the settings; they are not saved.
	opts          settingsState
	focus         int
	width, height int
	err           string
	busy          bool
}

// newForm prefills the current repo, its default branch and the settings;
// model, if set, replaces the configured engine's model (the last
// review's), so repeated reviews need only a branch name.
func newForm(s *i18n.Strings, curRepo string, cfg config.Config, model string) formState {
	f := formState{opts: newSettings(cfg)}
	if model != "" {
		eng := f.opts.engineName()
		ch := f.opts.chosen[eng]
		ch.model = model
		f.opts.chosen[eng] = ch
		f.opts.load()
	}
	for i := range f.inputs {
		ti := textinput.New()
		ti.Prompt = ""
		f.inputs[i] = ti
	}
	f.inputs[fieldRepo].SetValue(curRepo)
	f.inputs[fieldRepo].Placeholder = s.PlaceholderRepo
	f.inputs[fieldBranch].Placeholder = s.PlaceholderBranch
	base := "main"
	if curRepo != "" {
		base = gitx.DefaultBase(curRepo)
	}
	f.inputs[fieldBase].SetValue(base)

	f.desc = textarea.New()
	f.desc.Placeholder = s.PlaceholderDesc
	f.desc.ShowLineNumbers = false
	f.desc.Prompt = ""
	f.desc.CharLimit = 0
	f.desc.SetHeight(8)

	f.focus = fieldBranch
	if curRepo == "" {
		f.focus = fieldRepo
	}
	return f
}

// resize fits the fields to the screen; the description gets the lines
// the other fields leave (3 to 8).
func (f *formState) resize(width, height int) {
	f.width, f.height = width, height
	w := max(width-22, 20)
	for i := range f.inputs {
		f.inputs[i].Width = w
	}
	f.desc.SetWidth(w)
	fixed := 15 // title, text fields, the advanced row, footer
	if f.advanced {
		fixed += 7
	}
	f.desc.SetHeight(max(min(height-fixed, 8), 3))
}

// fields is how many fields tab goes through.
func (f *formState) fields() int {
	if f.advanced {
		return fieldCount
	}
	return fieldAdvanced + 1
}

func (f *formState) focusCmd() tea.Cmd {
	for i := range f.inputs {
		f.inputs[i].Blur()
	}
	f.desc.Blur()
	f.opts.focus = f.focus - fieldOptions // -1… when outside the options
	switch {
	case f.focus == fieldDesc:
		return f.desc.Focus()
	case f.focus < fieldDesc:
		return f.inputs[f.focus].Focus()
	}
	return nil // the other fields have no cursor
}

func (m *Model) updateForm(msg tea.Msg) tea.Cmd {
	f := &m.form
	switch {
	case f.opts.pick.active:
		return f.opts.updatePicker(msg)
	case f.opts.editing:
		return f.opts.updateInput(msg)
	}
	if key, ok := msg.(tea.KeyMsg); ok {
		if f.busy {
			return nil
		}
		k := key.String()
		option := f.focus >= fieldOptions
		switch k {
		case "esc":
			return m.openList()
		case "ctrl+s":
			return m.submitForm()
		case "tab", "down":
			if k == "down" && f.focus == fieldDesc {
				break // let the textarea move its cursor
			}
			f.focus = (f.focus + 1) % f.fields()
			return f.focusCmd()
		case "shift+tab", "up":
			if k == "up" && f.focus == fieldDesc {
				break
			}
			f.focus = (f.focus + f.fields() - 1) % f.fields()
			return f.focusCmd()
		case "enter", " ":
			switch {
			case f.focus == fieldAdvanced:
				f.advanced = !f.advanced
				f.resize(f.width, f.height)
				return nil
			case option && f.opts.focus == setAgents:
				f.opts.pick.open(f.opts.agents)
				return nil
			case k == "enter" && option && f.opts.onCustom():
				return f.opts.editCustom()
			case k == "enter" && (f.focus == fieldBase || option):
				return m.submitForm() // the rest is optional
			case k == "enter" && f.focus < fieldBase:
				f.focus++
				return f.focusCmd()
			}
		}
		if option {
			switch k {
			case "right", "l", " ":
				f.opts.change(1)
			case "left", "h":
				f.opts.change(-1)
			}
			return nil
		}
		if f.focus == fieldAdvanced {
			return nil
		}
	}

	var cmd tea.Cmd
	switch {
	case f.focus == fieldDesc:
		f.desc, cmd = f.desc.Update(msg)
	case f.focus < fieldDesc:
		f.inputs[f.focus], cmd = f.inputs[f.focus].Update(msg)
	}
	return cmd
}

// isPR reports whether the branch field holds a pull request link; its
// repository is then found or cloned, so the repository field is optional.
func (f *formState) isPR() bool {
	_, ok := ghpr.Parse(f.inputs[fieldBranch].Value())
	return ok
}

// input collects the form values.
func (f *formState) input() runner.NewReview {
	f.opts.remember()
	eng := f.opts.engineName()
	ch := f.opts.chosen[eng]
	return runner.NewReview{
		Repo:        expandHome(strings.TrimSpace(f.inputs[fieldRepo].Value())),
		Branch:      f.inputs[fieldBranch].Value(),
		Base:        f.inputs[fieldBase].Value(),
		Description: f.desc.Value(),
		Model:       ch.model,
		Engine:      eng,
		SetAgents:   true,
		Agents:      slices.Clone(ch.agents),
		Strategy:    agent.Strategies[f.opts.strategy],
		Language:    i18n.For(config.Languages[f.opts.language]).ReportLanguage,
	}
}

func (m *Model) submitForm() tea.Cmd {
	f := &m.form
	in := f.input()
	if strings.TrimSpace(in.Branch) == "" { // also checked by runner.Create
		f.err = m.s.ErrNoBranch
		f.focus = fieldBranch
		return f.focusCmd()
	}
	f.err = ""
	f.busy = true

	return func() tea.Msg {
		meta, err := m.run.Create(in)
		if err != nil {
			return createdMsg{err: err}
		}
		if err := m.run.StartBackground(m.exe, meta.ID); err != nil {
			meta.Status = store.StatusFailed
			meta.Error = err.Error()
			_ = m.run.Store.Save(meta)
			return createdMsg{meta: meta, err: err}
		}
		return createdMsg{meta: meta}
	}
}

func (m *Model) viewForm() string {
	f := &m.form
	var b strings.Builder
	b.WriteString(styleTitle.Render(m.s.FormTitle) + styleDim.Render(" · "+f.opts.engineName()) + "\n\n")
	labels := fieldLabels(m.s)
	f.inputs[fieldRepo].Placeholder = m.s.PlaceholderRepo
	if f.isPR() {
		f.inputs[fieldRepo].Placeholder = m.s.PlaceholderRepoPR
	}
	label := func(i int, text string) string {
		if i == f.focus {
			text = styleSelected.Render(text)
		}
		return styleLabel.Render(text) + "  "
	}
	for i := range fieldDesc {
		m.zones.add(0, lines(&b), m.width, 1, zoneField, i, 0)
		b.WriteString(label(i, labels[i]) + f.inputs[i].View() + "\n\n")
	}
	m.zones.add(0, lines(&b), m.width, 1+lipgloss.Height(f.desc.View()), zoneField, fieldDesc, 0)
	b.WriteString(label(fieldDesc, labels[fieldDesc]) + "\n" + f.desc.View() + "\n\n")

	head := "▸ " + m.s.FieldAdvanced
	if f.advanced {
		head = "▾ " + m.s.FieldAdvanced
	}
	if f.focus == fieldAdvanced {
		head = styleSelected.Render(head)
	}
	if !f.advanced {
		head += "  " + styleDim.Render(m.optionsSummary())
	}
	m.zones.add(0, lines(&b), m.width, 1, zoneField, fieldAdvanced, 0)
	b.WriteString(truncate(head, m.width) + "\n")
	if f.advanced {
		for i, text := range optionLabels(m.s) {
			m.zones.add(0, lines(&b), m.width, 1, zoneField, fieldOptions+i, 0)
			m.settingZones(&f.opts, i, 2+lipgloss.Width(styleLabel.Render(""))+2, lines(&b))
			b.WriteString(truncate("  "+label(fieldOptions+i, text)+m.viewSetting(&f.opts, i, f.focus == fieldOptions+i), m.width) + "\n")
		}
		if f.opts.engineName() == engine.Codex {
			b.WriteString(styleDim.Render(m.s.AgentCodexNote) + "\n")
		}
	}
	b.WriteString("\n")
	switch {
	case f.busy:
		busy := m.s.FormBusy
		if f.isPR() {
			busy = m.s.FormBusyPR
		}
		b.WriteString(m.spin.View() + " " + busy + "\n")
	case f.err != "":
		b.WriteString(styleFailed.Render(f.err) + "\n")
	default:
		b.WriteString("\n")
	}
	help := m.s.HelpForm
	switch {
	case f.opts.editing:
		help = m.s.HelpSettingsInput
	case f.focus == fieldBase:
		help = m.s.HelpFormBase
	case f.focus == fieldDesc:
		help = m.s.HelpFormDesc
	case f.focus == fieldAdvanced:
		help = m.s.HelpFormAdvanced
	case f.opts.focus == setAgents:
		help = m.s.HelpFormAgents
	case f.focus >= fieldOptions:
		help = m.s.HelpFormModel
	}
	rendered := styleHelp.Width(max(m.width, 1)).Render(help)
	m.helpKeys(rendered, help, 0, lines(&b))
	b.WriteString(rendered)
	if f.opts.pick.active {
		return m.modal(b.String(), func() string { return m.viewAgentPicker(&f.opts.pick) })
	}
	return b.String()
}

// optionsSummary is the hidden advanced fields in one line.
func (m *Model) optionsSummary() string {
	f := &m.form
	f.opts.remember()
	eng := f.opts.engineName()
	ch := f.opts.chosen[eng]
	parts := []string{eng, m.modelLabel(eng, ch.model), config.Languages[f.opts.language], m.agentsSummary(ch.agents)}
	if len(ch.agents) > 1 || agent.IsAuto(ch.agents) {
		parts = append(parts, []string{m.s.StrategyMerge, m.s.StrategyParallel}[f.opts.strategy])
	}
	return strings.Join(parts, " · ")
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
	return p
}
