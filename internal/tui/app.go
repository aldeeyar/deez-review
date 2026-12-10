// Package tui is the interactive front end: a list of reviews, a form to
// start one, a review screen with a follow-up chat, and the settings.
package tui

import (
	"context"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/aldeeyar/deez-review/internal/config"
	"github.com/aldeeyar/deez-review/internal/engine"
	"github.com/aldeeyar/deez-review/internal/gitx"
	"github.com/aldeeyar/deez-review/internal/i18n"
	"github.com/aldeeyar/deez-review/internal/runner"
	"github.com/aldeeyar/deez-review/internal/store"
)

const refreshEvery = 2 * time.Second

type screen int

const (
	screenList screen = iota
	screenForm
	screenDetail
	screenSettings
	screenFindings
)

// Settings is the configuration the TUI shows and edits.
type Settings struct {
	Config config.Config // in effect for this run (including --lang/--engine)
	Saved  config.Config // as stored; the settings screen starts from it
	Path   string        // config file, shown after saving
	// Save stores the config and applies it to the runner.
	Save func(config.Config) error
}

// Model is the root Bubble Tea model.
type Model struct {
	run          *runner.Runner
	s            *i18n.Strings
	settings     Settings
	exe          string // path to this binary, used to start workers
	curRepo      string // git toplevel of the cwd, "" if not in a repo
	glamourStyle string

	width, height int
	screen        screen
	spin          spinner.Model
	asking        map[string]bool // review ID -> question in flight
	quitPending   bool            // asked to confirm quitting while answers are pending

	list     listState
	form     formState
	detail   detailState
	findings findingsState
	// findingsBusy are the reviews whose findings are being taken.
	findingsBusy map[string]bool
	set          settingsState
	zones        zones // what a click hits, from the last View
}

// Run starts the TUI.
func Run(r *runner.Runner, s *i18n.Strings, exe, cwd string, settings Settings) error {
	style := "light"
	if lipgloss.HasDarkBackground() {
		style = "dark"
	}
	curRepo, _ := gitx.Toplevel(cwd)

	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = styleRunning

	m := &Model{
		run:          r,
		s:            s,
		settings:     settings,
		exe:          exe,
		curRepo:      curRepo,
		glamourStyle: style,
		spin:         sp,
		asking:       map[string]bool{},
	}
	_, err := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion()).Run()
	return err
}

type (
	tickMsg time.Time
	listMsg struct {
		reviews []*store.Meta
		err     error
	}
	createdMsg struct {
		meta *store.Meta
		err  error
	}
	answerMsg struct {
		id  string
		err error
	}
)

