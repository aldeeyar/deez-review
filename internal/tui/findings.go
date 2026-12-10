package tui

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"unicode/utf16"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/aldeeyar/deez-review/internal/engine"
	"github.com/aldeeyar/deez-review/internal/ghpr"
	"github.com/aldeeyar/deez-review/internal/gitx"
	"github.com/aldeeyar/deez-review/internal/runner"
	"github.com/aldeeyar/deez-review/internal/store"
)

// Finding cards are wider than review cards: they hold sentences.
const (
	findingWidth  = 40
	findingHeight = 10
)

type findingsState struct {
	id      string
	meta    *store.Meta
	items   []store.Finding
	loading bool
	err     string
	msg     string
	cursor  int
	top     int
	picked  map[int]bool
	card    bool // the selected card shown in full
	vp      viewport.Model
	fix     *fixState // the run-agent confirmation, when open
}

// fixState is the confirmation before an agent fixes findings: the branch
// it switches to and what to do with uncommitted changes.
type fixState struct {
	idx         []int
	checking    bool     // the branch and the folder are being checked
	checkFailed bool     // the branch cannot be checked out: nothing to do
	current     string   // checked-out branch ("" = detached)
	changed     []string // uncommitted changes of tracked files
	others      int      // untracked files: they stay in the folder
	diverged    bool     // the local branch and origin's differ both ways
	stashed     bool     // the changes were put in git stash
	commit      bool     // typing a commit message
	input       textinput.Model
	err         string
}

type (
	findingsMsg struct {
		id    string
		items []store.Finding
		err   error
	}
	agentDoneMsg struct {
		id      string
		idx     []int
		branch  string
		from    string // the branch before ("" = detached)
		stashed bool
		err     error
	}
	fixCheckMsg struct {
		id       string
		current  string
		changed  []string
		others   int
		diverged bool
		err      error
	}
	commitDoneMsg struct {
		id  string
		err error
	}
)

// agentCommand is the interactive coding agent that fixes findings
// (replaceable in tests).
var agentCommand = func(eng, dir, prompt string, untrusted bool) *exec.Cmd {
	var cmd *exec.Cmd
	if engine.Or(eng) == engine.Codex {
		cmd = exec.Command("codex", prompt)
	} else {
		var args []string
		if untrusted {
			args = append(args, "--setting-sources", "user") // as for its review
		}
		cmd = exec.Command("claude", append(args, "--", prompt)...)
	}
	cmd.Dir = dir
	return cmd
}

// execProcess hands the terminal to cmd (replaceable in tests).
var execProcess = tea.ExecProcess

// copyToClipboard puts text on the system clipboard, falling back to the
// terminal's (OSC 52) without a clipboard tool (replaceable in tests).
var copyToClipboard = func(text string) error {
	for _, c := range [][]string{{"pbcopy"}, {"clip.exe"}, {"wl-copy"}, {"xclip", "-selection", "clipboard"}, {"xsel", "--clipboard", "--input"}} {
		path, err := exec.LookPath(c[0])
		if err != nil {
			continue
		}
		cmd := exec.Command(path, c[1:]...)
		in := []byte(text)
		if c[0] == "clip.exe" { // reads UTF-16 with a byte order mark; UTF-8 garbles non-ASCII
			in = utf16LE(text)
		}
		cmd.Stdin = bytes.NewReader(in)
		if cmd.Run() == nil {
			return nil
		}
		// e.g. xclip without a display: try the terminal
	}
	// The terminal's clipboard (OSC 52), written to the terminal itself
	// rather than the TUI's output.
	out := io.Writer(os.Stdout)
	if tty, err := os.OpenFile("/dev/tty", os.O_WRONLY, 0); err == nil {
		defer tty.Close()
		out = tty
	}
	_, err := fmt.Fprintf(out, "\x1b]52;c;%s\x07", base64.StdEncoding.EncodeToString([]byte(text)))
	return err
}

