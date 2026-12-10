package tui

import (
	"strings"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Mouse support: every view registers the screen areas that react to a
// click while it renders, so clicks hit exactly what is on screen.

type zoneKind int

const (
	zoneBackdrop    zoneKind = iota // behind a modal: clicks do nothing
	zoneKey                         // a key from a help line: a click presses it
	zoneRepo                        // a sidebar row of the list (i: 0 = all)
	zoneCard                        // a review card (i: index into visible)
	zoneFinding                     // a suggestion card (i)
	zoneDetailText                  // the review text
	zoneDetailInput                 // the question box
	zoneField                       // a form field (i)
	zoneChoice                      // an option of a setting (i: field, j: option)
	zoneAgents                      // the agents row of a form or settings
	zonePick                        // a row of the agent picker (i: index into shown)
)

type zone struct {
	x, y, w, h int
	kind       zoneKind
	i, j       int
	key        string
}

type zones []zone

func (z *zones) add(x, y, w, h int, kind zoneKind, i, j int) {
	if w > 0 && h > 0 {
		*z = append(*z, zone{x: x, y: y, w: w, h: h, kind: kind, i: i, j: j})
	}
}

// at is the zone under (x, y); the last added wins, so modals, added
// last, cover the screen under them.
func (z zones) at(x, y int) (zone, bool) {
	for i := len(z) - 1; i >= 0; i-- {
		c := z[i]
		if x >= c.x && x < c.x+c.w && y >= c.y && y < c.y+c.h {
			return c, true
		}
	}
	return zone{}, false
}

// lines is the number of lines written so far: the row the next text
// starts on.
func lines(b *strings.Builder) int { return strings.Count(b.String(), "\n") }

// helpKeys makes the hints of a rendered help line clickable. help is the
// plain text ("enter open · n new · …"); rendered is how it is shown,
// perhaps wrapped, starting at (x0, y0).
func (m *Model) helpKeys(rendered, help string, x0, y0 int) {
	shown := strings.Split(ansi.Strip(rendered), "\n")
	line, col := 0, 0 // where the search goes on, in bytes
	for _, seg := range strings.Split(help, " · ") {
		fields := strings.Fields(seg)
		if len(fields) == 0 {
			continue
		}
		key, ok := helpKey(fields[0])
		for ; line < len(shown); line, col = line+1, 0 {
			start := hintAt(shown[line], col, fields[0])
			if start < 0 {
				continue
			}
			text := shown[line][start:]
			end := strings.Index(text, " · ")
			if end < 0 {
				end = len(text)
			}
			col = start + end
			if ok {
				x := x0 + ansi.StringWidth(shown[line][:start])
				w := ansi.StringWidth(strings.TrimRight(text[:end], " "))
				m.zones = append(m.zones, zone{x: x, y: y0 + line, w: w, h: 1, kind: zoneKey, key: key})
			}
			break
		}
	}
}

// hintAt is where a hint starting with word begins in line at or after
// col: at the start of the line or after "· ", not inside another hint
// (the "c" of "pick").
func hintAt(line string, col int, word string) int {
	for col <= len(line) {
		i := strings.Index(line[col:], word)
		if i < 0 {
			return -1
		}
		start := col + i
		before := strings.TrimRight(line[:start], " ")
		if before == "" || strings.HasSuffix(before, "·") {
			return start
		}
		col = start + len(word)
	}
	return -1
}

// helpKey is the key a hint starts with ("enter/space" → enter), if a
// click can press it: arrows and letter ranges cannot.
func helpKey(field string) (string, bool) {
	if field != "/" {
		field, _, _ = strings.Cut(field, "/")
	}
	switch field {
	case "space", "пробел", "spatie":
		return " ", true
	case "[": // "[ ] repository": two keys in one hint
		return "", false
	}
	if _, ok := specialKeys[field]; ok {
		return field, true
	}
	r, size := utf8.DecodeRuneInString(field)
	if size == len(field) && r > ' ' && r < utf8.RuneSelf {
		return field, true
	}
	return "", false
}

var specialKeys = map[string]tea.KeyType{
	"enter": tea.KeyEnter, "esc": tea.KeyEsc, "tab": tea.KeyTab, "shift+tab": tea.KeyShiftTab,
	"ctrl+f": tea.KeyCtrlF, "ctrl+s": tea.KeyCtrlS, "pgup": tea.KeyPgUp, "pgdn": tea.KeyPgDown,
}

// keyMsg is the key press for a key name from helpKey.
func keyMsg(name string) tea.KeyMsg {
	if t, ok := specialKeys[name]; ok {
		return tea.KeyMsg{Type: t}
	}
	if name == " " {
		return tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(name)}
}

// modal draws fg (rendered by render, which may add zones relative to the
// box's content) over bg and moves those zones to where the box lands.
//
// A background taller than the terminal loses its top lines on screen, so
// the box goes over the lines that are shown.
func (m *Model) modal(bg string, render func() string) string {
	lines := strings.Split(bg, "\n")
	over := max(len(lines)-m.height, 0)
	m.zones.add(0, over, m.width, m.height, zoneBackdrop, 0, 0)
	start := len(m.zones)
	fg := render()
	x, y := overlayPos(fg, m.width, m.height)
	for i := start; i < len(m.zones); i++ {
		m.zones[i].x += x + 2 // border and padding
		m.zones[i].y += over + y + 1
	}
	shown := overlay(strings.Join(lines[over:], "\n"), fg, m.width, m.height)
	return strings.Join(append(lines[:over:over], shown), "\n")
}

// choiceSpans are the columns of the options of a choiceRow.
func choiceSpans(options []string) [][2]int {
	spans := make([][2]int, len(options))
	x := 0
	for i, o := range options {
		w := lipgloss.Width(o) + 2
		spans[i] = [2]int{x, x + w}
		x += w + 1
	}
	return spans
}

// settingZones makes the value of setting i, drawn at (x, y), clickable.
func (m *Model) settingZones(st *settingsState, i, x, y int) {
	if st.editing {
		return // typing a custom model
	}
	if i == setAgents {
		m.zones.add(x, y, max(m.width-x, 1), 1, zoneAgents, i, 0)
		return
	}
	for j, s := range choiceSpans(m.settingChoices(st, i)) {
		m.zones.add(x+s[0], y, s[1]-s[0], 1, zoneChoice, i, j)
	}
}

// mouse handles a mouse event.
func (m *Model) mouse(msg tea.MouseMsg) tea.Cmd {
	if m.quitPending {
		return nil
	}
	ev := tea.MouseEvent(msg)
	if ev.IsWheel() {
		return m.wheel(msg)
	}
	if ev.Action != tea.MouseActionPress || ev.Button != tea.MouseButtonLeft {
		return nil
	}
	z, ok := m.zones.at(msg.X, msg.Y)
	if !ok {
		return nil
	}
	return m.click(z)
}

func (m *Model) wheel(msg tea.MouseMsg) tea.Cmd {
	dir := 1
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		dir = -1
	case tea.MouseButtonWheelLeft, tea.MouseButtonWheelRight:
		return nil // sideways swipes on a trackpad
	}
	move := map[int]string{-1: "up", 1: "down"}[dir]
	switch m.screen {
	case screenList:
		l := &m.list
		if l.confirm != nil {
			return nil
		}
		if z, ok := m.zones.at(msg.X, msg.Y); ok && z.kind == zoneRepo {
			l.selectRepo(dir)
			return nil
		}
		l.moveCard(move, gridCols(m.width))
	case screenDetail:
		var cmd tea.Cmd
		m.detail.vp, cmd = m.detail.vp.Update(msg)
		return cmd
	case screenFindings:
		f := &m.findings
		switch {
		case f.fix != nil:
		case f.card:
			var cmd tea.Cmd
			f.vp, cmd = f.vp.Update(msg)
			return cmd
		case len(f.items) > 0 && !f.loading:
			f.cursor, _ = gridMove(f.cursor, len(f.items), findingCols(m.width), move)
		}
	case screenForm, screenSettings:
		if p := m.openPicker(); p != nil && !p.typing {
			p.move(dir)
		}
	}
	return nil
}

