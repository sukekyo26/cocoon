package clihelpers

import (
	"os"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/charmbracelet/x/ansi"
)

// FitToTerminal keeps the top line of form, its title, on screen when the
// form is just taller than the terminal. huh v2.0.3 leaves the blank line
// above the help out of a Group's height, so a field shrunk to the terminal
// draws one line too many and bubbletea drops the top line. Remove this once
// huh counts that line (TestHuhForm_StillOverflowsTerminal fails then).
// It replaces the program options set on form before it, so set the output
// or input (Form.WithOutput, Form.WithInput) after calling it.
func FitToTerminal(form *huh.Form) *huh.Form {
	fitted, _ := applyFitLayout(form)
	return fitted
}

func applyFitLayout(form *huh.Form) (*huh.Form, *fitLayout) {
	l := &fitLayout{height: 0}
	// WithProgramOptions replaces huh's own options, which only send the output to stderr.
	return form.WithLayout(l).WithProgramOptions(tea.WithOutput(os.Stderr), tea.WithFilter(l.observe)), l
}

// fitLayout is huh's default layout with one blank line dropped from a view
// taller than the terminal. bubbletea calls observe and View from the same
// event loop, so height needs no lock.
type fitLayout struct{ height int }

func (l *fitLayout) View(f *huh.Form) string {
	return dropBlankLine(huh.LayoutDefault.View(f), l.height)
}

func (*fitLayout) GroupWidth(f *huh.Form, g *huh.Group, w int) int {
	return huh.LayoutDefault.GroupWidth(f, g, w)
}

// observe records the terminal height and passes every message on as it is:
// a filter that changed the size would change the height bubbletea draws in too.
func (l *fitLayout) observe(_ tea.Model, msg tea.Msg) tea.Msg {
	if ws, ok := msg.(tea.WindowSizeMsg); ok {
		l.height = ws.Height
	}
	return msg
}

// dropBlankLine removes the lowest blank line of a view taller than height,
// and leaves every other view, or a height not known yet (0), as it is.
func dropBlankLine(view string, height int) string {
	if height <= 0 {
		return view
	}
	lines := strings.Split(view, "\n")
	if len(lines) <= height {
		return view
	}
	for i, line := range slices.Backward(lines) {
		if strings.TrimSpace(ansi.Strip(line)) == "" {
			return strings.Join(append(lines[:i:i], lines[i+1:]...), "\n")
		}
	}
	return view
}
