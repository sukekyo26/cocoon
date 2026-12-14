package plugincli_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/i18n"
	"github.com/sukekyo26/cocoon/internal/plugin"
)

// TestScaffoldValidationFailureIsLocalized pins that the decode error of the
// re-loaded plugin.toml, wrapped as scaffold wraps it, renders in the user's
// language. A scaffold template that decodes badly cannot be reached from the
// CLI, so the wrap is built here as scaffold.go builds it.
func TestScaffoldValidationFailureIsLocalized(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "plugin.toml")
	if err := os.WriteFile(path, []byte("[metadata]\nbogus = 1\n"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	_, lerr := plugin.Load(path)
	if lerr == nil {
		t.Fatal("plugin.Load accepted an unknown key")
	}
	err := clihelpers.FailureWrap(lerr, "plugin_scaffold_validation_failed")
	var loc i18n.Localizer
	if !errors.As(err, &loc) {
		t.Fatalf("err = %T, want an i18n.Localizer", err)
	}
	got := loc.Localize(i18n.New(i18n.LangJA))
	for _, want := range []string{"生成された plugin.toml が strict 検証に失敗", "~~~~~ このキーは使えません"} {
		if !strings.Contains(got, want) {
			t.Errorf("ja = %q, want it to contain %q", got, want)
		}
	}
}
