// Package formtest drives the forms of the prompts in tests, without a terminal.
package formtest

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/charmbracelet/x/ansi"
)

// TallTerminal is taller than any picker, so huh never shrinks the field to fit the terminal.
const TallTerminal = 1 << 15

func Resize(t *testing.T, form *huh.Form, width int) (*huh.Form, string) {
	t.Helper()
	model, _ := form.Update(tea.WindowSizeMsg{Width: width, Height: TallTerminal})
	resized, ok := model.(*huh.Form)
	if !ok {
		t.Fatalf("Update returned %T, want *huh.Form", model)
	}
	return resized, ansi.Strip(resized.View())
}

// Press sends one key to form.
func Press(t *testing.T, form *huh.Form, key tea.KeyPressMsg) *huh.Form {
	t.Helper()
	model, _ := form.Update(key)
	pressed, ok := model.(*huh.Form)
	if !ok {
		t.Fatalf("Update returned %T, want *huh.Form", model)
	}
	return pressed
}

func FieldRows(view string) (options, blank int) {
	for line := range strings.SplitSeq(view, "\n") {
		rest, ok := strings.CutPrefix(line, "┃")
		if !ok {
			continue
		}
		rest = strings.TrimSpace(rest)
		if rest == "" {
			blank++
			continue
		}
		rest = strings.TrimSpace(strings.TrimPrefix(rest, ">"))
		if strings.HasPrefix(rest, "•") || strings.HasPrefix(rest, "✓") {
			options++
		}
	}
	return options, blank
}

func OptionRows(view string) []string {
	var rows []string
	for line := range strings.SplitSeq(view, "\n") {
		rest, ok := strings.CutPrefix(line, "┃")
		if !ok {
			continue
		}
		rest = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(rest), ">"))
		if strings.HasPrefix(rest, "•") || strings.HasPrefix(rest, "✓") {
			rows = append(rows, strings.TrimRight(line, " "))
		}
	}
	return rows
}

func FragmentRows(view string) int {
	fragments, seen := 0, false
	for line := range strings.SplitSeq(view, "\n") {
		rest, ok := strings.CutPrefix(line, "┃")
		if !ok || strings.TrimSpace(rest) == "" {
			continue
		}
		rest = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(rest), ">"))
		switch {
		case strings.HasPrefix(rest, "•") || strings.HasPrefix(rest, "✓"):
			seen = true
		case seen:
			fragments++
		}
	}
	return fragments
}
