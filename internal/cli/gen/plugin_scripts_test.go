package gencli_test

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	gencli "github.com/sukekyo26/cocoon/internal/cli/gen"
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

// TestGen_PluginScriptsSetting pins the switch between the two forms: going
// inline deletes plugins/, coming back restores it.
func TestGen_PluginScriptsSetting(t *testing.T) {
	// No t.Parallel(): t.Setenv blocks parallel execution.
	work := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	pinEnglish(t)
	setConfig := func(value string) {
		t.Helper()
		body := strings.Replace(minimalWorkspaceTOML, "enable = []", `enable = ["starship", "uv"]`, 1)
		body = strings.Replace(body, "[workspace]\n", "[workspace]\nplugin_scripts = \""+value+"\"\n", 1)
		if err := os.WriteFile(filepath.Join(work, "workspace.toml"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	out := filepath.Join(work, ".devcontainer")

	setConfig("files")
	runGenIn(t, work)
	first := readTree(t, out)

	setConfig("inline")
	stdout := runGenIn(t, work)
	if strings.Contains(stdout, "wrote .devcontainer/plugins") || strings.Count(stdout, "removed .devcontainer/plugins/") != 3 {
		t.Errorf("want the 3 scripts deleted and none written:\n%s", stdout)
	}
	if _, err := os.Stat(filepath.Join(out, "plugins")); !os.IsNotExist(err) {
		t.Errorf("plugins/ is left: %v", err)
	}

	setConfig("files")
	runGenIn(t, work)
	if again := readTree(t, out); !maps.Equal(again, first) {
		t.Errorf("back to files gives other files: %v", slices.Sorted(maps.Keys(again)))
	}

	setConfig("both")
	var stderr bytes.Buffer
	cmd := gencli.NewCommand(&bytes.Buffer{}, &stderr)
	cmd.SetArgs(nil)
	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error()+stderr.String(), `plugin_scripts must be "files" or "inline" (got "both")`) {
		t.Errorf("err = %v\n%s", err, stderr.String())
	}
	if again := readTree(t, out); !maps.Equal(again, first) {
		t.Error("a config that fails changed the files")
	}
}
