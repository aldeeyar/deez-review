package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/lipgloss"

	"github.com/aldeeyar/deez-review/internal/agent"
	"github.com/aldeeyar/deez-review/internal/engine"
	"github.com/aldeeyar/deez-review/internal/ghpr"
	"github.com/aldeeyar/deez-review/internal/i18n"
	"github.com/aldeeyar/deez-review/internal/store"
)

const inputHeight = 3

type detailState struct {
	id         string
	meta       *store.Meta
	report     string
	chat       []store.ChatEntry
	vp         viewport.Model
	input      textarea.Model
	focusInput bool
	err        string

	renderKey string // what the viewport content was rendered from
}

func newDetail(s *i18n.Strings, id string) detailState {
	ta := textarea.New()
	ta.Placeholder = s.AskPlaceholder
	ta.ShowLineNumbers = false
	ta.Prompt = ""
	ta.CharLimit = 0
	ta.SetHeight(inputHeight)
	ta.KeyMap.InsertNewline.SetKeys("alt+enter", "ctrl+j")

	return detailState{id: id, vp: viewport.New(0, 0), input: ta}
}

func (d *detailState) canAsk() bool {
	return d.meta != nil && d.meta.Status == store.StatusDone
}

func (d *detailState) resize(m *Model) {
	if m.width == 0 {
		return
	}
	// header 2 lines, status line 1, help 1, input box when available.
	h := m.height - 4
	if d.canAsk() {
		h -= inputHeight + 2
	}
	d.vp.Width = m.width
	d.vp.Height = max(h, 3)
	d.input.SetWidth(max(m.width-2, 10))
	d.renderKey = "" // force re-render at the new width
}

// refresh reloads the review from disk and re-renders if anything changed.
func (d *detailState) refresh(m *Model) {
	meta, err := m.run.Store.Load(d.id)
	if err != nil {
		d.err = m.s.Error(err)
		return
	}
	wasAsk := d.canAsk()
	d.meta = meta
	if d.canAsk() != wasAsk {
		d.resize(m)
		if d.canAsk() {
			d.focusInput = true
			d.input.Focus()
		}
	}
	if d.report, err = m.run.Store.Report(d.id); err != nil {
		d.err = err.Error()
	}
	if d.chat, err = m.run.Store.Chat(d.id); err != nil {
		d.err = err.Error()
	}

	key := fmt.Sprintf("%s|%d|%d|%d|%t", meta.Status, len(d.report), len(d.chat), d.vp.Width, m.asking[d.id])
	if key == d.renderKey {
		return
	}
	atBottom := d.vp.AtBottom() || d.renderKey == ""
	d.renderKey = key
	d.vp.SetContent(d.render(m))
	if atBottom && len(d.chat) > 0 {
		d.vp.GotoBottom()
	}
}

func (d *detailState) render(m *Model) string {
	var md strings.Builder
	s := m.s
	meta := d.meta
	if meta.PR != "" {
		md.WriteString(meta.PR + "\n\n")
	}
	if meta.Description != "" {
		md.WriteString("## " + s.TaskHeading + "\n\n" + meta.Description + "\n\n---\n\n")
	}
	switch meta.Status {
	case store.StatusRunning:
		md.WriteString(s.ReviewRunning + "\n")
	case store.StatusFailed:
		md.WriteString(s.ReviewFailed + "\n\n```\n" + meta.Error + "\n```\n")
	}
	if d.report != "" {
		md.WriteString(d.report + "\n")
	}
	if len(d.chat) > 0 {
		md.WriteString("\n---\n\n## " + s.QuestionsHeading + "\n\n")
	}
	for _, e := range d.chat {
		switch e.Role {
		case store.RoleUser:
			md.WriteString("> **" + s.You + ":** " + strings.ReplaceAll(e.Text, "\n", "\n> ") + "\n\n")
		case store.RoleAssistant:
			md.WriteString(e.Text + "\n\n")
		case store.RoleError:
			md.WriteString("**" + s.ErrorLabel + ":** `" + strings.ReplaceAll(e.Text, "`", "'") + "`\n\n")
		}
	}

	r, err := glamour.NewTermRenderer(
		glamour.WithStandardStyle(m.glamourStyle),
		glamour.WithWordWrap(max(d.vp.Width-4, 20)),
	)
	if err != nil {
		return md.String()
	}
	out, err := r.Render(md.String())
	if err != nil {
		return md.String()
	}
	return out
}

