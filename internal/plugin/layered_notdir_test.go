package plugin_test

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/plugin"
	"github.com/sukekyo26/cocoon/internal/warn"
)

// TestNewLayeredFS_NotDirectoryEntry pins that an entry named like a plugin id
// that is not a plugin directory still makes its layer own the id, and that
// loading it names the entry, what it hides and the link's target, instead of
// silently using a lower layer.
func TestNewLayeredFS_NotDirectoryEntry(t *testing.T) {
	t.Parallel()
	const (
		notDir       = "err_field_plugins_enable_not_dir"
		brokenTarget = "err_field_plugins_enable_broken_link"
	)
	noTarget := func(string, string) string { return "" }
	shapes := []struct {
		name   string
		make   func(t *testing.T, layerDir, outside, id string)
		code   string
		target func(outside, id string) string
	}{
		{name: "regular file", make: regularFile, code: notDir, target: noTarget},
		{name: "empty file", make: emptyFile, code: notDir, target: noTarget},
		{name: "link to a file", make: linkToFile, code: notDir, target: func(o, _ string) string { return filepath.Join(o, "afile") }},
		{name: "broken link", make: brokenLink, code: brokenTarget, target: func(o, _ string) string { return filepath.Join(o, "nowhere") }},
		{name: "link to itself", make: selfLink, code: brokenTarget, target: func(_, id string) string { return id }},
	}
	cases := []struct {
		name   string
		id     string // alpha is built in, zulu is not
		layer  string // layer holding the entry
		user   bool   // a loadable user plugin of the same id
		suffix string
	}{
		{name: "project hides built-in", id: "alpha", layer: plugin.SourceProject, suffix: "_builtin"},
		{name: "project hides user", id: "zulu", layer: plugin.SourceProject, user: true, suffix: "_user"},
		{name: "project only", id: "zulu", layer: plugin.SourceProject},
		{name: "user hides built-in", id: "alpha", layer: plugin.SourceUser, suffix: "_builtin"},
		{name: "user only", id: "zulu", layer: plugin.SourceUser},
	}
	for _, sh := range shapes {
		for _, tc := range cases {
			t.Run(sh.name+"/"+tc.name, func(t *testing.T) {
				t.Parallel()
				dirs := map[string]string{plugin.SourceProject: t.TempDir(), plugin.SourceUser: t.TempDir()}
				outside := t.TempDir()
				if tc.user {
					writeSamplePlugin(t, dirs[plugin.SourceUser], tc.id)
				}
				sh.make(t, dirs[tc.layer], outside, tc.id)
				layered := newLayered(t, makeEmbedded(), dirs[plugin.SourceUser], dirs[plugin.SourceProject])
				if got := layered.Source(tc.id); got != tc.layer {
					t.Fatalf("Source(%q) = %q, want %q", tc.id, got, tc.layer)
				}
				_, err := plugin.LoadEnabledFromFS(layered, []string{tc.id}, "/work/cocoon.toml", "")
				var ve *config.ValidationError
				if !errors.As(err, &ve) || len(ve.Errors) != 1 {
					t.Fatalf("err = %v, want one *config.ValidationError", err)
				}
				hidden := ""
				if tc.user {
					hidden = filepath.Join(dirs[plugin.SourceUser], tc.id)
				}
				want := []any{tc.id, filepath.Join(dirs[tc.layer], tc.id), hidden, sh.target(outside, tc.id)}
				if got := ve.Errors[0]; got.Code != sh.code+tc.suffix || !slices.Equal(got.Args, want) {
					t.Errorf("FieldError = %s %v, want %s %v", got.Code, got.Args, sh.code+tc.suffix, want)
				}
			})
		}
	}
}

