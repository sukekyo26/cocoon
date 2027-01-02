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
	"github.com/sukekyo26/cocoon/internal/fsx"
	"github.com/sukekyo26/cocoon/internal/plugin"
	"github.com/sukekyo26/cocoon/internal/warn"
)

// TestNewLayeredFS_NotDirectoryEntry pins that an entry named like a plugin id
// that is not a plugin directory still makes its layer own the id, and that
// loading it names the entry, what it hides and the link's target, instead of
// silently using a lower layer.
func TestNewLayeredFS_NotDirectoryEntry(t *testing.T) {
	t.Parallel()
	noTarget := func(string, string) string { return "" }
	shapes := []struct {
		name   string
		make   func(t *testing.T, layerDir, outside, id string)
		kind   fsx.Kind
		target func(outside, id string) string
	}{
		{name: "regular file", make: regularFile, kind: fsx.KindNotDir, target: noTarget},
		{name: "empty file", make: emptyFile, kind: fsx.KindNotDir, target: noTarget},
		{
			name: "link to a file", make: linkToFile, kind: fsx.KindLinkThroughFile,
			target: func(o, _ string) string { return filepath.Join(o, "afile") },
		},
		{
			name: "broken link", make: brokenLink, kind: fsx.KindBrokenLink,
			target: func(o, _ string) string { return filepath.Join(o, "nowhere") },
		},
		{name: "link to itself", make: selfLink, kind: fsx.KindLinkLoop, target: func(_, id string) string { return id }},
	}
	cases := []struct {
		name  string
		id    string // alpha is built in, zulu is not
		layer string // layer holding the entry
		user  bool   // a loadable user plugin of the same id
		code  string
	}{
		{name: "project hides built-in", id: "alpha", layer: plugin.SourceProject, code: "err_plugin_entry_hides_builtin"},
		{name: "project hides user", id: "zulu", layer: plugin.SourceProject, user: true, code: "err_plugin_entry_hides_user"},
		{name: "project only", id: "zulu", layer: plugin.SourceProject, code: "err_plugin_entry_enable"},
		{name: "user hides built-in", id: "alpha", layer: plugin.SourceUser, code: "err_plugin_entry_hides_builtin"},
		{name: "user only", id: "zulu", layer: plugin.SourceUser, code: "err_plugin_entry_enable"},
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
				got := ve.Errors[0]
				if got.Code != tc.code || len(got.Args) != 3 || got.Args[0] != tc.id || got.Args[2] != hidden {
					t.Fatalf("FieldError = %s %v, want %s [%s <why> %s]", got.Code, got.Args, tc.code, tc.id, hidden)
				}
				var pe *fsx.PathError
				if why, isErr := got.Args[1].(error); !isErr || !errors.As(why, &pe) {
					t.Fatalf("Args[1] = %v, want a *fsx.PathError", got.Args[1])
				}
				entry := filepath.Join(dirs[tc.layer], tc.id)
				if pe.Kind != sh.kind || pe.At != entry || pe.Link != sh.target(outside, tc.id) || pe.Role != fsx.RolePluginDir {
					t.Errorf("why = %v at %s link %q role %s, want %v at %s link %q role %s",
						pe.Kind, pe.At, pe.Link, pe.Role, sh.kind, entry, sh.target(outside, tc.id), fsx.RolePluginDir)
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
// or not, overrides nothing, even when its id is passed in.
func TestLogOverrides_SkipsNotDirectoryEntries(t *testing.T) {
	t.Parallel()
	projectDir := writeProjectOverlay(t) // alpha
	regularFile(t, projectDir, "", "bravo")
	regularFile(t, projectDir, "", "notes")
	layered := newLayered(t, makeEmbedded(), "", projectDir)
	sink := warn.New()
	layered.LogOverrides(sink, []string{"notes", "bravo", "alpha"})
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
// that any other path that is not a readable directory is a *fsx.PathError
// naming the path to fix: the layer, or the parent that hides it.
func TestNewLayeredFS_LayerDir(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		// make prepares root; the layer is root/.cocoon/plugins.
		make    func(t *testing.T, root string)
		wantErr bool
		kind    fsx.Kind
		// at is what the error names, relative to root; "" is the layer.
		at       string
		wantZulu bool // the layer is read and owns zulu
		chmod    bool // relies on permissions (skipped as root)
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
		{name: "layer is a file", wantErr: true, kind: fsx.KindNotDir, make: func(t *testing.T, root string) {
			t.Helper()
			mkdir(t, filepath.Join(root, ".cocoon"))
			regularFile(t, filepath.Join(root, ".cocoon"), "", "plugins")
		}},
		{name: "layer is a broken link", wantErr: true, kind: fsx.KindBrokenLink, make: func(t *testing.T, root string) {
			t.Helper()
			mkdir(t, filepath.Join(root, ".cocoon"))
			symlink(t, filepath.Join(root, "moved"), filepath.Join(root, ".cocoon", "plugins"))
		}},
		{name: "layer cannot be read", wantErr: true, kind: fsx.KindUnreadable, chmod: true, make: func(t *testing.T, root string) {
			t.Helper()
			dir := filepath.Join(root, ".cocoon", "plugins")
			mkdir(t, dir)
			chmod(t, dir, 0o300)
		}},
		{name: "layer cannot be entered", wantErr: true, kind: fsx.KindUnsearchable, chmod: true, make: func(t *testing.T, root string) {
			t.Helper()
			dir := filepath.Join(root, ".cocoon", "plugins")
			mkdir(t, dir)
			chmod(t, dir, 0o600)
		}},
		{name: "parent cannot be searched", wantErr: true, kind: fsx.KindUnsearchable, at: ".cocoon", chmod: true, make: func(t *testing.T, root string) {
			t.Helper()
			mkdir(t, filepath.Join(root, ".cocoon", "plugins"))
			chmod(t, filepath.Join(root, ".cocoon"), 0)
		}},
		{name: "nothing there, home cannot be searched", wantErr: true, kind: fsx.KindUnsearchable, at: ".", chmod: true, make: func(t *testing.T, root string) {
			t.Helper()
			chmod(t, root, 0)
		}},
		{name: "parent is a file", wantErr: true, kind: fsx.KindNotDir, at: ".cocoon", make: func(t *testing.T, root string) {
			t.Helper()
			regularFile(t, root, "", ".cocoon")
		}},
		{name: "parent is a broken link", wantErr: true, kind: fsx.KindBrokenLink, at: ".cocoon", make: func(t *testing.T, root string) {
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
				if !tc.wantErr {
					if err != nil {
						t.Fatalf("err = %v, want none", err)
					}
					if got := layered.Source("zulu") == layer; got != tc.wantZulu {
						t.Errorf("Source(zulu) = %q, want the layer: %v", layered.Source("zulu"), tc.wantZulu)
					}
					return
				}
				var pe *fsx.PathError
				if !errors.As(err, &pe) {
					t.Fatalf("err = %v, want a *fsx.PathError", err)
				}
				at := dir
				if tc.at != "" {
					at = filepath.Join(root, tc.at)
				}
				if pe.Kind != tc.kind || pe.At != at || pe.Path != dir || pe.Role != fsx.RolePluginLayer {
					t.Errorf("err = %v at %s path %s role %s, want %v at %s path %s role %s",
						pe.Kind, pe.At, pe.Path, pe.Role, tc.kind, at, dir, fsx.RolePluginLayer)
				}
			})
		}
	}
}

// TestNewLayeredFS_EntryLinkLikeDirectory pins that a plugin entry that is a
// link to a directory is judged as the directory itself: both load when your
// user can enter but not list them (0311), as loading reads plugin.toml by
// name.
func TestNewLayeredFS_EntryLinkLikeDirectory(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root reads a directory whatever its mode")
	}
	for _, viaLink := range []bool{false, true} {
		t.Run(fmt.Sprintf("link=%v", viaLink), func(t *testing.T) {
			t.Parallel()
			projectDir, outside := t.TempDir(), t.TempDir()
			dir := projectDir
			if viaLink {
				dir = outside
			}
			writeSamplePlugin(t, dir, "zulu")
			if viaLink {
				symlink(t, filepath.Join(outside, "zulu"), filepath.Join(projectDir, "zulu"))
			}
			chmod(t, filepath.Join(dir, "zulu"), 0o311)
			layered := newLayered(t, makeEmbedded(), "", projectDir)
			if got := layered.Source("zulu"); got != plugin.SourceProject {
				t.Fatalf("Source(zulu) = %q, want %q", got, plugin.SourceProject)
			}
			if _, err := plugin.LoadEnabledFromFS(layered, []string{"zulu"}, "/work/cocoon.toml", ""); err != nil {
				t.Fatalf("LoadEnabledFromFS = %v, want nil", err)
			}
		})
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
	if err := os.MkdirAll(dir, 0o755); err != nil {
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
		if err := os.Chmod(dir, 0o755); err != nil {
			t.Error(err)
		}
	})
}

// TestSuggestIDs_BrokenLinkInLayer pins that a broken link in a layer does not
// take away the ids offered from every layer.
func TestSuggestIDs_BrokenLinkInLayer(t *testing.T) {
	t.Parallel()
	for _, layer := range []string{"project", "user"} {
		t.Run(layer, func(t *testing.T) {
			t.Parallel()
			dirs := map[string]string{"project": t.TempDir(), "user": t.TempDir()}
			writeSamplePlugin(t, dirs["user"], "notes")
			if err := os.Symlink(filepath.Join(dirs[layer], "nowhere"), filepath.Join(dirs[layer], "dead")); err != nil {
				t.Fatal(err)
			}
			layered := newLayered(t, makeEmbedded(), dirs["user"], dirs["project"])
			for id, want := range map[string]string{"alhpa": "alpha", "ntoes": "notes"} {
				if got := plugin.SuggestIDs(layered, id); !slices.Equal(got, []string{want}) {
					t.Errorf("SuggestIDs(%q) = %v, want %q", id, got, want)
				}
			}
		})
	}
}
