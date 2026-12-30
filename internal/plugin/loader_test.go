package plugin_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/plugin"
	"github.com/sukekyo26/cocoon/internal/suggest"
)

func TestLoad_Sample(t *testing.T) {
	t.Parallel()

	p, err := plugin.Load(filepath.Join("testdata", "plugin_sample.toml"))
	require.NoError(t, err)
	require.Equal(t, "Sample", p.Metadata.Name)
	require.True(t, p.Install.RequiresRoot)
	require.Equal(t, []string{"/home/${USERNAME}/.sample"}, p.Install.Volumes)
	require.Equal(t, map[string]string{"SAMPLE_HOME": "/home/${USERNAME}/.sample"}, p.Install.Env)
	require.False(t, p.Version.VersionCapable)
}

func TestLoad_MissingFile(t *testing.T) {
	t.Parallel()
	_, err := plugin.Load(filepath.Join(t.TempDir(), "missing.toml"))
	require.Error(t, err)
}

// TestLoad_RejectsRetiredUserDirsField pins the contract that the
// removed [install].user_dirs field surfaces as a strict-unmarshal error
// rather than being silently ignored, so authors discover the migration
// to [install].volumes immediately.
func TestLoad_RejectsRetiredUserDirsField(t *testing.T) {
	t.Parallel()

	body := []byte(`[metadata]
name = "Retired"
description = "uses removed user_dirs (https://example.com)"

[install]
requires_root = true
user_dirs = ["/home/${USERNAME}/.cache/x"]

[version]
version_capable = false
`)
	dir := t.TempDir()
	path := filepath.Join(dir, "plugin.toml")
	require.NoError(t, os.WriteFile(path, body, 0o600))

	_, err := plugin.Load(path)
	require.Error(t, err)
	if !strings.Contains(err.Error(), "user_dirs") {
		t.Errorf("expected error to mention user_dirs, got %v", err)
	}
}

// writeSamplePlugin copies testdata/plugin_sample.toml and its install
// script into dir/<id>/, a plugin the loader accepts.
func writeSamplePlugin(t *testing.T, dir, id string) {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "plugin_sample.toml"))
	require.NoError(t, err)
	scriptBody, err := os.ReadFile(filepath.Join("testdata", "install.installer.sh"))
	require.NoError(t, err)
	pluginDir := filepath.Join(dir, id)
	require.NoError(t, os.MkdirAll(pluginDir, 0o755))
	//nolint:gosec // pluginDir is built from t.TempDir + a literal id.
	require.NoError(t, os.WriteFile(filepath.Join(pluginDir, "plugin.toml"), body, 0o600))
	//nolint:gosec // pluginDir is built from t.TempDir + a literal id.
	require.NoError(t, os.WriteFile(filepath.Join(pluginDir, "install.installer.sh"), scriptBody, 0o600))
}

// TestLoad_InstallShIsNotRead pins that an install.sh beside plugin.toml is
// not a plugin file: whatever it is, the plugin loads from its plugin.toml path
// and from a layer, and install.sh is not among its scripts.
func TestLoad_InstallShIsNotRead(t *testing.T) {
	t.Parallel()
	shapes := map[string]func(t *testing.T, p string){
		"file": func(t *testing.T, p string) {
			t.Helper()
			require.NoError(t, os.WriteFile(p, []byte("#!/bin/sh\n"), 0o600))
		},
		"broken link": func(t *testing.T, p string) { t.Helper(); require.NoError(t, os.Symlink("gone", p)) },
		"loop":        func(t *testing.T, p string) { t.Helper(); require.NoError(t, os.Symlink("install.sh", p)) },
		"directory":   func(t *testing.T, p string) { t.Helper(); require.NoError(t, os.Mkdir(p, 0o755)) },
	}
	for name, mk := range shapes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writeSamplePlugin(t, dir, "sample")
			mk(t, filepath.Join(dir, "sample", "install.sh"))
			_, err := plugin.Load(filepath.Join(dir, "sample", "plugin.toml"))
			require.NoError(t, err)
			layered := newLayered(t, makeEmbedded(), "", dir)
			_, err = plugin.LoadEnabledFromFS(layered, []string{"sample"}, "/work/cocoon.toml", "")
			require.NoError(t, err)
		})
	}
}

