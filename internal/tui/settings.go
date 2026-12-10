package tui

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/aldeeyar/deez-review/internal/agent"
	"github.com/aldeeyar/deez-review/internal/config"
	"github.com/aldeeyar/deez-review/internal/engine"
	"github.com/aldeeyar/deez-review/internal/i18n"
)

const (
	setEngine = iota
	setLanguage
	setAgents
	setStrategy
	setModel
	setCount
)

// engineChoice is what the screen keeps per engine while you switch.
type engineChoice struct {
	agents []string // checked, in the order checked
	model  string
}

type settingsState struct {
	engine   int      // index into engine.Names
	language int      // index into config.Languages
	strategy int      // index into agent.Strategies
	agents   []string // checked, in the order checked
	pick     agentPicker
	models   picker
	chosen   map[string]engineChoice
	input    textinput.Model // for the "custom…" option
	editing  bool            // typing a custom value for the focused field
	focus    int
	err      string
}

// customChoice is the last option of the agent and model lists: it lets
// you type a value the list does not offer (a plugin agent, a repository
// agent, a full model name).
const customChoice = "\x00custom"

// picker is a row of options with one chosen.
type picker struct {
	choices []string
	idx     int
}

func (p *picker) move(delta int) {
	n := len(p.choices)
	p.idx = (p.idx + delta + n) % n
}

func (p *picker) value() string { return p.choices[p.idx] }

// set fills the picker with offered, selecting current (added if it is not
// offered), and appends the custom option.
func (p *picker) set(offered []string, current string) {
	p.choices, p.idx = withChoice(offered, current)
	p.choices = append(p.choices, customChoice)
}

