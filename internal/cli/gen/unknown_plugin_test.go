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
		{name: "empty dir of unknown id", enable: `"nosuch"`, emptyDir: "project", want: `has no plugin.toml; add plugin.toml there, or remove the directory and remove "nosuch" from [plugins].enable`},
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

// TestGen_StopsOnUnreadablePluginTOML pins that an enabled project plugin whose
// plugin.toml cannot be read stops gen with its path on disk and what to do.
//
//nolint:paralleltest // t.Setenv / t.Chdir.
func TestGen_StopsOnUnreadablePluginTOML(t *testing.T) {
	work := t.TempDir()
	t.Setenv("HOME", work)
	pinEnglish(t)
	t.Chdir(work)
	ws := strings.Replace(minimalWorkspaceTOML, "enable = []", `enable = ["go"]`, 1)
	if err := os.WriteFile(filepath.Join(work, "workspace.toml"), []byte(ws), 0o600); err != nil {
		t.Fatalf("write workspace.toml: %v", err)
	}
	tomlPath := filepath.Join(work, ".cocoon", "plugins", "go", "plugin.toml")
	if err := os.MkdirAll(tomlPath, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", tomlPath, err)
	}
	var stdout, stderr bytes.Buffer
	cmd := gencli.NewCommand(&stdout, &stderr)
	cmd.SetArgs(nil)
	err := cmd.Execute()
	if !errors.Is(err, clihelpers.ErrFailure) || errors.Is(err, clihelpers.ErrUsage) {
		t.Fatalf("err = %v, want ErrFailure (exit 1)", err)
	}
	if want := "cannot read " + tomlPath + " (is a directory); make it a file you can read"; !strings.HasPrefix(err.Error(), want) {
		t.Errorf("err = %q, want it to start with %q", err.Error(), want)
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

// TestGen_SymlinkedProjectPlugin pins that gen builds from a project plugin
// directory placed as a symlink to a directory outside the layer.
//
//nolint:paralleltest // t.Setenv / t.Chdir.
func TestGen_SymlinkedProjectPlugin(t *testing.T) {
	work := t.TempDir()
	t.Setenv("HOME", filepath.Join(work, "home"))
	pinEnglish(t)
	t.Chdir(work)
	ws := strings.Replace(minimalWorkspaceTOML, "enable = []", `enable = ["linked"]`, 1)
	if err := os.WriteFile(filepath.Join(work, "workspace.toml"), []byte(ws), 0o600); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "linked")
	if err := os.MkdirAll(target, 0o755); err != nil { //nolint:gosec // under t.TempDir
		t.Fatal(err)
	}
	toml := "[metadata]\nname = \"linked\"\ndescription = \"x\"\nurl = \"https://example.test\"\ndefault = false\n\n" +
		"[install]\nrequires_root = false\ndefault_method = \"binary\"\n\n" +
		"[install.methods.binary]\ndescription = \"x\"\n\n[version]\nversion_capable = false\n"
	if err := os.WriteFile(filepath.Join(target, "plugin.toml"), []byte(toml), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "install.binary.sh"), []byte("echo linked-plugin-marker\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(work, ".cocoon", "plugins"), 0o755); err != nil { //nolint:gosec // under t.TempDir
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(work, ".cocoon", "plugins", "linked")); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	cmd := gencli.NewCommand(&stdout, &stderr)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("gen: %v\n%s%s", err, stdout.String(), stderr.String())
	}
	body, err := os.ReadFile(filepath.Join(work, ".devcontainer", "Dockerfile")) //nolint:gosec // under t.TempDir
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "echo linked-plugin-marker") {
		t.Errorf("Dockerfile lacks the linked plugin's install script:\n%s", body)
	}
}

// TestGen_NotDirectoryProjectPlugin pins that gen stops, naming the entry, when
// the project layer holds a file named like an enabled built-in plugin, and
// writes nothing.
//
//nolint:paralleltest // t.Setenv / t.Chdir.
func TestGen_NotDirectoryProjectPlugin(t *testing.T) {
	work := t.TempDir()
	t.Setenv("HOME", filepath.Join(work, "home"))
	pinEnglish(t)
	t.Chdir(work)
	ws := strings.Replace(minimalWorkspaceTOML, "enable = []", `enable = ["go"]`, 1)
	if err := os.WriteFile(filepath.Join(work, "workspace.toml"), []byte(ws), 0o600); err != nil {
		t.Fatal(err)
	}
	layerDir := filepath.Join(work, ".cocoon", "plugins")
	if err := os.MkdirAll(layerDir, 0o755); err != nil { //nolint:gosec // under t.TempDir
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(work, "nowhere"), filepath.Join(layerDir, "go")); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	err := gencli.NewCommand(&stdout, &stderr).Execute()
	if !errors.Is(err, clihelpers.ErrFailure) {
		t.Fatalf("err = %v, want ErrFailure\n%s%s", err, stdout.String(), stderr.String())
	}
	want := filepath.Join(layerDir, "go") + " links to " + filepath.Join(work, "nowhere") +
		`, which cannot be opened, so it hides the built-in plugin "go"`
	if !strings.Contains(err.Error(), want) {
		t.Errorf("err = %q, want %q", err.Error(), want)
	}
	if _, serr := os.Stat(filepath.Join(work, ".devcontainer")); !errors.Is(serr, os.ErrNotExist) {
		t.Errorf(".devcontainer exists after a failed gen: %v", serr)
	}
}
