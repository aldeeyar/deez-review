package tui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/aldeeyar/deez-review/internal/codex"
	"github.com/aldeeyar/deez-review/internal/engine"
	"github.com/aldeeyar/deez-review/internal/gitx"
	"github.com/aldeeyar/deez-review/internal/i18n"
	"github.com/aldeeyar/deez-review/internal/runner"
	"github.com/aldeeyar/deez-review/internal/store"
)

const (
	fieldRepo = iota
	fieldBranch
	fieldBase
	fieldModel
	fieldDesc
	fieldCount
)

func fieldLabels(s *i18n.Strings) [fieldCount]string {
	return [fieldCount]string{s.FieldRepo, s.FieldBranch, s.FieldBase, s.FieldModel, s.FieldDesc}
}

// modelChoices are the Claude models offered in the form; "" keeps the
// model set in the reviewing agent's definition.
var modelChoices = []string{"", "opus", "sonnet", "haiku", "fable"}

// codexModels lists the models codex offers (from its own cache);
// replaceable in tests.
var codexModels = codex.ListedModels

// modelChoicesFor returns the models offered for an engine, "" (the
// default) first. The result is a fresh slice.
func modelChoicesFor(eng string) []string {
	if eng == engine.Codex {
		return append([]string{""}, codexModels()...)
	}
	return slices.Clone(modelChoices)
}

// withChoice returns choices and the index of current, appending it if it
// is not offered (e.g. a full model name from the config or `-m`).
func withChoice(choices []string, current string) ([]string, int) {
	if i := slices.Index(choices, current); i >= 0 {
		return choices, i
	}
	return append(choices, current), len(choices)
}

type formState struct {
	engine  string
	inputs  [fieldModel]textinput.Model // text fields: repo, branch, base
	choices []string                    // modelChoices plus a custom last-used model
	model   int                         // index into choices
	desc    textarea.Model
	focus   int
	err     string
	busy    bool
}

// newForm prefills the current repo, its default branch and the model of
// the last review, so repeated reviews need only a branch name.
func newForm(s *i18n.Strings, curRepo, eng, lastModel string) formState {
	f := formState{engine: engine.Or(eng)}
	for i := range f.inputs {
		ti := textinput.New()
		ti.Prompt = ""
		f.inputs[i] = ti
	}
	f.inputs[fieldRepo].SetValue(curRepo)
	f.inputs[fieldRepo].Placeholder = s.PlaceholderRepo
	f.inputs[fieldBranch].Placeholder = s.PlaceholderBranch
	base := "main"
	if curRepo != "" {
		base = gitx.DefaultBase(curRepo)
	}
	f.inputs[fieldBase].SetValue(base)
	f.choices, f.model = withChoice(modelChoicesFor(f.engine), lastModel)

	f.desc = textarea.New()
	f.desc.Placeholder = s.PlaceholderDesc
	f.desc.ShowLineNumbers = false
	f.desc.Prompt = ""
	f.desc.CharLimit = 0
	f.desc.SetHeight(8)

	f.focus = fieldBranch
	if curRepo == "" {
		f.focus = fieldRepo
	}
	return f
}

func (f *formState) resize(width int) {
	w := max(width-22, 20)
	for i := range f.inputs {
		f.inputs[i].Width = w
	}
	f.desc.SetWidth(w)
}

func (f *formState) focusCmd() tea.Cmd {
	for i := range f.inputs {
		f.inputs[i].Blur()
	}
	f.desc.Blur()
	switch {
	case f.focus == fieldDesc:
		return f.desc.Focus()
	case f.focus < fieldModel:
		return f.inputs[f.focus].Focus()
	}
	return nil // the model selector has no cursor
}

