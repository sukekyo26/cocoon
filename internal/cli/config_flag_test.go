package cli_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
)

// TestConfigFlag pins that gen, gen workspace and lock read the config file
// that --config names (cwd holds none, so discovery would fail), and that
// --workspace is an unknown flag: a usage error that writes nothing.
func TestConfigFlag(t *testing.T) {
	for _, c := range []struct {
		args  []string
		wrote string
	}{
		{[]string{"gen"}, ".devcontainer/Dockerfile"},
		{[]string{"gen", "workspace", "--folder", "."}, "infra.code-workspace"},
		{[]string{"lock"}, "cocoon.lock"},
	} {
		t.Run(strings.Join(c.args, " "), func(t *testing.T) {
			base := t.TempDir()
			t.Setenv("HOME", filepath.Join(base, "home"))
			for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
				t.Setenv(k, "")
			}
			t.Setenv("COCOON_LANG", "en")
			cfg := filepath.Join(base, "infra", "cocoon.toml")
			writeDriftFile(t, cfg, "[container]\nservice_name = \"dev\"\nusername = \"dev\"\nimage = \"ubuntu\"\nimage_version = \"24.04\"\n\n[plugins]\nenable = []\n")
			writeDriftFile(t, filepath.Join(base, "app", "keep"), "")
			t.Chdir(filepath.Join(base, "app"))
			wrote := filepath.Join(base, "infra", c.wrote)

			err := runDriftCmd(append(slices.Clone(c.args), "--workspace", cfg)...)
			if !errors.Is(err, clihelpers.ErrUsage) || !strings.Contains(err.Error(), "--workspace") {
				t.Fatalf("--workspace: err = %v, want a usage error naming --workspace", err)
			}
			if _, statErr := os.Stat(wrote); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("--workspace wrote %s: %v", wrote, statErr)
			}

			if err := runDriftCmd(append(slices.Clone(c.args), "--config", cfg)...); err != nil {
				t.Fatalf("--config: %v", err)
			}
			if _, err := os.Stat(wrote); err != nil {
				t.Fatalf("--config did not write %s: %v", wrote, err)
			}
		})
	}
}