func tick() tea.Cmd {
	return tea.Tick(refreshEvery, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m *Model) loadList() tea.Cmd {
	return func() tea.Msg {
		reviews, err := m.run.Store.List()
		return listMsg{reviews: reviews, err: err}
	}
}

func (m *Model) ask(id, question string) tea.Cmd {
	m.asking[id] = true
	return func() tea.Msg {
		_, err := m.run.Ask(context.Background(), id, question)
		return answerMsg{id: id, err: err}
	}
}

// Init implements tea.Model.
func (m *Model) Init() tea.Cmd {
	return tea.Batch(m.loadList(), tick(), m.spin.Tick)
}

// Update implements tea.Model.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		if !showSide(m.width) {
			m.list.side = false // no sidebar to focus
		}
		// Only the open screen's widgets exist; zero-value ones panic on resize.
		switch m.screen {
		case screenForm:
			m.form.resize(m.width, m.height)
		case screenDetail:
			m.detail.resize(m)
		case screenFindings:
			if m.findings.card && len(m.findings.items) > 0 {
				m.showCard()
			}
		}
		return m, nil

	case tea.MouseMsg:
		return m, m.mouse(msg)

	case tea.KeyMsg:
		if m.quitPending {
			if m.s.IsYes(msg.String()) || msg.String() == "ctrl+c" {
				return m, m.quit() // quitPending still set: quits for real
			}
			m.quitPending = false
			return m, nil
		}
		if msg.String() == "ctrl+c" {
			return m, m.quit()
		}

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd

	case tickMsg:
		var cmd tea.Cmd
		switch m.screen {
		case screenList:
			cmd = m.loadList()
		case screenDetail:
			m.detail.refresh(m)
		}
		return m, tea.Batch(cmd, tick())

	case listMsg:
		m.list.set(msg.reviews, msg.err, m.s.ListReadErrF, m.curRepo)
		return m, nil

	case answerMsg:
		delete(m.asking, msg.id)
		if m.screen == screenDetail && m.detail.meta != nil && m.detail.meta.ID == msg.id {
			m.detail.err = ""
			if msg.err != nil {
				m.detail.err = m.s.Error(msg.err)
			}
			m.detail.refresh(m)
			m.detail.vp.GotoBottom()
		}
		return m, nil

	case findingsMsg:
		m.findingsDone(msg)
		return m, nil

	case fixCheckMsg:
		m.fixChecked(msg)
		return m, nil

	case commitDoneMsg:
		return m, m.commitDone(msg)

	case agentDoneMsg:
		m.agentDone(msg)
		return m, nil

	case createdMsg:
		m.form.busy = false
		if msg.meta == nil {
			m.form.err = m.s.Error(msg.err)
			return m, nil
		}
		m.openDetail(msg.meta.ID)
		if msg.err != nil {
			m.detail.err = m.s.Error(msg.err)
		}
		return m, nil
	}

	switch m.screen {
	case screenForm:
		return m, m.updateForm(msg)
	case screenDetail:
		return m, m.updateDetail(msg)
	case screenSettings:
		return m, m.updateSettings(msg)
	case screenFindings:
		return m, m.updateFindings(msg)
	default:
		return m, m.updateList(msg)
	}
}

// View implements tea.Model.
func (m *Model) View() string {
	m.zones = m.zones[:0]
	out := m.view()
	// A view taller than the terminal loses its top lines on screen; the
	// zones move up with the rest.
	if over := lipgloss.Height(out) - m.height; over > 0 && m.height > 0 {
		kept := m.zones[:0]
		for _, z := range m.zones {
			z.y -= over
			if z.y+z.h > 0 {
				kept = append(kept, z)
			}
		}
		m.zones = kept
	}
	return out
}

func (m *Model) view() string {
	if m.width == 0 {
		return ""
	}
	if m.quitPending {
		return styleRunning.Render(m.s.QuitPending) + "\n\n" + m.s.QuitConfirm
	}
	switch m.screen {
	case screenForm:
		return m.viewForm()
	case screenDetail:
		return m.viewDetail()
	case screenSettings:
		return m.viewSettings()
	case screenFindings:
		return m.viewFindings()
	default:
		return m.viewList()
	}
}

// quit exits, first asking for confirmation if a question is in flight:
// its answer would be lost because the engine runs inside this process.
func (m *Model) quit() tea.Cmd {
	if len(m.asking) == 0 {
		return tea.Quit
	}
	if !m.quitPending {
		m.quitPending = true
		return nil
	}
	for id := range m.asking {
		_ = m.run.Store.AppendChat(id, store.ChatEntry{Role: store.RoleError, Text: m.s.AnswerInterrupted})
	}
	return tea.Quit
}

func (m *Model) openList() tea.Cmd {
	m.screen = screenList
	return m.loadList()
}

func (m *Model) openForm() tea.Cmd {
	m.screen = screenForm
	// The configured model wins; without one, repeat the last review's
	// if it used the same engine.
	eng := engine.Or(m.settings.Config.Engine)
	model := m.settings.Config.Model()
	if model == "" && len(m.list.items) > 0 {
		if last := m.list.items[0]; engine.Or(last.Engine) == eng { // list is newest first
			model = last.Model
		}
	}
	repo := m.curRepo
	if m.list.repo != "" {
		repo = m.list.repo // the repository picked in the sidebar
	}
	m.form = newForm(m.s, repo, m.settings.Config, model)
	m.form.resize(m.width, m.height)
	return m.form.focusCmd()
}

func (m *Model) openDetail(id string) {
	m.screen = screenDetail
	m.detail = newDetail(m.s, id)
	m.detail.resize(m)
	m.detail.refresh(m)
}