// TestLoadEnabledFromFS_MissingPluginsAreOneConfigError pins that every enabled
// id without a plugin.toml is reported, in enable order, as one
// *config.ValidationError on the config path at plugins.enable.<index>, with the
// ids near it.
func TestLoadEnabledFromFS_MissingPluginsAreOneConfigError(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeSamplePlugin(t, dir, "sample")
	const configPath = "/work/cocoon.toml"

	out, err := plugin.LoadEnabledFromFS(os.DirFS(dir), []string{"sample", "nosuch", "simple"}, configPath, dir)
	var ve *config.ValidationError
	require.ErrorAs(t, err, &ve)
	require.Nil(t, out)
	require.Equal(t, configPath, ve.Path)
	require.Equal(t, []config.FieldError{
		{Loc: []string{"plugins", "enable", "1"}, Code: "err_field_plugins_enable_unknown_plugin", Args: []any{"nosuch", suggest.Hint(nil)}},
		{Loc: []string{"plugins", "enable", "2"}, Code: "err_field_plugins_enable_unknown_plugin", Args: []any{"simple", suggest.Hint{"sample"}}},
	}, ve.Errors)
}

func TestLoadEnabledFromFS_LoadsExistingPlugin(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeSamplePlugin(t, dir, "sample")

	out, err := plugin.LoadEnabledFromFS(os.DirFS(dir), []string{"sample"}, "", dir)
	require.NoError(t, err)
	require.Len(t, out, 1)
	require.Contains(t, out, "sample")
}

// TestLoadEnabledFromFS_NilSrcReturnsSentinel pins the contract
// documented on LoadEnabledFromFS: a nil source surfaces ErrNilPluginsFS
// instead of panicking inside fs.Stat. Both an empty and a non-empty
// enable list are exercised so the early return short-circuits in both
// cases (a nil fs is a programming error regardless of what was asked).
func TestLoadEnabledFromFS_NilSrcReturnsSentinel(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		enabled []string
	}{
		{name: "empty_enable_list", enabled: nil},
		{name: "non_empty_enable_list", enabled: []string{"foo"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			out, err := plugin.LoadEnabledFromFS(nil, tc.enabled, "", "")
			if !errors.Is(err, plugin.ErrNilPluginsFS) {
				t.Fatalf("err = %v, want errors.Is(.., ErrNilPluginsFS)", err)
			}
			if out != nil {
				t.Errorf("out = %v, want nil on error", out)
			}
		})
	}
}

const methodTOMLBody = `
[metadata]
name = "x"
description = "y"
url = "https://example.com/x"

[install]
default_method = "official"

[install.methods.official]
description = "Official installer"

[install.methods.binary]
description = "Direct binary"

[version]
version_capable = false
`

// TestLoad_MethodScriptMissing pins that Load rejects a plugin declaring
// [install.methods.<name>] when the matching install.<name>.sh file is
// missing from the same directory.
func TestLoad_MethodScriptMissing(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	tomlPath := filepath.Join(dir, "plugin.toml")
	require.NoError(t, os.WriteFile(tomlPath, []byte(methodTOMLBody), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "install.official.sh"), []byte("#!/bin/sh\n"), 0o600))
	// install.binary.sh intentionally absent.
	_, err := plugin.Load(tomlPath)
	require.Error(t, err)
	require.Contains(t, err.Error(), "install.binary.sh does not exist")
}

