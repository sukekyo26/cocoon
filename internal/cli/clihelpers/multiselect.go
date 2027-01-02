package clihelpers

import (
	"io"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// FitMultiSelect sizes a huh.MultiSelect so every option row stays visible.
// huh v2.0.3 sizes the options viewport, when no height is set, as the
// options' line count minus the title and description lines, so a short
// list under a wrapped description shows no options at all. WithWidth sets
// the full height instead; a terminal shorter than that still shrinks it
// through Group.WithHeight.
// It also cuts each option row to one line (see theme), as huh does not
// wrap a MultiSelect option and its scroll counts one line per option.
// Remove this wrapper once huh both sizes the viewport and fits option rows
// itself (TestHuhMultiSelect_StillHidesOptions and
// TestHuhMultiSelect_StillWrapsOptions both fail then).
type FitMultiSelect struct {
	*huh.MultiSelect[string]
	title, description string
	options            int
	// optionWidth is the width an option's text is cut to; 0 or less leaves it whole.
	optionWidth int
}

// NewFitMultiSelect is a multi-select over options that starts with *target
// chosen and puts the choice there, in the order of options. huh toggles an
// option by its text, so no two options may have the same text.
func NewFitMultiSelect(title, description string, options []huh.Option[string], target *[]string) *FitMultiSelect {
	f := &FitMultiSelect{
		MultiSelect: huh.NewMultiSelect[string]().
			Title(title).
			Description(description).
			Options(options...).
			Value(target),
		title:       title,
		description: description,
		options:     len(options),
		optionWidth: 0,
	}
	f.WithTheme(huh.ThemeFunc(f.theme))
	return f
}

// theme is ThemeCharm with every option row cut to optionWidth, ending in "…".
// huh calls it on each render, so a resize takes effect on the next frame.
// Cutting in the style leaves the option's text whole for "/" to match.
// The text input styles are the ones the "/" filter input has without a
// theme, as MultiSelect.WithTheme copies them into it.
func (f *FitMultiSelect) theme(isDark bool) *huh.Styles {
	s := huh.ThemeCharm(isDark)
	filter := textinput.DefaultDarkStyles()
	s.Focused.TextInput.Prompt = filter.Focused.Prompt
	s.Focused.TextInput.Text = filter.Focused.Text
	s.Focused.TextInput.Placeholder = filter.Focused.Placeholder
	s.Focused.TextInput.Cursor = lipgloss.NewStyle().Foreground(filter.Cursor.Color)
	if w := f.optionWidth; w > 0 {
		cut := func(text string) string { return ansi.Truncate(text, w, "…") }
		for _, fs := range []*huh.FieldStyles{&s.Focused, &s.Blurred} {
			fs.SelectedOption = fs.SelectedOption.Transform(cut)
			fs.UnselectedOption = fs.UnselectedOption.Transform(cut)
		}
	}
	return s
}

// RunAccessible prints every option whole: the accessible prompt (TERM=dumb)
// lists one option per numbered line and draws no screen, so a cut only hides text.
func (f *FitMultiSelect) RunAccessible(w io.Writer, r io.Reader) error {
	f.optionWidth = 0
	return f.MultiSelect.RunAccessible(w, r) //nolint:wrapcheck // the Form wraps the prompt's error
}

// Update keeps the wrapper in the group: huh's Group swaps a field for what
// its Update returns, and MultiSelect returns itself, which would drop
// WithWidth on the next resize.
func (f *FitMultiSelect) Update(msg tea.Msg) (huh.Model, tea.Cmd) {
	_, cmd := f.MultiSelect.Update(msg)
	return f, cmd
}

// WithWidth mirrors huh's own title and description wrapping to size the field.
func (f *FitMultiSelect) WithWidth(width int) huh.Field {
	f.MultiSelect.WithWidth(width)
	f.optionWidth = 0
	if width <= 0 {
		return f
	}
	// Measured with ThemeCharm, the base of the field's own theme, which a Form theme does not replace.
	styles := huh.ThemeCharm(true).Focused
	limit := width - styles.Base.GetHorizontalFrameSize()
	f.optionWidth = limit - lipgloss.Width(styles.MultiSelectSelector.String()) -
		max(lipgloss.Width(styles.SelectedPrefix.String()), lipgloss.Width(styles.UnselectedPrefix.String()))
	f.Height(renderedHeight(styles.Title, f.title, limit) +
		renderedHeight(styles.Description, f.description, limit) +
		f.options)
	return f
}

// renderedHeight is 0 for empty text, as huh does not render an empty title or description.
func renderedHeight(style lipgloss.Style, text string, limit int) int {
	if text == "" {
		return 0
	}
	return lipgloss.Height(style.Render(lipgloss.Wrap(text, limit, ",.-; ")))
}
