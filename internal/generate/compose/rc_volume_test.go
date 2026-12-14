package compose

import (
	"io/fs"
	"maps"
	"slices"
	"testing"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/plugin"
)

// TestRCFileOutsideEveryVolume pins that no shell's rc file sits under a
// volume cocoon or a built-in plugin mounts: Docker seeds a named volume from
// the image only while it is empty, so an rc file below one would keep the
// first image's content after a rebuild.
func TestRCFileOutsideEveryVolume(t *testing.T) {
	t.Parallel()
	catalog, err := plugin.CatalogFS()
	if err != nil {
		t.Fatal(err)
	}
	dirs, err := fs.ReadDir(catalog, ".")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, d := range dirs {
		if d.IsDir() {
			ids = append(ids, d.Name())
		}
	}
	plugins, err := plugin.LoadEnabledFromFS(catalog, ids, "cocoon.toml", "")
	if err != nil {
		t.Fatal(err)
	}
	volumes := map[string]string{}
	for p := range reservedMountPaths {
		volumes[p] = "cocoon"
	}
	for _, id := range slices.Sorted(maps.Keys(plugins)) {
		for _, v := range plugins[id].Install.Volumes {
			volumes[v] = id
		}
	}
	if len(volumes) <= len(reservedMountPaths) {
		t.Fatalf("no plugin volume loaded from the catalog (%d plugins)", len(plugins))
	}
	for _, shell := range []string{"bash", "zsh", "fish"} {
		t.Run(shell, func(t *testing.T) {
			t.Parallel()
			ctx := &generate.WorkspaceContext{WS: &config.Workspace{
				Container: config.ContainerSpec{Shell: &config.ContainerShellSpec{Default: &shell}},
			}}
			rc := "/home/${USERNAME}/" + ctx.RCFilePath()
			for v, owner := range volumes {
				if under(rc, v) {
					t.Errorf("rc file %s is under the %s volume %s", rc, owner, v)
				}
			}
		})
	}
}
