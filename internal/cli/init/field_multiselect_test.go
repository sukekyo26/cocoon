//nolint:testpackage // renders the unexported multi-select builders.
package initcli

import (
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"

	"github.com/sukekyo26/cocoon/internal/aliasbundles"
	"github.com/sukekyo26/cocoon/internal/aptcategories"
	"github.com/sukekyo26/cocoon/internal/i18n"
)

// TestMultiSelects_ShowEveryOption pins the fitMultiSelect workaround: huh
// v2.0.3 alone shows no option of the alias-bundle picker, whose description
// wraps to as many lines as it has options.
func TestMultiSelects_ShowEveryOption(t *testing.T) {
	t.Parallel()
	for _, lang := range []i18n.Lang{i18n.LangEN, i18n.LangJA} {
		cat := i18n.New(lang)
		aliasLabels := make([]string, 0, len(aliasbundles.AliasBundles))
		aptLabels := make([]string, 0, len(aptcategories.AptCategories))
		for _, b := range aliasbundles.AliasBundles {
			aliasLabels = append(aliasLabels, b.Label)
		}
		for _, c := range aptcategories.AptCategories {
			aptLabels = append(aptLabels, c.Label)
		}
		cases := []struct {
			name   string
			field  func(*[]string) huh.Field
			labels []string
		}{
			{"alias", func(v *[]string) huh.Field { return aliasBundlesMultiSelect(cat, v) }, aliasLabels},
			{"apt", func(v *[]string) huh.Field { return aptMultiSelect(cat, v) }, aptLabels},
		}
		for _, tc := range cases {
			for _, width := range []int{120, 60, 40} {
				t.Run(string(lang)+"/"+tc.name+"/"+strconv.Itoa(width), func(t *testing.T) {
					t.Parallel()
					if len(tc.labels) == 0 {
						t.Fatal("no options to check")
					}
					var target []string
					form := huh.NewForm(huh.NewGroup(tc.field(&target)))
					form.Init()
					model, _ := form.Update(tea.WindowSizeMsg{Width: width, Height: 100})
					rendered, ok := model.(*huh.Form)
					if !ok {
						t.Fatalf("Update returned %T, want *huh.Form", model)
					}
					view := rendered.View()
					for _, label := range tc.labels {
						if !strings.Contains(view, label) {
							t.Errorf("option %q not shown at width %d:\n%s", label, width, view)
						}
					}
				})
			}
		}
	}
}

// TestFitMultiSelect_KeepsEveryOptionAcrossResizes pins that the wrapper stays
// in the form after Update: narrowing the terminal wraps the description onto
// more lines, and only the wrapper grows the field to keep the options shown.
func TestFitMultiSelect_KeepsEveryOptionAcrossResizes(t *testing.T) {
	t.Parallel()
	cat := i18n.New(i18n.LangJA)
	var target []string
	form := huh.NewForm(huh.NewGroup(aliasBundlesMultiSelect(cat, &target)))
	form.Init()
	for _, width := range []int{120, 40, 30} {
		model, _ := form.Update(tea.WindowSizeMsg{Width: width, Height: 100})
		rendered, ok := model.(*huh.Form)
		if !ok {
			t.Fatalf("Update returned %T, want *huh.Form", model)
		}
		form = rendered
		view := form.View()
		for _, b := range aliasbundles.AliasBundles {
			if !strings.Contains(view, b.Label) {
				t.Errorf("option %q not shown after resizing to width %d:\n%s", b.Label, width, view)
			}
		}
	}
}
