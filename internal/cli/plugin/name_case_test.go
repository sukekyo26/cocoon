package plugincli_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
)

// TestPluginShow_StopsOnNameCase pins that plugin show refuses a project
// plugin.toml whose [install.env] is spelled [install.ENV].
//
//nolint:paralleltest // t.Chdir mutates process cwd.
func TestPluginShow_StopsOnNameCase(t *testing.T) {
	withIsolatedHome(t)
	work := t.TempDir()
	seedWorkspace(t, work, "[plugins]\nenable = []\n")
	dir := filepath.Join(work, ".cocoon", "plugins", "go")
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // under t.TempDir
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.toml"), []byte(linkedPluginTOML+"\n[install.ENV]\nX = \"2\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(work)
	out, err := runPluginCmd(t, "show", "go")
	if !errors.Is(err, clihelpers.ErrFailure) {
		t.Fatalf("err = %v, want ErrFailure\n%s", err, out)
	}
	if want := "names are case-sensitive: write \"env\""; !strings.Contains(err.Error(), want) {
		t.Errorf("err = %q, want it to contain %q", err, want)
	}
}

// TestPin_WriteRefusesNameCase pins that pin --write checks the config file
// before writing: [Plugins] gets gen's error and the file stays unchanged.
//
//nolint:paralleltest // t.Chdir mutates process cwd.
func TestPin_WriteRefusesNameCase(t *testing.T) {
	withIsolatedHome(t)
	dir := t.TempDir()
	original := "[Plugins]\nenable = [\"go\"]\n"
	path := seedWorkspace(t, dir, original)
	t.Chdir(dir)

	_, stderr, err := runPinCmd(t, "go", "1.23.4", "--write")
	if !errors.Is(err, clihelpers.ErrFailure) {
		t.Fatalf("err = %v, want ErrFailure\nstderr: %s", err, stderr)
	}
	if want := "names are case-sensitive: write \"plugins\""; !strings.Contains(err.Error(), want) {
		t.Errorf("err = %q, want it to contain %q", err, want)
	}
	got, rerr := os.ReadFile(path) //nolint:gosec // tmp under t.TempDir
	if rerr != nil {
		t.Fatalf("read: %v", rerr)
	}
	if string(got) != original {
		t.Errorf("config file modified despite refusal:\n%s", got)
	}
}
