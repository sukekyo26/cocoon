package gencli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// myPluginTOML is a project plugin with one binary method. capable makes it
// version_capable, and extra goes at the end of its [install] table.
func myPluginTOML(capable bool, extra string) string {
	body := `[metadata]
name = "My"
description = "mine"
url = "https://example.com"

[install]
requires_root = true
default_method = "binary"

[install.methods.binary]
description = "x"
` + extra + `
[version]
`
	if !capable {
		return body + "version_capable = false\n"
	}
	return body + `version_capable = true

[version.source.latest]
type = "github-release"
repo = "a/b"

[version.source.checksum]
type = "none"
`
}

// seedMyPlugin writes the project plugin myp under work with files beside
// its plugin.toml (name to content).
func seedMyPlugin(t *testing.T, work, pluginTOML string, files map[string]string) {
	t.Helper()
	dir := filepath.Join(work, ".cocoon", "plugins", "myp")
	mustDo(t, os.MkdirAll(dir, 0o755))
	mustDo(t, os.WriteFile(filepath.Join(dir, "plugin.toml"), []byte(pluginTOML), 0o600))
	for name, body := range files {
		mustDo(t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600))
	}
}

// writeGenConfig writes cocoon.toml in work enabling enable, with tail after it.
func writeGenConfig(t *testing.T, work, enable, tail string) {
	t.Helper()
	body := strings.Replace(minimalWorkspaceTOML, "enable = []", "enable = ["+enable+"]", 1) + tail
	mustDo(t, os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte(body), 0o600))
}

// TestGen_OptionsVersionAndPinAreKnobs pins that version and pin, which older
// versions kept for the main version, are knobs a plugin may declare under
// [install.extra_versions]: the values set in [plugins.options] reach the
// install step.
func TestGen_OptionsVersionAndPinAreKnobs(t *testing.T) {
	// No t.Parallel(): t.Setenv blocks parallel execution.
	work := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	pinEnglish(t)
	seedMyPlugin(t, work, myPluginTOML(true, `
[install.extra_versions]
version = { env = "MY_VERSION", default = "1" }
pin = { env = "MY_PIN", default = "1" }
`), map[string]string{"install.binary.sh": "echo hi\n"})
	writeGenConfig(t, work, `"myp=1.0.0"`, "\n[plugins.options]\nmyp = { version = \"2\", pin = \"3\" }\n")
	runGenIn(t, work)
	dockerfile, err := os.ReadFile(filepath.Join(work, ".devcontainer", "Dockerfile"))
	mustDo(t, err)
	for _, want := range []string{`MY_VERSION="2"`, `MY_PIN="3"`} {
		if !strings.Contains(string(dockerfile), want) {
			t.Errorf("Dockerfile missing %s", want)
		}
	}
}

// TestGen_OptionsVersionAndPinUndeclared pins that version and pin in
// [plugins.options] stop gen as keys the plugin does not declare, without a
// note on older versions.
func TestGen_OptionsVersionAndPinUndeclared(t *testing.T) {
	cases := []struct{ name, enable, options, want string }{
		{"no_options_version", `"shellcheck"`, `shellcheck = { version = "0.10.0" }`, `plugin "shellcheck" declares no options under [install.extra_versions]`},
		{"no_options_pin", `"shellcheck"`, `shellcheck = { pin = "0.10.0" }`, `plugin "shellcheck" declares no options under [install.extra_versions]`},
		{"other_options_version", `"android-sdk"`, `android-sdk = { version = "1" }`, `plugin "android-sdk" declares no option "version" under [install.extra_versions]; use one of: api_level, build_tools, extra_packages`},
		{"not_capable", `"myp"`, `myp = { version = "2" }`, `plugin "myp" is not version_capable and takes no [plugins.options]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// No t.Parallel(): t.Setenv blocks parallel execution.
			work := t.TempDir()
			t.Setenv("HOME", t.TempDir())
			pinEnglish(t)
			seedMyPlugin(t, work, myPluginTOML(false, ""), map[string]string{"install.binary.sh": "echo hi\n"})
			writeGenConfig(t, work, tc.enable, "\n[plugins.options]\n"+tc.options+"\n")
			t.Chdir(work)
			_, _, err := runGenArgs(t)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

// TestGen_InstallShIsNotCopied pins that an install.sh beside plugin.toml is
// neither read nor written to .devcontainer/plugins/: only the scripts of the
// plugin's methods are.
func TestGen_InstallShIsNotCopied(t *testing.T) {
	// No t.Parallel(): t.Setenv blocks parallel execution.
	work := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	pinEnglish(t)
	seedMyPlugin(t, work, myPluginTOML(false, ""), map[string]string{
		"install.binary.sh": "echo method\n",
		"install.sh":        "echo other\n",
	})
	writeGenConfig(t, work, `"myp"`, "")
	runGenIn(t, work)
	entries, err := os.ReadDir(filepath.Join(work, ".devcontainer", "plugins", "myp"))
	mustDo(t, err)
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if strings.Join(names, ",") != "install.binary.sh" {
		t.Errorf("plugins/myp holds %v, want only install.binary.sh", names)
	}
}
