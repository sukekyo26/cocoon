package gencli_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	gencli "github.com/sukekyo26/cocoon/internal/cli/gen"
)

// TestGen_StopsOnNameCase pins that a config table spelled in another case
// stops gen as a config error naming the fix, before anything is written.
//
//nolint:paralleltest // t.Setenv / t.Chdir.
func TestGen_StopsOnNameCase(t *testing.T) {
	work := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	pinEnglish(t)
	t.Chdir(work)
	ws := strings.Replace(minimalWorkspaceTOML, "[container]", "[CONTAINER]", 1)
	if err := os.WriteFile(filepath.Join(work, "workspace.toml"), []byte(ws), 0o600); err != nil {
		t.Fatalf("write workspace.toml: %v", err)
	}
	var stdout, stderr bytes.Buffer
	err := gencli.NewCommand(&stdout, &stderr).Execute()
	if !errors.Is(err, clihelpers.ErrFailure) || errors.Is(err, clihelpers.ErrUsage) {
		t.Fatalf("err = %v, want ErrFailure (a config error, exit 1)", err)
	}
	if want := "unknown field; names are case-sensitive: write \"container\""; !strings.Contains(err.Error(), want) {
		t.Errorf("err = %q, want it to contain %q", err, want)
	}
	if _, statErr := os.Stat(filepath.Join(work, ".devcontainer")); !os.IsNotExist(statErr) {
		t.Errorf(".devcontainer/ must not be written, stat err = %v", statErr)
	}
}