func utf16LE(s string) []byte {
	out := []byte{0xFF, 0xFE}
	for _, u := range utf16.Encode([]rune(s)) {
		out = append(out, byte(u), byte(u>>8))
	}
	return out
}

// openFindings shows review id's findings, taking them from the report
// first if they were never taken.
func (m *Model) openFindings(id string, refresh bool) tea.Cmd {
	meta, err := m.run.Store.Load(id)
	if err != nil {
		m.detail.err = m.s.Error(err)
		return nil
	}
	m.screen = screenFindings
	m.findings = findingsState{id: id, meta: meta, picked: map[int]bool{}, vp: viewport.New(0, 0)}
	f := &m.findings
	if !refresh {
		items, ok, err := m.run.Store.Findings(id)
		if err == nil && ok {
			f.items = items
			return nil
		}
	}
	f.loading = true
	if m.findingsBusy[id] {
		return nil // already being taken; its result lands here
	}
	if m.findingsBusy == nil {
		m.findingsBusy = map[string]bool{}
	}
	m.findingsBusy[id] = true
	return func() tea.Msg {
		items, err := m.run.Findings(context.Background(), id, true)
		return findingsMsg{id: id, items: items, err: err}
	}
}

// findingsDone shows freshly taken findings, if they are awaited.
func (m *Model) findingsDone(msg findingsMsg) {
	delete(m.findingsBusy, msg.id)
	f := &m.findings
	if m.screen != screenFindings || f.id != msg.id || !f.loading {
		return // the screen shows what is saved; a late result must not swap the cards under it
	}
	f.loading = false
	f.items, f.err = msg.items, ""
	if msg.err != nil {
		f.err = m.s.Error(msg.err)
	}
	f.cursor, f.top, f.picked, f.card, f.fix = 0, 0, map[int]bool{}, false, nil
}

// chosen are the picked findings, or the one under the cursor.
func (f *findingsState) chosen() []int {
	var idx []int
	for i := range f.items {
		if f.picked[i] {
			idx = append(idx, i)
		}
	}
	if len(idx) == 0 && f.cursor < len(f.items) {
		idx = []int{f.cursor}
	}
	return idx
}

func (f *findingsState) prompt(idx []int) string {
	sel := make([]store.Finding, len(idx))
	for i, j := range idx {
		sel[i] = f.items[j]
	}
	return runner.FixPrompt(f.meta, sel)
}

func findingCols(width int) int { return max((width+cardGap)/(findingWidth+cardGap), 1) }

func (m *Model) updateFindings(msg tea.Msg) tea.Cmd {
	f := &m.findings
	if f.fix != nil {
		return m.updateFix(msg)
	}
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		if f.card {
			var cmd tea.Cmd
			f.vp, cmd = f.vp.Update(msg)
			return cmd
		}
		return nil
	}
	k := key.String()
	switch k {
	case "esc", "q":
		if f.card {
			f.card = false
			return nil
		}
		m.screen = screenDetail
		m.detail.refresh(m)
		return nil
	case "R":
		if !f.loading && !m.findingsBusy[f.id] {
			return m.openFindings(f.id, true)
		}
		return nil
	}
	if f.loading || len(f.items) == 0 {
		return nil
	}
	switch k {
	case "c":
		idx := f.chosen()
		if err := copyToClipboard(f.prompt(idx)); err != nil {
			f.msg = styleFailed.Render(fmt.Sprintf(m.s.CopyErrF, err))
		} else {
			f.msg = fmt.Sprintf(m.s.CopiedF, len(idx))
		}
		return nil
	case "a":
		return m.openFix(f.chosen())
	}
	if f.card {
		switch k {
		case "h", "left":
			f.cursor = max(f.cursor-1, 0)
			m.showCard()
		case "l", "right":
			f.cursor = min(f.cursor+1, len(f.items)-1)
			m.showCard()
		default:
			var cmd tea.Cmd
			f.vp, cmd = f.vp.Update(msg)
			return cmd
		}
		return nil
	}
	switch k {
	case "enter":
		f.card = true
		m.showCard()
	case " ":
		f.picked[f.cursor] = !f.picked[f.cursor]
		if !f.picked[f.cursor] {
			delete(f.picked, f.cursor)
		}
	default:
		if dir, ok := moves[k]; ok {
			f.cursor, _ = gridMove(f.cursor, len(f.items), findingCols(m.width), dir)
		}
	}
	return nil
}

