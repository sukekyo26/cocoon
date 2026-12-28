package plugin_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/plugin"
)

// TestResolveMethod_DefaultMethodUndeclaredFails pins that ResolveMethod
// returns a declared method or an error: a plugin whose default_method is not
// one of its [install.methods] fails with ErrDefaultMethodUndeclared, with or
// without a workspace override, rather than resolving to "".
func TestResolveMethod_DefaultMethodUndeclaredFails(t *testing.T) {
	t.Parallel()
	binary := map[string]plugin.InstallMethod{"binary": {Description: "x"}}
	cases := []struct {
		name    string
		install plugin.Install
		methods map[string]string
	}{
		{"no_methods", plugin.Install{}, nil},
		{"no_methods_with_override", plugin.Install{}, map[string]string{"x": "binary"}},
		{"empty_default", plugin.Install{Methods: binary}, nil},
		{"empty_default_with_override", plugin.Install{Methods: binary}, map[string]string{"x": "binary"}},
		{"undeclared_default", plugin.Install{DefaultMethod: "apt", Methods: binary}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := plugin.ResolveMethod(&plugin.Plugin{Install: tc.install}, "x", tc.methods, config.FamilyApt)
			require.ErrorIs(t, err, plugin.ErrDefaultMethodUndeclared)
			require.Empty(t, got)
		})
	}
}

// TestResolveMethod_WorkspaceOverrideWins pins that an explicit
// workspace override takes precedence over default_method.
func TestResolveMethod_WorkspaceOverrideWins(t *testing.T) {
	t.Parallel()
	p := &plugin.Plugin{
		Install: plugin.Install{
			DefaultMethod: "official",
			Methods: map[string]plugin.InstallMethod{
				"official": {Description: "x"},
				"binary":   {Description: "y"},
			},
		},
	}
	got, err := plugin.ResolveMethod(p, "x", map[string]string{"x": "binary"}, config.FamilyApt)
	require.NoError(t, err)
	require.Equal(t, "binary", got)
}

// TestResolveMethod_DefaultsWhenNoOverride pins that an absent / nil /
// empty-string workspace entry falls back to default_method.
func TestResolveMethod_DefaultsWhenNoOverride(t *testing.T) {
	t.Parallel()
	p := &plugin.Plugin{
		Install: plugin.Install{
			DefaultMethod: "official",
			Methods: map[string]plugin.InstallMethod{
				"official": {Description: "x"},
			},
		},
	}
	cases := []struct {
		name    string
		methods map[string]string
	}{
		{"nil_map", nil},
		{"empty_map", map[string]string{}},
		{"empty_string_value", map[string]string{"x": ""}},
		{"unrelated_id_set", map[string]string{"other": "binary"}},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := plugin.ResolveMethod(p, "x", tc.methods, config.FamilyApt)
			require.NoError(t, err)
			require.Equal(t, "official", got)
		})
	}
}

// TestResolveMethod_UnknownMethodIsSentinel pins the error class: the
// caller can distinguish "workspace points at a method the plugin
// doesn't declare" from other failures via errors.Is. The package
// message intentionally omits the plugin id; callers add their own
// id context to avoid duplicate wrapping.
func TestResolveMethod_UnknownMethodIsSentinel(t *testing.T) {
	t.Parallel()
	p := &plugin.Plugin{
		Install: plugin.Install{
			DefaultMethod: "official",
			Methods: map[string]plugin.InstallMethod{
				"official": {Description: "x"},
			},
		},
	}
	_, err := plugin.ResolveMethod(p, "x", map[string]string{"x": "ghost"}, config.FamilyApt)
	require.ErrorIs(t, err, plugin.ErrUnknownMethod)
	require.Contains(t, err.Error(), "ghost")
}

