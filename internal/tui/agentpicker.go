package tui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/aldeeyar/deez-review/internal/agent"
)

// agentPicker is the modal that chooses agents: a scrolling checklist
// with a filter and a custom name. It edits a copy; the caller takes
// checked when it closes with ok.
type agentPicker struct {
	active    bool
	options   []string // auto, offered, checked ones not offered, customChoice
	user      []string // offered agents from ~/.claude/agents
	checked   []string // in the order checked
	cursor    int      // index into shown()
	top       int      // first shown row on screen
	filter    textinput.Model
	filtering bool // typing into the filter
	typing    bool // typing a custom name
	input     textinput.Model
}

// toggleAgent checks or unchecks name. Auto picks on its own, so it is
// never checked together with other agents.
func toggleAgent(checked []string, name string) []string {
	switch i := slices.Index(checked, name); {
	case i >= 0:
		return slices.Delete(slices.Clone(checked), i, i+1)
	case name == agent.Auto:
		return []string{agent.Auto}
	default:
		return append(slices.DeleteFunc(slices.Clone(checked), func(n string) bool { return n == agent.Auto }), name)
	}
}

// open shows auto, the offered agents and the checked ones.
func (p *agentPicker) open(checked []string) {
	offered := listAgents()
	p.user = slices.DeleteFunc(slices.Clone(offered), agent.IsCatalog)
	p.options = append([]string{agent.Auto}, offered...)
	for _, n := range checked {
		if !slices.Contains(p.options, n) {
			p.options = append(p.options, n) // e.g. a plugin agent typed in
		}
	}
	p.options = append(p.options, customChoice)
	p.checked = slices.Clone(checked)
	p.cursor, p.top = 0, 0
	if len(checked) > 0 { // start on the first checked one
		p.cursor = max(slices.Index(p.options, checked[0]), 0)
	}
	p.filter = textinput.New()
	p.filter.Prompt = "/ "
	p.input = textinput.New()
	p.input.Prompt = "+ "
	p.filtering, p.typing = false, false
	p.active = true
}

// shown are the options matching the filter; custom… is always last.
func (p *agentPicker) shown() []string {
	q := strings.ToLower(strings.TrimSpace(p.filter.Value()))
	if q == "" {
		return p.options
	}
	return slices.DeleteFunc(slices.Clone(p.options), func(o string) bool {
		return o != customChoice && !strings.Contains(strings.ToLower(o), q)
	})
}

func (p *agentPicker) current() string {
	shown := p.shown()
	return shown[min(p.cursor, len(shown)-1)]
}

func (p *agentPicker) move(delta int) {
	n := len(p.shown())
	p.cursor = (p.cursor + delta + n) % n
}

// update handles a key; done reports that the picker closed and ok that
// its choice is to be taken.
func (p *agentPicker) update(msg tea.Msg) (done, ok bool, cmd tea.Cmd) {
	key, isKey := msg.(tea.KeyMsg)
	if !isKey {
		return false, false, nil
	}
	k := key.String()
	switch {
	case p.typing:
		switch k {
		case "esc":
			p.typing = false
		case "enter":
			p.typing = false
			if v := strings.TrimSpace(p.input.Value()); v != "" {
				if !slices.Contains(p.options, v) {
					p.options = slices.Insert(p.options, len(p.options)-1, v)
				}
				if !slices.Contains(p.checked, v) {
					p.checked = toggleAgent(p.checked, v)
				}
				p.filter.SetValue("")
				p.cursor = slices.Index(p.options, v)
			}
		default:
			p.input, cmd = p.input.Update(msg)
		}
		return false, false, cmd
	case p.filtering:
		switch k {
		case "esc":
			p.filtering = false
			p.filter.SetValue("")
			p.filter.Blur()
			p.cursor = 0
		case "enter":
			p.filtering = false
			p.filter.Blur()
		case "up":
			p.move(-1)
		case "down":
			p.move(1)
		default:
			before := p.filter.Value()
			p.filter, cmd = p.filter.Update(msg)
			if p.filter.Value() != before {
				p.cursor, p.top = 0, 0
			}
		}
		return false, false, cmd
	}
	switch k {
	case "esc":
		p.active = false
		return true, false, nil
	case "up", "k":
		p.move(-1)
	case "down", "j":
		p.move(1)
	case "home", "g":
		p.cursor = 0
	case "end", "G":
		p.cursor = len(p.shown()) - 1
	case "/":
		p.filtering = true
		return false, false, p.filter.Focus()
	case " ", "enter":
		if p.current() == customChoice {
			p.typing = true
			p.input.SetValue("")
			return false, false, p.input.Focus()
		}
		if k == "enter" {
			p.active = false
			return true, true, nil
		}
		p.checked = toggleAgent(p.checked, p.current())
	}
	return false, false, nil
}

// agentsSummary is what checked means: the built-in reviewer, auto or
// the agents' names.
func (m *Model) agentsSummary(checked []string) string {
	switch {
	case agent.IsAuto(checked):
		return m.s.AgentAutoLabel
	case len(checked) > 0:
		return strings.Join(checked, " + ")
	}
	return m.s.AgentBuiltinLabel
}