// showCard fills the viewport with the selected finding in full.
func (m *Model) showCard() {
	f := &m.findings
	f.vp.Width, f.vp.Height = m.width, max(m.height-6, 3) // room for a wrapped help
	it := f.items[f.cursor]
	w := max(m.width-2, 20)
	var b strings.Builder
	b.WriteString(m.severityLabel(it.Severity) + "  " + styleTitle.Render(ansi.Wrap(it.Title, w, "")) + "\n\n")
	section := func(label, text string) {
		if text != "" {
			b.WriteString(styleSelected.Render(label) + "\n" + ansi.Wrap(text, w, "") + "\n\n")
		}
	}
	section(m.s.FindingWhere, location(it))
	section(m.s.FindingProblem, it.Problem)
	section(m.s.FindingFix, it.Fix)
	section(m.s.FindingPrompt, styleDim.Render(ansi.Wrap(f.prompt([]int{f.cursor}), w, "")))
	f.vp.SetContent(b.String())
	f.vp.GotoTop()
}

func location(it store.Finding) string {
	if it.File == "" || it.Line == 0 {
		return it.File
	}
	return fmt.Sprintf("%s:%d", it.File, it.Line)
}

func (m *Model) severityLabel(sev string) string {
	switch sev {
	case "critical":
		return styleFailed.Render("● " + m.s.SevCritical)
	case "major":
		return styleRunning.Render("● " + m.s.SevMajor)
	case "nit":
		return styleDim.Render("○ " + m.s.SevNit)
	}
	return "○ " + m.s.SevMinor
}

func (m *Model) viewFindings() string {
	f := &m.findings
	var b strings.Builder
	head := styleTitle.Render(m.s.FindingsTitle) + styleDim.Render("  "+prLabel(f.meta)+" → "+f.meta.Base)
	if n := len(f.picked); n > 0 {
		head += styleSelected.Render(fmt.Sprintf("  ✓ %d", n))
	}
	b.WriteString(truncate(head, m.width) + "\n\n")
	help := m.s.HelpFindings
	if f.card {
		help = m.s.HelpFindingCard
	}
	help = styleHelp.Width(max(m.width, 1)).Render(help)
	bodyHeight := max(m.height-3-lipgloss.Height(help), 3)
	var body string
	switch {
	case f.loading:
		body = m.spin.View() + " " + m.s.FindingsLoading
	case f.err != "":
		body = styleFailed.Render(ansi.Wrap(f.err, max(m.width, 20), ""))
	case len(f.items) == 0:
		body = styleDim.Render(m.s.FindingsEmpty)
	case f.card:
		body = f.vp.View()
	default:
		body = m.viewFindingGrid(bodyHeight)
	}
	b.WriteString(lipgloss.NewStyle().Height(bodyHeight).MaxHeight(bodyHeight).MaxWidth(max(m.width, 1)).Render(body) + "\n")
	m.helpKeys(help, map[bool]string{false: m.s.HelpFindings, true: m.s.HelpFindingCard}[f.card], 0, lines(&b)+1)
	b.WriteString(truncate(f.msg, m.width) + "\n" + help)
	if f.fix != nil {
		return m.modal(b.String(), m.viewFix)
	}
	return b.String()
}