// TestLoadEnabledFromFS_ReportsEveryNotDirectoryEntry pins that every enabled
// id whose entry is not a directory is reported at once, at its own index.
func TestLoadEnabledFromFS_ReportsEveryNotDirectoryEntry(t *testing.T) {
	t.Parallel()
	projectDir := t.TempDir()
	regularFile(t, projectDir, "", "alpha")
	regularFile(t, projectDir, "", "bravo")
	layered := newLayered(t, makeEmbedded(), "", projectDir)
	_, err := plugin.LoadEnabledFromFS(layered, []string{"alpha", "bravo"}, "/work/cocoon.toml", "")
	var ve *config.ValidationError
	if !errors.As(err, &ve) || len(ve.Errors) != 2 {
		t.Fatalf("err = %v, want a *config.ValidationError with both ids", err)
	}
	for i, fe := range ve.Errors {
		if loc := strings.Join(fe.Loc, "."); loc != fmt.Sprintf("plugins.enable.%d", i) {
			t.Errorf("Errors[%d].Loc = %s, want plugins.enable.%d", i, loc, i)
		}
	}
}

// TestNewLayeredFS_ClaimsOnlyPluginIDNames pins that only an entry named like a
// plugin id owns an id, whatever the entry is: .DS_Store, README.md or a .git
// directory in a layer neither hides nor adds a plugin.
func TestNewLayeredFS_ClaimsOnlyPluginIDNames(t *testing.T) {
	t.Parallel()
	projectDir := t.TempDir()
	for _, name := range []string{".DS_Store", "README.md", ".gitkeep", "Makefile", "Go", "alpha_old", "notes"} {
		regularFile(t, projectDir, "", name)
	}
	for _, name := range []string{".git", "My_Tool", "alpha.bak"} {
		mkdir(t, filepath.Join(projectDir, name))
	}
	layered := newLayered(t, makeEmbedded(), "", projectDir)
	want := map[string]string{"alpha": plugin.SourceEmbedded, "bravo": plugin.SourceEmbedded, "notes": plugin.SourceProject}
	if got := layered.Sources(); !maps.Equal(got, want) {
		t.Errorf("Sources() = %v, want %v", got, want)
	}
}

// TestLogOverrides_SkipsNotDirectoryEntries pins that only an owner that is a
// plugin directory is reported as overriding: a file named like an id, built in
// or not, overrides nothing.
func TestLogOverrides_SkipsNotDirectoryEntries(t *testing.T) {
	t.Parallel()
	projectDir := writeProjectOverlay(t) // alpha
	regularFile(t, projectDir, "", "bravo")
	regularFile(t, projectDir, "", "notes")
	layered := newLayered(t, makeEmbedded(), "", projectDir)
	sink := warn.New()
	layered.LogOverrides(sink)
	got := make([]string, 0, len(sink.All()))
	for _, w := range sink.All() {
		got = append(got, fmt.Sprintf("%v", w.Args[0]))
	}
	if want := []string{"alpha"}; !slices.Equal(got, want) {
		t.Errorf("LogOverrides ids = %v, want %v", got, want)
	}
}

