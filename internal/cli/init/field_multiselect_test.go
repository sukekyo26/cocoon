//nolint:testpackage // renders the unexported multi-select builders.
package initcli

import (
	"bytes"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sukekyo26/cocoon/internal/aliasbundles"
	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/i18n"
	"github.com/sukekyo26/cocoon/internal/packagecategories"
)

var debianImage, _ = config.FindImage("debian")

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

func pressKey(t *testing.T, form *huh.Form, key tea.KeyPressMsg) *huh.Form {
	t.Helper()
	model, _ := form.Update(key)
	pressed, ok := model.(*huh.Form)
	if !ok {
		t.Fatalf("Update returned %T, want *huh.Form", model)
	}
	return pressed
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

// optionRows returns the option rows of the focused field, trailing spaces cut.
func optionRows(view string) []string {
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

// fragmentRows counts the field rows below the first option that start no
// option: the pieces of an option row wrapped onto the next line.
func fragmentRows(view string) int {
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

// TestMultiSelects_FitEveryWidth pins that fitMultiSelect sizes each picker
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
						_, view := resizeForm(t, form, width)
						if options, blank := fieldRows(view); options != len(tc.ids) || blank != 0 {
							t.Fatalf("width %d: %d of %d options shown, %d empty rows:\n%s",
								width, options, len(tc.ids), blank, view)
						}
						if n := fragmentRows(view); n != 0 {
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
			form := huh.NewForm(huh.NewGroup(newFitMultiSelect("Pick", "", options, &target)))
			form.Init()
			_, view := resizeForm(t, form, width)
			rows := optionRows(view)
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

// TestFitMultiSelect_NarrowField pins the narrow end: below 20 columns no
// option row wraps onto the next line, and once the border, cursor and mark leave
// no room the option is drawn whole rather than cut to nothing.
func TestFitMultiSelect_NarrowField(t *testing.T) {
	t.Parallel()
	key := "General utilities (tree, less, rsync)"
	for width := 10; width < 20; width++ {
		var target []string
		form := huh.NewForm(huh.NewGroup(newFitMultiSelect("Pick", "", []huh.Option[string]{huh.NewOption(key, "k")}, &target)))
		form.Init()
		_, view := resizeForm(t, form, width)
		if n := fragmentRows(view); n != 0 {
			t.Fatalf("width %d: the option row wrapped onto %d more lines:\n%s", width, n, view)
		}
	}
	for _, width := range []int{0, 5, 6} {
		var target []string
		f := newFitMultiSelect("Pick", "", []huh.Option[string]{huh.NewOption(key, "k")}, &target)
		f.WithWidth(width)
		if got := f.theme(true).Focused.UnselectedOption.Render(key); !strings.Contains(got, key) {
			t.Fatalf("width %d: option drawn as %q, want it whole", width, got)
		}
	}
}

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
	form, _ = resizeForm(t, form, 40)
	for _, r := range "/" + word {
		form = pressKey(t, form, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	rows := optionRows(ansi.Strip(form.View()))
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
		for i, row := range optionRows(view) {
			if strings.HasPrefix(strings.TrimSpace(strings.TrimPrefix(row, "┃")), ">") {
				return i
			}
		}
		return -1
	}
	target := []string{packagecategories.All[2].ID, packagecategories.All[4].ID}
	form := huh.NewForm(huh.NewGroup(packageCategoriesMultiSelect(i18n.New(i18n.LangEN), debianImage, &target)))
	form.Init()
	form, view := resizeForm(t, form, 80)
	if got := cursorRow(view); got != 0 {
		t.Fatalf("cursor starts on option %d, want 0:\n%s", got, view)
	}
	for range 5 {
		form = pressKey(t, form, tea.KeyPressMsg{Code: tea.KeyDown})
	}
	_, view = resizeForm(t, form, 60)
	if got := cursorRow(view); got != 5 {
		t.Fatalf("cursor on option %d after a resize, want 5:\n%s", got, view)
	}
}

// TestFitMultiSelect_AccessibleKeepsOptionsWhole pins that the accessible
// prompt (TERM=dumb) prints a chosen option whole: it lists one option per
// line in its own style and draws no screen to fit.
func TestFitMultiSelect_AccessibleKeepsOptionsWhole(t *testing.T) {
	t.Parallel()
	key := "General utilities (tree, less, rsync, file, bc, wget, gettext-base, uuid-runtime)"
	target := []string{"k"}
	field := newFitMultiSelect("Pick", "", []huh.Option[string]{huh.NewOption(key, "k")}, &target)
	var out bytes.Buffer
	form := clihelpers.FitToTerminal(huh.NewForm(huh.NewGroup(field))).
		WithAccessible(true).WithWidth(40).WithInput(strings.NewReader("0\n")).WithOutput(&out)
	if err := form.Run(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got := ansi.Strip(out.String()); !strings.Contains(got, key) || strings.Contains(got, "…") {
		t.Fatalf("accessible prompt printed, want %q whole:\n%s", key, got)
	}
}

// TestHuhMultiSelect_StillWrapsOptions fails once huh fits an option row
// wider than the field on one row; fitMultiSelect then no longer needs to cut.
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
	_, view := resizeForm(t, form, 40)
	if fragmentRows(view) == 0 {
		t.Fatalf("huh now draws a long MultiSelect option on one row; stop cutting it in fitMultiSelect:\n%s", view)
	}
}

// TestFitMultiSelect_FilterLineAsHuhDrawsIt pins that the field's own theme
// leaves the "/" filter line drawn as on a MultiSelect without a theme.
func TestFitMultiSelect_FilterLineAsHuhDrawsIt(t *testing.T) {
	t.Parallel()
	options := []huh.Option[string]{huh.NewOption("git", "git"), huh.NewOption("docker", "docker")}
	filterLine := func(field huh.Field) string {
		form := huh.NewForm(huh.NewGroup(field))
		form.Init()
		form, _ = resizeForm(t, form, 80)
		for _, r := range "/g" {
			form = pressKey(t, form, tea.KeyPressMsg{Code: r, Text: string(r)})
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
	got := filterLine(newFitMultiSelect("Pick", "", options, &fitTarget))
	if got != want {
		t.Fatalf("filter line = %q, want %q as huh draws it", got, want)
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
