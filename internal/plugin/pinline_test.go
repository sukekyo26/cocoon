package plugin_test

import (
	"testing"

	"github.com/sukekyo26/cocoon/internal/plugin"
)

// TestFormatEnableEntry pins the enable-array element formatter by category:
// a bare version is written after "=", a "v"-prefixed version round-trips,
// and no version ("") is the bare id.
func TestFormatEnableEntry(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, id, version, want string
	}{
		{"exact", "go", "1.23.4", "go=1.23.4"},
		{"exact_v_prefix", "zig", "v0.14.0", "zig=v0.14.0"},
		{"no_version_is_bare_id", "uv", "", "uv"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := plugin.FormatEnableEntry(tc.id, tc.version); got != tc.want {
				t.Errorf("FormatEnableEntry(%q, %q) = %q, want %q", tc.id, tc.version, got, tc.want)
			}
		})
	}
}
