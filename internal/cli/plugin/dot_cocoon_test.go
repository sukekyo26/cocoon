package plugincli_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/fsx/fsxtest"
)

// TestPluginList_DotCocoonConfigReadsRootLayer pins that with the config in
// <root>/.cocoon/, the project layer is <root>/.cocoon/plugins (not
// <root>/.cocoon/.cocoon/plugins), from <root>, from inside .cocoon/ and from
// .COCOON where the file system says it is .cocoon.
func TestPluginList_DotCocoonConfigReadsRootLayer(t *testing.T) {
	for _, cwd := range []string{".", ".cocoon", ".COCOON"} {
		t.Run(cwd, func(t *testing.T) {
			withIsolatedHome(t)
			root := t.TempDir()
			dir := filepath.Join(root, ".cocoon", "plugins", "uv")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			seedWorkspace(t, filepath.Join(root, ".cocoon"), "[plugins]\nenable = []\n")
			fsxtest.LinkOtherCase(t, root, ".cocoon", ".COCOON")
			toml := "[metadata]\nname = \"uv (project)\"\ndescription = \"x\"\ndefault = false\n\n[install]\nrequires_root = false\n\n[version]\nversion_capable = false\n"
			if err := os.WriteFile(filepath.Join(dir, "plugin.toml"), []byte(toml), 0o600); err != nil {
				t.Fatal(err)
			}
			t.Chdir(filepath.Join(root, cwd))
			out, err := runPluginCmd(t, "list")
			if err != nil {
				t.Fatalf("list: %v\n%s", err, out)
			}
			var row string
			for _, line := range strings.Split(out, "\n") {
				if strings.HasPrefix(line, "uv ") {
					row = line
				}
			}
			if f := strings.Fields(row); len(f) < 2 || f[1] != "project" {
				t.Errorf("uv row = %q, want SOURCE project\n%s", row, out)
			}
		})
	}
}

// TestPluginCmds_StopOnTwoConfigs pins that list and pin --write do not treat
// two config files as "no project layer" or pick one: both stop with exit 1
// and leave the config files as they were.
func TestPluginCmds_StopOnTwoConfigs(t *testing.T) {
	for _, args := range [][]string{{"list"}, {"pin", "uv", "0.5.0", "--write"}} {
		t.Run(args[0], func(t *testing.T) {
			withIsolatedHome(t)
			root := t.TempDir()
			if err := os.MkdirAll(filepath.Join(root, ".cocoon"), 0o755); err != nil {
				t.Fatal(err)
			}
			body := "[plugins]\nenable = []\n"
			paths := []string{seedWorkspace(t, root, body), seedWorkspace(t, filepath.Join(root, ".cocoon"), body)}
			t.Chdir(root)
			out, err := runPluginCmd(t, args...)
			if !errors.Is(err, config.ErrTwoConfigs) || !errors.Is(err, clihelpers.ErrFailure) {
				t.Fatalf("err = %v, want ErrTwoConfigs as ErrFailure\n%s", err, out)
			}
			for _, p := range paths {
				got, readErr := os.ReadFile(p)
				if readErr != nil || string(got) != body {
					t.Errorf("%s changed: %q (%v)", p, got, readErr)
				}
			}
		})
	}
}
