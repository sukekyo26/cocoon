package plugin_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/plugin"
)

func settingsTestPlugins() map[string]*plugin.Plugin {
	methods := func(def string, names ...string) plugin.Install {
		m := make(map[string]plugin.InstallMethod, len(names))
		for _, n := range names {
			m[n] = plugin.InstallMethod{Description: n}
		}
		return plugin.Install{DefaultMethod: def, Methods: m}
	}
	sidecar := &plugin.VersionSource{Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumSidecar}}
	none := &plugin.VersionSource{Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumNone}}
	android := methods("archive", "archive")
	android.ExtraVersions = map[string]plugin.ExtraVersionSpec{
		"api_level":      {Env: "ANDROID_SDK_API_LEVEL", Default: "35"},
		"build_tools":    {Env: "ANDROID_SDK_BUILD_TOOLS", Default: "35.0.0"},
		"extra_packages": {Env: "ANDROID_SDK_EXTRA_PACKAGES", Default: "", List: true},
	}
	shared := true
	return map[string]*plugin.Plugin{
		"go":          {Install: methods("archive", "archive"), Version: plugin.Version{VersionCapable: true, Source: sidecar}},
		"copilot-cli": {Install: methods("binary", "binary", "installer"), Version: plugin.Version{VersionCapable: true, Source: none}},
		"apt-tool":    {Install: methods("apt", "apt"), Version: plugin.Version{VersionCapable: true}},
		"android-sdk": {Install: android, Version: plugin.Version{VersionCapable: true, SharedChecksum: &shared}},
		"nerd-fonts":  {Install: methods("archive", "archive"), Version: plugin.Version{VersionCapable: true, SharedChecksum: &shared, Source: sidecar}},
		"pgp-tool":    {Install: methods("binary", "binary"), Version: plugin.Version{VersionCapable: true, Verify: plugin.VerifyPGP}},
		"pgp-sidecar": {Install: methods("binary", "binary"), Version: plugin.Version{VersionCapable: true, Verify: plugin.VerifyPGP, Source: sidecar}},
		"docker-cli":  {Install: methods("apt", "apt"), Version: plugin.Version{VersionCapable: false}},
		"legacy":      {Version: plugin.Version{VersionCapable: true}},
	}
}

