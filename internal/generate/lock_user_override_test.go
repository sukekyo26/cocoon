package generate_test

import (
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/lockfile"
	"github.com/sukekyo26/cocoon/internal/plugin"
)

// TestLockDrift_UserOverride pins which drifts carry the user-layer plugin's
// directory: only the kinds a layer can cause (an entry missing, left over,
// without a checksum or locked from another checksum source), and only when the
// config file enables the plugin and the user layer owns it — not the
// project layer (which wins over the user layer and is committed) nor the
// embedded catalog. An entry left over for a plugin the config file does not
// enable names no directory: no layer's plugin of it is loaded.
func TestLockDrift_UserOverride(t *testing.T) {
	t.Parallel()
	sourceless := &plugin.Plugin{Version: plugin.Version{VersionCapable: true}}
	sourced := &plugin.Plugin{Version: plugin.Version{
		VersionCapable: true,
		Source: &plugin.VersionSource{
			Latest: plugin.LatestSpec{Type: "text"}, Checksum: plugin.ChecksumSpec{Type: "sidecar"},
		},
	}}
	entry := func(id, requested string, extra map[string]string) lockfile.LockPlugin {
		return lockfile.LockPlugin{
			ID: id, Requested: requested, Version: "1", ChecksumAMD64: "x", ChecksumARM64: "y",
			ChecksumSourceHash: sourced.Version.Source.ChecksumSourceHash(), Extra: extra,
		}
	}
	lock := func(hashOf map[string]string, entries ...lockfile.LockPlugin) *lockfile.Lock {
		return &lockfile.Lock{LockVersion: 1, InputsHash: lockfile.ComputeInputsHash(hashOf), Plugins: entries}
	}
	noChecksum := entry("p", "latest", nil)
	noChecksum.ChecksumARM64 = ""
	otherSource := entry("p", "latest", nil)
	otherSource.ChecksumSourceHash = "old"
	kinds := []struct {
		name     string
		plugin   *plugin.Plugin
		override config.PluginVersionOverride
		lock     *lockfile.Lock
		code     string
		layered  bool // a layer can cause it, so a user-layer plugin is named
		disabled bool // the config file does not enable p
	}{
		{name: "left_over", plugin: sourceless, lock: lock(map[string]string{"p": "latest"}, entry("p", "latest", nil)), code: "err_lock_out_of_date", layered: true},
		{name: "left_over_not_enabled", lock: lock(map[string]string{"p": "latest"}, entry("p", "latest", nil)), code: "err_lock_out_of_date", disabled: true},
		{name: "no_entry", plugin: sourced, lock: lock(map[string]string{}), code: "err_lock_no_entry", layered: true},
		{name: "missing_checksum", plugin: sourced, lock: lock(map[string]string{"p": "latest"}, noChecksum), code: "err_lock_missing_checksum", layered: true},
		{name: "checksum_source_changed", plugin: sourced, lock: lock(map[string]string{"p": "latest"}, otherSource), code: "err_lock_checksum_source_changed", layered: true},
		{
			name: "requested_mismatch", plugin: sourced, override: config.PluginVersionOverride{Spec: "=2.0.0", Pin: "2.0.0"},
			lock: lock(map[string]string{"p": "latest"}, entry("p", "latest", nil)), code: "err_lock_requested_mismatch",
		},
		{
			name: "stale_options", plugin: sourced, override: config.PluginVersionOverride{Extra: map[string]string{"k": "2"}},
			lock: lock(map[string]string{"p": "latest"}, entry("p", "latest", map[string]string{"k": "1"})), code: "err_lock_stale_options",
		},
	}
	for _, k := range kinds {
		for _, layer := range []string{plugin.SourceUser, plugin.SourceProject, plugin.SourceEmbedded} {
			t.Run(k.name+"/"+layer, func(t *testing.T) {
				t.Parallel()
				userDir, projectDir := t.TempDir(), t.TempDir()
				if layer != plugin.SourceEmbedded {
					writePluginTOML(t, userDir)
				}
				if layer == plugin.SourceProject {
					writePluginTOML(t, projectDir)
				}
				embedded := fstest.MapFS{"p/plugin.toml": &fstest.MapFile{Data: []byte("# embedded\n")}}
				layered, err := plugin.NewLayeredFS(embedded, userDir, projectDir)
				if err != nil {
					t.Fatal(err)
				}
				ws := &config.Workspace{Plugins: config.PluginsSpec{
					Enable:   []string{"p"},
					Versions: map[string]config.PluginVersionOverride{"p": k.override},
				}}
				plugins := map[string]*plugin.Plugin{"p": k.plugin}
				if k.disabled {
					ws.Plugins = config.PluginsSpec{Enable: []string{}}
					plugins = map[string]*plugin.Plugin{}
				}
				c := &generate.WorkspaceContext{WS: ws, PluginsFS: layered, Plugins: plugins, Lock: k.lock}
				d := c.LockDrift("cocoon.lock")
				if d == nil || d.Code != k.code {
					t.Fatalf("LockDrift = %+v, want code %s", d, k.code)
				}
				want := ""
				if k.layered && layer == plugin.SourceUser {
					want = filepath.Join(userDir, "p")
				}
				if d.UserOverride != want {
					t.Errorf("UserOverride = %q, want %q", d.UserOverride, want)
				}
			})
		}
	}
}

func writePluginTOML(t *testing.T, layerDir string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(layerDir, "p"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(layerDir, "p", "plugin.toml"), []byte("# layer\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}
