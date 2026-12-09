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
	engine   int // index into engine.Names
	language int // index into config.Languages
	strategy int // index into agent.Strategies
	agents   checklist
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

// checklist is a list of options, any number of them checked.
type checklist struct {
	options []string // offered, then checked ones not offered, then customChoice
	checked []string // in the order checked
	cursor  int
}

func (c *checklist) set(offered, checked []string) {
	c.checked = slices.Clone(checked)
	c.options = slices.Clone(offered)
	for _, n := range checked {
		if !slices.Contains(c.options, n) {
			c.options = append(c.options, n) // e.g. a plugin agent typed in
		}
	}
	c.options = append(c.options, customChoice)
	c.cursor = min(c.cursor, len(c.options)-1)
}

func (c *checklist) move(delta int) {
	n := len(c.options)
	c.cursor = (c.cursor + delta + n) % n
}

func (c *checklist) current() string { return c.options[c.cursor] }

// toggle checks or unchecks name. Auto picks on its own, so it is never
// checked together with other agents.
func (c *checklist) toggle(name string) {
	switch i := slices.Index(c.checked, name); {
	case i >= 0:
		c.checked = slices.Delete(c.checked, i, i+1)
	case name == agent.Auto:
		c.checked = []string{agent.Auto}
	default:
		c.checked = append(slices.DeleteFunc(c.checked, func(n string) bool { return n == agent.Auto }), name)
	}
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
	st.agents.set(append([]string{agent.Auto}, listAgents()...), ch.agents)
	st.models.set(modelChoicesFor(st.engineName()), ch.model)
}

func (st *settingsState) engineName() string { return engine.Names[st.engine] }

// remember stores the shown agents and model for the selected engine; the
// custom option itself is not a model and keeps the previous one.
func (st *settingsState) remember() {
	eng := st.engineName()
	ch := st.chosen[eng]
	ch.agents = slices.Clone(st.agents.checked)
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

// onCustom reports whether the cursor of the focused list is on "custom…".
func (st *settingsState) onCustom() bool {
	switch st.focus {
	case setAgents:
		return st.agents.current() == customChoice
	case setModel:
		return st.models.value() == customChoice
	}
	return false
}

func (m *Model) openSettings() tea.Cmd {
	m.screen = screenSettings
	m.set = newSettings(m.settings.Saved)
	return nil
}

func (m *Model) updateSettings(msg tea.Msg) tea.Cmd {
	st := &m.set
	if st.editing {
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
	case (k == "enter" || (k == " " && st.focus == setAgents)) && st.onCustom():
		st.editing = true
		st.input.SetValue("")
		return st.input.Focus()
	case k == " " && st.focus == setAgents:
		st.agents.toggle(st.agents.current())
		return nil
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
	case setAgents:
		st.agents.move(delta)
	case setModel:
		st.models.move(delta)
	}
	return nil
}

// updateInput handles typing a custom agent or model: enter adds it (an
// agent checked, a model selected), esc cancels.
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
			switch {
			case v == "":
			case st.focus == setAgents:
				if !slices.Contains(st.agents.checked, v) {
					st.agents.toggle(v)
				}
				st.agents.set(st.agents.options[:len(st.agents.options)-1], st.agents.checked)
				st.agents.cursor = slices.Index(st.agents.options, v)
			case st.focus == setModel:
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
		b.WriteString(styleLabel.Render(label) + "  ")
		switch i {
		case setEngine:
			b.WriteString(choiceRow(engine.Names, st.engine, st.focus == i))
		case setLanguage:
			b.WriteString(choiceRow(config.Languages, st.language, st.focus == i))
		case setAgents:
			b.WriteString(m.viewAgents())
		case setStrategy:
			names := []string{m.s.StrategyMerge, m.s.StrategyParallel}
			b.WriteString(choiceRow(names, st.strategy, st.focus == i))
			if len(st.agents.checked) < 2 {
				b.WriteString(styleDim.Render("  " + m.s.StrategyOneAgent))
			}
		case setModel:
			if st.editing && st.focus == i {
				b.WriteString(st.input.View())
				break
			}
			names := make([]string, len(st.models.choices))
			for j, c := range st.models.choices {
				names[j] = m.s.CustomChoice
				if c != customChoice {
					names[j] = m.modelLabel(st.engineName(), c)
				}
			}
			b.WriteString(choiceRow(names, st.models.idx, st.focus == i))
		}
		b.WriteString("\n\n")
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
	b.WriteString(styleHelp.Render(help))
	return b.String()
}

// viewAgents renders the agent checklist wrapped to the screen width,
// with what is checked (none = the built-in reviewer) on the first line.
func (m *Model) viewAgents() string {
	st := &m.set
	indent := strings.Repeat(" ", lipgloss.Width(styleLabel.Render(""))+2)
	summary := m.s.AgentBuiltinLabel
	switch {
	case agent.IsAuto(st.agents.checked):
		summary = m.s.AgentAutoLabel
	case len(st.agents.checked) > 0:
		summary = strings.Join(st.agents.checked, " + ")
	}
	out := styleTitle.Render(summary)
	if st.editing && st.focus == setAgents {
		return out + "\n" + indent + st.input.View()
	}

	width := max(m.width-len(indent), 30)
	line, lineW := "", 0
	var lines []string
	for i, o := range st.agents.options {
		text := "[ ] " + o
		switch {
		case o == customChoice:
			text = m.s.CustomChoice
		case o == agent.Auto && slices.Contains(st.agents.checked, o):
			text = "[x] " + m.s.AgentAutoLabel
		case o == agent.Auto:
			text = "[ ] " + m.s.AgentAutoLabel
		case slices.Contains(st.agents.checked, o):
			text = "[x] " + o
		}
		w := lipgloss.Width(text) + 2
		if lineW > 0 && lineW+w > width {
			lines = append(lines, line)
			line, lineW = "", 0
		}
		style := styleDim
		switch {
		case i == st.agents.cursor && st.focus == setAgents:
			style = styleSelected
		case slices.Contains(st.agents.checked, o):
			style = lipgloss.NewStyle()
		}
		line += style.Render(text) + "  "
		lineW += w
	}
	lines = append(lines, line)
	for _, l := range lines {
		out += "\n" + indent + l
	}
	return out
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
