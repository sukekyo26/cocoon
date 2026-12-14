package generate_test

import (
	"testing"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/lockfile"
	"github.com/sukekyo26/cocoon/internal/plugin"
)

// TestLockDrift pins the single judgement gen, gen --locked and lock --check
// share: which mismatch is reported, and that per-plugin ones come first, in
// enable order, before the whole-lock out-of-date one.
func TestLockDrift(t *testing.T) {
	t.Parallel()
	vc := &plugin.Plugin{Version: plugin.Version{VersionCapable: true}} //nolint:exhaustruct // sourceless: no checksum arches
	ws := func(enable ...string) *config.Workspace {
		return &config.Workspace{Plugins: config.PluginsSpec{ //nolint:exhaustruct // partial fixture
			Enable: enable,
			Versions: map[string]config.PluginVersionOverride{ //nolint:exhaustruct // pins only
				"a": {Spec: "=1.0.0", Pin: "1.0.0"}, "b": {Spec: "=2.0.0", Pin: "2.0.0"},
			},
		}}
	}
	entry := func(id, requested string) lockfile.LockPlugin {
		return lockfile.LockPlugin{ID: id, Requested: requested, Version: "1"} //nolint:exhaustruct // no checksum
	}
	lock := func(hashOf map[string]string, entries ...lockfile.LockPlugin) *lockfile.Lock {
		return &lockfile.Lock{LockVersion: 1, InputsHash: lockfile.ComputeInputsHash(hashOf), Plugins: entries}
	}
	both := map[string]string{"a": "=1.0.0", "b": "=2.0.0"}
	cases := []struct {
		name     string
		ws       *config.Workspace
		lock     *lockfile.Lock
		wantCode string // "" means in sync
		wantID   string
	}{
		{name: "in_sync", ws: ws("a", "b"), lock: lock(both, entry("a", "=1.0.0"), entry("b", "=2.0.0"))},
		{name: "nothing_to_lock_without_file", ws: ws()},
		{name: "missing", ws: ws("a"), wantCode: "err_lock_lock_missing"},
		{name: "no_entry", ws: ws("a", "b"), lock: lock(both, entry("a", "=1.0.0")), wantCode: "err_lock_no_entry", wantID: "b"},
		{
			name: "plugin_before_hash", ws: ws("a"), lock: lock(map[string]string{"x": "latest"}, entry("a", "=0.9.0")),
			wantCode: "err_lock_requested_mismatch", wantID: "a",
		},
		{
			name: "enable_order", ws: ws("b", "a"), lock: lock(both, entry("a", "=0.9.0"), entry("b", "=1.9.0")),
			wantCode: "err_lock_requested_mismatch", wantID: "b",
		},
		{
			name: "entry_not_in_config", ws: ws("a"), lock: lock(map[string]string{"a": "=1.0.0"}, entry("a", "=1.0.0"), entry("z", "latest")),
			wantCode: "err_lock_out_of_date",
		},
		{name: "hash_only", ws: ws("a"), lock: lock(both, entry("a", "=1.0.0")), wantCode: "err_lock_out_of_date"},
		{name: "stale_lock_nothing_lockable", ws: ws(), lock: lock(both, entry("a", "=1.0.0")), wantCode: "err_lock_out_of_date"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := &generate.WorkspaceContext{WS: tc.ws, Plugins: map[string]*plugin.Plugin{"a": vc, "b": vc}, Lock: tc.lock} //nolint:exhaustruct // partial fixture
			d := c.LockDrift("cocoon.lock")
			if tc.wantCode == "" {
				if d != nil {
					t.Fatalf("LockDrift = %+v, want nil", d)
				}
				return
			}
			if d == nil || d.Code != tc.wantCode {
				t.Fatalf("LockDrift = %+v, want code %s", d, tc.wantCode)
			}
			if d.Args[0] != "cocoon.lock" {
				t.Errorf("first arg = %v, want the lock path", d.Args[0])
			}
			if tc.wantID != "" && d.Args[1] != tc.wantID {
				t.Errorf("plugin arg = %v, want %s", d.Args[1], tc.wantID)
			}
		})
	}
}

// TestLockDrift_ChecksumSource pins that an entry is stale when the plugin now
// fetches its checksums from another source, in both directions between
// fetching and not fetching one, and that a requested mismatch is named first.
func TestLockDrift_ChecksumSource(t *testing.T) {
	t.Parallel()
	src := func(kind string) *plugin.Plugin {
		return &plugin.Plugin{Version: plugin.Version{ //nolint:exhaustruct // partial fixture
			VersionCapable: true,
			Source: &plugin.VersionSource{ //nolint:exhaustruct // checksum only
				Checksum: plugin.ChecksumSpec{Type: kind, AssetURL: "https://x.test/${version}-${arch}", Suffix: ".sha256"}, //nolint:exhaustruct // sidecar
			},
		}}
	}
	sidecar, none := src("sidecar"), src("none")
	entry := func(requested, hash, checksum string) lockfile.LockPlugin {
		return lockfile.LockPlugin{ //nolint:exhaustruct // no extra
			ID: "a", Requested: requested, Version: "1.0.0", ChecksumAMD64: checksum, ChecksumARM64: checksum, ChecksumSourceHash: hash,
		}
	}
	ws := &config.Workspace{Plugins: config.PluginsSpec{ //nolint:exhaustruct // partial fixture
		Enable:   []string{"a"},
		Versions: map[string]config.PluginVersionOverride{"a": {Spec: "=1.0.0", Pin: "1.0.0"}}, //nolint:exhaustruct // pin only
	}}
	cur := sidecar.Version.Source.ChecksumSourceHash()
	cases := []struct {
		name     string
		plugin   *plugin.Plugin
		entry    lockfile.LockPlugin
		wantCode string
	}{
		{name: "same_source", plugin: sidecar, entry: entry("=1.0.0", cur, "c")},
		{name: "other_source", plugin: sidecar, entry: entry("=1.0.0", "old", "c"), wantCode: "err_lock_checksum_source_changed"},
		{name: "none_to_sidecar", plugin: sidecar, entry: entry("=1.0.0", "", "c"), wantCode: "err_lock_checksum_source_changed"},
		{name: "sidecar_to_none", plugin: none, entry: entry("=1.0.0", cur, "c"), wantCode: "err_lock_checksum_source_changed"},
		{name: "none_both", plugin: none, entry: entry("=1.0.0", "", "")},
		{name: "no_hash_checksum_none", plugin: none, entry: entry("=1.0.0", "", "c"), wantCode: "err_lock_checksum_source_changed"},
		{name: "requested_first", plugin: sidecar, entry: entry("latest", "old", "c"), wantCode: "err_lock_requested_mismatch"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			l := &lockfile.Lock{
				LockVersion: 1, InputsHash: lockfile.ComputeInputsHash(map[string]string{"a": "=1.0.0"}), Plugins: []lockfile.LockPlugin{tc.entry},
			}
			c := &generate.WorkspaceContext{WS: ws, Plugins: map[string]*plugin.Plugin{"a": tc.plugin}, Lock: l} //nolint:exhaustruct // partial fixture
			d := c.LockDrift("cocoon.lock")
			if tc.wantCode == "" {
				if d != nil {
					t.Fatalf("LockDrift = %+v, want nil", d)
				}
				return
			}
			if d == nil || d.Code != tc.wantCode {
				t.Fatalf("LockDrift = %+v, want code %s", d, tc.wantCode)
			}
			if d.Args[1] != "a" {
				t.Errorf("plugin arg = %v, want a", d.Args[1])
			}
		})
	}
}
