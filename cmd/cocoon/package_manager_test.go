package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const pmConfig = "[container]\nservice_name = \"dev\"\nusername = \"dev\"\nimage = %q\nimage_version = %q\n\n[plugins]\nenable = [%s]\n%s"

// pmPlugin writes a project plugin with the given install methods, the first
// of them the default, and package sections.
func pmPlugin(t *testing.T, dir, id, sections string, methods ...string) {
	t.Helper()
	pluginDir := filepath.Join(dir, ".cocoon", "plugins", id)
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		t.Fatal(err)
	}
	var toml strings.Builder
	fmt.Fprintf(&toml, "[metadata]\nname = %q\ndescription = \"x\"\nurl = \"https://example.com\"\n%s"+
		"[install]\nrequires_root = true\ndefault_method = %q\n", id, sections, methods[0])
	for _, m := range methods {
		fmt.Fprintf(&toml, "[install.methods.%s]\ndescription = \"x\"\n", m)
		writeExitTestFile(t, filepath.Join(pluginDir, "install."+m+".sh"), "#!/usr/bin/env bash\nset -euo pipefail\necho "+m+"\n")
	}
	toml.WriteString("[version]\nversion_capable = false\n")
	writeExitTestFile(t, filepath.Join(pluginDir, "plugin.toml"), toml.String())
}

