package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/aldeeyar/deez-review/internal/engine"
	"github.com/aldeeyar/deez-review/internal/store"
)

type listState struct {
	items   []*store.Meta
	cursor  int
	confirm bool // waiting for y/n on delete
	msg     string
}

func (l *listState) set(items []*store.Meta, err error, readErrF string) {
	// Keep the cursor on the same review across refreshes.
	var selected string
	if l.cursor < len(l.items) {
		selected = l.items[l.cursor].ID
	}
	l.items = items
	l.cursor = 0
	for i, it := range items {
		if it.ID == selected {
			l.cursor = i
			break
		}
	}
	if err != nil {
		l.msg = fmt.Sprintf(readErrF, err)
	}
}

func (l *listState) selected() *store.Meta {
	if l.cursor < 0 || l.cursor >= len(l.items) {
		return nil
	}
	return l.items[l.cursor]
}

func (m *Model) updateList(msg tea.Msg) tea.Cmd {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return nil
	}
	l := &m.list

	if l.confirm {
		l.confirm = false
		if !m.s.IsYes(key.String()) {
			l.msg = ""
			return nil
		}
		sel := l.selected()
		if sel == nil {
			return nil
		}
		if err := m.run.Cancel(sel.ID); err != nil {
			l.msg = fmt.Sprintf(m.s.ListStopErrF, err)
			return nil
		}
		if err := m.run.Store.Delete(sel.ID); err != nil {
			l.msg = fmt.Sprintf(m.s.ListDeleteErrF, err)
		} else {
			l.msg = m.s.ListDeleted
		}
		return m.loadList()
	}

	l.msg = ""
	switch key.String() {
	case "q", "esc":
		return m.quit()
	case "up", "k":
		if l.cursor > 0 {
			l.cursor--
		}
	case "down", "j":
		if l.cursor < len(l.items)-1 {
			l.cursor++
		}
	case "home", "g":
		l.cursor = 0
	case "end", "G":
		l.cursor = max(len(l.items)-1, 0)
	case "n":
		return m.openForm()
	case "s":
		return m.openSettings()
	case "r":
		return m.loadList()
	case "enter":
		if sel := l.selected(); sel != nil {
			m.openDetail(sel.ID)
		}
	case "d":
		if sel := l.selected(); sel != nil {
			l.confirm = true
			l.msg = fmt.Sprintf(m.s.ConfirmDeleteF, sel.Branch, sel.Base)
			if sel.Status == store.StatusRunning {
				l.msg = fmt.Sprintf(m.s.ConfirmStopDelF, sel.Branch, sel.Base)
			}
		}
	}
	return nil
}

func (m *Model) viewList() string {
	l := &m.list
	var b strings.Builder
	b.WriteString(styleTitle.Render(m.s.ListTitle) + "\n\n")

	if len(l.items) == 0 {
		b.WriteString(styleDim.Render(m.s.ListEmpty) + "\n")
	}

	// Rows available for items: total minus title (2) and footer (2).
	rows := max(m.height-4, 1)
	start := 0
	if l.cursor >= rows {
		start = l.cursor - rows + 1
	}
	end := min(start+rows, len(l.items))

	for i := start; i < end; i++ {
		it := l.items[i]
		line := fmt.Sprintf("%s → %s", it.Branch, it.Base)
		eng := engine.Or(it.Engine)
		meta := fmt.Sprintf("%-14s %-6s %-12s %s", repoName(it.Repo), eng, firstLine(m.modelLabel(eng, it.Model), 12), m.ago(it.CreatedAt))
		if it.Description != "" {
			meta += "  " + firstLine(it.Description, 40)
		}

		prefix := "  "
		lineStyle := lipgloss.NewStyle()
		if i == l.cursor {
			prefix = styleSelected.Render("▸ ")
			lineStyle = styleSelected
		} else if m.curRepo != "" && it.Repo != m.curRepo {
			lineStyle = styleDim
		}
		row := prefix + m.statusIcon(it.Status) + " " + lineStyle.Render(fmt.Sprintf("%-40s", line)) + "  " + styleDim.Render(meta)
		b.WriteString(truncate(row, m.width) + "\n")
	}

	// Push the footer to the bottom.
	used := 2 + max(end-start, boolToInt(len(l.items) == 0))
	for range max(m.height-used-2, 0) {
		b.WriteString("\n")
	}
	if l.msg != "" {
		b.WriteString(l.msg)
	}
	b.WriteString("\n" + styleHelp.Render(m.s.ListHelp))
	return b.String()
}

func firstLine(s string, n int) string {
	s, _, _ = strings.Cut(s, "\n")
	r := []rune(s)
	if len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

func truncate(s string, width int) string {
	return lipgloss.NewStyle().MaxWidth(width).Render(s)
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