func (m *Model) viewFindingGrid(height int) string {
	f := &m.findings
	cols, rows := findingCols(m.width), max(height/findingHeight, 1)
	f.top = gridTop(f.top, f.cursor, len(f.items), cols, rows)
	var lines []string
	for r := f.top; r < f.top+rows && r*cols < len(f.items); r++ {
		var cards []string
		for c := 0; c < cols && r*cols+c < len(f.items); c++ {
			if c > 0 {
				cards = append(cards, strings.Repeat(" ", cardGap))
			}
			m.zones.add(c*(findingWidth+cardGap), 2+(r-f.top)*findingHeight, findingWidth, findingHeight, zoneFinding, r*cols+c, 0)
			cards = append(cards, m.viewFindingCard(r*cols+c))
		}
		lines = append(lines, lipgloss.JoinHorizontal(lipgloss.Top, cards...))
	}
	return strings.Join(lines, "\n")
}

func (m *Model) viewFindingCard(i int) string {
	f := &m.findings
	it := f.items[i]
	w := findingWidth - 4
	top := m.severityLabel(it.Severity)
	if f.picked[i] {
		top = styleSelected.Render("✓ ") + top
	}
	if it.AgentRuns > 0 {
		top += styleDim.Render("  " + fmt.Sprintf(m.s.FindingAgentRunsF, it.AgentRuns))
	}
	title := wrapTo(it.Title, w, 2)
	if i == f.cursor {
		title = styleSelected.Render(title)
	} else {
		title = styleTitle.Render(title)
	}
	lines := []string{top, title, styleDim.Render(firstLine(location(it), w)), wrapTo(it.Problem, w, 4)}
	box := styleBox
	if i == f.cursor {
		box = styleBoxFocus
	}
	return box.Width(findingWidth-2).Height(findingHeight-2).MaxHeight(findingHeight).Padding(0, 1).Render(strings.Join(lines, "\n"))
}

// wrapTo wraps s to width cells, keeping at most n lines (… when cut).
func wrapTo(s string, width, n int) string {
	lines := strings.Split(ansi.Wrap(strings.Join(strings.Fields(s), " "), width, ""), "\n")
	if len(lines) > n {
		lines = lines[:n]
		lines[n-1] = ansi.Truncate(lines[n-1], width-1, "") + "…"
	}
	return strings.Join(lines, "\n")
}

// openFix asks before an agent fixes the findings at idx: the branch is
// switched in the user's folder, so uncommitted changes are stashed or
// committed first. Everything that could stop the switch is checked
// before that.
func (m *Model) openFix(idx []int) tea.Cmd {
	f := &m.findings
	if f.meta.Status != store.StatusDone {
		return nil
	}
	in := textinput.New()
	in.Prompt = "> "
	in.CharLimit = 200
	f.fix = &fixState{idx: idx, checking: true, input: in}
	meta := *f.meta
	return func() tea.Msg {
		msg := fixCheckMsg{id: meta.ID}
		if pr, ok := ghpr.Parse(meta.PR); ok {
			_ = gitx.FetchPR(meta.Repo, pr.Number) // the ref may be pruned since; offline is fine if it is there
		}
		check, err := gitx.CheckSwitch(meta.Repo, meta.Branch, "origin/"+meta.Branch)
		if err != nil {
			msg.err = err
			return msg
		}
		msg.diverged = check.Diverged
		if msg.current, err = gitx.CurrentBranch(meta.Repo); err != nil {
			msg.err = err
			return msg
		}
		changed, err := gitx.Changed(meta.Repo)
		if err != nil {
			msg.err = err
			return msg
		}
		for _, c := range changed {
			if strings.HasPrefix(c, "??") {
				msg.others++
			} else {
				msg.changed = append(msg.changed, c)
			}
		}
		return msg
	}
}

func (m *Model) fixChecked(msg fixCheckMsg) {
	f := &m.findings
	if m.screen != screenFindings || f.id != msg.id || f.fix == nil || !f.fix.checking {
		return
	}
	fx := f.fix
	fx.checking = false
	if msg.err != nil {
		fx.err, fx.checkFailed = m.s.Error(msg.err), true
		return
	}
	fx.current, fx.changed, fx.others, fx.diverged = msg.current, msg.changed, msg.others, msg.diverged
}

