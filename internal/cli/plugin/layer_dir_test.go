package plugincli_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	plugincli "github.com/sukekyo26/cocoon/internal/cli/plugin"
)

const linkedPluginTOML = `[metadata]
name = "Go (linked)"
description = "linked project plugin"
default = false

[install]
requires_root = false

[version]
version_capable = false
`

func runPluginCmd(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var stdout, stderr strings.Builder
	cmd := plugincli.NewCommand(&stdout, &stderr)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return stdout.String() + stderr.String(), err
}

// TestPluginShowPin_DirWithoutPluginTOML pins that show and pin on a project
// directory without plugin.toml give gen's message (the directory and what to
// do) as a failure, for an id the built-in catalog has and one it does not.
//
//nolint:paralleltest // t.Setenv / t.Chdir.
func TestPluginShowPin_DirWithoutPluginTOML(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{args: []string{"show", "go"}, want: `has no plugin.toml, so it hides the built-in plugin "go"`},
		{args: []string{"pin", "go", "1.23.4"}, want: `has no plugin.toml, so it hides the built-in plugin "go"`},
		{args: []string{"show", "nosuch2"}, want: "has no plugin.toml; add plugin.toml there"},
		{args: []string{"pin", "nosuch2", "1.0.0"}, want: "has no plugin.toml; add plugin.toml there"},
	}
	for _, tc := range cases {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			withIsolatedHome(t)
			work := t.TempDir()
			seedWorkspace(t, work, "[plugins]\nenable = []\n")
			dir := filepath.Join(work, ".cocoon", "plugins", tc.args[1])
			if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // under t.TempDir
				t.Fatal(err)
			}
			t.Chdir(work)
			out, err := runPluginCmd(t, tc.args...)
			if !errors.Is(err, clihelpers.ErrFailure) || errors.Is(err, clihelpers.ErrUsage) {
				t.Fatalf("err = %v, want ErrFailure (exit 1)\n%s", err, out)
			}
			if !strings.Contains(err.Error(), dir) || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %q, want it to name %s and contain %q", err.Error(), dir, tc.want)
			}
		})
	}
}

// TestPluginList_DirWithoutPluginTOML pins that list's row for such a directory
// points at show for the reason.
//
//nolint:paralleltest // t.Setenv / t.Chdir.
func TestPluginList_DirWithoutPluginTOML(t *testing.T) {
	withIsolatedHome(t)
	work := t.TempDir()
	seedWorkspace(t, work, "[plugins]\nenable = []\n")
	dir := filepath.Join(work, ".cocoon", "plugins", "go")
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // under t.TempDir
		t.Fatal(err)
	}
	t.Chdir(work)
	out, err := runPluginCmd(t, "list", "--source", "project")
	if err != nil {
		t.Fatalf("list: %v\n%s", err, out)
	}
	if want := "<cannot be loaded; run `cocoon plugin show go` to see why>"; !strings.Contains(out, want) {
		t.Errorf("list output missing %q:\n%s", want, out)
	}
}

// TestPluginShowList_SymlinkedPluginDir pins that a project or user plugin
// directory placed as a symlink to a directory outside the layer is that layer's
// plugin, hiding the built-in plugin of the same id.
//
//nolint:paralleltest // t.Setenv / t.Chdir.
func TestPluginShowList_SymlinkedPluginDir(t *testing.T) {
	for _, layer := range []string{"project", "user"} {
		t.Run(layer, func(t *testing.T) {
			home := withIsolatedHome(t)
			work := t.TempDir()
			seedWorkspace(t, work, "[plugins]\nenable = []\n")
			target := filepath.Join(t.TempDir(), "go")
			if err := os.MkdirAll(target, 0o755); err != nil { //nolint:gosec // under t.TempDir
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(target, "plugin.toml"), []byte(linkedPluginTOML), 0o600); err != nil {
				t.Fatal(err)
			}
			layerDir := filepath.Join(work, ".cocoon", "plugins")
			if layer == "user" {
				layerDir = filepath.Join(home, ".cocoon", "plugins")
			}
			if err := os.MkdirAll(layerDir, 0o755); err != nil { //nolint:gosec // under t.TempDir
				t.Fatal(err)
			}
			if err := os.Symlink(target, filepath.Join(layerDir, "go")); err != nil {
				t.Fatal(err)
			}
			t.Chdir(work)
			out, err := runPluginCmd(t, "show", "go")
			if err != nil {
				t.Fatalf("show: %v\n%s", err, out)
			}
			for _, w := range []string{"source:       " + layer, "linked project plugin"} {
				if !strings.Contains(out, w) {
					t.Errorf("show output missing %q:\n%s", w, out)
				}
			}
			out, err = runPluginCmd(t, "list", "--source", layer)
			if err != nil {
				t.Fatalf("list: %v\n%s", err, out)
			}
			if !strings.Contains(out, "linked project plugin") {
				t.Errorf("list --source %s missing the linked plugin:\n%s", layer, out)
			}
		})
	}
}

