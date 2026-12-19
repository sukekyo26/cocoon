package initcli

import (
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
)

// fitMultiSelect sizes a huh.MultiSelect so every option row stays visible.
// huh v2.0.3 sizes the options viewport, when no height is set, as the
// options' line count minus the title and description lines, so a short
// list under a wrapped description shows no options at all. WithWidth sets
// the full height instead; a terminal shorter than that still shrinks it
// through Group.WithHeight.
// Remove this wrapper once huh sizes the viewport itself
// (TestHuhMultiSelect_StillHidesOptions fails then).
type fitMultiSelect struct {
	*huh.MultiSelect[string]
	title, description string
	options            int
}

func newFitMultiSelect(title, description string, options []huh.Option[string], target *[]string) *fitMultiSelect {
	return &fitMultiSelect{
		MultiSelect: huh.NewMultiSelect[string]().
			Title(title).
			Description(description).
			Options(options...).
			Value(target),
		title:       title,
		description: description,
		options:     len(options),
	}
}

// Update keeps the wrapper in the group: huh's Group swaps a field for what
// its Update returns, and MultiSelect returns itself, which would drop
// WithWidth on the next resize.
func (f *fitMultiSelect) Update(msg tea.Msg) (huh.Model, tea.Cmd) {
	_, cmd := f.MultiSelect.Update(msg)
	return f, cmd
}

// WithWidth mirrors huh's own title and description wrapping to size the field.
func (f *fitMultiSelect) WithWidth(width int) huh.Field {
	f.MultiSelect.WithWidth(width)
	if width <= 0 {
		return f
	}
	// LIMIT: measures with ThemeCharm, the theme huh falls back to; set a theme on the Form and this must use it too.
	// LIMIT: counts one line per option; an option row wider than the field wraps when huh renders it, so the
	// field grows past this height and, on a short terminal, the cursor row can leave the screen.
	styles := huh.ThemeCharm(true).Focused
	limit := width - styles.Base.GetHorizontalFrameSize()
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
