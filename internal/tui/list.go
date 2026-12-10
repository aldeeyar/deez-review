package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/aldeeyar/deez-review/internal/engine"
	"github.com/aldeeyar/deez-review/internal/store"
)

// The list screen: repositories on the left, reviews as cards on the
// right. The state and its moves below know nothing about rendering, so
// they read like the model a GUI would show.

const (
	cardWidth    = 26 // with the border; cells are about twice as tall as wide, so 26×10 looks square
	cardHeight   = 10
	cardGap      = 1
	sideWidth    = 22
	sideMinWidth = 60 // narrower terminals hide the sidebar
)

// repoGroup is a repository in the sidebar.
type repoGroup struct {
	Path  string
	Count int
}

type listState struct {
	items   []*store.Meta // every review, newest first
	repos   []repoGroup   // most recently reviewed first
	repo    string        // filter: "" = all repositories
	cursor  int           // index into visible()
	top     int           // first grid row on screen
	side    bool          // focus on the sidebar
	started bool          // the starting filter was applied
	confirm *store.Meta   // the review waiting for y/n on delete, shown in a modal
	sideTop int           // first sidebar row on screen
	msg     string
}

// groupRepos lists the repositories of items, newest review first.
func groupRepos(items []*store.Meta) []repoGroup {
	var groups []repoGroup
	index := map[string]int{}
	for _, it := range items {
		i, ok := index[it.Repo]
		if !ok {
			i = len(groups)
			index[it.Repo] = i
			groups = append(groups, repoGroup{Path: it.Repo})
		}
		groups[i].Count++
	}
	return groups
}

// set replaces the reviews, keeping the selected review and filter. The
// first time, the filter starts on curRepo if it has reviews.
func (l *listState) set(items []*store.Meta, err error, readErrF, curRepo string) {
	var selected string
	if sel := l.selected(); sel != nil {
		selected = sel.ID
	}
	l.items = items
	l.repos = groupRepos(items)
	if !l.started {
		l.started = true
		l.repo = curRepo
	}
	if l.repoIndex() < 0 {
		l.repo = ""
	}
	if l.confirm != nil { // show the review as it is now (e.g. no longer running)
		for _, it := range items {
			if it.ID == l.confirm.ID {
				l.confirm = it
			}
		}
	}
	l.cursor = 0
	for i, it := range l.visible() {
		if it.ID == selected {
			l.cursor = i
			break
		}
	}
	if err != nil {
		l.msg = fmt.Sprintf(readErrF, err)
	}
}

// visible are the reviews of the selected repository.
func (l *listState) visible() []*store.Meta {
	if l.repo == "" {
		return l.items
	}
	var out []*store.Meta
	for _, it := range l.items {
		if it.Repo == l.repo {
			out = append(out, it)
		}
	}
	return out
}

func (l *listState) selected() *store.Meta {
	v := l.visible()
	if l.cursor < 0 || l.cursor >= len(v) {
		return nil
	}
	return v[l.cursor]
}

// repoIndex is the sidebar row of the filter: 0 is "All", -1 a repository
// that has no reviews.
func (l *listState) repoIndex() int {
	if l.repo == "" {
		return 0
	}
	for i, g := range l.repos {
		if g.Path == l.repo {
			return i + 1
		}
	}
	return -1
}

// selectRepo moves the filter by delta rows of the sidebar, wrapping.
func (l *listState) selectRepo(delta int) {
	n := len(l.repos) + 1
	i := (max(l.repoIndex(), 0) + delta + n) % n
	l.repo = ""
	if i > 0 {
		l.repo = l.repos[i-1].Path
	}
	l.cursor, l.top = 0, 0
}

// showSide reports whether the sidebar fits.
func showSide(width int) bool { return width >= sideMinWidth }

// gridCols is how many cards fit in a row.
func gridCols(width int) int {
	if showSide(width) {
		width -= sideWidth + cardGap
	}
	return max((width+cardGap)/(cardWidth+cardGap), 1)
}

// gridRows is how many card rows fit in a body of height lines.
func gridRows(height int) int { return max(height/cardHeight, 1) }

// moveCard moves the card cursor in a grid of cols columns. Left from the
// first column reports leaving the grid (to the sidebar).
func (l *listState) moveCard(dir string, cols int) (left bool) {
	l.cursor, left = gridMove(l.cursor, len(l.visible()), cols, dir)
	return left
}

// gridMove moves cursor in a grid of n cards, cols per row; left reports
// a move left out of the first column.
func gridMove(cursor, n, cols int, dir string) (next int, left bool) {
	if n == 0 {
		return 0, dir == "left"
	}
	switch dir {
	case "left":
		if cursor%cols == 0 {
			return cursor, true
		}
		cursor--
	case "right":
		if cursor%cols < cols-1 && cursor+1 < n {
			cursor++
		}
	case "up":
		if cursor-cols >= 0 {
			cursor -= cols
		}
	case "down":
		switch {
		case cursor+cols < n:
			cursor += cols
		case cursor/cols < (n-1)/cols: // a shorter last row
			cursor = n - 1
		}
	case "first":
		cursor = 0
	case "last":
		cursor = n - 1
	}
	return cursor, false
}

