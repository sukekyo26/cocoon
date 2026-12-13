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
	"github.com/sukekyo26/cocoon/internal/i18n"
)

const unknownPluginLock = `lock_version = 1
inputs_hash = 'x'

[[plugins]]
id = 'nosuch'
requested = '=1.0.0'
version = '1.0.0'
`

// TestGen_StopsOnPluginNoLayerResolves pins that an enable entry no layer
// resolves stops gen before anything is written, with one message whatever the
// pin or cocoon.lock says, and that a plugin.toml-less directory in the project
// or user layer gets its own message instead of "unknown plugin".
//
//nolint:paralleltest // t.Setenv / t.Chdir.
func TestGen_StopsOnPluginNoLayerResolves(t *testing.T) {
	cases := []struct {
		name     string
		enable   string
		lock     string
		emptyDir string // "project" or "user": create .cocoon/plugins/<id>/ without plugin.toml there
		args     []string
		want     string
	}{
		{name: "unknown", enable: `"nosuch"`, want: `plugins.enable.0: unknown plugin "nosuch"`},
		{name: "unknown pinned", enable: `"nosuch=1.0.0"`, want: `plugins.enable.0: unknown plugin "nosuch"`},
		{name: "unknown with lock entry", enable: `"nosuch"`, lock: unknownPluginLock, want: `plugins.enable.0: unknown plugin "nosuch"`},
		{name: "unknown locked", enable: `"nosuch=1.0.0"`, lock: unknownPluginLock, args: []string{"--locked"}, want: `plugins.enable.0: unknown plugin "nosuch"`},
		{name: "second of two unknown", enable: `"go", "nosuch", "nada"`, want: `plugins.enable.1: unknown plugin "nosuch"`},
		{name: "empty project dir hides built-in", enable: `"go"`, emptyDir: "project", want: `has no plugin.toml, so it hides the built-in plugin "go"`},
		{name: "empty user dir hides built-in", enable: `"go"`, emptyDir: "user", want: `has no plugin.toml, so it hides the built-in plugin "go"`},
		{name: "empty dir of unknown id", enable: `"nosuch"`, emptyDir: "project", want: `has no plugin.toml; add plugin.toml there`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			work := t.TempDir()
			home := filepath.Join(work, "home")
			if err := os.MkdirAll(home, 0o755); err != nil {
				t.Fatalf("mkdir home: %v", err)
			}
			t.Setenv("HOME", home)
			pinEnglish(t)
			t.Chdir(work)
			ws := strings.Replace(minimalWorkspaceTOML, "enable = []", "enable = ["+tc.enable+"]", 1)
			if err := os.WriteFile(filepath.Join(work, "workspace.toml"), []byte(ws), 0o600); err != nil {
				t.Fatalf("write workspace.toml: %v", err)
			}
			if tc.lock != "" {
				if err := os.WriteFile(filepath.Join(work, "cocoon.lock"), []byte(tc.lock), 0o600); err != nil {
					t.Fatalf("write cocoon.lock: %v", err)
				}
			}
			var dir string
			switch tc.emptyDir {
			case "project":
				dir = filepath.Join(work, ".cocoon", "plugins", strings.Trim(tc.enable, `"`))
			case "user":
				dir = filepath.Join(home, ".cocoon", "plugins", strings.Trim(tc.enable, `"`))
			}
			if dir != "" {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatalf("mkdir %s: %v", dir, err)
				}
			}

			var stdout, stderr bytes.Buffer
			cmd := gencli.NewCommand(&stdout, &stderr)
			cmd.SetArgs(tc.args)
			err := cmd.Execute()
			if !errors.Is(err, clihelpers.ErrFailure) || errors.Is(err, clihelpers.ErrUsage) {
				t.Fatalf("err = %v, want ErrFailure (a config error, exit 1)\nstdout:\n%s", err, stdout.String())
			}
			if prefix := filepath.Join(work, "workspace.toml") + ": plugins.enable."; !strings.HasPrefix(err.Error(), prefix) {
				t.Errorf("err = %q, want it to start with %q", err.Error(), prefix)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %q, want it to contain %q", err.Error(), tc.want)
			}
			if dir != "" && !strings.Contains(err.Error(), dir) {
				t.Errorf("err = %q, want it to name the directory %s", err.Error(), dir)
			}
			if _, statErr := os.Stat(filepath.Join(work, ".devcontainer")); !os.IsNotExist(statErr) {
				t.Errorf(".devcontainer/ must not be written, stat err = %v", statErr)
			}
		})
	}
}

// TestGen_UnknownPluginMessageIsLocalized pins that the unknown-plugin error
// renders in Japanese at the CLI boundary.
//
//nolint:paralleltest // t.Setenv / t.Chdir.
func TestGen_UnknownPluginMessageIsLocalized(t *testing.T) {
	work := t.TempDir()
	t.Setenv("HOME", work)
	pinEnglish(t)
	t.Chdir(work)
	ws := strings.Replace(minimalWorkspaceTOML, "enable = []", `enable = ["nosuch"]`, 1)
	if err := os.WriteFile(filepath.Join(work, "workspace.toml"), []byte(ws), 0o600); err != nil {
		t.Fatalf("write workspace.toml: %v", err)
	}
	var stdout, stderr bytes.Buffer
	cmd := gencli.NewCommand(&stdout, &stderr)
	err := cmd.Execute()
	var loc i18n.Localizer
	if !errors.As(err, &loc) {
		t.Fatalf("err = %v, want an i18n.Localizer", err)
	}
	if got := loc.Localize(i18n.New(i18n.LangJA)); !strings.Contains(got, `不明なプラグイン "nosuch"`) {
		t.Errorf("ja message = %q, want it to contain 不明なプラグイン \"nosuch\"", got)
	}
}