// TestRunPackageManagerMismatch pins, for each setting the base image's package
// manager cannot serve, that gen and lock stop with exit code 1 and what they
// say in both languages; and that the settings that do work pass.
func TestRunPackageManagerMismatch(t *testing.T) {
	const apt, dnf = "[apt]\npackages = [\"x1\"]\n", "[dnf]\npackages = [\"x1\"]\n"
	al := func(enable, rest string) string { return fmt.Sprintf(pmConfig, "amazonlinux", "2023", enable, rest) }
	deb := func(enable, rest string) string { return fmt.Sprintf(pmConfig, "debian", "12", enable, rest) }
	cases := []struct {
		name, config string
		sections     string   // of the project plugin my-tool
		methods      []string // of the project plugin my-tool
		en, ja       string   // "" = passes
	}{
		{
			name: "apt-section", config: al("", apt),
			en: `apt: [apt] cannot be used with image = "amazonlinux" (its packages are installed with dnf). Write dnf package names in [dnf] instead`,
			ja: `apt: [apt] は image = "amazonlinux" では使えません（パッケージは dnf で入れます）。[dnf] に dnf のパッケージ名で書いてください`,
		},
		{
			name: "dnf-section", config: deb("", dnf),
			en: `dnf: [dnf] cannot be used with image = "debian" (its packages are installed with apt). Write them in [apt] instead`,
			ja: `dnf: [dnf] は image = "debian" では使えません（パッケージは apt で入れます）。[apt] に書いてください`,
		},
		{
			name: "tag", config: fmt.Sprintf(pmConfig, "amazonlinux", "2", "", ""),
			en: `cocoon supports only the amazonlinux tags 2023 and 2023. followed by digits and dots (got: 2)`,
			ja: `amazonlinux で使えるのは 2023 か、2023. の後が数字と点だけのタグです（指定値: 2）`,
		},
		{
			name: "packages-unknown", config: al(`"my-tool"`, ""), sections: apt, methods: []string{"binary"},
			en: `plugins.enable.0: cocoon does not know which packages plugin "my-tool" needs on image = "amazonlinux". In its plugin.toml, set [dnf].packages to the dnf package names ([] when it needs none), or remove it from [plugins].enable`,
			ja: `plugins.enable.0: プラグイン "my-tool" が image = "amazonlinux" で要るパッケージが分かりません。plugin.toml の [dnf].packages に dnf のパッケージ名を書くか（要らなければ []）、[plugins].enable から外してください`,
		},
		{
			name: "packages-unknown-on-apt", config: deb(`"my-tool"`, ""), sections: dnf, methods: []string{"binary"},
			en: `which packages plugin "my-tool" needs on image = "debian". In its plugin.toml, set [apt].packages to the apt`,
			ja: `プラグイン "my-tool" が image = "debian" で要るパッケージが分かりません。plugin.toml の [apt].packages に apt の`,
		},
		{
			name: "no-method", config: al(`"my-tool"`, ""), methods: []string{"apt"},
			en: `plugins.enable.0: plugin "my-tool" has no way to install on image = "amazonlinux". Add [install.methods.dnf] to its plugin.toml and install.dnf.sh beside it, or remove it from [plugins].enable`,
			ja: `plugins.enable.0: プラグイン "my-tool" には image = "amazonlinux" で使える入れ方がありません。plugin.toml に [install.methods.dnf] を、同じ場所に install.dnf.sh を足すか、[plugins].enable から外してください`,
		},
		{
			name: "no-method-on-apt", config: deb(`"my-tool"`, ""), methods: []string{"dnf"},
			en: `plugin "my-tool" has no way to install on image = "debian". Add [install.methods.apt]`,
			ja: `プラグイン "my-tool" には image = "debian" で使える入れ方がありません。plugin.toml に [install.methods.apt] を`,
		},
		{
			name: "chosen-method", config: al(`"my-tool"`, "[plugins.methods]\nmy-tool = \"apt\"\n"), methods: []string{"apt", "dnf"},
			en: `plugins.methods.my-tool: plugin "my-tool": install method "apt" cannot be used with image = "amazonlinux"; use one of: dnf`,
			ja: `plugins.methods.my-tool: プラグイン "my-tool" の入れ方 "apt" は image = "amazonlinux" では使えません。選べるのは dnf です`,
		},
		{
			name: "default-method", config: al(`"my-tool"`, ""), methods: []string{"apt", "binary", "installer"},
			en: `plugins.enable.0: plugin "my-tool" installs with "apt" by default, which image = "amazonlinux" does not have. Set [plugins.methods] my-tool to one of: binary, installer`,
			ja: `plugins.enable.0: プラグイン "my-tool" の既定の入れ方 "apt" は image = "amazonlinux" では使えません。[plugins.methods] の my-tool に、使える入れ方を書いてください: binary, installer`,
		},
		{name: "ok-empty-dnf-packages", config: al(`"my-tool"`, ""), sections: apt + "[dnf]\npackages = []\n", methods: []string{"binary"}},
		{name: "ok-empty-apt-packages", config: al(`"my-tool"`, ""), sections: "[apt]\npackages = []\n", methods: []string{"binary"}},
		{name: "ok-dnf-method", config: al(`"my-tool"`, ""), sections: apt + dnf, methods: []string{"apt", "dnf"}},
		{name: "ok-other-method", config: al(`"my-tool"`, "[plugins.methods]\nmy-tool = \"binary\"\n"), methods: []string{"apt", "binary"}},
		// What the image's own repositories lack may come from the added ones.
		{name: "ok-repo-packages", config: al("", "[dnf]\npackages = [\"fzf\"]\nrepo_packages = [\"spal-release\"]\n")},
		{
			name:   "ok-repos",
			config: al("", "[dnf]\npackages = [\"fzf\"]\n[[dnf.repos]]\nname = \"x\"\nurl = \"https://example.com/r\"\nkey_url = \"https://example.com/k\"\n"),
		},
	}
	for _, tc := range cases {
		for lang, want := range map[string]string{"en": tc.en, "ja": tc.ja} {
			for _, command := range []string{"gen", "lock"} {
				t.Run(tc.name+"/"+lang+"/"+command, func(t *testing.T) {
					dir := t.TempDir()
					writeExitTestFile(t, filepath.Join(dir, "cocoon.toml"), tc.config)
					if tc.methods != nil {
						pmPlugin(t, dir, "my-tool", tc.sections, tc.methods...)
					}
					t.Setenv("HOME", t.TempDir())
					t.Setenv("COCOON_LANG", lang)
					t.Chdir(dir)
					wantCode := 1
					if want == "" {
						wantCode = 0
					}
					var stdout, stderr bytes.Buffer
					if got := run([]string{command}, &stdout, &stderr); got != wantCode {
						t.Fatalf("exit code = %d, want %d (stderr %q)", got, wantCode, stderr.String())
					}
					if !strings.Contains(stderr.String(), want) {
						t.Errorf("stderr = %q, want it to contain %q", stderr.String(), want)
					}
				})
			}
		}
	}
}