// agentSource says where an agent comes from.
func (m *Model) agentSource(p *agentPicker, name string) string {
	for _, e := range agent.Catalog {
		if e.Name != name {
			continue
		}
		if len(e.Exts) > 0 { // ecc-go-reviewer → go
			return m.s.AgentBundled + " · " + strings.TrimSuffix(strings.TrimPrefix(name, "ecc-"), "-reviewer")
		}
		return m.s.AgentBundled
	}
	switch {
	case slices.Contains(p.user, name):
		return "~/.claude"
	case agent.IsPlugin(name):
		return "plugin"
	}
	return ""
}

// viewAgentPicker renders the modal box.
func (m *Model) viewAgentPicker(p *agentPicker) string {
	width := min(64, max(m.width-4, 24))
	inner := width - 4 // border and padding
	shown := p.shown()
	rows := max(min(len(shown), m.height-12), 3)
	p.cursor = min(p.cursor, len(shown)-1)
	switch {
	case p.cursor < p.top:
		p.top = p.cursor
	case p.cursor >= p.top+rows:
		p.top = p.cursor - rows + 1
	}
	p.top = max(min(p.top, len(shown)-rows), 0)

	var b strings.Builder
	b.WriteString(styleTitle.Render(m.s.FieldAgents) + "  " + styleDim.Render(truncate(m.agentsSummary(p.checked), inner-lipgloss.Width(m.s.FieldAgents)-2)) + "\n")
	pos := fmt.Sprintf("%d/%d", min(p.cursor+1, len(shown)), len(shown))
	line := styleDim.Render(m.s.AgentFilterHint)
	if p.filtering || p.filter.Value() != "" {
		p.filter.Width = inner - 3 - len(pos) - 1
		line = p.filter.View()
	}
	line = ansi.Truncate(line, inner-len(pos)-1, "")
	b.WriteString(line + strings.Repeat(" ", max(inner-lipgloss.Width(line)-len(pos), 1)) + styleDim.Render(pos) + "\n")
	for i := p.top; i < min(p.top+rows, len(shown)); i++ {
		m.zones.add(0, lines(&b), inner, 1, zonePick, i, 0)
		o := shown[i]
		marker := "  "
		if i == p.cursor {
			marker = "▸ "
		}
		var text string
		switch {
		case o == customChoice && p.typing:
			p.input.Width = inner - 5
			b.WriteString(marker + p.input.View() + "\n")
			continue
		case o == customChoice:
			text = "+ " + m.s.CustomChoice
		default:
			box := "[ ] "
			if slices.Contains(p.checked, o) {
				box = "[x] "
			}
			name := o
			if o == agent.Auto {
				name = m.s.AgentAutoLabel
			}
			src := m.agentSource(p, o)
			nameW := inner - 2 - 4 - lipgloss.Width(src) - 1
			name = ansi.Truncate(name, max(nameW, 4), "…")
			gap := strings.Repeat(" ", max(inner-2-4-lipgloss.Width(name)-lipgloss.Width(src), 1))
			text = box + name + gap + styleDim.Render(src)
		}
		style := lipgloss.NewStyle()
		if i == p.cursor {
			style = styleSelected
		}
		b.WriteString(style.Render(marker+text) + "\n")
	}
	if len(shown) == 1 { // only custom…
		b.WriteString(styleDim.Render(m.s.AgentNoMatch) + "\n")
	}
	help := m.s.HelpAgentPicker
	switch {
	case p.typing:
		help = m.s.HelpSettingsInput
	case p.filtering:
		help = m.s.HelpAgentFilter
	}
	b.WriteString("\n")
	rendered := styleHelp.Width(inner).Render(help)
	m.helpKeys(rendered, help, 0, lines(&b))
	b.WriteString(rendered)
	return styleBoxFocus.Width(width-2).Padding(0, 1).Render(b.String())
}

// overlay draws fg centered over bg, a screen of width×height cells.
// overlayPos is where overlay puts fg's top left corner.
func overlayPos(fg string, width, height int) (x, y int) {
	return max((width-lipgloss.Width(fg))/2, 0), max((height-lipgloss.Height(fg))/2, 0)
}

func overlay(bg, fg string, width, height int) string {
	lines := strings.Split(bg, "\n")
	for len(lines) < height {
		lines = append(lines, "")
	}
	fgLines := strings.Split(fg, "\n")
	fw := lipgloss.Width(fg)
	x, y := overlayPos(fg, width, height)
	for i, fl := range fgLines {
		row := y + i
		for row >= len(lines) {
			lines = append(lines, "")
		}
		bl := lines[row]
		left := ansi.Truncate(bl, x, "")
		left += strings.Repeat(" ", x-ansi.StringWidth(left))
		right := ansi.TruncateLeft(bl, x+fw, "")
		// A wide character cut by the box's right edge stays whole; keep
		// the line within the screen.
		if over := ansi.StringWidth(left) + fw + ansi.StringWidth(right) - width; over > 0 {
			right = ansi.Truncate(right, max(ansi.StringWidth(right)-over, 0), "")
		}
		lines[row] = left + "\x1b[0m" + fl + "\x1b[0m" + right
	}
	return strings.Join(lines, "\n")
}
