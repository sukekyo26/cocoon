//nolint:testpackage // drives the unexported layout and filter of FitToTerminal.
package clihelpers

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/charmbracelet/x/ansi"
)

const overflowTitle = "Pick one"

// overflowForm is a select with more options than an 80x24 terminal holds,
// so huh shrinks its Group to the terminal.
func overflowForm() *huh.Form {
	options := make([]huh.Option[string], 40)
	for i := range options {
		options[i] = huh.NewOption(fmt.Sprintf("option %d", i), strconv.Itoa(i))
	}
	var target string
	return huh.NewForm(huh.NewGroup(huh.NewSelect[string]().Title(overflowTitle).Options(options...).Value(&target)))
}

func sizedView(t *testing.T, form *huh.Form, size tea.WindowSizeMsg) []string {
	t.Helper()
	form.Init()
	model, _ := form.Update(size)
	resized, ok := model.(*huh.Form)
	if !ok {
		t.Fatalf("Update returned %T, want *huh.Form", model)
	}
	return strings.Split(ansi.Strip(resized.View()), "\n")
}

// TestHuhForm_StillOverflowsTerminal fails once huh fits a shrunk Group into
// the terminal by itself; FitToTerminal is then no longer needed.
func TestHuhForm_StillOverflowsTerminal(t *testing.T) {
	t.Parallel()
	size := tea.WindowSizeMsg{Width: 80, Height: 24}
	if lines := sizedView(t, overflowForm(), size); len(lines) <= size.Height {
		t.Fatalf("huh now draws %d lines in a %d-line terminal; remove FitToTerminal:\n%s",
			len(lines), size.Height, strings.Join(lines, "\n"))
	}
}

func TestFitToTerminal_KeepsTitleOnScreen(t *testing.T) {
	t.Parallel()
	size := tea.WindowSizeMsg{Width: 80, Height: 24}
	form, l := applyFitLayout(overflowForm())
	l.observe(nil, size)
	lines := sizedView(t, form, size)
	if len(lines) > size.Height || !strings.Contains(lines[0], overflowTitle) {
		t.Fatalf("drew %d lines in a %d-line terminal, first %q; want the title first:\n%s",
			len(lines), size.Height, lines[0], strings.Join(lines, "\n"))
	}
}

func TestDropBlankLine(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		view   string
		height int
		want   string
	}{
		{"fits", "title\n\nhelp", 3, "title\n\nhelp"},
		{"one_over_drops_lowest_blank", "title\n\nfield\n \x1b[0m \nhelp", 4, "title\n\nfield\nhelp"},
		{"two_over_drops_one", "title\n\nfield\n\nhelp", 3, "title\n\nfield\nhelp"},
		{"no_blank_line", "title\nfield\nhelp", 2, "title\nfield\nhelp"},
		{"height_unknown", "title\n\nhelp", 0, "title\n\nhelp"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := dropBlankLine(tc.view, tc.height); got != tc.want {
				t.Fatalf("dropBlankLine(%q, %d) = %q, want %q", tc.view, tc.height, got, tc.want)
			}
		})
	}
}

// TestFitLayout_ObservePassesMessagesOn pins that the filter only records the
// height: a changed size would shrink the screen bubbletea draws as well.
func TestFitLayout_ObservePassesMessagesOn(t *testing.T) {
	t.Parallel()
	var l fitLayout
	size := tea.WindowSizeMsg{Width: 80, Height: 24}
	if got := l.observe(nil, size); got != size {
		t.Fatalf("observe(%v) = %v, want it unchanged", size, got)
	}
	key := tea.KeyPressMsg{Code: tea.KeyDown}
	if got := l.observe(nil, key); got != key {
		t.Fatalf("observe(%v) = %v, want it unchanged", key, got)
	}
	if l.height != size.Height {
		t.Fatalf("height = %d, want %d", l.height, size.Height)
	}
}