func (m *Model) updateFix(msg tea.Msg) tea.Cmd {
	f := &m.findings
	fx := f.fix
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return nil
	}
	k := key.String()
	if fx.commit {
		switch k {
		case "esc":
			fx.commit = false
			fx.input.Blur()
			return nil
		case "enter":
			text := strings.TrimSpace(fx.input.Value())
			if text == "" {
				return nil
			}
			fx.commit = false
			fx.input.Blur()
			id := f.id
			// Through the terminal: hooks and signing may ask for input.
			return execProcess(gitx.CommitTrackedCmd(f.meta.Repo, text), func(err error) tea.Msg { return commitDoneMsg{id: id, err: err} })
		}
		var cmd tea.Cmd
		fx.input, cmd = fx.input.Update(msg)
		return cmd
	}
	ready := !fx.checking && !fx.checkFailed
	switch {
	case k == "esc":
		f.fix = nil
	case !ready:
	case len(fx.changed) > 0 && k == "s":
		if err := gitx.Stash(f.meta.Repo, fmt.Sprintf(m.s.FixStashMsgF, f.meta.Branch)); err != nil {
			fx.err = m.s.Error(err)
			return nil
		}
		fx.stashed, fx.changed, fx.others = true, nil, 0
		return m.startFix()
	case len(fx.changed) > 0 && k == "c" && fx.current != "": // a commit on no branch would be lost by the switch
		fx.commit = true
		return fx.input.Focus()
	case len(fx.changed) == 0 && k == "enter":
		fx.err = ""
		return m.startFix()
	}
	return nil
}

func (m *Model) commitDone(msg commitDoneMsg) tea.Cmd {
	f := &m.findings
	if m.screen != screenFindings || f.id != msg.id || f.fix == nil {
		return nil
	}
	if msg.err != nil {
		f.fix.err = fmt.Sprintf(m.s.FixCommitErrF, msg.err)
		return nil
	}
	if changed, err := gitx.Changed(f.meta.Repo); err == nil {
		f.fix.changed = nil
		for _, c := range changed {
			if !strings.HasPrefix(c, "??") {
				f.fix.changed = append(f.fix.changed, c)
			}
		}
		if len(f.fix.changed) > 0 {
			return nil // a hook changed files: ask again
		}
	}
	return m.startFix()
}

// startFix checks out the reviewed branch and hands the terminal to the
// agent; the TUI comes back when it exits.
func (m *Model) startFix() tea.Cmd {
	f := &m.findings
	fx := f.fix
	meta := f.meta
	if fx.current != meta.Branch {
		if err := gitx.Switch(meta.Repo, meta.Branch, "origin/"+meta.Branch); err != nil {
			fx.err = m.s.Error(err)
			if fx.stashed {
				fx.err += "\n" + m.stashNote(fx.current)
			}
			return nil
		}
	}
	idx := fx.idx
	f.fix = nil
	cmd := agentCommand(meta.Engine, meta.Repo, f.prompt(idx), meta.Cloned)
	done := agentDoneMsg{id: meta.ID, idx: idx, branch: meta.Branch, from: fx.current, stashed: fx.stashed}
	return execProcess(cmd, func(err error) tea.Msg {
		done.err = err
		return done
	})
}

func (m *Model) stashNote(from string) string {
	if from == "" {
		return m.s.AgentStashedNote
	}
	return fmt.Sprintf(m.s.AgentStashedBackF, from)
}

