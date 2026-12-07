package tui

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/aldeeyar/deez-review/internal/engine"
	"github.com/aldeeyar/deez-review/internal/store"
)

var (
	styleTitle    = lipgloss.NewStyle().Bold(true)
	styleHelp     = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "245", Dark: "241"})
	styleDim      = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "245", Dark: "243"})
	styleSelected = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "25", Dark: "117"})
	styleRunning  = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "130", Dark: "214"})
	styleDone     = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "28", Dark: "42"})
	styleFailed   = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "160", Dark: "203"})
	styleLabel    = lipgloss.NewStyle().Width(18)
	styleBox      = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.AdaptiveColor{Light: "250", Dark: "238"})
	styleBoxFocus = styleBox.BorderForeground(lipgloss.AdaptiveColor{Light: "25", Dark: "117"})
)

func (m *Model) statusIcon(s store.Status) string {
	switch s {
	case store.StatusRunning:
		return m.spin.View()
	case store.StatusDone:
		return styleDone.Render("✓")
	default:
		return styleFailed.Render("✗")
	}
}

func (m *Model) statusText(s store.Status) string {
	switch s {
	case store.StatusRunning:
		return styleRunning.Render(m.s.StatusRunning)
	case store.StatusDone:
		return styleDone.Render(m.s.StatusDone)
	default:
		return styleFailed.Render(m.s.StatusFailed)
	}
}

// modelLabel names a model, "" being the agent's own (claude) or the
// CLI's default (codex).
func (m *Model) modelLabel(eng, model string) string {
	switch {
	case model != "":
		return model
	case eng == engine.Codex:
		return m.s.ModelDefault
	default:
		return m.s.ModelFromAgent
	}
}

func repoName(path string) string { return filepath.Base(path) }

func (m *Model) ago(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return m.s.AgoJustNow
	case d < time.Hour:
		return fmt.Sprintf(m.s.AgoMinutesF, int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf(m.s.AgoHoursF, int(d.Hours()))
	default:
		return fmt.Sprintf(m.s.AgoDaysF, int(d.Hours()/24))
	}
}
