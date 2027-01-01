//nolint:testpackage // renders the unexported multi-select builders.
package initcli

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sukekyo26/cocoon/internal/aliasbundles"
	"github.com/sukekyo26/cocoon/internal/cli/formtest"
	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/i18n"
	"github.com/sukekyo26/cocoon/internal/packagecategories"
)

var debianImage, _ = config.FindImage("debian")

// formtest.Resize sends a terminal size to form and returns the form and its view without ANSI codes.
// formtest.FieldRows counts the rows of the focused field that start an option
// (a wrapped option adds rows without a mark) and the rows that are empty.
// formtest.OptionRows returns the option rows of the focused field, trailing spaces cut.
// formtest.FragmentRows counts the field rows below the first option that start no
// option: the pieces of an option row wrapped onto the next line.
// everyOther returns every other id, so a picker starts with options both chosen and not.
func everyOther(ids []string) []string {
	var picked []string
	for i, id := range ids {
		if i%2 == 0 {
			picked = append(picked, id)
		}
	}
	return picked
}

// TestMultiSelects_FitEveryWidth pins that FitMultiSelect sizes each picker
// to exactly its title, description and options, and draws each option on
// one row: too few rows hide the last options, too
// many leave empty rows inside the field, and a wrapped option pushes the
// cursor row out of the scroll. Chosen and unchosen options are drawn with
// different styles, so each picker is checked with none and half chosen. The
// plugin picker goes through the same wrapper with more options, so it
// samples every tenth width to keep the race run short.
func TestMultiSelects_FitEveryWidth(t *testing.T) {
	t.Parallel()
	plugins := loadPluginsForTest(t)
	aliasIDs := make([]string, len(aliasbundles.AliasBundles))
	for i, b := range aliasbundles.AliasBundles {
		aliasIDs[i] = b.ID
	}
	categoryIDs := make([]string, len(packagecategories.All))
	for i, c := range packagecategories.All {
		categoryIDs[i] = c.ID
	}
	pluginIDs := slices.Sorted(maps.Keys(plugins))
	for _, lang := range []i18n.Lang{i18n.LangEN, i18n.LangJA} {
		cat := i18n.New(lang)
		cases := []struct {
			name  string
			field func(*[]string) huh.Field
			ids   []string
			step  int
		}{
			{"alias", func(v *[]string) huh.Field { return aliasBundlesMultiSelect(cat, v) }, aliasIDs, 1},
			{"package_categories", func(v *[]string) huh.Field { return packageCategoriesMultiSelect(cat, debianImage, v) }, categoryIDs, 1},
			{"plugins", func(v *[]string) huh.Field { return pluginsMultiSelect(cat, plugins, debianImage, v) }, pluginIDs, 10},
		}
		for _, tc := range cases {
			for _, chosen := range []struct {
				name string
				ids  []string
			}{{"none_chosen", nil}, {"half_chosen", everyOther(tc.ids)}} {
				t.Run(string(lang)+"/"+tc.name+"/"+chosen.name, func(t *testing.T) {
					t.Parallel()
					if len(tc.ids) == 0 {
						t.Fatal("no options to check")
					}
					for width := 20; width <= 140; width += tc.step {
						target := slices.Clone(chosen.ids)
						form := huh.NewForm(huh.NewGroup(tc.field(&target)))
						form.Init()
						_, view := formtest.Resize(t, form, width)
						if options, blank := formtest.FieldRows(view); options != len(tc.ids) || blank != 0 {
							t.Fatalf("width %d: %d of %d options shown, %d empty rows:\n%s",
								width, options, len(tc.ids), blank, view)
						}
						if n := formtest.FragmentRows(view); n != 0 {
							t.Fatalf("width %d: %d option rows wrapped onto the next line:\n%s", width, n, view)
						}
					}
				})
			}
		}
	}
}

