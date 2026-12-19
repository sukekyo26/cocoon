//nolint:testpackage // renders the unexported multi-select builders.
package initcli

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sukekyo26/cocoon/internal/aliasbundles"
	"github.com/sukekyo26/cocoon/internal/aptcategories"
	"github.com/sukekyo26/cocoon/internal/i18n"
)

// tallTerminal is taller than any picker, so huh never shrinks the field to fit the terminal.
const tallTerminal = 1 << 15

// resizeForm sends a terminal size to form and returns the form and its view without ANSI codes.
func resizeForm(t *testing.T, form *huh.Form, width int) (*huh.Form, string) {
	t.Helper()
	model, _ := form.Update(tea.WindowSizeMsg{Width: width, Height: tallTerminal})
	resized, ok := model.(*huh.Form)
	if !ok {
		t.Fatalf("Update returned %T, want *huh.Form", model)
	}
	return resized, ansi.Strip(resized.View())
}

// fieldRows counts the rows of the focused field that start an option
// (a wrapped option adds rows without a mark) and the rows that are empty.
func fieldRows(view string) (options, blank int) {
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

// TestMultiSelects_FitEveryWidth pins that fitMultiSelect sizes each picker
// to exactly its title, description and options: too few rows hide the last
// options, too many leave empty rows inside the field. The plugin picker goes
// through the same wrapper with more options, so it samples every tenth
// width to keep the race run short.
func TestMultiSelects_FitEveryWidth(t *testing.T) {
	t.Parallel()
	plugins := loadPluginsForTest(t)
	for _, lang := range []i18n.Lang{i18n.LangEN, i18n.LangJA} {
		cat := i18n.New(lang)
		cases := []struct {
			name    string
			field   func(*[]string) huh.Field
			options int
			step    int
		}{
			{"alias", func(v *[]string) huh.Field { return aliasBundlesMultiSelect(cat, v) }, len(aliasbundles.AliasBundles), 1},
			{"apt", func(v *[]string) huh.Field { return aptMultiSelect(cat, v) }, len(aptcategories.AptCategories), 1},
			{"plugins", func(v *[]string) huh.Field { return pluginsMultiSelect(cat, plugins, "", v) }, len(plugins), 10},
		}
		for _, tc := range cases {
			t.Run(string(lang)+"/"+tc.name, func(t *testing.T) {
				t.Parallel()
				if tc.options == 0 {
					t.Fatal("no options to check")
				}
				for width := 20; width <= 140; width += tc.step {
					var target []string
					form := huh.NewForm(huh.NewGroup(tc.field(&target)))
					form.Init()
					_, view := resizeForm(t, form, width)
					if options, blank := fieldRows(view); options != tc.options || blank != 0 {
						t.Fatalf("width %d: %d of %d options shown, %d empty rows:\n%s",
							width, options, tc.options, blank, view)
					}
				}
			})
		}
	}
}

// TestFitMultiSelect_FitsAcrossResizes pins that the wrapper stays in the
// form after Update and sizes the field again on every resize, both when the
// description wraps onto more lines and when it unwraps.
func TestFitMultiSelect_FitsAcrossResizes(t *testing.T) {
	t.Parallel()
	cat := i18n.New(i18n.LangJA)
	var target []string
	form := huh.NewForm(huh.NewGroup(aliasBundlesMultiSelect(cat, &target)))
	form.Init()
	for _, width := range []int{120, 40, 30, 120} {
		var view string
		form, view = resizeForm(t, form, width)
		if options, blank := fieldRows(view); options != len(aliasbundles.AliasBundles) || blank != 0 {
			t.Fatalf("after resizing to width %d: %d of %d options shown, %d empty rows:\n%s",
				width, options, len(aliasbundles.AliasBundles), blank, view)
		}
	}
}

// TestHuhMultiSelect_StillHidesOptions fails once huh shows every option of
// a MultiSelect without a height; fitMultiSelect is then no longer needed.
func TestHuhMultiSelect_StillHidesOptions(t *testing.T) {
	t.Parallel()
	cat := i18n.New(i18n.LangEN)
	options := make([]huh.Option[string], 0, len(aliasbundles.AliasBundles))
	for _, b := range aliasbundles.AliasBundles {
		options = append(options, huh.NewOption(b.Label, b.ID))
	}
	var target []string
	field := huh.NewMultiSelect[string]().
		Title(cat.Msg("init_prompt_alias_bundles")).
		Description(cat.Msg("init_desc_alias_bundles")).
		Options(options...).
		Value(&target)
	form := huh.NewForm(huh.NewGroup(field))
	form.Init()
	_, view := resizeForm(t, form, 120)
	if shown, _ := fieldRows(view); shown == len(options) {
		t.Fatalf("huh now shows every option of a MultiSelect without a height; remove fitMultiSelect:\n%s", view)
	}
}