// TestCheckSettings pins each rule CheckSettings owns: the location and the
// message code of every problem, in order, and nil for settings that fit.
func TestCheckSettings(t *testing.T) {
	t.Parallel()
	sum := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	sameSum, otherSum := strings.Clone(sum), strings.Repeat("b", 64)
	type want struct{ loc, code string }
	cases := []struct {
		name    string
		enable  []string
		methods map[string]string
		options map[string]config.PluginVersionOverride
		pins    map[string]string
		want    []want
	}{
		{
			name: "method_undeclared", enable: []string{"go"}, methods: map[string]string{"go": "nosuch"},
			want: []want{{"plugins.methods.go", "err_field_plugins_method_undeclared"}},
		},
		{
			name: "method_case_differs", enable: []string{"go"}, methods: map[string]string{"go": "Archive"},
			want: []want{{"plugins.methods.go", "err_field_plugins_method_undeclared"}},
		},
		{name: "method_declared", enable: []string{"copilot-cli"}, methods: map[string]string{"copilot-cli": "installer"}},
		{name: "method_on_plugin_without_methods_left_to_loader", enable: []string{"legacy"}, methods: map[string]string{"legacy": "binary"}},
		{name: "method_id_not_loaded_skipped", enable: []string{"go"}, methods: map[string]string{"nosuch": "binary"}},
		{
			name: "option_none_declared", enable: []string{"go"},
			options: map[string]config.PluginVersionOverride{"go": {Extra: map[string]string{"foo": "1"}}},
			want:    []want{{"plugins.options.go.foo", "err_field_plugins_option_none"}},
		},
		{
			name: "option_undeclared_case_differs", enable: []string{"android-sdk"},
			options: map[string]config.PluginVersionOverride{"android-sdk": {Extra: map[string]string{"API_LEVEL": "36"}}},
			want:    []want{{"plugins.options.android-sdk.API_LEVEL", "err_field_plugins_option_undeclared"}},
		},
		{
			name: "options_declared_and_list_array", enable: []string{"android-sdk"},
			options: map[string]config.PluginVersionOverride{"android-sdk": {
				Extra:       map[string]string{"api_level": "36", "extra_packages": "emulator platform-tools"},
				ExtraArrays: map[string]struct{}{"extra_packages": {}},
			}},
		},
		{
			name: "option_array_on_single_value", enable: []string{"android-sdk"},
			options: map[string]config.PluginVersionOverride{"android-sdk": {
				Extra:       map[string]string{"api_level": "36 37"},
				ExtraArrays: map[string]struct{}{"api_level": {}},
			}},
			want: []want{{"plugins.options.android-sdk.api_level", "err_field_plugins_option_not_list"}},
		},
		{
			name: "pin_not_capable", enable: []string{"go", "docker-cli"}, pins: map[string]string{"docker-cli": "=1.0.0"},
			want: []want{{"plugins.enable.1", "err_field_plugins_pin_not_capable"}},
		},
		{
			name: "latest_not_capable", enable: []string{"docker-cli"}, pins: map[string]string{"docker-cli": config.VersionSpecLatest},
			want: []want{{"plugins.enable.0", "err_field_plugins_pin_not_capable"}},
		},
		{name: "bare_not_capable", enable: []string{"docker-cli"}},
		{name: "pin_capable", enable: []string{"go"}, pins: map[string]string{"go": "=1.23.4"}},
		{
			name: "options_table_not_capable_says_table_only", enable: []string{"docker-cli"},
			options: map[string]config.PluginVersionOverride{"docker-cli": {Extra: map[string]string{"foo": "1"}}},
			want:    []want{{"plugins.options.docker-cli", "err_field_plugins_options_not_capable"}},
		},
		{
			name: "empty_options_table_not_capable", enable: []string{"docker-cli"},
			options: map[string]config.PluginVersionOverride{"docker-cli": {}},
			want:    []want{{"plugins.options.docker-cli", "err_field_plugins_options_not_capable"}},
		},
		{
			name: "checksum_installer_method", enable: []string{"copilot-cli"}, methods: map[string]string{"copilot-cli": "installer"},
			options: map[string]config.PluginVersionOverride{"copilot-cli": {ChecksumAmd64: &sum}},
			want:    []want{{"plugins.options.copilot-cli.checksum_amd64", "err_field_plugins_checksum_method"}},
		},
		{
			name: "checksum_apt_default_method_both_keys", enable: []string{"apt-tool"},
			options: map[string]config.PluginVersionOverride{"apt-tool": {ChecksumAmd64: &sum, ChecksumArm64: &sum}},
			want: []want{
				{"plugins.options.apt-tool.checksum_amd64", "err_field_plugins_checksum_method"},
				{"plugins.options.apt-tool.checksum_arm64", "err_field_plugins_checksum_method"},
			},
		},
		{
			name: "checksum_pgp", enable: []string{"pgp-tool"},
			options: map[string]config.PluginVersionOverride{"pgp-tool": {ChecksumArm64: &sum}},
			want:    []want{{"plugins.options.pgp-tool.checksum_arm64", "err_field_plugins_checksum_verify"}},
		},
		{
			name: "checksum_verify_before_auto", enable: []string{"pgp-sidecar"},
			options: map[string]config.PluginVersionOverride{"pgp-sidecar": {ChecksumAmd64: &sum}},
			want:    []want{{"plugins.options.pgp-sidecar.checksum_amd64", "err_field_plugins_checksum_verify"}},
		},
		{
			name: "checksum_auto_resolved", enable: []string{"go"},
			options: map[string]config.PluginVersionOverride{"go": {ChecksumAmd64: &sum}},
			want:    []want{{"plugins.options.go.checksum_amd64", "err_field_plugins_checksum_auto"}},
		},
		{
			name: "checksum_method_before_auto", enable: []string{"copilot-cli"}, methods: map[string]string{"copilot-cli": "installer"},
			options: map[string]config.PluginVersionOverride{"copilot-cli": {ChecksumAmd64: &sum}},
			want:    []want{{"plugins.options.copilot-cli.checksum_amd64", "err_field_plugins_checksum_method"}},
		},
		{
			name: "checksum_binary_none_source", enable: []string{"copilot-cli"},
			options: map[string]config.PluginVersionOverride{"copilot-cli": {ChecksumAmd64: &sum}},
		},
		{
			name: "checksum_with_unknown_method_left_to_methods", enable: []string{"copilot-cli"}, methods: map[string]string{"copilot-cli": "nosuch"},
			options: map[string]config.PluginVersionOverride{"copilot-cli": {ChecksumAmd64: &sum}},
			want:    []want{{"plugins.methods.copilot-cli", "err_field_plugins_method_undeclared"}},
		},
		{
			name: "checksum_shared_differ", enable: []string{"android-sdk"},
			options: map[string]config.PluginVersionOverride{"android-sdk": {ChecksumAmd64: &sum, ChecksumArm64: &otherSum}},
			want:    []want{{"plugins.options.android-sdk.checksum_arm64", "err_field_plugins_checksum_shared_differ"}},
		},
		{
			name: "checksum_shared_same", enable: []string{"android-sdk"},
			options: map[string]config.PluginVersionOverride{"android-sdk": {ChecksumAmd64: &sum, ChecksumArm64: &sameSum}},
		},
		{
			name: "checksum_shared_amd64_only", enable: []string{"android-sdk"},
			options: map[string]config.PluginVersionOverride{"android-sdk": {ChecksumAmd64: &sum}},
		},
		{
			name: "checksum_shared_arm64_only", enable: []string{"android-sdk"},
			options: map[string]config.PluginVersionOverride{"android-sdk": {ChecksumArm64: &otherSum}},
		},
		{
			name: "checksum_per_arch_differ", enable: []string{"copilot-cli"},
			options: map[string]config.PluginVersionOverride{"copilot-cli": {ChecksumAmd64: &sum, ChecksumArm64: &otherSum}},
		},
		{
			name: "checksum_shared_differ_auto_resolved_says_auto_only", enable: []string{"nerd-fonts"},
			options: map[string]config.PluginVersionOverride{"nerd-fonts": {ChecksumAmd64: &sum, ChecksumArm64: &otherSum}},
			want: []want{
				{"plugins.options.nerd-fonts.checksum_amd64", "err_field_plugins_checksum_auto"},
				{"plugins.options.nerd-fonts.checksum_arm64", "err_field_plugins_checksum_auto"},
			},
		},
		{
			name: "collects_all_in_order", enable: []string{"go", "copilot-cli", "docker-cli"},
			methods: map[string]string{"go": "nosuch", "copilot-cli": "nope"},
			pins:    map[string]string{"docker-cli": "=1"},
			options: map[string]config.PluginVersionOverride{"go": {Extra: map[string]string{"foo": "1", "bar": "2"}}},
			want: []want{
				{"plugins.enable.2", "err_field_plugins_pin_not_capable"},
				{"plugins.methods.copilot-cli", "err_field_plugins_method_undeclared"},
				{"plugins.methods.go", "err_field_plugins_method_undeclared"},
				{"plugins.options.go.bar", "err_field_plugins_option_none"},
				{"plugins.options.go.foo", "err_field_plugins_option_none"},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			spec := config.PluginsSpec{Enable: tc.enable, Methods: tc.methods, Versions: map[string]config.PluginVersionOverride{}}
			spec.OptionsRaw = map[string]any{}
			for id, ov := range tc.options {
				spec.Versions[id] = ov
				spec.OptionsRaw[id] = map[string]any{}
			}
			for id, pin := range tc.pins {
				ov := spec.Versions[id]
				ov.Spec = pin
				spec.Versions[id] = ov
			}
			err := plugin.CheckSettings(spec, settingsTestPlugins(), "cocoon.toml")
			if tc.want == nil {
				require.NoError(t, err)
				return
			}
			var verr *config.ValidationError
			require.ErrorAs(t, err, &verr)
			require.Equal(t, "cocoon.toml", verr.Path)
			got := make([]want, 0, len(verr.Errors))
			for _, fe := range verr.Errors {
				got = append(got, want{fe.LocString(), fe.Code})
			}
			require.Equal(t, tc.want, got)
		})
	}
}