// TestLoad_MethodScriptsPresent pins the happy path: all declared
// methods have their install.<name>.sh and Load succeeds.
func TestLoad_MethodScriptsPresent(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	tomlPath := filepath.Join(dir, "plugin.toml")
	require.NoError(t, os.WriteFile(tomlPath, []byte(methodTOMLBody), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "install.official.sh"), []byte("#!/bin/sh\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "install.binary.sh"), []byte("#!/bin/sh\n"), 0o600))
	p, err := plugin.Load(tomlPath)
	require.NoError(t, err)
	require.Equal(t, "official", p.Install.DefaultMethod)
	require.Contains(t, p.Install.Methods, "official")
	require.Contains(t, p.Install.Methods, "binary")
}

// TestLoad_RequiresInstallMethods pins the new mandatory invariant:
// every plugin.toml must declare at least one [install.methods.<name>]
// entry. Single-method plugins still need one entry; the legacy
// "no [install.methods] → use install.sh" path is gone.
func TestLoad_RequiresInstallMethods(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	tomlPath := filepath.Join(dir, "plugin.toml")
	body := `
[metadata]
name = "x"
description = "y"
url = "https://example.com/x"

[install]
requires_root = false

[version]
version_capable = false
`
	require.NoError(t, os.WriteFile(tomlPath, []byte(body), 0o600))
	_, err := plugin.Load(tomlPath)
	require.Error(t, err)
	require.Contains(t, err.Error(), "[install.methods] must declare at least one entry")
	require.Contains(t, err.Error(), "binary / installer / apt / dnf / archive")
}

// TestLoad_InstallShDoesNotStandInForAScript pins that an install.sh does not make
// up for what a plugin lacks, and adds no error of its own: a plugin without
// [install.methods], or without the script of a declared method, stops with
// that one error.
func TestLoad_InstallShDoesNotStandInForAScript(t *testing.T) {
	t.Parallel()
	noMethods := strings.Replace(methodTOMLBody, `default_method = "official"

[install.methods.official]
description = "Official installer"

[install.methods.binary]
description = "Direct binary"
`, "", 1)
	cases := []struct {
		name, body string
		scripts    []string
		code       string
	}{
		{name: "no methods", body: noMethods, code: "err_pval_methods_required"},
		{name: "method script missing", body: methodTOMLBody, scripts: []string{"install.official.sh"}, code: "err_pval_method_sh_missing"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			tomlPath := filepath.Join(dir, "plugin.toml")
			require.NoError(t, os.WriteFile(tomlPath, []byte(tc.body), 0o600))
			for _, s := range append(tc.scripts, "install.sh") {
				require.NoError(t, os.WriteFile(filepath.Join(dir, s), []byte("#!/bin/sh\n"), 0o600))
			}
			_, err := plugin.Load(tomlPath)
			var ve *config.ValidationError
			require.ErrorAs(t, err, &ve)
			require.Len(t, ve.Errors, 1, "errors: %v", ve.Errors)
			require.Equal(t, tc.code, ve.Errors[0].Code)
		})
	}
}

// TestLoad_DroppedFieldsAreUnknownKeys pins that [metadata] default and
// conflicts and [install] build_args stop the load as any unknown key does.
func TestLoad_DroppedFieldsAreUnknownKeys(t *testing.T) {
	t.Parallel()
	const metadata = "[metadata]\nname = \"x\"\ndescription = \"y\"\nurl = \"https://example.com/x\"\n"
	const install = "[install]\nrequires_root = false\ndefault_method = \"binary\"\n"
	const rest = "[install.methods.binary]\ndescription = \"x\"\n[version]\nversion_capable = false\n"
	cases := []struct {
		name string
		body string
		key  string
	}{
		{"metadata_default", metadata + "default = true\n" + install + rest, "default"},
		{"metadata_conflicts", metadata + "conflicts = [\"other\"]\n" + install + rest, "conflicts"},
		{"install_build_args", metadata + install + "build_args = [\"MY_VAL\"]\n" + rest, "build_args"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			tomlPath := filepath.Join(dir, "plugin.toml")
			require.NoError(t, os.WriteFile(tomlPath, []byte(tc.body), 0o600))
			require.NoError(t, os.WriteFile(filepath.Join(dir, "install.binary.sh"), []byte("#!/bin/sh\n"), 0o600))
			_, err := plugin.Load(tomlPath)
			var ve *config.ValidationError
			require.ErrorAs(t, err, &ve)
			require.Len(t, ve.Errors, 1, "errors: %v", ve.Errors)
			require.Equal(t, "err_toml_unknown_fields", ve.Errors[0].Code)
			require.Contains(t, err.Error(), tc.key)
		})
	}
}
