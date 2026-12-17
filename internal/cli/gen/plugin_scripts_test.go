package gencli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestGen_PluginScriptsOutput pins what gen prints of the plugin scripts: one
// line for those written, and a line for each one deleted once the plugin is
// disabled.
func TestGen_PluginScriptsOutput(t *testing.T) {
	// No t.Parallel(): t.Setenv blocks parallel execution.
	work := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	pinEnglish(t)
	gen := func(enable string) string {
		t.Helper()
		body := strings.Replace(minimalWorkspaceTOML, "enable = []", "enable = ["+enable+"]", 1)
		if err := os.WriteFile(filepath.Join(work, "workspace.toml"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return runGenIn(t, work)
	}

	out := gen(`"starship", "uv"`)
	if n := strings.Count(out, ".devcontainer/plugins"); n != 1 ||
		!strings.Contains(out, "wrote .devcontainer/plugins/ (3 files)\n") {
		t.Errorf("want one line for the 3 scripts:\n%s", out)
	}

	out = gen(`"uv"`)
	for _, want := range []string{
		"wrote .devcontainer/plugins/ (1 files)\n",
		"removed .devcontainer/plugins/starship/install.binary.sh\n",
		"removed .devcontainer/plugins/starship/install_user.sh\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout missing %q:\n%s", want, out)
		}
	}

	out = gen("")
	if strings.Contains(out, "wrote .devcontainer/plugins") ||
		!strings.Contains(out, "removed .devcontainer/plugins/uv/install.installer.sh\n") {
		t.Errorf("want only the deletion:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(work, ".devcontainer", "plugins")); !os.IsNotExist(err) {
		t.Errorf("plugins/ is left: %v", err)
	}
}