func (m *Model) updateDetail(msg tea.Msg) tea.Cmd {
	d := &m.detail
	key, isKey := msg.(tea.KeyMsg)
	if !isKey {
		var cmd tea.Cmd
		d.vp, cmd = d.vp.Update(msg)
		return cmd
	}

	switch key.String() {
	case "esc":
		return m.openList()
	case "tab":
		if d.canAsk() {
			d.focusInput = !d.focusInput
			if d.focusInput {
				return d.input.Focus()
			}
			d.input.Blur()
		}
		return nil
	case "pgup", "pgdown", "ctrl+u", "ctrl+d":
		var cmd tea.Cmd
		d.vp, cmd = d.vp.Update(msg)
		return cmd
	case "ctrl+f": // also while typing a question
		if d.canAsk() {
			return m.openFindings(d.id, false)
		}
		return nil
	}

	if d.focusInput && d.canAsk() {
		// Arrows scroll the text while the question is one line: they
		// have nowhere to go in it.
		if k := key.String(); (k == "up" || k == "down") && d.input.LineCount() <= 1 {
			var cmd tea.Cmd
			d.vp, cmd = d.vp.Update(msg)
			return cmd
		}
		if key.String() == "enter" {
			q := strings.TrimSpace(d.input.Value())
			if q == "" || m.asking[d.id] {
				return nil
			}
			d.input.Reset()
			d.err = ""
			cmd := m.ask(d.id, q)
			d.chat = append(d.chat, store.ChatEntry{Role: store.RoleUser, Text: q})
			d.renderKey = ""
			d.vp.SetContent(d.render(m))
			d.vp.GotoBottom()
			return cmd
		}
		var cmd tea.Cmd
		d.input, cmd = d.input.Update(msg)
		return cmd
	}

	switch key.String() {
	case "q":
		return m.openList()
	case "f":
		if d.canAsk() {
			return m.openFindings(d.id, false)
		}
	}
	var cmd tea.Cmd
	d.vp, cmd = d.vp.Update(msg)
	return cmd
}

func (m *Model) viewDetail() string {
	d := &m.detail
	var b strings.Builder
	if d.meta == nil {
		b.WriteString(styleFailed.Render(d.err) + "\n\n")
		m.helpKeys(m.s.HelpBack, m.s.HelpBack, 0, lines(&b))
		b.WriteString(styleHelp.Render(m.s.HelpBack))
		return b.String()
	}
	meta := d.meta
	head := fmt.Sprintf("%s → %s", prLabel(meta), meta.Base)
	eng := engine.Or(meta.Engine)
	sub := fmt.Sprintf("%s · %s · %s · %s · %s · %s", repoName(meta.Repo), eng, fmt.Sprintf(m.s.HeaderModelF, m.modelLabel(eng, meta.Model)), m.agentsLabel(meta), meta.CreatedAt.Format(m.s.DateFormat), m.statusText(meta.Status))
	b.WriteString(truncate(styleTitle.Render(head)+"  "+m.statusIcon(meta.Status)+"  "+styleDim.Render(sub), m.width) + "\n")
	b.WriteString(styleDim.Render(strings.Repeat("─", m.width)) + "\n")
	m.zones.add(0, lines(&b), m.width, d.vp.Height, zoneDetailText, 0, 0)
	b.WriteString(d.vp.View() + "\n")

	switch {
	case m.asking[d.id]:
		b.WriteString(m.spin.View() + " " + m.s.Answering)
	case d.err != "":
		b.WriteString(truncate(styleFailed.Render(firstLine(d.err, max(m.width-1, 1))), m.width))
	default:
		b.WriteString(styleDim.Render(fmt.Sprintf("%3.f%%", d.vp.ScrollPercent()*100)))
	}
	b.WriteString("\n")

	if d.canAsk() {
		box := styleBox
		if d.focusInput {
			box = styleBoxFocus
		}
		in := box.Render(d.input.View())
		m.zones.add(0, lines(&b), m.width, lipgloss.Height(in), zoneDetailInput, 0, 0)
		b.WriteString(in + "\n")
	}

	help := m.s.HelpDetail
	if d.canAsk() {
		help = m.s.HelpDetailAsk
	}
	m.helpKeys(styleHelp.Render(help), help, 0, lines(&b))
	b.WriteString(styleHelp.Render(help))
	return b.String()
}

// agentsLabel names the review's agents (the built-in reviewer if none)
// and, with several, how they were combined.
func (m *Model) agentsLabel(meta *store.Meta) string {
	prefix := ""
	if meta.Auto {
		if len(meta.Agents) == 0 && meta.Status == store.StatusRunning {
			return m.s.AgentAutoLabel // not picked yet
		}
		prefix = "auto: "
	}
	if len(meta.Agents) == 0 {
		return prefix + m.s.AgentBuiltinLabel
	}
	label := prefix + strings.Join(meta.Agents, " + ")
	if len(meta.Agents) > 1 && meta.Strategy == agent.StrategyParallel {
		label += " (" + m.s.StrategyParallel + ")"
	}
	return label
}

// prLabel names what was reviewed: the branch, or "PR #n: title" for a
// pull request.
func prLabel(meta *store.Meta) string {
	pr, ok := ghpr.Parse(meta.PR)
	if !ok {
		return meta.Branch
	}
	label := fmt.Sprintf("PR #%d", pr.Number)
	if meta.PRTitle != "" {
		label += ": " + meta.PRTitle
	}
	return label
}