// TestNewLayeredFS_LayerDir pins when a project or user layer path counts as
// absent (nothing there, with a directory as its nearest existing parent) and
// that any other path that is not a readable directory is a *LayerError
// naming the path to fix: the layer, or the parent that hides it.
func TestNewLayeredFS_LayerDir(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		// make prepares root; the layer is root/.cocoon/plugins.
		make     func(t *testing.T, root string)
		wantCode string // "" = no error
		// wantParent is the parent the error names, relative to root; "" when
		// the error names only the layer.
		wantParent string
		wantZulu   bool // the layer is read and owns zulu
		chmod      bool // relies on permissions (skipped as root)
	}{
		{name: "nothing there", make: func(*testing.T, string) {}},
		{name: "parent link to a directory without plugins", make: func(t *testing.T, root string) {
			t.Helper()
			mkdir(t, filepath.Join(root, "dots"))
			symlink(t, filepath.Join(root, "dots"), filepath.Join(root, ".cocoon"))
		}},
		{name: "layer link to a directory", wantZulu: true, make: func(t *testing.T, root string) {
			t.Helper()
			writeSamplePlugin(t, filepath.Join(root, "dots"), "zulu")
			mkdir(t, filepath.Join(root, ".cocoon"))
			symlink(t, filepath.Join(root, "dots"), filepath.Join(root, ".cocoon", "plugins"))
		}},
		{name: "layer is a file", wantCode: "err_plugin_layer_not_dir", make: func(t *testing.T, root string) {
			t.Helper()
			mkdir(t, filepath.Join(root, ".cocoon"))
			regularFile(t, filepath.Join(root, ".cocoon"), "", "plugins")
		}},
		{name: "layer is a broken link", wantCode: "err_plugin_layer_broken_link", make: func(t *testing.T, root string) {
			t.Helper()
			mkdir(t, filepath.Join(root, ".cocoon"))
			symlink(t, filepath.Join(root, "moved"), filepath.Join(root, ".cocoon", "plugins"))
		}},
		{name: "layer cannot be read", wantCode: "err_plugin_layer_unreadable", chmod: true, make: func(t *testing.T, root string) {
			t.Helper()
			dir := filepath.Join(root, ".cocoon", "plugins")
			mkdir(t, dir)
			chmod(t, dir, 0)
		}},
		{name: "parent cannot be searched", wantCode: "err_plugin_layer_parent_unreadable", wantParent: ".cocoon", chmod: true, make: func(t *testing.T, root string) {
			t.Helper()
			mkdir(t, filepath.Join(root, ".cocoon", "plugins"))
			chmod(t, filepath.Join(root, ".cocoon"), 0)
		}},
		{name: "nothing there, home cannot be searched", wantCode: "err_plugin_layer_parent_unreadable", wantParent: ".", chmod: true, make: func(t *testing.T, root string) {
			t.Helper()
			chmod(t, root, 0)
		}},
		{name: "parent is a file", wantCode: "err_plugin_layer_parent_not_dir", wantParent: ".cocoon", make: func(t *testing.T, root string) {
			t.Helper()
			regularFile(t, root, "", ".cocoon")
		}},
		{name: "parent is a broken link", wantCode: "err_plugin_layer_parent_broken_link", wantParent: ".cocoon", make: func(t *testing.T, root string) {
			t.Helper()
			symlink(t, filepath.Join(root, "moved"), filepath.Join(root, ".cocoon"))
		}},
	}
	for _, tc := range cases {
		for _, layer := range []string{plugin.SourceProject, plugin.SourceUser} {
			t.Run(tc.name+"/"+layer, func(t *testing.T) {
				t.Parallel()
				if tc.chmod && os.Geteuid() == 0 {
					t.Skip("root reads a directory whatever its mode")
				}
				root := t.TempDir()
				tc.make(t, root)
				dir := filepath.Join(root, ".cocoon", "plugins")
				userDir, projectDir := "", dir
				if layer == plugin.SourceUser {
					userDir, projectDir = dir, ""
				}
				layered, err := plugin.NewLayeredFS(makeEmbedded(), userDir, projectDir)
				if tc.wantCode == "" {
					if err != nil {
						t.Fatalf("err = %v, want none", err)
					}
					if got := layered.Source("zulu") == layer; got != tc.wantZulu {
						t.Errorf("Source(zulu) = %q, want the layer: %v", layered.Source("zulu"), tc.wantZulu)
					}
					return
				}
				var le *plugin.LayerError
				if !errors.As(err, &le) || le.Code != tc.wantCode {
					t.Fatalf("err = %v, want a *LayerError with code %s", err, tc.wantCode)
				}
				if le.Args[0] != dir {
					t.Errorf("Args[0] = %v, want the layer %s", le.Args[0], dir)
				}
				if tc.wantParent == "" {
					if len(le.Args) != 2 {
						t.Errorf("Args = %v, want only the layer and the reason", le.Args)
					}
					return
				}
				if parent := filepath.Join(root, tc.wantParent); len(le.Args) != 3 || le.Args[2] != parent {
					t.Errorf("Args = %v, want the parent %s last", le.Args, parent)
				}
			})
		}
	}
}

func emptyFile(t *testing.T, layerDir, _, id string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(layerDir, id), nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

func mkdir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // test fixture directory
		t.Fatal(err)
	}
}

// chmod sets dir's mode and restores it at cleanup so t.TempDir can remove it.
func chmod(t *testing.T, dir string, mode os.FileMode) {
	t.Helper()
	if err := os.Chmod(dir, mode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(dir, 0o755); err != nil { //nolint:gosec // restore so the temp dir can be removed
			t.Error(err)
		}
	})
}
