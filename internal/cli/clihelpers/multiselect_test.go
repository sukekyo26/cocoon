//nolint:testpackage // reads the unexported theme.
package clihelpers

import (
	"bytes"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sukekyo26/cocoon/internal/cli/formtest"
)

func TestFitMultiSelect_CutsOptionsAtTheEdge(t *testing.T) {
	t.Parallel()
	const width = 30
	cases := []struct {
		name     string
		key      string
		wantRow  string // the row after the mark
		rowWidth int
	}{
		{"fits_exactly", strings.Repeat("a", 24), strings.Repeat("a", 24), width},
		{"one_column_over", strings.Repeat("a", 25), strings.Repeat("a", 23) + "…", width},
		{"wide_rune_on_the_edge", strings.Repeat("a", 22) + "あb", strings.Repeat("a", 22) + "…", width - 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			target := []string{"chosen"}
			options := []huh.Option[string]{huh.NewOption(tc.key, "unchosen"), huh.NewOption(tc.key, "chosen")}
			form := huh.NewForm(huh.NewGroup(NewFitMultiSelect("Pick", "", options, &target)))
			form.Init()
			_, view := formtest.Resize(t, form, width)
			rows := formtest.OptionRows(view)
			if len(rows) != len(options) {
				t.Fatalf("%d option rows, want %d:\n%s", len(rows), len(options), view)
			}
			for _, row := range rows {
				if !strings.HasSuffix(row, " "+tc.wantRow) || ansi.StringWidth(row) != tc.rowWidth {
					t.Fatalf("row %q (%d columns), want it to end in %q at %d columns",
						row, ansi.StringWidth(row), tc.wantRow, tc.rowWidth)
				}
			}
		})
	}
}

func TestFitMultiSelect_NarrowField(t *testing.T) {
	t.Parallel()
	key := "General utilities (tree, less, rsync)"
	for width := 10; width < 20; width++ {
		var target []string
		form := huh.NewForm(huh.NewGroup(NewFitMultiSelect("Pick", "", []huh.Option[string]{huh.NewOption(key, "k")}, &target)))
		form.Init()
		_, view := formtest.Resize(t, form, width)
		if n := formtest.FragmentRows(view); n != 0 {
			t.Fatalf("width %d: the option row wrapped onto %d more lines:\n%s", width, n, view)
		}
	}
	for _, width := range []int{0, 5, 6} {
		var target []string
		f := NewFitMultiSelect("Pick", "", []huh.Option[string]{huh.NewOption(key, "k")}, &target)
		f.WithWidth(width)
		if got := f.theme(true).Focused.UnselectedOption.Render(key); !strings.Contains(got, key) {
			t.Fatalf("width %d: option drawn as %q, want it whole", width, got)
		}
	}
}

func TestFitMultiSelect_AccessibleKeepsOptionsWhole(t *testing.T) {
	t.Parallel()
	key := "General utilities (tree, less, rsync, file, bc, wget, gettext-base, uuid-runtime)"
	target := []string{"k"}
	field := NewFitMultiSelect("Pick", "", []huh.Option[string]{huh.NewOption(key, "k")}, &target)
	var out bytes.Buffer
	form := FitToTerminal(huh.NewForm(huh.NewGroup(field))).
		WithAccessible(true).WithWidth(40).WithInput(strings.NewReader("0\n")).WithOutput(&out)
	if err := form.Run(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got := ansi.Strip(out.String()); !strings.Contains(got, key) || strings.Contains(got, "…") {
		t.Fatalf("accessible prompt printed, want %q whole:\n%s", key, got)
	}
}

func TestHuhMultiSelect_StillWrapsOptions(t *testing.T) {
	t.Parallel()
	var target []string
	field := huh.NewMultiSelect[string]().
		Title("Pick").
		Options(huh.NewOption(strings.Repeat("long option ", 10), "k")).
		Value(&target).
		Height(10)
	form := huh.NewForm(huh.NewGroup(field))
	form.Init()
	_, view := formtest.Resize(t, form, 40)
	if formtest.FragmentRows(view) == 0 {
		t.Fatalf("huh now draws a long MultiSelect option on one row; stop cutting it in FitMultiSelect:\n%s", view)
	}
}

func TestFitMultiSelect_FilterLineAsHuhDrawsIt(t *testing.T) {
	t.Parallel()
	options := []huh.Option[string]{huh.NewOption("git", "git"), huh.NewOption("docker", "docker")}
	filterLine := func(field huh.Field) string {
		form := huh.NewForm(huh.NewGroup(field))
		form.Init()
		form, _ = formtest.Resize(t, form, 80)
		for _, r := range "/g" {
			form = formtest.Press(t, form, tea.KeyPressMsg{Code: r, Text: string(r)})
		}
		for line := range strings.SplitSeq(form.View(), "\n") {
			if strings.Contains(ansi.Strip(line), "/") {
				return line
			}
		}
		t.Fatalf("no filter line in:\n%s", form.View())
		return ""
	}
	var plainTarget, fitTarget []string
	want := filterLine(huh.NewMultiSelect[string]().Title("Pick").Options(options...).Value(&plainTarget))
	got := filterLine(NewFitMultiSelect("Pick", "", options, &fitTarget))
	if got != want {
		t.Fatalf("filter line = %q, want %q as huh draws it", got, want)
	}
}