func (m *Model) updateForm(msg tea.Msg) tea.Cmd {
	f := &m.form
	if key, ok := msg.(tea.KeyMsg); ok {
		if f.busy {
			return nil
		}
		switch key.String() {
		case "esc":
			return m.openList()
		case "ctrl+s":
			return m.submitForm()
		case "tab", "down":
			if key.String() == "down" && f.focus == fieldDesc {
				break // let the textarea move its cursor
			}
			f.focus = (f.focus + 1) % fieldCount
			return f.focusCmd()
		case "shift+tab", "up":
			if key.String() == "up" && f.focus == fieldDesc {
				break
			}
			f.focus = (f.focus + fieldCount - 1) % fieldCount
			return f.focusCmd()
		case "enter":
			if f.focus != fieldDesc {
				if f.focus == fieldBase || f.focus == fieldModel {
					return m.submitForm() // the rest is optional
				}
				f.focus++
				return f.focusCmd()
			}
		}
		if f.focus == fieldModel {
			switch key.String() {
			case "right", "l", " ":
				f.model = (f.model + 1) % len(f.choices)
			case "left", "h":
				f.model = (f.model + len(f.choices) - 1) % len(f.choices)
			}
			return nil
		}
	}

	var cmd tea.Cmd
	switch {
	case f.focus == fieldDesc:
		f.desc, cmd = f.desc.Update(msg)
	case f.focus < fieldModel:
		f.inputs[f.focus], cmd = f.inputs[f.focus].Update(msg)
	}
	return cmd
}

// input collects the form values.
func (f *formState) input() runner.NewReview {
	return runner.NewReview{
		Repo:        expandHome(strings.TrimSpace(f.inputs[fieldRepo].Value())),
		Branch:      f.inputs[fieldBranch].Value(),
		Base:        f.inputs[fieldBase].Value(),
		Description: f.desc.Value(),
		Model:       f.choices[f.model],
		Engine:      f.engine,
	}
}

func (m *Model) submitForm() tea.Cmd {
	f := &m.form
	in := f.input()
	if strings.TrimSpace(in.Branch) == "" { // also checked by runner.Create
		f.err = m.s.ErrNoBranch
		f.focus = fieldBranch
		return f.focusCmd()
	}
	f.err = ""
	f.busy = true

	return func() tea.Msg {
		meta, err := m.run.Create(in)
		if err != nil {
			return createdMsg{err: err}
		}
		if err := m.run.StartBackground(m.exe, meta.ID); err != nil {
			meta.Status = store.StatusFailed
			meta.Error = err.Error()
			_ = m.run.Store.Save(meta)
			return createdMsg{meta: meta, err: err}
		}
		return createdMsg{meta: meta}
	}
}

func (m *Model) viewForm() string {
	f := &m.form
	var b strings.Builder
	b.WriteString(styleTitle.Render(m.s.FormTitle) + styleDim.Render(" · "+f.engine) + "\n\n")
	labels := fieldLabels(m.s)
	for i := range fieldCount {
		label := labels[i]
		if i == f.focus {
			label = styleSelected.Render(label)
		}
		b.WriteString(styleLabel.Render(label) + "  ")
		switch i {
		case fieldDesc:
			b.WriteString("\n" + f.desc.View() + "\n")
		case fieldModel:
			b.WriteString(m.viewModelChoices() + "\n\n")
		default:
			b.WriteString(f.inputs[i].View() + "\n\n")
		}
	}
	b.WriteString("\n")
	switch {
	case f.busy:
		b.WriteString(m.spin.View() + " " + m.s.FormBusy + "\n")
	case f.err != "":
		b.WriteString(styleFailed.Render(f.err) + "\n")
	default:
		b.WriteString("\n")
	}
	var help string
	switch f.focus {
	case fieldBase:
		help = m.s.HelpFormBase
	case fieldModel:
		help = m.s.HelpFormModel
	case fieldDesc:
		help = m.s.HelpFormDesc
	default:
		help = m.s.HelpForm
	}
	b.WriteString(styleHelp.Render(help))
	return b.String()
}

// viewModelChoices renders all models in a row with the chosen one marked.
func (m *Model) viewModelChoices() string {
	f := &m.form
	parts := make([]string, len(f.choices))
	for i, c := range f.choices {
		label := m.modelLabel(f.engine, c)
		switch {
		case i == f.model && f.focus == fieldModel:
			parts[i] = styleSelected.Render("‹" + label + "›")
		case i == f.model:
			parts[i] = styleTitle.Render(" " + label + " ")
		default:
			parts[i] = styleDim.Render(" " + label + " ")
		}
	}
	return strings.Join(parts, " ")
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
	return p
}