// TestPluginShowPinList_NotDirectoryEntry pins that a file named like a plugin
// id in the project or user layer makes show and pin fail with the entry and
// what it hides, and list point at show on that id's row, instead of using the
// built-in plugin.
//
//nolint:paralleltest // t.Setenv / t.Chdir.
func TestPluginShowPinList_NotDirectoryEntry(t *testing.T) {
	const want = `is not a directory, so it hides the built-in plugin "go"`
	for _, layer := range []string{"project", "user"} {
		t.Run(layer, func(t *testing.T) {
			home := withIsolatedHome(t)
			work := t.TempDir()
			seedWorkspace(t, work, "[plugins]\nenable = []\n")
			layerDir := filepath.Join(work, ".cocoon", "plugins")
			if layer == "user" {
				layerDir = filepath.Join(home, ".cocoon", "plugins")
			}
			if err := os.MkdirAll(layerDir, 0o755); err != nil { //nolint:gosec // under t.TempDir
				t.Fatal(err)
			}
			entry := filepath.Join(layerDir, "go")
			if err := os.WriteFile(entry, []byte("x\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			t.Chdir(work)
			for _, args := range [][]string{{"show", "go"}, {"pin", "go", "1.23.4"}} {
				out, err := runPluginCmd(t, args...)
				if !errors.Is(err, clihelpers.ErrFailure) || errors.Is(err, clihelpers.ErrUsage) {
					t.Fatalf("%v: err = %v, want ErrFailure (exit 1)\n%s", args, err, out)
				}
				if !strings.Contains(err.Error(), entry+" "+want) {
					t.Errorf("%v: err = %q, want %q", args, err.Error(), entry+" "+want)
				}
			}
			out, err := runPluginCmd(t, "list", "--source", layer)
			if err != nil {
				t.Fatalf("list: %v\n%s", err, out)
			}
			if cell := "<cannot be loaded; run `cocoon plugin show go` to see why>"; !strings.Contains(out, cell) {
				t.Errorf("list --source %s missing %q:\n%s", layer, cell, out)
			}
		})
	}
}

// TestPluginShowList_StrayFilesInLayer pins that files not named like a plugin
// id (.DS_Store, README.md) leave the layer empty and the built-in plugin used.
//
//nolint:paralleltest // t.Setenv / t.Chdir.
func TestPluginShowList_StrayFilesInLayer(t *testing.T) {
	withIsolatedHome(t)
	work := t.TempDir()
	seedWorkspace(t, work, "[plugins]\nenable = []\n")
	layerDir := filepath.Join(work, ".cocoon", "plugins")
	if err := os.MkdirAll(filepath.Join(layerDir, ".git"), 0o755); err != nil { //nolint:gosec // under t.TempDir
		t.Fatal(err)
	}
	for _, name := range []string{".DS_Store", "README.md"} {
		if err := os.WriteFile(filepath.Join(layerDir, name), []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(work)
	out, err := runPluginCmd(t, "show", "go")
	if err != nil || !strings.Contains(out, "source:       embedded") {
		t.Fatalf("show go: err = %v, want the built-in plugin:\n%s", err, out)
	}
	out, err = runPluginCmd(t, "list", "--source", "project")
	if err != nil {
		t.Fatalf("list: %v\n%s", err, out)
	}
	if lines := strings.Split(strings.TrimSpace(out), "\n"); len(lines) != 1 {
		t.Errorf("list --source project = %q, want only the header", out)
	}
}

// TestPluginShow_LayerParentIsFile pins that ~/.cocoon being a file stops show
// with the path to fix instead of reading no user layer.
//
//nolint:paralleltest // t.Setenv / t.Chdir.
func TestPluginShow_LayerParentIsFile(t *testing.T) {
	home := withIsolatedHome(t)
	work := t.TempDir()
	seedWorkspace(t, work, "[plugins]\nenable = []\n")
	parent := filepath.Join(home, ".cocoon")
	if err := os.WriteFile(parent, []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(work)
	out, err := runPluginCmd(t, "show", "go")
	if !errors.Is(err, clihelpers.ErrFailure) {
		t.Fatalf("err = %v, want ErrFailure\n%s", err, out)
	}
	if want := parent + " is not a directory, so the plugin layer directory " + filepath.Join(parent, "plugins"); !strings.Contains(err.Error(), want) {
		t.Errorf("err = %q, want %q", err.Error(), want)
	}
}