// typingCustom reports whether a custom model is being typed: the keys
// go to its input, so clicks must not move the focus away from it.
func (m *Model) typingCustom() bool {
	return m.screen == screenForm && m.form.opts.editing || m.screen == screenSettings && m.set.editing
}

// openPicker is the agent picker shown on screen, or nil.
func (m *Model) openPicker() *agentPicker {
	switch {
	case m.screen == screenForm && m.form.opts.pick.active:
		return &m.form.opts.pick
	case m.screen == screenSettings && m.set.pick.active:
		return &m.set.pick
	}
	return nil
}

func (m *Model) press(key string) tea.Cmd {
	_, cmd := m.Update(keyMsg(key))
	return cmd
}

func (m *Model) click(z zone) tea.Cmd {
	switch z.kind {
	case zoneBackdrop:
		if m.screen == screenList && m.list.confirm != nil {
			return m.press("esc") // a click beside the question says no
		}
	case zoneKey:
		return m.press(z.key)
	case zoneRepo:
		l := &m.list
		l.msg = ""
		l.selectRepo(z.i - max(l.repoIndex(), 0))
		l.side = false
	case zoneCard:
		l := &m.list
		l.msg = ""
		if l.cursor == z.i && !l.side {
			return m.press("enter") // a second click opens
		}
		l.cursor, l.side = z.i, false
	case zoneFinding:
		f := &m.findings
		if f.cursor == z.i {
			return m.press("enter")
		}
		f.cursor = z.i
	case zoneDetailText:
		m.detail.focusInput = false
		m.detail.input.Blur()
	case zoneDetailInput:
		m.detail.focusInput = true
		return m.detail.input.Focus()
	case zoneField:
		f := &m.form
		if f.busy || z.i >= f.fields() || f.opts.editing {
			return nil
		}
		f.focus = z.i
		cmd := f.focusCmd()
		if z.i == fieldAdvanced {
			return m.press("enter") // show or hide
		}
		return cmd
	case zoneChoice, zoneAgents:
		if m.typingCustom() {
			return nil // enter or esc ends typing first
		}
		st := &m.set
		if m.screen == screenForm {
			f := &m.form
			if f.busy {
				return nil
			}
			f.focus = fieldOptions + z.i
			f.focusCmd()
			st = &f.opts
		} else {
			st.focus = z.i
		}
		if z.kind == zoneAgents {
			st.pick.open(st.agents)
			return nil
		}
		return st.choose(z.i, z.j)
	case zonePick:
		p := m.openPicker()
		if p == nil || p.typing || z.i >= len(p.shown()) {
			return nil
		}
		if p.filtering { // keep the filter, stop typing into it
			p.filtering = false
			p.filter.Blur()
		}
		p.cursor = z.i
		return m.press(" ") // check it, or type a custom one
	}
	return nil
}