// gridTop is the first row shown so that cursor's row is visible.
func gridTop(top, cursor, n, cols, rows int) int {
	row := cursor / cols
	switch {
	case row < top:
		top = row
	case row >= top+rows:
		top = row - rows + 1
	}
	return max(min(top, (n-1)/cols-rows+1), 0)
}

// scroll keeps the cursor's row on screen.
func (l *listState) scroll(cols, rows int) {
	l.top = gridTop(l.top, l.cursor, len(l.visible()), cols, rows)
}

var moves = map[string]string{
	"left": "left", "h": "left", "right": "right", "l": "right",
	"up": "up", "k": "up", "down": "down", "j": "down",
	"home": "first", "g": "first", "end": "last", "G": "last",
}

func (m *Model) updateList(msg tea.Msg) tea.Cmd {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return nil
	}
	l := &m.list

	if l.confirm != nil {
		// The confirmed review, by ID: a refresh may have moved the cursor.
		id := l.confirm.ID
		l.confirm = nil
		if !m.s.IsYes(key.String()) {
			l.msg = ""
			return nil
		}
		if err := m.run.Cancel(id); err != nil {
			l.msg = fmt.Sprintf(m.s.ListStopErrF, err)
			return nil
		}
		if err := m.run.Store.Delete(id); err != nil {
			l.msg = fmt.Sprintf(m.s.ListDeleteErrF, err)
		} else {
			l.msg = m.s.ListDeleted
		}
		return m.loadList()
	}

	l.msg = ""
	k := key.String()
	if l.side && !showSide(m.width) {
		l.side = false // the terminal got narrow
	}
	switch k {
	case "q", "esc":
		return m.quit()
	case "n":
		return m.openForm()
	case "s":
		return m.openSettings()
	case "r":
		return m.loadList()
	case "tab", "shift+tab":
		l.side = !l.side && showSide(m.width)
		return nil
	case "[":
		l.selectRepo(-1)
		return nil
	case "]":
		l.selectRepo(1)
		return nil
	}

	if l.side {
		switch moves[k] {
		case "up":
			l.selectRepo(-1)
		case "down":
			l.selectRepo(1)
		case "right":
			l.side = false
		}
		if k == "enter" {
			l.side = false
		}
		return nil
	}

	if dir, ok := moves[k]; ok {
		if l.moveCard(dir, gridCols(m.width)) && showSide(m.width) {
			l.side = true
		}
		return nil
	}
	switch k {
	case "enter":
		if sel := l.selected(); sel != nil {
			m.openDetail(sel.ID)
		}
	case "d":
		if sel := l.selected(); sel != nil {
			l.confirm = sel
		}
	}
	return nil
}

func (m *Model) viewList() string {
	l := &m.list
	title := styleTitle.Render(m.s.ListTitle)
	if !showSide(m.width) {
		title += styleDim.Render("  " + m.repoLabel(l.repo))
	}
	title = truncate(title, m.width)

	// The help wraps on narrow terminals; the body gets what is left
	// under the title (2 lines) and above the message line and the help.
	help := styleHelp.Width(max(m.width, 1)).Render(m.s.ListHelp)
	bodyHeight := max(m.height-3-lipgloss.Height(help), cardHeight)
	cols, rows := gridCols(m.width), gridRows(bodyHeight)
	var body string
	if len(l.items) == 0 {
		body = styleDim.Render(m.s.ListEmpty)
	} else {
		l.scroll(cols, rows)
		body = m.viewGrid(cols, rows)
		if showSide(m.width) {
			body = lipgloss.JoinHorizontal(lipgloss.Top, m.viewSide(min(bodyHeight, rows*cardHeight)), strings.Repeat(" ", cardGap), body)
		}
	}
	body = lipgloss.NewStyle().Height(bodyHeight).MaxHeight(bodyHeight).MaxWidth(max(m.width, 1)).Render(body)

	footer := l.msg
	m.helpKeys(help, m.s.ListHelp, 0, 3+bodyHeight)
	out := title + "\n\n" + body + "\n" + truncate(footer, m.width) + "\n" + help
	if l.confirm != nil {
		return m.modal(out, m.viewConfirmDelete)
	}
	return out
}

// viewConfirmDelete asks whether to delete the review in l.confirm.
func (m *Model) viewConfirmDelete() string {
	it := m.list.confirm
	width := min(56, max(m.width-4, 30))
	inner := width - 4
	eng := engine.Or(it.Engine)
	title, style := m.s.DeleteTitle, styleBoxFocus
	if it.Status == store.StatusRunning {
		title, style = m.s.DeleteRunningTitle, style.BorderForeground(styleFailed.GetForeground())
	}
	var b strings.Builder
	b.WriteString(styleFailed.Render(ansi.Wrap(title, inner, "")) + "\n\n")
	icon := m.statusIcon(it.Status) // the spinner can be two cells wide
	b.WriteString(icon + " " + styleTitle.Render(firstLine(prLabel(it), inner-lipgloss.Width(icon)-1)) + "\n")
	b.WriteString(styleDim.Render(firstLine("→ "+it.Base, inner)) + "\n")
	b.WriteString(styleDim.Render(firstLine(repoName(it.Repo)+" · "+eng+" · "+m.ago(it.CreatedAt), inner)) + "\n")
	if it.Description != "" {
		b.WriteString(firstLine(it.Description, inner) + "\n")
	}
	b.WriteString("\n" + styleDim.Render(ansi.Wrap(m.s.DeleteNote, inner, "")) + "\n\n")
	help := styleHelp.Width(inner).Render(m.s.HelpDelete)
	m.helpKeys(help, m.s.HelpDelete, 0, lines(&b))
	b.WriteString(help)
	return style.Width(width-2).Padding(0, 1).Render(b.String())
}

