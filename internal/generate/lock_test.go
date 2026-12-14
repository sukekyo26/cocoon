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