// listAgents lists the agents to pick from (replaceable in tests): the
// bundled ones and the user's. Repository agents are left out: the setting
// is global, so they would break reviews of other repositories. They can
// still be typed in as a custom value.
var listAgents = func() []string {
	home, _ := os.UserHomeDir()
	names := agent.CatalogNames()
	for _, n := range agent.List(home, "") {
		if !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	return names
}

func newSettings(cfg config.Config) settingsState {
	st := settingsState{
		engine:   max(slices.Index(engine.Names, engine.Or(cfg.Engine)), 0),
		language: max(slices.Index(config.Languages, cfg.Language), 0),
		strategy: max(slices.Index(agent.Strategies, cfg.MultiAgent), 0),
		chosen: map[string]engineChoice{
			engine.Claude: {agents: cfg.Claude.Agents, model: cfg.Claude.Model},
			engine.Codex:  {agents: cfg.Codex.Agents, model: cfg.Codex.Model},
		},
	}
	st.input = textinput.New()
	st.input.Prompt = ""
	st.input.Width = 40
	st.load()
	return st
}

// load shows the agents and models of the selected engine, with its saved
// ones selected.
func (st *settingsState) load() {
	ch := st.chosen[st.engineName()]
	st.agents = slices.Clone(ch.agents)
	st.models.set(modelChoicesFor(st.engineName()), ch.model)
}

func (st *settingsState) engineName() string { return engine.Names[st.engine] }

// remember stores the shown agents and model for the selected engine; the
// custom option itself is not a model and keeps the previous one.
func (st *settingsState) remember() {
	eng := st.engineName()
	ch := st.chosen[eng]
	ch.agents = slices.Clone(st.agents)
	if mdl := st.models.value(); mdl != customChoice {
		ch.model = mdl
	}
	st.chosen[eng] = ch
}

// config applies the edits to base, keeping fields the screen does not show.
func (st *settingsState) config(base config.Config) config.Config {
	st.remember()
	c := base
	c.Engine = st.engineName()
	c.Language = config.Languages[st.language]
	c.MultiAgent = agent.Strategies[st.strategy]
	c.Claude = config.EngineConfig{Agents: st.chosen[engine.Claude].agents, Model: st.chosen[engine.Claude].model}
	c.Codex = config.EngineConfig{Agents: st.chosen[engine.Codex].agents, Model: st.chosen[engine.Codex].model}
	return c
}

// onCustom reports whether the model field is focused on "custom…".
func (st *settingsState) onCustom() bool {
	return st.focus == setModel && st.models.value() == customChoice
}

// change moves the choice of the focused field by delta.
func (st *settingsState) change(delta int) {
	switch st.focus {
	case setEngine:
		st.remember()
		n := len(engine.Names)
		st.engine = (st.engine + delta + n) % n
		st.load()
	case setLanguage:
		n := len(config.Languages)
		st.language = (st.language + delta + n) % n
	case setStrategy:
		n := len(agent.Strategies)
		st.strategy = (st.strategy + delta + n) % n
	case setModel:
		st.models.move(delta)
	}
}

// editCustom starts typing a custom model.
func (st *settingsState) editCustom() tea.Cmd {
	st.editing = true
	st.input.SetValue("")
	return st.input.Focus()
}

// updatePicker passes msg to the open agent picker and takes its choice.
func (st *settingsState) updatePicker(msg tea.Msg) tea.Cmd {
	done, ok, cmd := st.pick.update(msg)
	if done && ok {
		st.agents = slices.Clone(st.pick.checked)
		st.remember()
	}
	return cmd
}

func (m *Model) openSettings() tea.Cmd {
	m.screen = screenSettings
	m.set = newSettings(m.settings.Saved)
	return nil
}

func (m *Model) updateSettings(msg tea.Msg) tea.Cmd {
	st := &m.set
	switch {
	case st.pick.active:
		return st.updatePicker(msg)
	case st.editing:
		return st.updateInput(msg)
	}
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return nil
	}
	k := key.String()
	switch {
	case k == "esc":
		return m.openList()
	case st.focus == setAgents && (k == "enter" || k == " "):
		st.pick.open(st.agents)
		return nil
	case k == "enter" && st.onCustom():
		return st.editCustom()
	case k == "enter" || k == "ctrl+s":
		return m.saveSettings()
	case k == "tab" || k == "down" || k == "j":
		st.focus = (st.focus + 1) % setCount
		return nil
	case k == "shift+tab" || k == "up" || k == "k":
		st.focus = (st.focus + setCount - 1) % setCount
		return nil
	}
	delta := 0
	switch k {
	case "right", "l", " ":
		delta = 1
	case "left", "h":
		delta = -1
	default:
		return nil
	}
	st.change(delta)
	return nil
}

// updateInput handles typing a custom model: enter selects it, esc
// cancels.
func (st *settingsState) updateInput(msg tea.Msg) tea.Cmd {
	if key, ok := msg.(tea.KeyMsg); ok {
		switch key.String() {
		case "esc":
			st.editing = false
			st.input.Blur()
			return nil
		case "enter":
			st.editing = false
			st.input.Blur()
			v := strings.TrimSpace(st.input.Value())
			if v != "" {
				st.models.set(st.models.choices[:len(st.models.choices)-1], v)
			}
			st.remember()
			return nil
		}
	}
	var cmd tea.Cmd
	st.input, cmd = st.input.Update(msg)
	return cmd
}

func (m *Model) saveSettings() tea.Cmd {
	cfg := m.set.config(m.settings.Saved)
	if err := cfg.Validate(); err != nil {
		m.set.err = fmt.Sprintf(m.s.SettingsSaveErrF, err)
		return nil
	}
	if m.settings.Save != nil {
		if err := m.settings.Save(cfg); err != nil {
			m.set.err = fmt.Sprintf(m.s.SettingsSaveErrF, err)
			return nil
		}
	}
	m.settings.Saved = cfg
	m.settings.Config = cfg // flags given at start no longer apply
	m.s = i18n.For(cfg.Language)
	cmd := m.openList()
	m.list.msg = fmt.Sprintf(m.s.SettingsSavedF, m.settings.Path)
	return cmd
}

