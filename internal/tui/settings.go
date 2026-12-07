package tui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/aldeeyar/deez-review/internal/config"
	"github.com/aldeeyar/deez-review/internal/engine"
	"github.com/aldeeyar/deez-review/internal/i18n"
)

const (
	setEngine = iota
	setLanguage
	setAgent
	setModel
	setCount
)

type settingsState struct {
	engine   int // index into engine.Names
	language int // index into config.Languages
	agent    textinput.Model
	model    textinput.Model // model of the selected engine
	models   map[string]string
	focus    int
	err      string
}

func newSettings(s *i18n.Strings, cfg config.Config) settingsState {
	st := settingsState{
		engine:   max(slices.Index(engine.Names, engine.Or(cfg.Engine)), 0),
		language: max(slices.Index(config.Languages, cfg.Language), 0),
		models:   map[string]string{engine.Claude: cfg.Claude.Model, engine.Codex: cfg.Codex.Model},
	}
	st.agent = textinput.New()
	st.agent.Prompt = ""
	st.agent.SetValue(cfg.Claude.Agent)
	st.model = textinput.New()
	st.model.Prompt = ""
	st.setPlaceholders(s)
	st.model.SetValue(st.models[st.engineName()])
	return st
}

func (st *settingsState) engineName() string { return engine.Names[st.engine] }

func (st *settingsState) setPlaceholders(s *i18n.Strings) {
	st.agent.Placeholder = s.PlaceholderAgent
	st.model.Placeholder = s.PlaceholderModel
}

func (st *settingsState) resize(width int) {
	w := max(width-22, 20)
	st.agent.Width = w
	st.model.Width = w
}

func (st *settingsState) focusCmd() tea.Cmd {
	st.agent.Blur()
	st.model.Blur()
	switch st.focus {
	case setAgent:
		return st.agent.Focus()
	case setModel:
		return st.model.Focus()
	}
	return nil // selectors have no cursor
}

// switchEngine keeps each engine's model while the other is shown.
func (st *settingsState) switchEngine(delta int) {
	st.models[st.engineName()] = st.model.Value()
	n := len(engine.Names)
	st.engine = (st.engine + delta + n) % n
	st.model.SetValue(st.models[st.engineName()])
}

// config applies the edits to base, keeping fields the screen does not show.
func (st *settingsState) config(base config.Config) config.Config {
	st.models[st.engineName()] = st.model.Value()
	c := base
	c.Engine = st.engineName()
	c.Language = config.Languages[st.language]
	c.Claude.Agent = strings.TrimSpace(st.agent.Value())
	c.Claude.Model = strings.TrimSpace(st.models[engine.Claude])
	c.Codex.Model = strings.TrimSpace(st.models[engine.Codex])
	return c
}

func (m *Model) openSettings() tea.Cmd {
	m.screen = screenSettings
	m.set = newSettings(m.s, m.settings.Saved)
	m.set.resize(m.width)
	return m.set.focusCmd()
}

func (m *Model) updateSettings(msg tea.Msg) tea.Cmd {
	st := &m.set
	if key, ok := msg.(tea.KeyMsg); ok {
		switch key.String() {
		case "esc":
			return m.openList()
		case "enter", "ctrl+s":
			return m.saveSettings()
		case "tab", "down":
			st.focus = (st.focus + 1) % setCount
			return st.focusCmd()
		case "shift+tab", "up":
			st.focus = (st.focus + setCount - 1) % setCount
			return st.focusCmd()
		}
		if st.focus == setEngine || st.focus == setLanguage {
			delta := 0
			switch key.String() {
			case "right", "l", " ":
				delta = 1
			case "left", "h":
				delta = -1
			}
			if delta != 0 && st.focus == setEngine {
				st.switchEngine(delta)
			} else if delta != 0 {
				n := len(config.Languages)
				st.language = (st.language + delta + n) % n
			}
			return nil
		}
	}

	var cmd tea.Cmd
	switch st.focus {
	case setAgent:
		st.agent, cmd = st.agent.Update(msg)
	case setModel:
		st.model, cmd = st.model.Update(msg)
	}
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
	labels := [setCount]string{m.s.FieldEngine, m.s.FieldLanguage, m.s.FieldAgent, m.s.FieldModel}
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
		case setAgent:
			b.WriteString(st.agent.View())
			if st.engineName() == engine.Codex {
				b.WriteString("\n" + styleLabel.Render("") + "  " + styleDim.Render(m.s.AgentCodexNote))
			}
		case setModel:
			b.WriteString(st.model.View() + styleDim.Render("  ("+st.engineName()+")"))
		}
		b.WriteString("\n\n")
	}
	if st.err != "" {
		b.WriteString(styleFailed.Render(st.err) + "\n")
	} else {
		b.WriteString("\n")
	}
	help := m.s.HelpSettings
	if st.focus == setEngine || st.focus == setLanguage {
		help = m.s.HelpSettingsPick
	}
	b.WriteString(styleHelp.Render(help))
	return b.String()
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