// TestCheckSettingsListsDeclaredNames pins that the method and option
// messages name what the plugin declares, sorted, so the user can pick one.
func TestCheckSettingsListsDeclaredNames(t *testing.T) {
	t.Parallel()
	spec := config.PluginsSpec{
		Enable:     []string{"copilot-cli", "android-sdk"},
		Methods:    map[string]string{"copilot-cli": "nosuch"},
		OptionsRaw: map[string]any{"android-sdk": map[string]any{}},
		Versions: map[string]config.PluginVersionOverride{
			"android-sdk": {Extra: map[string]string{"api_lvl": "36"}},
		},
	}
	err := plugin.CheckSettings(spec, settingsTestPlugins(), "cocoon.toml")
	var verr *config.ValidationError
	require.ErrorAs(t, err, &verr)
	require.Len(t, verr.Errors, 2)
	require.Equal(t, []any{"copilot-cli", "nosuch", "binary, installer"}, verr.Errors[0].Args)
	require.Equal(t, []any{"android-sdk", "api_lvl", "api_level, build_tools, extra_packages"}, verr.Errors[1].Args)
}

// TestCheckSettingsEnableIndexIsTheWrittenEntry pins that the enable index
// CheckSettings reports is the index of the entry in the config file, for a
// config that went through LoadWorkspace (Enable keeps EnableRaw's order).
func TestCheckSettingsEnableIndexIsTheWrittenEntry(t *testing.T) {
	t.Parallel()
	body := "[container]\nservice_name = \"dev\"\nusername = \"dev\"\nimage = \"debian\"\nimage_version = \"12\"\n" +
		"[plugins]\nenable = [\"go=1.23.4\", \"copilot-cli\", \"docker-cli=latest\"]\n"
	path := filepath.Join(t.TempDir(), "cocoon.toml")
	require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
	ws, err := config.LoadWorkspace(path)
	require.NoError(t, err)
	err = plugin.CheckSettings(ws.Plugins, settingsTestPlugins(), path)
	var verr *config.ValidationError
	require.ErrorAs(t, err, &verr)
	require.Len(t, verr.Errors, 1)
	require.Equal(t, "plugins.enable.2", verr.Errors[0].LocString())
}