// repoLabel names a filter.
func (m *Model) repoLabel(repo string) string {
	if repo == "" {
		return m.s.ListAll
	}
	return repoName(repo)
}

func (m *Model) viewSide(height int) string {
	l := &m.list
	inner := sideWidth - 4 // border and padding
	row := func(i int, name string, count int) string {
		n := fmt.Sprint(count)
		name = firstLine(name, max(inner-len(n)-3, 1))
		text := name + strings.Repeat(" ", max(inner-2-lipgloss.Width(name)-len(n), 1)) + n
		switch {
		case i == l.repoIndex() && l.side:
			return styleSelected.Render("▸ " + text)
		case i == l.repoIndex():
			return styleTitle.Render("▸ " + text)
		}
		return "  " + styleDim.Render(text)
	}
	lines := []string{row(0, m.s.ListAll, len(l.items))}
	for i, g := range l.repos {
		lines = append(lines, row(i+1, repoName(g.Path), g.Count))
	}
	// Scroll to keep the selected repository visible.
	fit := max(height-2, 1)
	sel := max(l.repoIndex(), 0)
	switch {
	case sel < l.sideTop:
		l.sideTop = sel
	case sel >= l.sideTop+fit:
		l.sideTop = sel - fit + 1
	}
	l.sideTop = max(min(l.sideTop, len(lines)-fit), 0)
	lines = lines[l.sideTop:min(l.sideTop+fit, len(lines))]
	for j := range lines {
		m.zones.add(0, 3+j, sideWidth, 1, zoneRepo, l.sideTop+j, 0) // under the title and the top border
	}
	style := styleBox
	if l.side {
		style = styleBoxFocus
	}
	return style.Width(sideWidth-2).Height(fit).Padding(0, 1).Render(strings.Join(lines, "\n"))
}

func (m *Model) viewGrid(cols, rows int) string {
	l := &m.list
	items := l.visible()
	var gridRowsOut []string
	for r := l.top; r < l.top+rows; r++ {
		var cards []string
		for c := range cols {
			i := r*cols + c
			if i >= len(items) {
				break
			}
			if c > 0 {
				cards = append(cards, strings.Repeat(" ", cardGap))
			}
			x := c * (cardWidth + cardGap)
			if showSide(m.width) {
				x += sideWidth + cardGap
			}
			m.zones.add(x, 2+(r-l.top)*cardHeight, cardWidth, cardHeight, zoneCard, i, 0)
			cards = append(cards, m.viewCard(items[i], i == l.cursor))
		}
		if len(cards) == 0 {
			break
		}
		gridRowsOut = append(gridRowsOut, lipgloss.JoinHorizontal(lipgloss.Top, cards...))
	}
	return lipgloss.JoinVertical(lipgloss.Left, gridRowsOut...)
}

// viewCard renders one review as a small rounded card.
func (m *Model) viewCard(it *store.Meta, selected bool) string {
	w := cardWidth - 4 // border and padding
	eng := engine.Or(it.Engine)
	title := firstLine(prLabel(it), w-2)
	titleStyle := lipgloss.NewStyle().Bold(true)
	if selected && !m.list.side {
		titleStyle = styleSelected
	}
	second := it.Description
	if m.list.repo == "" {
		second = repoName(it.Repo)
	}
	lines := []string{
		m.statusIcon(it.Status) + " " + titleStyle.Render(title),
		styleDim.Render(firstLine("→ "+it.Base, w)),
		"",
		firstLine(second, w),
		styleDim.Render(firstLine(eng+" · "+m.modelLabel(eng, it.Model), w)),
		styleDim.Render(firstLine(m.agentsLabel(it), w)),
		styleDim.Render(firstLine(m.ago(it.CreatedAt), w)),
		m.statusText(it.Status),
	}
	style := styleBox
	if selected {
		style = styleBoxFocus
	}
	return style.Width(cardWidth-2).Height(cardHeight-2).Padding(0, 1).Render(strings.Join(lines, "\n"))
}

// firstLine is s's first line cut to n terminal cells (wide characters
// such as emoji and CJK take two).
func firstLine(s string, n int) string {
	s, _, _ = strings.Cut(s, "\n")
	return ansi.Truncate(s, max(n, 0), "…")
}

func truncate(s string, width int) string {
	return lipgloss.NewStyle().MaxWidth(width).Render(s)
}