func (m *Model) viewSettings() string {
	st := &m.set
	var b strings.Builder
	b.WriteString(styleTitle.Render(m.s.SettingsTitle) + "\n\n")
	labels := [setCount]string{m.s.FieldEngine, m.s.FieldLanguage, m.s.FieldAgents, m.s.FieldStrategy, m.s.FieldModel}
	for i := range setCount {
		label := labels[i]
		if i == st.focus {
			label = styleSelected.Render(label)
		}
		m.settingZones(st, i, lipgloss.Width(styleLabel.Render(""))+2, lines(&b))
		b.WriteString(styleLabel.Render(label) + "  " + m.viewSetting(st, i, st.focus == i) + "\n\n")
	}
	if st.err != "" {
		b.WriteString(styleFailed.Render(st.err) + "\n")
	} else {
		b.WriteString("\n")
	}
	if st.engineName() == engine.Codex {
		b.WriteString(styleDim.Render(m.s.AgentCodexNote) + "\n")
	}
	help := m.s.HelpSettings
	switch {
	case st.editing:
		help = m.s.HelpSettingsInput
	case st.focus == setAgents:
		help = m.s.HelpSettingsAgents
	}
	m.helpKeys(styleHelp.Render(help), help, 0, lines(&b))
	b.WriteString(styleHelp.Render(help))
	if st.pick.active {
		return m.modal(b.String(), func() string { return m.viewAgentPicker(&st.pick) })
	}
	return b.String()
}

// settingChoices are the options of setting i as shown (none for the
// agents, chosen in the picker).
func (m *Model) settingChoices(st *settingsState, i int) []string {
	switch i {
	case setEngine:
		return engine.Names
	case setLanguage:
		return config.Languages
	case setStrategy:
		return []string{m.s.StrategyMerge, m.s.StrategyParallel}
	case setModel:
		names := make([]string, len(st.models.choices))
		for j, c := range st.models.choices {
			names[j] = m.s.CustomChoice
			if c != customChoice {
				names[j] = m.modelLabel(st.engineName(), c)
			}
		}
		return names
	}
	return nil
}

// choose picks option j of setting i (focused); the custom model is
// typed in.
func (st *settingsState) choose(i, j int) tea.Cmd {
	switch i {
	case setEngine:
		if j != st.engine && j < len(engine.Names) {
			st.remember()
			st.engine = j
			st.load()
		}
	case setLanguage:
		st.language = min(j, len(config.Languages)-1)
	case setStrategy:
		st.strategy = min(j, len(agent.Strategies)-1)
	case setModel:
		if j < len(st.models.choices) {
			st.models.idx = j
			if st.onCustom() {
				return st.editCustom()
			}
		}
	}
	return nil
}

// viewSetting renders the value of field i of st.
func (m *Model) viewSetting(st *settingsState, i int, focused bool) string {
	switch i {
	case setEngine:
		return choiceRow(engine.Names, st.engine, focused)
	case setLanguage:
		return choiceRow(config.Languages, st.language, focused)
	case setAgents:
		out := styleTitle.Render(" " + m.agentsSummary(st.agents) + " ") // aligned with choiceRow
		if focused {
			out += styleDim.Render(" " + m.s.AgentChooseHint)
		}
		return out
	case setStrategy:
		out := choiceRow(m.settingChoices(st, i), st.strategy, focused)
		if len(st.agents) < 2 && !agent.IsAuto(st.agents) {
			out += styleDim.Render("  " + m.s.StrategyOneAgent)
		}
		return out
	case setModel:
		if st.editing && focused {
			return st.input.View()
		}
		return choiceRow(m.settingChoices(st, i), st.models.idx, focused)
	}
	return ""
}

// choiceRow renders options in a row with the chosen one marked.
func choiceRow(options []string, chosen int, focused bool) string {
	parts := make([]string, len(options))
	for i, o := range options {
		switch {
		case i == chosen && focused:
			parts[i] = styleSelected.Render("‹" + o + "›")
		case i == chosen:
			parts[i] = styleTitle.Render(" " + o + " ")
		default:
			parts[i] = styleDim.Render(" " + o + " ")
		}
	}
	return strings.Join(parts, " ")
}