// TestResolveMethod_NilPluginIsSentinel pins fail-fast: a nil plugin
// pointer surfaces ErrNilPlugin instead of panicking on the dereference
// of p.Install.Methods.
func TestResolveMethod_NilPluginIsSentinel(t *testing.T) {
	t.Parallel()
	_, err := plugin.ResolveMethod(nil, "x", map[string]string{"x": "binary"}, config.FamilyApt)
	require.ErrorIs(t, err, plugin.ErrNilPlugin)
	require.Contains(t, err.Error(), `"x"`)
}

// TestMethodVerifiesByChecksum pins which install method categories consume the
// $CHECKSUM_AMD64 / $CHECKSUM_ARM64 env pair: only binary and archive download a
// discrete asset and run sha256sum -c. installer and apt verify by other means;
// any other (custom) category defaults to checksum-capable.
func TestMethodVerifiesByChecksum(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		method string
		want   bool
	}{
		{"binary", "binary", true},
		{"archive", "archive", true},
		{"installer", "installer", false},
		{"apt", "apt", false},
		{"dnf", "dnf", false},
		{"custom_category", "custom", true},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := plugin.MethodVerifiesByChecksum(tc.method); got != tc.want {
				t.Errorf("plugin.MethodVerifiesByChecksum(%q) = %v, want %v", tc.method, got, tc.want)
			}
		})
	}
}

// TestUsableMethods pins that the other package manager's method is left out and
// the rest come sorted.
func TestUsableMethods(t *testing.T) {
	t.Parallel()
	methods := func(names ...string) *plugin.Plugin {
		p := &plugin.Plugin{Install: plugin.Install{Methods: map[string]plugin.InstallMethod{}}}
		for _, m := range names {
			p.Install.Methods[m] = plugin.InstallMethod{Description: m}
		}
		return p
	}
	all := methods("installer", "dnf", "binary", "apt")
	require.Equal(t, []string{"apt", "binary", "installer"}, plugin.UsableMethods(all, config.FamilyApt))
	require.Equal(t, []string{"binary", "dnf", "installer"}, plugin.UsableMethods(all, config.FamilyDnf))
	require.Empty(t, plugin.UsableMethods(methods("apt"), config.FamilyDnf))
}

// TestResolveMethod_Family pins which method each package manager's images get.
func TestResolveMethod_Family(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		def     string
		methods []string
		chosen  string
		family  config.Family
		want    string // "" = ErrMethodWrongFamily
	}{
		{"binary-on-apt", "binary", []string{"binary"}, "", config.FamilyApt, "binary"},
		{"binary-on-dnf", "binary", []string{"binary"}, "", config.FamilyDnf, "binary"},
		{"binary-on-dnf-with-dnf", "binary", []string{"binary", "dnf"}, "", config.FamilyDnf, "binary"},
		{"apt-on-dnf-with-dnf", "apt", []string{"apt", "dnf"}, "", config.FamilyDnf, "dnf"},
		{"dnf-on-apt-with-apt", "dnf", []string{"apt", "dnf"}, "", config.FamilyApt, "apt"},
		{"apt-on-dnf", "apt", []string{"apt"}, "", config.FamilyDnf, ""},
		{"apt-on-dnf-with-binary", "apt", []string{"apt", "binary"}, "", config.FamilyDnf, ""},
		{"dnf-on-apt", "dnf", []string{"dnf"}, "", config.FamilyApt, ""},
		{"chosen-binary", "apt", []string{"apt", "binary", "dnf"}, "binary", config.FamilyDnf, "binary"},
		{"chosen-apt-on-dnf", "apt", []string{"apt", "dnf"}, "apt", config.FamilyDnf, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := &plugin.Plugin{Install: plugin.Install{DefaultMethod: tc.def, Methods: map[string]plugin.InstallMethod{}}}
			for _, m := range tc.methods {
				p.Install.Methods[m] = plugin.InstallMethod{Description: m}
			}
			got, err := plugin.ResolveMethod(p, "x", map[string]string{"x": tc.chosen}, tc.family)
			if tc.want == "" {
				require.ErrorIs(t, err, plugin.ErrMethodWrongFamily)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}
