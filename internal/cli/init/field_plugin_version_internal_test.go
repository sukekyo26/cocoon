package initcli

import (
	"testing"

	"charm.land/huh/v2"

	"github.com/sukekyo26/cocoon/internal/i18n"
)

// typePrompt returns a form runner that types s into the select-or-input
// field it is handed, as a user would on the manual-input row.
func typePrompt(t *testing.T, s string) func(huh.Field) error {
	t.Helper()
	return func(f huh.Field) error {
		sf, ok := f.(*selectOrInputField)
		if !ok {
			t.Fatalf("field is %T, want *selectOrInputField", f)
		}
		*sf.target = s
		return nil
	}
}

// TestPromptOnePluginVersion_LatestIsUnpinned pins that the word latest typed
// in any case (or the LATEST row) leaves the plugin unpinned (""), so its
// enable element is written as the bare id, and that a version is returned
// as typed (trimmed).
//
//nolint:paralleltest // withFakePrompt swaps the shared runSingleFieldForm seam.
func TestPromptOnePluginVersion_LatestIsUnpinned(t *testing.T) {
	cat := i18n.New(i18n.LangEN)
	for in, want := range map[string]string{
		"latest": "", "Latest": "", " LATEST ": "", pluginVersionLatestSentinel: "",
		"1.23.4": "1.23.4", " v1.2.3 ": "v1.2.3",
	} {
		withFakePrompt(t, typePrompt(t, in))
		got, err := promptOnePluginVersion(cat, "go", "")
		if err != nil {
			t.Fatalf("%q: %v", in, err)
		}
		if got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}