// TestFitMultiSelect_CutsOptionsAtTheEdge pins where an option is cut: the
// field is 30 columns, and the border, cursor and mark take 6 of them.
// TestFitMultiSelect_NarrowField pins the narrow end: below 20 columns no
// option row wraps onto the next line, and once the border, cursor and mark leave
// no room the option is drawn whole rather than cut to nothing.
// TestFitMultiSelect_FilterMatchesTheWholeOption pins that "/" matches the
// part of an option the cut hides, as the cut is only in the style.
func TestFitMultiSelect_FilterMatchesTheWholeOption(t *testing.T) {
	t.Parallel()
	const word = "ripgrep"
	var want int
	for _, c := range packagecategories.All {
		if strings.Contains(strings.ToLower(fmt.Sprintf("%s (%s)", c.Label, c.Description)), word) {
			want++
		}
	}
	if want == 0 {
		t.Fatalf("no package category mentions %q", word)
	}
	var target []string
	form := huh.NewForm(huh.NewGroup(packageCategoriesMultiSelect(i18n.New(i18n.LangEN), debianImage, &target)))
	form.Init()
	form, _ = formtest.Resize(t, form, 40)
	for _, r := range "/" + word {
		form = formtest.Press(t, form, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	rows := formtest.OptionRows(ansi.Strip(form.View()))
	if len(rows) != want {
		t.Fatalf("%d options left after /%s, want %d:\n%s", len(rows), word, want, strings.Join(rows, "\n"))
	}
	if !slices.ContainsFunc(rows, func(row string) bool { return !strings.Contains(row, word) }) {
		t.Fatalf("every row left shows %q, so the cut part is not checked:\n%s", word, strings.Join(rows, "\n"))
	}
}

// TestFitMultiSelect_CursorStaysPut pins that the cursor starts on the first
// option even when later options are chosen, and stays on its option across
// a resize.
func TestFitMultiSelect_CursorStaysPut(t *testing.T) {
	t.Parallel()
	cursorRow := func(view string) int {
		for i, row := range formtest.OptionRows(view) {
			if strings.HasPrefix(strings.TrimSpace(strings.TrimPrefix(row, "┃")), ">") {
				return i
			}
		}
		return -1
	}
	target := []string{packagecategories.All[2].ID, packagecategories.All[4].ID}
	form := huh.NewForm(huh.NewGroup(packageCategoriesMultiSelect(i18n.New(i18n.LangEN), debianImage, &target)))
	form.Init()
	form, view := formtest.Resize(t, form, 80)
	if got := cursorRow(view); got != 0 {
		t.Fatalf("cursor starts on option %d, want 0:\n%s", got, view)
	}
	for range 5 {
		form = formtest.Press(t, form, tea.KeyPressMsg{Code: tea.KeyDown})
	}
	_, view = formtest.Resize(t, form, 60)
	if got := cursorRow(view); got != 5 {
		t.Fatalf("cursor on option %d after a resize, want 5:\n%s", got, view)
	}
}

// TestFitMultiSelect_AccessibleKeepsOptionsWhole pins that the accessible
// prompt (TERM=dumb) prints a chosen option whole: it lists one option per
// line in its own style and draws no screen to fit.
// TestHuhMultiSelect_StillWrapsOptions fails once huh fits an option row
// wider than the field on one row; FitMultiSelect then no longer needs to cut.
// TestFitMultiSelect_FilterLineAsHuhDrawsIt pins that the field's own theme
// leaves the "/" filter line drawn as on a MultiSelect without a theme.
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
		form, view = formtest.Resize(t, form, width)
		if options, blank := formtest.FieldRows(view); options != len(aliasbundles.AliasBundles) || blank != 0 {
			t.Fatalf("after resizing to width %d: %d of %d options shown, %d empty rows:\n%s",
				width, options, len(aliasbundles.AliasBundles), blank, view)
		}
	}
}

// TestHuhMultiSelect_StillHidesOptions fails once huh shows every option of
// a MultiSelect without a height; FitMultiSelect is then no longer needed.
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
	_, view := formtest.Resize(t, form, 120)
	if shown, _ := formtest.FieldRows(view); shown == len(options) {
		t.Fatalf("huh now shows every option of a MultiSelect without a height; remove FitMultiSelect:\n%s", view)
	}
}