// agentDone records the agent run on its findings.
func (m *Model) agentDone(msg agentDoneMsg) {
	items, _, err := m.run.Store.Findings(msg.id)
	if err == nil {
		for _, i := range msg.idx {
			if i < len(items) {
				items[i].AgentRuns++
			}
		}
		_ = m.run.Store.WriteFindings(msg.id, items)
	}
	if m.screen != screenFindings || m.findings.id != msg.id {
		return
	}
	f := &m.findings
	if err == nil && len(items) == len(f.items) {
		f.items = items
	}
	f.msg = fmt.Sprintf(m.s.AgentDoneF, msg.branch)
	if msg.stashed {
		f.msg += " · " + m.stashNote(msg.from)
	}
	if msg.err != nil {
		f.msg = styleFailed.Render(fmt.Sprintf(m.s.AgentErrF, msg.err))
	}
}

func (m *Model) viewFix() string {
	f := &m.findings
	fx := f.fix
	width := min(70, max(m.width-4, 30))
	inner := width - 4
	var b strings.Builder
	eng := engine.Or(f.meta.Engine)
	b.WriteString(styleTitle.Render(fmt.Sprintf(m.s.FixTitleF, eng, len(fx.idx))) + "\n")
	b.WriteString(styleDim.Render(truncate(homeShort(f.meta.Repo), inner)) + "\n\n")
	help := m.s.HelpFixClean
	switch {
	case fx.checking:
		b.WriteString(m.spin.View() + " " + m.s.FixChecking + "\n")
		help = m.s.HelpFixCancel
	case !fx.checkFailed:
		cur := fx.current
		if cur == "" {
			cur = m.s.FixDetached
		}
		if cur == f.meta.Branch {
			b.WriteString(fmt.Sprintf(m.s.FixSameBranchF, f.meta.Branch) + "\n")
		} else {
			b.WriteString(styleRunning.Render(ansi.Wrap(fmt.Sprintf(m.s.FixBranchF, cur, f.meta.Branch), inner, "")) + "\n")
		}
		if fx.diverged {
			b.WriteString(styleRunning.Render(ansi.Wrap(fmt.Sprintf(m.s.FixDivergedF, f.meta.Branch), inner, "")) + "\n")
		}
		if f.meta.Cloned {
			b.WriteString(styleRunning.Render(ansi.Wrap(m.s.FixClonedNote, inner, "")) + "\n")
		}
		if fx.others > 0 {
			b.WriteString(styleDim.Render(ansi.Wrap(fmt.Sprintf(m.s.FixUntrackedF, fx.others), inner, "")) + "\n")
		}
	}
	if len(fx.changed) > 0 && !fx.checking {
		b.WriteString("\n" + styleRunning.Render(fmt.Sprintf(m.s.FixDirtyF, len(fx.changed))) + "\n")
		for i, c := range fx.changed {
			if i == 8 {
				b.WriteString(styleDim.Render(fmt.Sprintf("  … +%d", len(fx.changed)-i)) + "\n")
				break
			}
			b.WriteString(styleDim.Render("  "+truncate(c, inner-2)) + "\n")
		}
		help = m.s.HelpFixDirty
		if fx.current == "" {
			help = m.s.HelpFixDirtyDetached
		}
	}
	if fx.commit {
		fx.input.Width = inner - 3
		b.WriteString("\n" + m.s.FixCommitPrompt + "\n" + fx.input.View() + "\n")
		help = m.s.HelpFixCommit
	}
	if fx.err != "" {
		b.WriteString("\n" + styleFailed.Render(ansi.Wrap(fx.err, inner, "")) + "\n")
		switch {
		case fx.checkFailed:
			help = m.s.HelpFixCancel
		case len(fx.changed) == 0:
			help = m.s.HelpFixRetry
		}
	}
	b.WriteString("\n")
	rendered := styleHelp.Width(inner).Render(help)
	m.helpKeys(rendered, help, 0, lines(&b))
	b.WriteString(rendered)
	return styleBoxFocus.Width(width-2).Padding(0, 1).Render(b.String())
}

// homeShort writes the home folder as ~.
func homeShort(p string) string {
	if home, err := os.UserHomeDir(); err == nil && (p == home || strings.HasPrefix(p, home+string(os.PathSeparator))) {
		return "~" + strings.TrimPrefix(p, home)
	}
	return p
}
