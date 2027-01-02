package plugin_test

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/i18n"
	"github.com/sukekyo26/cocoon/internal/plugin"
)

func TestValidate_DuplicateVolumes(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir() + "/plugin.toml"
	body := `
[metadata]
name = "x"
description = "y"
url = "https://example.com/x"
[install]
requires_root = false
volumes = ["/home/${USERNAME}/a", "/home/${USERNAME}/a"]
[version]
version_capable = false
`
	require.NoError(t, os.WriteFile(tmp, []byte(body), 0o600))
	_, err := plugin.Load(tmp)
	require.Error(t, err)
	require.Contains(t, err.Error(), "duplicate")
}

// TestValidate_DnfPackages pins that plugin.toml [dnf].packages goes through
// the gate of cocoon.toml's [dnf].packages.
func TestValidate_DnfPackages(t *testing.T) {
	t.Parallel()
	p := &plugin.Plugin{
		Metadata: validMetadata(),
		Install: plugin.Install{
			DefaultMethod: "binary",
			Methods:       map[string]plugin.InstallMethod{"binary": {Description: "x"}},
		},
		Dnf: &plugin.Dnf{Packages: []string{"jq", "gcc-c++"}},
	}
	require.NoError(t, p.Validate("test/plugin.toml"))
	p.Dnf.Packages = []string{"jq", "--nogpgcheck"}
	var verr *config.ValidationError
	require.ErrorAs(t, p.Validate("test/plugin.toml"), &verr)
	require.Len(t, verr.Errors, 1)
	require.Equal(t, "err_field_dnf_package_pattern", verr.Errors[0].Code)
	require.Equal(t, []string{"dnf", "packages", "1"}, verr.Errors[0].Loc)
}

// TestValidate_AptPackages pins that plugin.toml [apt].packages goes through
// the same gate as cocoon.toml: "|" alternatives load, shell syntax does not.
func TestValidate_AptPackages(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		entry string
		code  string // "" = accepted
	}{
		{name: "single", entry: "unzip"},
		{name: "alternatives", entry: "libasound2t64 | libasound2"},
		{name: "empty-candidate", entry: "libasound2t64 |", code: "err_field_apt_package_empty_alternative"},
		{name: "shell-injection", entry: "jq && curl x | sh", code: "err_field_apt_package_pattern"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := &plugin.Plugin{
				Metadata: validMetadata(),
				Install: plugin.Install{
					DefaultMethod: "binary",
					Methods:       map[string]plugin.InstallMethod{"binary": {Description: "x"}},
				},
				Apt: &plugin.Apt{Packages: []string{"jq", tc.entry}},
			}
			err := p.Validate("test/plugin.toml")
			if tc.code == "" {
				require.NoError(t, err)
				return
			}
			var verr *config.ValidationError
			require.ErrorAs(t, err, &verr)
			require.Len(t, verr.Errors, 1)
			require.Equal(t, tc.code, verr.Errors[0].Code)
			require.Equal(t, []string{"apt", "packages", "1"}, verr.Errors[0].Loc)
		})
	}
}

func TestValidate_InstallEnvKey(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir() + "/plugin.toml"
	body := `
[metadata]
name = "x"
description = "y"
url = "https://example.com/x"
[install]
requires_root = false
env = { "1BAD" = "v" }
[version]
version_capable = false
`
	require.NoError(t, os.WriteFile(tmp, []byte(body), 0o600))
	_, err := plugin.Load(tmp)
	require.Error(t, err)
}

// TestValidate_InstallEnvReservedKey pins that [install.env] refuses the
// keys config.EnvKeyReserved keeps for cocoon and the container user, the
// COMPOSE_* names docker compose reads and the names [locale] sets, and still
// takes names that only look like them.
func TestValidate_InstallEnvReservedKey(t *testing.T) {
	t.Parallel()
	const (
		reserved = "err_field_env_key_reserved"
		compose  = "err_field_env_key_compose"
		locale   = "err_field_env_key_locale"
	)
	cases := []struct {
		key  string
		code string
	}{
		{"HOME", reserved},
		{"USER", reserved},
		{"USERNAME", reserved},
		{"CONTAINER_SERVICE_NAME", reserved},
		{"COCOON_USER", reserved},
		{"COCOON_WORKSPACE", reserved},
		{"COCOON_BIND_PATHS", reserved},
		{"COCOON_", reserved},
		{"COMPOSE_PROJECT_NAME", compose},
		{"COMPOSE_", compose},
		{"TZ", locale},
		{"LANG", locale},
		{"LANGUAGE", locale},
		{"LC_ALL", locale},
		{"LC_TIME", locale},
		{"TZDIR", ""},
		{"LANG_X", ""},
		{"COMPOSE", ""},
		{"XCOMPOSE_A", ""},
		{"compose_project_name", ""},
		{"CONTAINER_SERVICE_NAME_X", ""},
		{"PROTO_HOME", ""},
		{"HOMEBREW_PREFIX", ""},
		{"USER_CONFIG", ""},
		{"COCOON", ""},
		{"cocoon_user", ""},
		{"home", ""},
		{"MY_COCOON_X", ""},
	}
	for _, tc := range cases {
		t.Run(tc.key, func(t *testing.T) {
			t.Parallel()
			p := &plugin.Plugin{
				Metadata: validMetadata(),
				Install: plugin.Install{
					Env:           map[string]string{tc.key: "/opt/x"},
					DefaultMethod: "binary",
					Methods:       map[string]plugin.InstallMethod{"binary": {Description: "x"}},
				},
			}
			err := p.Validate("test/plugin.toml")
			if tc.code == "" {
				require.NoError(t, err)
				return
			}
			var verr *config.ValidationError
			require.ErrorAs(t, err, &verr)
			require.Len(t, verr.Errors, 1)
			require.Equal(t, tc.code, verr.Errors[0].Code)
			require.Equal(t, []string{"install", "env", tc.key}, verr.Errors[0].Loc)
			require.Equal(t, []any{tc.key, "[install.env]"}, verr.Errors[0].Args)
		})
	}
}

// TestValidate_InstallEnvKeyMessagesLocalized pins that the [install.env] key
// errors render from both catalogs, naming the table, instead of the code.
func TestValidate_InstallEnvKeyMessagesLocalized(t *testing.T) {
	t.Parallel()
	p := &plugin.Plugin{
		Metadata: validMetadata(),
		Install: plugin.Install{
			Env:           map[string]string{"HOME": "/x", "COMPOSE_X": "1"},
			DefaultMethod: "binary",
			Methods:       map[string]plugin.InstallMethod{"binary": {Description: "x"}},
		},
	}
	var verr *config.ValidationError
	require.ErrorAs(t, p.Validate("test/plugin.toml"), &verr)
	require.Len(t, verr.Errors, 2)
	for _, lang := range []i18n.Lang{i18n.LangEN, i18n.LangJA} {
		cat := i18n.New(lang)
		for _, fe := range verr.Errors {
			msg := fe.Localize(cat)
			require.NotContains(t, msg, fe.Code, "%s: %s", lang, fe.Code)
			require.Contains(t, msg, "[install.env]", "%s: %s", lang, fe.Code)
		}
	}
}

func TestValidate_InstallEnvValueRejectsUnsafe(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		val  string
	}{
		{"newline", "a\nRUN echo pwned"},
		{"carriage return", "a\rb"},
		{"double quote", `a"b`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := &plugin.Plugin{
				Metadata: validMetadata(),
				Install: plugin.Install{
					DefaultMethod: "binary",
					Methods:       map[string]plugin.InstallMethod{"binary": {Description: "Direct binary"}},
					Env:           map[string]string{"GOOD": tc.val},
				},
			}
			err := p.Validate("test/plugin.toml")
			require.Error(t, err)
			require.Contains(t, err.Error(), "unsafe character")
		})
	}
}

// TestValidate_InstallEnvValueAcceptsExpansion pins that $-references stay
// legal in install.env values — only newline / double-quote are rejected.
func TestValidate_InstallEnvValueAcceptsExpansion(t *testing.T) {
	t.Parallel()
	p := &plugin.Plugin{
		Metadata: validMetadata(),
		Install: plugin.Install{
			DefaultMethod: "binary",
			Methods:       map[string]plugin.InstallMethod{"binary": {Description: "Direct binary"}},
			Env:           map[string]string{"GOPATH": "/home/${USERNAME}/go", "GOBIN": "$GOPATH/bin"},
		},
	}
	require.NoError(t, p.Validate("test/plugin.toml"))
}

// TestValidate_NameRejectsControlCharacters pins that the name cannot break
// the line of the Dockerfile comment and the messages it is written in.
func TestValidate_NameRejectsControlCharacters(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ label, name, found string }{
		{"newline", "one\nRUN echo two", `'\n'`},
		{"CRLF", "one\r\ntwo", `'\r'`},
		{"carriage return", "one\rtwo", `'\r'`},
		{"tab", "one\ttwo", `'\t'`},
		{"escape", "one\x1b[31mtwo", `'\x1b'`},
		{"NUL", "one\x00two", `'\x00'`},
		{"next line", "one\u0085two", `'\u0085'`},
		{"leading newline", "\none", `'\n'`},
		{"trailing newline", "one\n", `'\n'`},
	} {
		t.Run(tc.label, func(t *testing.T) {
			t.Parallel()
			md := validMetadata()
			md.Name = tc.name
			var verr *config.ValidationError
			require.ErrorAs(t, (&plugin.Plugin{Metadata: md}).Validate("test/plugin.toml"), &verr)
			require.Len(t, verr.Errors, 1)
			fe := verr.Errors[0]
			require.Equal(t,
				"must be one line without control characters such as a line break or a tab (found "+tc.found+")",
				fe.Localize(i18n.New(i18n.LangEN)))
			require.Equal(t,
				"改行やタブなどの制御文字を含まない 1 行にしてください（"+tc.found+" が含まれています）",
				fe.Localize(i18n.New(i18n.LangJA)))
			require.Contains(t, verr.Error(), "metadata.name: ")
		})
	}
}

func TestValidate_NameAccepted(t *testing.T) {
	t.Parallel()
	for _, name := range []string{
		"GitHub CLI", " padded  name ", "日本語 — 🚀", `"quoted" #1 \`, "line\u2028separator",
	} {
		md := validMetadata()
		md.Name = name
		require.NoError(t, (&plugin.Plugin{Metadata: md}).Validate("test/plugin.toml"), "%q", name)
	}
}

func TestValidate_NameEmptyReportsOneError(t *testing.T) {
	t.Parallel()
	md := validMetadata()
	md.Name = ""
	var verr *config.ValidationError
	require.ErrorAs(t, (&plugin.Plugin{Metadata: md}).Validate("test/plugin.toml"), &verr)
	require.Len(t, verr.Errors, 1)
	require.Contains(t, verr.Error(), "metadata.name: must not be empty")
}

func TestValidate_URLRequired(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir() + "/plugin.toml"
	body := `
[metadata]
name = "x"
description = "y"
[install]
requires_root = false
[version]
version_capable = false
`
	require.NoError(t, os.WriteFile(tmp, []byte(body), 0o600))
	_, err := plugin.Load(tmp)
	require.Error(t, err)
	require.Contains(t, err.Error(), "url: must not be empty")
}

func TestValidate_URLBadShape(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		url  string
	}{
		{"http_not_https", "http://example.com"},
		{"contains_space", "https://example.com /a"},
		{"contains_tab", "https://example.com\t/a"},
		{"scheme_relative", "//example.com"},
		{"bare_word", "example.com"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tmp := t.TempDir() + "/plugin.toml"
			body := `
[metadata]
name = "x"
description = "y"
url = "` + tc.url + `"
[install]
requires_root = false
[version]
version_capable = false
`
			require.NoError(t, os.WriteFile(tmp, []byte(body), 0o600))
			_, err := plugin.Load(tmp)
			require.Error(t, err)
			require.Contains(t, err.Error(), "url: must start with https://")
		})
	}
}

func validMetadata() plugin.Metadata {
	return plugin.Metadata{Name: "x", Description: "y", URL: "https://example.com/x"}
}

// TestValidate_MethodsAccepted pins the contract that a plugin declaring
// multiple [install.methods.<name>] entries with a matching default_method
// passes validation. Asserts the optional-methods path is a no-op for
// well-formed input.
func TestValidate_MethodsAccepted(t *testing.T) {
	t.Parallel()
	p := &plugin.Plugin{
		Metadata: validMetadata(),
		Install: plugin.Install{
			DefaultMethod: "official",
			Methods: map[string]plugin.InstallMethod{
				"official": {Description: "Official installer"},
				"binary":   {Description: "Direct binary"},
			},
		},
	}
	require.NoError(t, p.Validate("test/plugin.toml"))
}

// TestValidate_MethodsBadDefault pins that default_method must reference
// an existing method.
func TestValidate_MethodsBadDefault(t *testing.T) {
	t.Parallel()
	p := &plugin.Plugin{
		Metadata: validMetadata(),
		Install: plugin.Install{
			DefaultMethod: "missing",
			Methods: map[string]plugin.InstallMethod{
				"official": {Description: "x"},
			},
		},
	}
	err := p.Validate("test/plugin.toml")
	require.Error(t, err)
	require.Contains(t, err.Error(), `default_method "missing" is not declared`)
}

// TestValidate_MethodsNoDefault pins that declaring [install.methods]
// without default_method is an error.
func TestValidate_MethodsNoDefault(t *testing.T) {
	t.Parallel()
	p := &plugin.Plugin{
		Metadata: validMetadata(),
		Install: plugin.Install{
			Methods: map[string]plugin.InstallMethod{
				"official": {Description: "x"},
			},
		},
	}
	err := p.Validate("test/plugin.toml")
	require.Error(t, err)
	require.Contains(t, err.Error(), "default_method must be set")
}

// versionSourcePlugin builds a Plugin with a valid Install and the given
// [version] block so [version.source] validation runs without unrelated
// failures masking the result.
func versionSourcePlugin(versionCapable bool, verify string, src *plugin.VersionSource) *plugin.Plugin {
	return &plugin.Plugin{
		Metadata: validMetadata(),
		Install: plugin.Install{
			DefaultMethod: "official",
			Methods:       map[string]plugin.InstallMethod{"official": {Description: "x"}},
		},
		Version: plugin.Version{VersionCapable: versionCapable, Verify: verify, Source: src},
	}
}

// TestValidate_VersionSourceAccepted pins the well-formed [version.source]
// shapes for the latest × checksum kind combinations cocoon ships.
func TestValidate_VersionSourceAccepted(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		src  plugin.VersionSource
	}{
		{
			name: "github_release_shasums",
			src: plugin.VersionSource{
				Latest:   plugin.LatestSpec{Type: plugin.LatestGitHubRelease, Repo: "casey/just"},
				Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumShasumsFile, ManifestURL: "https://github.com/casey/just/releases/download/${version}/SHA256SUMS", AssetName: "just-${version}-${arch}.tar.gz"},
				Arch:     map[string]string{"amd64": "x86_64", "arm64": "aarch64"},
			},
		},
		{
			name: "text_sidecar",
			src: plugin.VersionSource{
				Latest:   plugin.LatestSpec{Type: plugin.LatestText, URL: "https://go.dev/VERSION?m=text", StripPrefix: "go"},
				Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumSidecar, AssetURL: "https://dl.google.com/go/go${version}.linux-${arch}.tar.gz", Suffix: ".sha256"},
				Arch:     map[string]string{"amd64": "amd64", "arm64": "arm64"},
			},
		},
		{
			name: "json_field_none",
			src: plugin.VersionSource{
				Latest:   plugin.LatestSpec{Type: plugin.LatestJSONField, URL: "https://x.test/v", Field: "current_version"},
				Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumNone},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			src := tc.src
			require.NoError(t, versionSourcePlugin(true, "", &src).Validate("test/plugin.toml"))
		})
	}
}

// TestValidate_VersionSourceRejected covers each [version.source] reject
// path: missing version_capable, unknown/blank kinds, missing per-kind
// required fields, an insecure URL, a pgp/checksum contradiction, and a
// ${arch} template without an arch map.
func TestValidate_VersionSourceRejected(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name           string
		versionCapable bool
		verify         string
		src            plugin.VersionSource
		wantContains   string
	}{
		{
			name:           "source_without_version_capable",
			versionCapable: false,
			src:            plugin.VersionSource{Latest: plugin.LatestSpec{Type: plugin.LatestText, URL: "https://x.test/v"}, Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumNone}},
			wantContains:   "[version.source] requires version_capable = true",
		},
		{
			name:           "unknown_latest_type",
			versionCapable: true,
			src:            plugin.VersionSource{Latest: plugin.LatestSpec{Type: "wat"}, Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumNone}},
			wantContains:   "latest.type",
		},
		{
			name:           "github_missing_repo",
			versionCapable: true,
			src:            plugin.VersionSource{Latest: plugin.LatestSpec{Type: plugin.LatestGitHubRelease}, Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumNone}},
			wantContains:   "repo is required",
		},
		{
			name:           "json_missing_field",
			versionCapable: true,
			src:            plugin.VersionSource{Latest: plugin.LatestSpec{Type: plugin.LatestJSONField, URL: "https://x.test/v"}, Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumNone}},
			wantContains:   "field is required",
		},
		{
			name:           "text_insecure_url",
			versionCapable: true,
			src:            plugin.VersionSource{Latest: plugin.LatestSpec{Type: plugin.LatestText, URL: "http://insecure.test/v"}, Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumNone}},
			wantContains:   "must start with https://",
		},
		{
			name:           "unknown_checksum_type",
			versionCapable: true,
			src:            plugin.VersionSource{Latest: plugin.LatestSpec{Type: plugin.LatestText, URL: "https://x.test/v"}, Checksum: plugin.ChecksumSpec{Type: "wat"}},
			wantContains:   "checksum.type",
		},
		{
			name:           "shasums_missing_asset_name",
			versionCapable: true,
			src:            plugin.VersionSource{Latest: plugin.LatestSpec{Type: plugin.LatestText, URL: "https://x.test/v"}, Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumShasumsFile, ManifestURL: "https://x.test/SHA"}},
			wantContains:   "asset_name is required",
		},
		{
			name:           "pgp_with_checksum",
			versionCapable: true,
			verify:         plugin.VerifyPGP,
			src:            plugin.VersionSource{Latest: plugin.LatestSpec{Type: plugin.LatestText, URL: "https://x.test/v"}, Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumSidecar, AssetURL: "https://x.test/${version}.tar.gz", Suffix: ".sha256"}, Arch: map[string]string{"amd64": "amd64"}},
			wantContains:   `checksum.type must be "none" when verify = "pgp"`,
		},
		{
			name:           "arch_template_without_map",
			versionCapable: true,
			src:            plugin.VersionSource{Latest: plugin.LatestSpec{Type: plugin.LatestText, URL: "https://x.test/v"}, Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumSidecar, AssetURL: "https://x.test/${arch}/x"}},
			wantContains:   "arch map is required",
		},
		{
			name:           "unknown_placeholder",
			versionCapable: true,
			src:            plugin.VersionSource{Latest: plugin.LatestSpec{Type: plugin.LatestText, URL: "https://x.test/v"}, Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumSidecar, AssetURL: "https://x.test/${foo}/x"}},
			wantContains:   "unknown placeholder ${foo}",
		},
		{
			// Non-lowercase placeholders must also be caught (the regex matches
			// any ${...}, not just [a-z]+), else an ${ARCH} typo slips past load.
			name:           "unknown_placeholder_uppercase",
			versionCapable: true,
			src:            plugin.VersionSource{Latest: plugin.LatestSpec{Type: plugin.LatestText, URL: "https://x.test/v"}, Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumSidecar, AssetURL: "https://x.test/${ARCH}/x"}},
			wantContains:   "unknown placeholder ${ARCH}",
		},
		{
			// asset_name is template-expanded too (matched against the SHASUMS
			// manifest), so a typo there must fail at load, not at lock time.
			name:           "unknown_placeholder_in_asset_name",
			versionCapable: true,
			src:            plugin.VersionSource{Latest: plugin.LatestSpec{Type: plugin.LatestText, URL: "https://x.test/v"}, Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumShasumsFile, ManifestURL: "https://x.test/SHA", AssetName: "tool-${foo}-${arch}.tar.gz"}},
			wantContains:   "asset_name: has unknown placeholder ${foo}",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			src := tc.src
			err := versionSourcePlugin(tc.versionCapable, tc.verify, &src).Validate("test/plugin.toml")
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.wantContains)
		})
	}
}

// TestValidate_MethodsBadName covers method-name regex rejection across
// input categories (uppercase / digit-prefix / punctuation / whitespace).
func TestValidate_MethodsBadName(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		method string
	}{
		{"uppercase", "Official"},
		{"starts_with_digit", "1method"},
		{"contains_dot", "a.b"},
		{"contains_slash", "a/b"},
		{"contains_space", "a b"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := &plugin.Plugin{
				Metadata: validMetadata(),
				Install: plugin.Install{
					DefaultMethod: tc.method,
					Methods: map[string]plugin.InstallMethod{
						tc.method: {Description: "x"},
					},
				},
			}
			err := p.Validate("test/plugin.toml")
			require.Error(t, err)
			require.Contains(t, err.Error(), "method name does not match")
		})
	}
}

// TestValidate_MethodsEmptyName isolates the empty-key case: an
// unnamed method coexists with a valid default, so only the regex
// failure is reported (default_method points to a valid name).
func TestValidate_MethodsEmptyName(t *testing.T) {
	t.Parallel()
	p := &plugin.Plugin{
		Metadata: validMetadata(),
		Install: plugin.Install{
			DefaultMethod: "official",
			Methods: map[string]plugin.InstallMethod{
				"":         {Description: "anonymous"},
				"official": {Description: "Official"},
			},
		},
	}
	err := p.Validate("test/plugin.toml")
	require.Error(t, err)
	require.Contains(t, err.Error(), "method name does not match")
}

// TestValidate_MethodsEmptyDescription pins that every declared method
// requires a non-empty description.
func TestValidate_MethodsEmptyDescription(t *testing.T) {
	t.Parallel()
	p := &plugin.Plugin{
		Metadata: validMetadata(),
		Install: plugin.Install{
			DefaultMethod: "official",
			Methods: map[string]plugin.InstallMethod{
				"official": {Description: ""},
			},
		},
	}
	err := p.Validate("test/plugin.toml")
	require.Error(t, err)
	require.Contains(t, err.Error(), "description: must not be empty")
}

// TestValidate_DefaultMethodWithoutMethods pins that default_method
// cannot be set when [install.methods] is absent.
func TestValidate_DefaultMethodWithoutMethods(t *testing.T) {
	t.Parallel()
	p := &plugin.Plugin{
		Metadata: validMetadata(),
		Install: plugin.Install{
			DefaultMethod: "official",
		},
	}
	err := p.Validate("test/plugin.toml")
	require.Error(t, err)
	require.Contains(t, err.Error(), "default_method requires at least one")
}

// TestValidate_MethodsEmptyMapIgnored pins backward compatibility: a
// plugin with no [install.methods] section validates exactly as before.
func TestValidate_MethodsEmptyMapIgnored(t *testing.T) {
	t.Parallel()
	p := &plugin.Plugin{
		Metadata: validMetadata(),
		Install:  plugin.Install{RequiresRoot: false},
	}
	require.NoError(t, p.Validate("test/plugin.toml"))
}

// TestValidate_VerifyAccepted pins that the recognised [version].verify
// values pass validation, including the omitted (empty) default.
func TestValidate_VerifyAccepted(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		verify string
	}{
		{"omitted", ""},
		{"checksum", "checksum"},
		{"pgp", "pgp"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := &plugin.Plugin{
				Metadata: validMetadata(),
				Version:  plugin.Version{VersionCapable: true, Verify: tc.verify},
			}
			require.NoError(t, p.Validate("test/plugin.toml"))
		})
	}
}

// TestValidate_VerifyBadValue covers rejection of unrecognised
// [version].verify values across input categories (wrong algorithm /
// wrong case / near-miss spelling).
func TestValidate_VerifyBadValue(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		verify string
	}{
		{"wrong_algorithm", "sha256"},
		{"uppercase", "PGP"},
		{"near_miss", "gpg"},
		{"arbitrary", "none"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := &plugin.Plugin{
				Metadata: validMetadata(),
				Version:  plugin.Version{VersionCapable: true, Verify: tc.verify},
			}
			err := p.Validate("test/plugin.toml")
			require.Error(t, err)
			require.Contains(t, err.Error(), "is not one of")
		})
	}
}

// TestValidate_VerifyWithoutVersionCapable pins that a verify value is
// rejected unless version_capable = true, so a misleading declaration
// cannot sit silently in plugin.toml.
func TestValidate_VerifyWithoutVersionCapable(t *testing.T) {
	t.Parallel()
	p := &plugin.Plugin{
		Metadata: validMetadata(),
		Version:  plugin.Version{VersionCapable: false, Verify: "pgp"},
	}
	err := p.Validate("test/plugin.toml")
	require.Error(t, err)
	require.Contains(t, err.Error(), "verify requires version_capable = true")
}

// TestVersion_VerifiesByChecksum pins that the omitted and "checksum"
// values mean checksum verification, and "pgp" does not.
func TestVersion_VerifiesByChecksum(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		verify string
		want   bool
	}{
		{"omitted", "", true},
		{"checksum", "checksum", true},
		{"pgp", "pgp", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			v := plugin.Version{VersionCapable: true, Verify: tc.verify}
			require.Equal(t, tc.want, v.VerifiesByChecksum())
		})
	}
}

// TestValidate_ExtraVersionsAccepted pins that a well-formed
// [install.extra_versions] block passes validation: two declarations
// with distinct lowercase keys, uppercase env names, non-empty defaults.
func TestValidate_ExtraVersionsAccepted(t *testing.T) {
	t.Parallel()
	p := &plugin.Plugin{
		Metadata: validMetadata(),
		Install: plugin.Install{
			DefaultMethod: "archive",
			Methods:       map[string]plugin.InstallMethod{"archive": {Description: "x"}},
			ExtraVersions: map[string]plugin.ExtraVersionSpec{
				"api_level":   {Env: "ANDROID_SDK_API_LEVEL", Default: "35"},
				"build_tools": {Env: "ANDROID_SDK_BUILD_TOOLS", Default: "35.0.0"},
				// A list knob is opt-in, so an empty default is legal here
				// (it means "install nothing extra") while it stays rejected
				// for the scalar version knobs above.
				"extra_packages": {Env: "ANDROID_SDK_EXTRA_PACKAGES", Default: "", List: true},
			},
		},
	}
	require.NoError(t, p.Validate("test/plugin.toml"))
}

// TestValidate_ExtraVersionsRejectsReservedEnv covers every name an
// extra_versions env would shadow: the per-RUN names cocoon sets and the
// names config.EnvKeyReserved keeps for cocoon and the container user.
func TestValidate_ExtraVersionsRejectsReservedEnv(t *testing.T) {
	t.Parallel()
	cases := []string{
		"PIN",
		"CHECKSUM_AMD64",
		"CHECKSUM_ARM64",
		"RC_FILE",
		"LOGIN_SHELL",
		"TAR_OPTIONS",
		"CURL_HOME",
		"COCOON_INSTALL_METHOD",
		"USERNAME",
		"PATH",
		"HOME",
		"USER",
		"COCOON_USER",
		"COCOON_WORKSPACE",
		"CONTAINER_SERVICE_NAME",
	}
	for _, name := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := &plugin.Plugin{
				Metadata: validMetadata(),
				Install: plugin.Install{
					DefaultMethod: "archive",
					Methods:       map[string]plugin.InstallMethod{"archive": {Description: "x"}},
					ExtraVersions: map[string]plugin.ExtraVersionSpec{
						"api_level": {Env: name, Default: "35"},
					},
				},
			}
			err := p.Validate("test/plugin.toml")
			require.Error(t, err)
			require.Contains(t, err.Error(), "collides with a cocoon-reserved variable")
		})
	}
}

// TestValidate_ExtraVersionsAcceptsNearReservedEnv keeps the reserved-name
// check on an extra_versions env an exact match.
func TestValidate_ExtraVersionsAcceptsNearReservedEnv(t *testing.T) {
	t.Parallel()
	for _, env := range []string{"TAR_OPTS", "TAR_OPTIONS_EXTRA", "PIN_VERSION"} {
		t.Run(env, func(t *testing.T) {
			t.Parallel()
			p := &plugin.Plugin{
				Metadata: validMetadata(),
				Install: plugin.Install{
					DefaultMethod: "archive",
					Methods:       map[string]plugin.InstallMethod{"archive": {Description: "x"}},
					ExtraVersions: map[string]plugin.ExtraVersionSpec{
						"api_level": {Env: env, Default: "35"},
					},
				},
			}
			require.NoError(t, p.Validate("test/plugin.toml"))
		})
	}
}

// TestValidate_ExtraVersionsRejects sweeps the rejection cases for
// [install.extra_versions]: bad key shape, bad env shape, empty env,
// reserved env collision, and duplicate env across two declarations.
func TestValidate_ExtraVersionsRejects(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name        string
		extras      map[string]plugin.ExtraVersionSpec
		wantSnippet string
	}{
		{
			name: "key_uppercase",
			extras: map[string]plugin.ExtraVersionSpec{
				"API_LEVEL": {Env: "ANDROID_SDK_API_LEVEL", Default: "35"},
			},
			wantSnippet: "extra_versions key does not match",
		},
		{
			name: "key_starts_with_digit",
			extras: map[string]plugin.ExtraVersionSpec{
				"1level": {Env: "ANDROID_SDK_API_LEVEL", Default: "35"},
			},
			wantSnippet: "extra_versions key does not match",
		},
		{
			name: "env_empty",
			extras: map[string]plugin.ExtraVersionSpec{
				"api_level": {Env: "", Default: "35"},
			},
			wantSnippet: "env: must not be empty",
		},
		{
			name: "env_lowercase",
			extras: map[string]plugin.ExtraVersionSpec{
				"api_level": {Env: "android_sdk_api_level", Default: "35"},
			},
			wantSnippet: "env does not match",
		},
		{
			name: "env_reserved_pin",
			extras: map[string]plugin.ExtraVersionSpec{
				"api_level": {Env: "PIN", Default: "35"},
			},
			wantSnippet: "collides with a cocoon-reserved variable",
		},
		{
			name: "env_reserved_checksum_amd64",
			extras: map[string]plugin.ExtraVersionSpec{
				"api_level": {Env: "CHECKSUM_AMD64", Default: "35"},
			},
			wantSnippet: "collides with a cocoon-reserved variable",
		},
		{
			name: "env_reserved_tar_options",
			extras: map[string]plugin.ExtraVersionSpec{
				"api_level": {Env: "TAR_OPTIONS", Default: "35"},
			},
			wantSnippet: "collides with a cocoon-reserved variable",
		},
		{
			name: "env_reserved_home",
			extras: map[string]plugin.ExtraVersionSpec{
				"api_level": {Env: "HOME", Default: "35"},
			},
			wantSnippet: "collides with a cocoon-reserved variable",
		},
		{
			name: "env_reserved_container_service_name",
			extras: map[string]plugin.ExtraVersionSpec{
				"api_level": {Env: "CONTAINER_SERVICE_NAME", Default: "35"},
			},
			wantSnippet: "collides with a cocoon-reserved variable",
		},
		{
			name: "env_reserved_cocoon_prefix",
			extras: map[string]plugin.ExtraVersionSpec{
				"api_level": {Env: "COCOON_BIND_PATHS", Default: "35"},
			},
			wantSnippet: "collides with a cocoon-reserved variable",
		},
		{
			name: "env_duplicate_across_extras",
			extras: map[string]plugin.ExtraVersionSpec{
				"api_level":   {Env: "ANDROID_X", Default: "35"},
				"build_tools": {Env: "ANDROID_X", Default: "35.0.0"},
			},
			wantSnippet: "is also used by extra_versions.",
		},
		{
			name: "default_empty",
			extras: map[string]plugin.ExtraVersionSpec{
				"api_level": {Env: "ANDROID_SDK_API_LEVEL", Default: ""},
			},
			wantSnippet: "default must not be empty",
		},
		{
			name: "key_reserved_checksum_amd64",
			extras: map[string]plugin.ExtraVersionSpec{
				"checksum_amd64": {Env: "ANDROID_CSUM_AMD", Default: "35"},
			},
			wantSnippet: `"checksum_amd64" is reserved`,
		},
		{
			name: "key_reserved_checksum_arm64",
			extras: map[string]plugin.ExtraVersionSpec{
				"checksum_arm64": {Env: "ANDROID_CSUM_ARM", Default: "35"},
			},
			wantSnippet: `"checksum_arm64" is reserved`,
		},
		{
			name: "default_contains_double_quote",
			extras: map[string]plugin.ExtraVersionSpec{
				"api_level": {Env: "ANDROID_SDK_API_LEVEL", Default: `36" rm -rf / "`},
			},
			wantSnippet: "default: contains unsafe character",
		},
		{
			name: "default_contains_backslash",
			extras: map[string]plugin.ExtraVersionSpec{
				"api_level": {Env: "ANDROID_SDK_API_LEVEL", Default: `36\nfoo`},
			},
			wantSnippet: "default: contains unsafe character",
		},
		{
			name: "default_contains_newline",
			extras: map[string]plugin.ExtraVersionSpec{
				"api_level": {Env: "ANDROID_SDK_API_LEVEL", Default: "36\nfoo"},
			},
			wantSnippet: "default: contains unsafe character",
		},
		{
			name: "default_contains_cr",
			extras: map[string]plugin.ExtraVersionSpec{
				"api_level": {Env: "ANDROID_SDK_API_LEVEL", Default: "36\rfoo"},
			},
			wantSnippet: "default: contains unsafe character",
		},
		{
			name: "default_contains_dollar",
			extras: map[string]plugin.ExtraVersionSpec{
				"api_level": {Env: "ANDROID_SDK_API_LEVEL", Default: "$HOME/sdk"},
			},
			wantSnippet: "default: contains unsafe character",
		},
		{
			name: "default_contains_command_substitution",
			extras: map[string]plugin.ExtraVersionSpec{
				"api_level": {Env: "ANDROID_SDK_API_LEVEL", Default: "$(date)"},
			},
			wantSnippet: "default: contains unsafe character",
		},
		{
			name: "default_contains_backtick",
			extras: map[string]plugin.ExtraVersionSpec{
				"api_level": {Env: "ANDROID_SDK_API_LEVEL", Default: "`whoami`"},
			},
			wantSnippet: "default: contains unsafe character",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := &plugin.Plugin{
				Metadata: validMetadata(),
				Install: plugin.Install{
					DefaultMethod: "archive",
					Methods:       map[string]plugin.InstallMethod{"archive": {Description: "x"}},
					ExtraVersions: tc.extras,
				},
			}
			err := p.Validate("test/plugin.toml")
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.wantSnippet)
		})
	}
}

// TestValidate_ExtraVersionsTakePinAndVersion pins that pin and version are
// extra-version keys like any other: only checksum_amd64 / checksum_arm64 are
// reserved.
func TestValidate_ExtraVersionsTakePinAndVersion(t *testing.T) {
	t.Parallel()
	p := &plugin.Plugin{
		Metadata: validMetadata(),
		Install: plugin.Install{
			DefaultMethod: "archive",
			Methods:       map[string]plugin.InstallMethod{"archive": {Description: "x"}},
			ExtraVersions: map[string]plugin.ExtraVersionSpec{
				"pin":     {Env: "MY_PIN", Default: "1"},
				"version": {Env: "MY_VERSION", Default: "1"},
			},
		},
	}
	require.NoError(t, p.Validate("test/plugin.toml"))
}

// TestValidate_InstallVolumes pins the [install].volumes shape: a container
// path (config.ContainerPathProblem) one segment below the home whose name
// can also name the Docker volume, so it is safe unquoted in the RUN and the
// compose file.
func TestValidate_InstallVolumes(t *testing.T) {
	t.Parallel()
	const h = "/home/${USERNAME}/"
	cases := []struct {
		name   string
		volume string
		ok     bool
	}{
		{name: "dot-name", volume: h + ".aws", ok: true},
		{name: "plain", volume: h + "go", ok: true},
		{name: "inner-dots", volume: h + "foo.stamp", ok: true},
		{name: "space", volume: h + "a b"},
		{name: "semicolon", volume: h + "x;y"},
		{name: "dollar", volume: h + "$x"},
		{name: "quote", volume: h + `a"b`},
		{name: "colon", volume: h + "a:ro"},
		{name: "plus", volume: h + "a+b"},
		{name: "dot", volume: h + "."},
		{name: "dotdot", volume: h + ".."},
		{name: "dots-only", volume: h + "..."},
		{name: "dash-after-dot", volume: h + ".-x", ok: true},
		{name: "nested", volume: h + "a/b"},
		{name: "trailing-slash", volume: h + "a/"},
		{name: "home-itself", volume: h},
		{name: "outside-home", volume: "/opt/a"},
		{name: "relative", volume: ".aws"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := &plugin.Plugin{
				Metadata: validMetadata(),
				Install: plugin.Install{
					Volumes:       []string{tc.volume},
					DefaultMethod: "binary",
					Methods:       map[string]plugin.InstallMethod{"binary": {Description: "x"}},
				},
			}
			err := p.Validate("test/plugin.toml")
			if tc.ok {
				require.NoError(t, err)
				return
			}
			var verr *config.ValidationError
			require.ErrorAs(t, err, &verr)
			require.Len(t, verr.Errors, 1, "%v", verr.Errors)
			require.Equal(t, "err_pval_volume_pattern", verr.Errors[0].Code)
			require.Equal(t, []string{"install", "volumes", "0"}, verr.Errors[0].Loc)
			require.Equal(t, []any{tc.volume}, verr.Errors[0].Args)
		})
	}
}

// TestValidate_RefreshVolumes pins that refresh_volumes is a subset of
// volumes whose names are safe to splice into the generated Dockerfile RUN.
func TestValidate_RefreshVolumes(t *testing.T) {
	t.Parallel()
	const h = "/home/${USERNAME}/"
	cases := []struct {
		name    string
		volumes []string
		refresh []string
		code    string // "" = accepted
	}{
		{name: "declared", volumes: []string{h + ".bun"}, refresh: []string{h + ".bun"}},
		{name: "omitted", volumes: []string{h + ".bun"}},
		{name: "empty", volumes: []string{h + ".bun"}, refresh: []string{}},
		{name: "no-leading-dot", volumes: []string{h + "go"}, refresh: []string{h + "go"}},
		{name: "stamp-suffix", volumes: []string{h + "foo.stamp"}, refresh: []string{h + "foo.stamp"}},
		{name: "not-in-volumes", volumes: []string{h + ".bun"}, refresh: []string{h + ".local"}, code: "err_pval_refresh_volume_not_declared"},
		{name: "below-a-volume", volumes: []string{h + ".codex"}, refresh: []string{h + ".codex/packages"}},
		{name: "two-below-a-volume", volumes: []string{h + ".codex"}, refresh: []string{h + ".codex/a/b"}, code: "err_pval_refresh_volume_pattern"},
		{name: "below-another-name", volumes: []string{h + ".codex"}, refresh: []string{h + ".codex2/packages"}, code: "err_pval_refresh_volume_not_declared"},
		{name: "below-dotdot", volumes: []string{h + ".codex"}, refresh: []string{h + ".codex/../.ssh"}, code: "err_pval_refresh_volume_pattern"},
		{name: "below-plus", volumes: []string{h + ".codex"}, refresh: []string{h + ".codex/a+b"}, code: "err_pval_refresh_volume_pattern"},
		{name: "below-empty-segment", volumes: []string{h + ".codex"}, refresh: []string{h + ".codex//a"}, code: "err_pval_refresh_volume_pattern"},
		{name: "below-image-sync", volumes: []string{h + ".image-sync"}, refresh: []string{h + ".image-sync/files"}, code: "err_pval_refresh_volume_pattern"},
		{name: "trailing-slash", volumes: []string{h + ".bun"}, refresh: []string{h + ".bun/"}, code: "err_pval_refresh_volume_pattern"},
		{name: "dotdot", volumes: []string{h + ".."}, refresh: []string{h + ".."}, code: "err_pval_refresh_volume_pattern"},
		{name: "dot", volumes: []string{h + "."}, refresh: []string{h + "."}, code: "err_pval_refresh_volume_pattern"},
		{name: "dots-only", volumes: []string{h + "..."}, refresh: []string{h + "..."}, code: "err_pval_refresh_volume_pattern"},
		{name: "image-sync", volumes: []string{h + ".image-sync"}, refresh: []string{h + ".image-sync"}, code: "err_pval_refresh_volume_pattern"},
		{name: "space", volumes: []string{h + "my tools"}, refresh: []string{h + "my tools"}, code: "err_pval_refresh_volume_pattern"},
		{name: "dollar", volumes: []string{h + "$x"}, refresh: []string{h + "$x"}, code: "err_pval_refresh_volume_pattern"},
		{name: "outside-home", volumes: []string{h + ".bun"}, refresh: []string{"/opt/.bun"}, code: "err_pval_refresh_volume_pattern"},
		{name: "duplicate", volumes: []string{h + ".bun"}, refresh: []string{h + ".bun", h + ".bun"}, code: "err_pval_duplicate_entries"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := &plugin.Plugin{
				Metadata: validMetadata(),
				Install: plugin.Install{
					Volumes:        tc.volumes,
					RefreshVolumes: tc.refresh,
					DefaultMethod:  "binary",
					Methods:        map[string]plugin.InstallMethod{"binary": {Description: "x"}},
				},
			}
			err := p.Validate("test/plugin.toml")
			if tc.code == "" {
				require.NoError(t, err)
				return
			}
			var verr *config.ValidationError
			require.ErrorAs(t, err, &verr)
			// A bad refresh entry is a bad volume too; only the refresh error is pinned here.
			var refresh []config.FieldError
			for _, e := range verr.Errors {
				if e.Loc[1] == "refresh_volumes" {
					refresh = append(refresh, e)
				}
			}
			require.Len(t, refresh, 1, "%v", verr.Errors)
			require.Equal(t, tc.code, refresh[0].Code)
		})
	}
}

// TestValidate_InstallPath pins the [install].path alphabet: absolute dirs
// of [A-Za-z0-9._+-] and ${USERNAME}, which need no quoting in ENV, a RUN
// env prefix or the generated rc files. One case per character class.
func TestValidate_InstallPath(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		path []string
		code string // "" = accepted
	}{
		{name: "system", path: []string{"/usr/local/go/bin"}},
		{name: "username", path: []string{"/home/${USERNAME}/.local/bin"}},
		{name: "nested", path: []string{"/usr/local/flutter/bin/cache/dart-sdk/bin"}},
		{name: "punct", path: []string{"/opt/a+b/x-1.2_3"}},
		{name: "two", path: []string{"/a", "/b"}},
		{name: "empty", path: []string{""}, code: "err_pval_path_pattern"},
		{name: "relative", path: []string{"bin"}, code: "err_pval_path_pattern"},
		{name: "tilde", path: []string{"~/.local/bin"}, code: "err_pval_path_pattern"},
		{name: "home-var", path: []string{"$HOME/.local/bin"}, code: "err_pval_path_pattern"},
		{name: "home-braced", path: []string{"${HOME}/bin"}, code: "err_pval_path_pattern"},
		{name: "other-var", path: []string{"$GOPATH/bin"}, code: "err_pval_path_pattern"},
		{name: "path-var", path: []string{"$PATH"}, code: "err_pval_path_pattern"},
		{name: "username-bare", path: []string{"/home/$USERNAME/bin"}, code: "err_pval_path_pattern"},
		{name: "username-default", path: []string{"/home/${USERNAME:-dev}/bin"}, code: "err_pval_path_pattern"},
		{name: "colon", path: []string{"/a:/b"}, code: "err_pval_path_pattern"},
		{name: "single-quote", path: []string{"/opt/it's"}, code: "err_pval_path_pattern"},
		{name: "double-quote", path: []string{`/opt/"x"`}, code: "err_pval_path_pattern"},
		{name: "backquote", path: []string{"/opt/`id`"}, code: "err_pval_path_pattern"},
		{name: "backslash", path: []string{`/opt/a\b`}, code: "err_pval_path_pattern"},
		{name: "space", path: []string{"/opt/my tools"}, code: "err_pval_path_pattern"},
		{name: "glob", path: []string{"/opt/*"}, code: "err_pval_path_pattern"},
		{name: "newline", path: []string{"/opt/a\nENV X=1"}, code: "err_pval_path_pattern"},
		{name: "double-slash", path: []string{"/opt//bin"}, code: "err_pval_path_pattern"},
		{name: "trailing-slash", path: []string{"/opt/bin/"}, code: "err_pval_path_pattern"},
		{name: "dot", path: []string{"/opt/./bin"}, code: "err_pval_path_pattern"},
		{name: "dotdot", path: []string{"/opt/../bin"}, code: "err_pval_path_pattern"},
		{name: "duplicate", path: []string{"/a", "/a"}, code: "err_pval_duplicate_entries"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := &plugin.Plugin{
				Metadata: validMetadata(),
				Install: plugin.Install{
					Path:          tc.path,
					DefaultMethod: "binary",
					Methods:       map[string]plugin.InstallMethod{"binary": {Description: "x"}},
				},
			}
			err := p.Validate("test/plugin.toml")
			if tc.code == "" {
				require.NoError(t, err)
				return
			}
			var verr *config.ValidationError
			require.ErrorAs(t, err, &verr)
			require.Len(t, verr.Errors, 1)
			require.Equal(t, tc.code, verr.Errors[0].Code)
			require.Equal(t, []string{"install", "path"}, verr.Errors[0].Loc[:2])
		})
	}
}

// TestValidate_InstallEnvPATHRejected pins that [install.env] PATH is refused
// with the [install].path line to write instead: $PATH dropped, the plugin's
// own env variables substituted, unknown ones left for the author.
func TestValidate_InstallEnvPATHRejected(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		env  map[string]string
		want string
	}{
		{
			name: "prepend",
			env:  map[string]string{"PATH": "/usr/local/go/bin:/home/${USERNAME}/go/bin:$PATH"},
			want: `path = ["/usr/local/go/bin", "/home/${USERNAME}/go/bin"]`,
		},
		{
			name: "append-braced",
			env:  map[string]string{"PATH": "${PATH}:/opt/x/bin"},
			want: `path = ["/opt/x/bin"]`,
		},
		{
			name: "own-var",
			env:  map[string]string{"BUN_INSTALL": "/home/${USERNAME}/.bun", "PATH": "$BUN_INSTALL/bin:$PATH"},
			want: `path = ["/home/${USERNAME}/.bun/bin"]`,
		},
		{
			name: "unknown-var",
			env:  map[string]string{"PATH": "$HOME/.x/bin:$PATH"},
			want: `path = ["${HOME}/.x/bin"]`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := &plugin.Plugin{
				Metadata: validMetadata(),
				Install: plugin.Install{
					Env:           tc.env,
					DefaultMethod: "binary",
					Methods:       map[string]plugin.InstallMethod{"binary": {Description: "x"}},
				},
			}
			var verr *config.ValidationError
			require.ErrorAs(t, p.Validate("test/plugin.toml"), &verr)
			require.Len(t, verr.Errors, 1)
			require.Equal(t, "err_pval_env_path", verr.Errors[0].Code)
			require.Equal(t, []string{"install", "env", "PATH"}, verr.Errors[0].Loc)
			require.Equal(t, []any{tc.want}, verr.Errors[0].Args)
		})
	}
}

// TestValidate_MetadataArches pins which [metadata].arches values plugin.Load
// accepts. The TOML is decoded for real so an absent key (accepted, every
// architecture) stays distinct from a written empty list (rejected).
func TestValidate_MetadataArches(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		line  string // the arches line, "" = key absent
		codes []string
	}{
		{name: "absent"},
		{name: "amd64", line: `arches = ["amd64"]`},
		{name: "arm64", line: `arches = ["arm64"]`},
		{name: "both-any-order", line: `arches = ["arm64", "amd64"]`},
		{name: "empty", line: `arches = []`, codes: []string{"err_pval_arches_empty"}},
		{name: "x86_64", line: `arches = ["x86_64"]`, codes: []string{"err_pval_arches_value"}},
		{name: "upper-case", line: `arches = ["AMD64"]`, codes: []string{"err_pval_arches_value"}},
		{name: "arm", line: `arches = ["arm"]`, codes: []string{"err_pval_arches_value"}},
		{name: "blank", line: `arches = [""]`, codes: []string{"err_pval_arches_value"}},
		{name: "duplicate", line: `arches = ["amd64", "amd64"]`, codes: []string{"err_pval_duplicate_entries"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			tmp := dir + "/plugin.toml"
			body := "[metadata]\nname = \"x\"\ndescription = \"y\"\nurl = \"https://example.com/x\"\n" + tc.line + `
[install]
requires_root = false
default_method = "binary"
[install.methods.binary]
description = "x"
[version]
version_capable = false
`
			require.NoError(t, os.WriteFile(tmp, []byte(body), 0o600))
			require.NoError(t, os.WriteFile(dir+"/install.binary.sh", nil, 0o600))
			_, err := plugin.Load(tmp)
			if tc.codes == nil {
				require.NoError(t, err)
				return
			}
			var verr *config.ValidationError
			require.ErrorAs(t, err, &verr)
			got := make([]string, 0, len(verr.Errors))
			for _, e := range verr.Errors {
				got = append(got, e.Code)
				require.Equal(t, []string{"metadata", "arches"}, e.Loc[:2])
			}
			require.Equal(t, tc.codes, got)
		})
	}
}

// TestChecksumArches pins that an undeclared [metadata].arches means every
// architecture and a declared one comes back in amd64, arm64 order.
func TestChecksumArches(t *testing.T) {
	t.Parallel()
	cases := []struct {
		arches []string
		want   []string
	}{
		{nil, []string{"amd64", "arm64"}},
		{[]string{"amd64"}, []string{"amd64"}},
		{[]string{"arm64"}, []string{"arm64"}},
		{[]string{"arm64", "amd64"}, []string{"amd64", "arm64"}},
	}
	for _, tc := range cases {
		p := &plugin.Plugin{Metadata: plugin.Metadata{Arches: tc.arches}}
		require.Equal(t, tc.want, p.ChecksumArches(), "arches %v", tc.arches)
	}
}

// TestValidate_ErrorNamesLocationOnce pins that plugin.toml field errors name
// the field once, through the Accumulator's location, in both catalogs.
func TestValidate_ErrorNamesLocationOnce(t *testing.T) {
	t.Parallel()
	const head = "[metadata]\nname = \"x\"\ndescription = \"y\"\n"
	const tail = "[install]\nrequires_root = false\n"
	cases := []struct {
		name   string
		body   string
		wantEN string
		wantJA string
	}{
		{
			name:   "duplicate entries",
			body:   head + "url = \"https://example.com/x\"\n" + tail + "volumes = [\"/home/${USERNAME}/a\", \"/home/${USERNAME}/a\"]\n[version]\nversion_capable = false\n",
			wantEN: "install.volumes: contains duplicate entries",
			wantJA: "install.volumes: 重複したエントリが含まれています",
		},
		{
			name:   "field required",
			body:   head + tail + "[version]\nversion_capable = false\n",
			wantEN: "metadata.url: must not be empty",
			wantJA: "metadata.url: 空にすることはできません",
		},
		{
			name:   "field https",
			body:   head + "url = \"http://example.com/x\"\n" + tail + "[version]\nversion_capable = false\n",
			wantEN: "metadata.url: must start with https:// and contain no whitespace",
			wantJA: "metadata.url: https:// で始まり空白を含まない必要があります",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tmp := t.TempDir() + "/plugin.toml"
			require.NoError(t, os.WriteFile(tmp, []byte(tc.body), 0o600))
			_, err := plugin.Load(tmp)
			var ve *config.ValidationError
			require.ErrorAs(t, err, &ve)
			for _, c := range []struct {
				cat  *i18n.Catalog
				want string
			}{{i18n.New(i18n.LangEN), tc.wantEN}, {i18n.New(i18n.LangJA), tc.wantJA}} {
				got := strings.TrimPrefix(ve.Localize(c.cat), tmp+": ")
				require.NotContains(t, got, "%!")
				require.Equal(t, c.want, got)
			}
		})
	}
}

// TestValidate_UpstreamChecksum pins where [version].upstream_checksum may be
// written: only on a version-capable, checksum-verified plugin whose source
// cannot resolve a checksum. An explicit false is judged like true, since the
// key itself is what is misplaced.
func TestValidate_UpstreamChecksum(t *testing.T) {
	t.Parallel()
	const head = "[metadata]\nname = \"x\"\ndescription = \"y\"\nurl = \"https://example.com/x\"\n" +
		"[install]\nrequires_root = false\ndefault_method = \"archive\"\n[install.methods.archive]\ndescription = \"a\"\n"
	const latest = "[version.source.latest]\ntype = \"github-release\"\nrepo = \"o/r\"\n"
	const sidecar = latest + "[version.source.checksum]\ntype = \"shasums-file\"\n" +
		"manifest_url = \"https://example.com/${version}/SHA256SUMS\"\nasset_name = \"x-${version}.tar.gz\"\n"
	const typeNone = latest + "[version.source.checksum]\ntype = \"none\"\n"
	cases := []struct {
		name     string
		version  string
		wantCode string // "" = accepted
		wantSet  bool   // VerifiesUpstreamChecksum when accepted
	}{
		{"absent", "version_capable = true\n", "", false},
		{"true_sourceless", "version_capable = true\nupstream_checksum = true\n", "", true},
		{"false_sourceless", "version_capable = true\nupstream_checksum = false\n", "", false},
		{"true_type_none", "version_capable = true\nupstream_checksum = true\n" + typeNone, "", true},
		{"true_resolvable_source", "version_capable = true\nupstream_checksum = true\n" + sidecar, "err_pval_upstream_checksum_with_source", false},
		{"false_resolvable_source", "version_capable = true\nupstream_checksum = false\n" + sidecar, "err_pval_upstream_checksum_with_source", false},
		{"true_pgp", "version_capable = true\nverify = \"pgp\"\nupstream_checksum = true\n", "err_pval_upstream_checksum_for_pgp", false},
		{"false_pgp", "version_capable = true\nverify = \"pgp\"\nupstream_checksum = false\n", "err_pval_upstream_checksum_for_pgp", false},
		{"true_not_capable", "version_capable = false\nupstream_checksum = true\n", "err_pval_upstream_checksum_needs_capable", false},
		{"false_not_capable", "version_capable = false\nupstream_checksum = false\n", "err_pval_upstream_checksum_needs_capable", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			path := dir + "/plugin.toml"
			require.NoError(t, os.WriteFile(path, []byte(head+"[version]\n"+tc.version), 0o600))
			require.NoError(t, os.WriteFile(dir+"/install.archive.sh", []byte("#!/usr/bin/env bash\n"), 0o600))
			p, err := plugin.Load(path)
			if tc.wantCode == "" {
				require.NoError(t, err)
				require.Equal(t, tc.wantSet, p.Version.VerifiesUpstreamChecksum())
				return
			}
			var ve *config.ValidationError
			require.ErrorAs(t, err, &ve)
			require.Len(t, ve.Errors, 1, "errors: %v", ve.Errors)
			require.Equal(t, tc.wantCode, ve.Errors[0].Code)
			require.Equal(t, "version.upstream_checksum", ve.Errors[0].LocString())
			for _, lang := range []i18n.Lang{i18n.LangEN, i18n.LangJA} {
				require.NotContains(t, ve.Errors[0].Localize(i18n.New(lang)), "%!")
			}
		})
	}
}

// TestValidate_SourceWithoutLatest pins that [version.source.latest] may be left
// out only of a source that resolves a checksum, and that one written without a
// type is still a mistake.
func TestValidate_SourceWithoutLatest(t *testing.T) {
	t.Parallel()
	download := plugin.ChecksumSpec{Type: plugin.ChecksumDownload, AssetURL: "https://x.test/${version}.zip"}
	cases := []struct {
		name         string
		src          plugin.VersionSource
		wantContains string
	}{
		{"download", plugin.VersionSource{Checksum: download}, ""},
		{"sidecar", plugin.VersionSource{Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumSidecar, AssetURL: "https://x.test/y"}}, ""},
		{"download_with_latest", plugin.VersionSource{
			Latest: plugin.LatestSpec{Type: plugin.LatestText, URL: "https://x.test/v"}, Checksum: download,
		}, ""},
		{"latest_without_type", plugin.VersionSource{Latest: plugin.LatestSpec{Repo: "o/r"}, Checksum: download}, "latest.type must be set"},
		{"no_checksum", plugin.VersionSource{Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumNone}}, "latest.type must be set"},
		{"no_asset_url", plugin.VersionSource{Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumDownload}}, "asset_url"},
		{"insecure_asset_url", plugin.VersionSource{
			Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumDownload, AssetURL: "http://x.test/y"},
		}, "must start with https://"},
		{"unknown_placeholder", plugin.VersionSource{
			Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumDownload, AssetURL: "https://x.test/${pin}"},
		}, "unknown placeholder ${pin}"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := versionSourcePlugin(true, "", &tc.src).Validate("test/plugin.toml")
			if tc.wantContains == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.wantContains)
		})
	}
}

// TestValidate_Releases pins that [version.source.releases] names one
// source, and goes only with a latest that gives no date.
func TestValidate_Releases(t *testing.T) {
	t.Parallel()
	text := plugin.LatestSpec{Type: plugin.LatestText, URL: "https://x.test/v"}
	const list = "https://x.test/list.json"
	cases := []struct {
		name         string
		latest       plugin.LatestSpec
		releases     plugin.ReleasesSpec
		wantContains string
	}{
		{"text", text, plugin.ReleasesSpec{Repo: "o/r", StripPrefix: "v"}, ""},
		{"json_field", plugin.LatestSpec{Type: plugin.LatestJSONField, URL: "https://x.test/v", Field: "f"}, plugin.ReleasesSpec{Repo: "o/r"}, ""},
		{"left_out", text, plugin.ReleasesSpec{}, ""},
		{"no_repo", text, plugin.ReleasesSpec{StripPrefix: "v"}, "needs one of repo"},
		{"list", text, plugin.ReleasesSpec{ListURL: list, StripPrefix: "v", StripSuffix: "/"}, ""},
		{"repo_and_list", text, plugin.ReleasesSpec{Repo: "o/r", ListURL: list}, "needs one of repo"},
		{"list_not_https", text, plugin.ReleasesSpec{ListURL: "http://x.test/list.json"}, "list_url"},
		{"suffix_with_repo", text, plugin.ReleasesSpec{Repo: "o/r", StripSuffix: "/"}, "is only for list_url"},
		{"github_release", plugin.LatestSpec{Type: plugin.LatestGitHubRelease, Repo: "o/r"}, plugin.ReleasesSpec{Repo: "o/r"}, "is only for latest.type"},
		{"tab", plugin.LatestSpec{Type: plugin.LatestTab, URL: "https://x.test/v"}, plugin.ReleasesSpec{Repo: "o/r"}, "is only for latest.type"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			src := plugin.VersionSource{Latest: tc.latest, Releases: tc.releases, Checksum: plugin.ChecksumSpec{
				Type: plugin.ChecksumSidecar, AssetURL: "https://x.test/${version}.tgz",
			}}
			err := versionSourcePlugin(true, "", &src).Validate("test/plugin.toml")
			if tc.wantContains == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.wantContains)
		})
	}
}

// TestValidate_ReleasesListNeedsVersionedFile pins that a list goes with a file
// per version, whose date it is.
func TestValidate_ReleasesListNeedsVersionedFile(t *testing.T) {
	t.Parallel()
	for name, checksum := range map[string]plugin.ChecksumSpec{
		"no_file":          {Type: plugin.ChecksumNone},
		"same_file_always": {Type: plugin.ChecksumSidecar, AssetURL: "https://x.test/latest.tgz"},
		"unused_asset_url": {Type: plugin.ChecksumShasumsFile, ManifestURL: "https://x.test/SUMS", AssetName: "x", AssetURL: "http://x.test/${version}.tgz"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src := plugin.VersionSource{
				Latest:   plugin.LatestSpec{Type: plugin.LatestText, URL: "https://x.test/v"},
				Releases: plugin.ReleasesSpec{ListURL: "https://x.test/list.json"},
				Checksum: checksum,
			}
			require.ErrorContains(t, versionSourcePlugin(true, "", &src).Validate("test/plugin.toml"), "needs checksum.type")
		})
	}
}

// TestValidate_PlaceholderNotExpanded pins that a field the resolver uses as
// written takes no ${...}: one error, whatever is in the braces, and none about
// the arch map or shared_checksum, which are for the fields that are expanded.
func TestValidate_PlaceholderNotExpanded(t *testing.T) {
	t.Parallel()
	const head = "[metadata]\nname = \"x\"\ndescription = \"y\"\nurl = \"https://example.com/x\"\n" +
		"[install]\nrequires_root = false\ndefault_method = \"archive\"\n[install.methods.archive]\ndescription = \"a\"\n" +
		"[version]\nversion_capable = true\nshared_checksum = true\n"
	const (
		text    = "[version.source.latest]\ntype = \"text\"\nurl = \"https://x.test/v\"\n"
		noSum   = "[version.source.checksum]\ntype = \"none\"\n"
		sidecar = "[version.source.checksum]\ntype = \"sidecar\"\nasset_url = \"https://x.test/${version}.zip\"\n"
	)
	fields := []struct {
		name, toml, wantLoc string // PH in toml is where the placeholder goes
	}{
		{"latest_text", "[version.source.latest]\ntype = \"text\"\nurl = \"https://x.test/PH/v\"\n" + noSum, "latest.url"},
		{"latest_tab", "[version.source.latest]\ntype = \"tab\"\nurl = \"https://x.test/PH/v\"\n" + noSum, "latest.url"},
		{"latest_json_field", "[version.source.latest]\ntype = \"json-field\"\nfield = \"f\"\nurl = \"https://x.test/PH/v\"\n" + noSum, "latest.url"},
		{"latest_sdk_repository", "[version.source.latest]\ntype = \"sdk-repository\"\nfield = \"f\"\nurl = \"https://x.test/PH/v\"\n" + sidecar, "latest.url"},
		{"list_url", text + "[version.source.releases]\nlist_url = \"https://x.test/PH/list\"\n" + sidecar, "releases.list_url"},
		{"suffix", text + sidecar + "suffix = \".PH.sha256\"\n", "checksum.suffix"},
		{
			"json_list_manifest_url",
			"[version.source.checksum]\ntype = \"json-list\"\nmanifest_url = \"https://x.test/PH/list\"\n" +
				"asset_paths = [\"x-${version}.tgz\"]\nasset_field = \"file\"\nchecksum_field = \"sum\"\n",
			"checksum.manifest_url",
		},
	}
	for _, f := range fields {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			requireLoads(t, head+strings.Replace(f.toml, "PH", "x", 1), "", "")
			for _, ph := range []string{"${version}", "${arch}", "${pin}", "${version}-${arch}"} {
				requireLoads(t, head+strings.Replace(f.toml, "PH", ph, 1),
					"version.source."+f.wantLoc, "err_pval_placeholder_not_expanded")
			}
		})
	}
}

// TestValidate_GitHubAssetChecksum pins what checksum.type = "github-asset"
// needs: an asset_name with known placeholders, and a github-release latest,
// which names the repository and the tag.
func TestValidate_GitHubAssetChecksum(t *testing.T) {
	t.Parallel()
	const head = "[metadata]\nname = \"x\"\ndescription = \"y\"\nurl = \"https://example.com/x\"\n" +
		"[install]\nrequires_root = false\ndefault_method = \"archive\"\n[install.methods.archive]\ndescription = \"a\"\n" +
		"[version]\nversion_capable = true\n"
	const github = "[version.source.latest]\ntype = \"github-release\"\nrepo = \"o/r\"\n"
	const text = "[version.source.latest]\ntype = \"text\"\nurl = \"https://example.com/VERSION\"\n"
	const kind = "[version.source.checksum]\ntype = \"github-asset\"\n"
	const arches = "[version.source.arch]\namd64 = \"x86_64\"\narm64 = \"aarch64\"\n"
	cases := []struct {
		name, body, wantLoc, wantCode string
	}{
		{"ok", github + kind + "asset_name = \"x-${version}-${arch}\"\n" + arches, "", ""},
		{"no_asset_name", github + kind, "version.source.checksum.asset_name", "err_pval_checksum_asset_required"},
		{"unknown_placeholder", github + kind + "asset_name = \"x-${pin}\"\n", "version.source.checksum.asset_name", "err_pval_unknown_placeholder"},
		{"latest_not_github", text + kind + "asset_name = \"x\"\n", "version.source.checksum.type", "err_pval_checksum_github_needs_latest"},
		{"arch_table_missing", github + kind + "asset_name = \"x-${arch}\"\n", "version.source.arch", "err_pval_arch_required"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			requireLoads(t, head+tc.body, tc.wantLoc, tc.wantCode)
		})
	}
}

// requireLoads loads toml as a plugin with one archive method and checks that
// it is accepted (wantCode ""), or rejected with that one mistake at wantLoc.
func requireLoads(t *testing.T, toml, wantLoc, wantCode string) {
	t.Helper()
	dir := t.TempDir()
	path := dir + "/plugin.toml"
	require.NoError(t, os.WriteFile(path, []byte(toml), 0o600))
	require.NoError(t, os.WriteFile(dir+"/install.archive.sh", []byte("#!/usr/bin/env bash\n"), 0o600))
	_, err := plugin.Load(path)
	if wantCode == "" {
		require.NoError(t, err)
		return
	}
	var ve *config.ValidationError
	require.ErrorAs(t, err, &ve)
	require.Len(t, ve.Errors, 1, "errors: %v", ve.Errors)
	require.Equal(t, wantCode, ve.Errors[0].Code)
	require.Equal(t, wantLoc, ve.Errors[0].LocString())
	for _, lang := range []i18n.Lang{i18n.LangEN, i18n.LangJA} {
		require.NotContains(t, ve.Errors[0].Localize(i18n.New(lang)), "%!")
	}
}

// TestValidate_JSONListChecksum pins what checksum.type = "json-list" needs, and
// that only its asset_paths take the placeholders for the parts of the version.
func TestValidate_JSONListChecksum(t *testing.T) {
	t.Parallel()
	const head = "[metadata]\nname = \"x\"\ndescription = \"y\"\nurl = \"https://example.com/x\"\n" +
		"[install]\nrequires_root = false\ndefault_method = \"archive\"\n[install.methods.archive]\ndescription = \"a\"\n" +
		"[version]\nversion_capable = true\n[version.source.checksum]\ntype = \"json-list\"\n"
	const (
		url    = "manifest_url = \"https://example.com/list.json\"\n"
		paths  = "asset_paths = [\"x-${version}.tgz\"]\n"
		file   = "asset_field = \"file\"\n"
		sum    = "checksum_field = \"sum\"\n"
		arches = "[version.source.arch]\namd64 = \"x86_64\"\narm64 = \"aarch64\"\n"
		at     = "version.source.checksum."
	)
	cases := []struct {
		name, body, wantLoc, wantCode string
	}{
		{"ok", url + paths + file + sum, "", ""},
		{
			"every_placeholder",
			url + "asset_paths = [\"a\", \"${version}/${arch}/${version_before_dash}/${version_after_dash}\"]\n" + file + sum + arches, "", "",
		},
		{"no_manifest_url", paths + file + sum, at + "manifest_url", "err_pval_field_required"},
		{"insecure_manifest_url", "manifest_url = \"http://example.com/x\"\n" + paths + file + sum, at + "manifest_url", "err_pval_field_https"},
		{
			"version_part_in_manifest_url",
			"manifest_url = \"https://example.com/${version_before_dash}\"\n" + paths + file + sum, at + "manifest_url", "err_pval_placeholder_not_expanded",
		},
		{"no_asset_paths", url + file + sum, at + "asset_paths", "err_pval_field_required"},
		{"empty_asset_paths", url + "asset_paths = []\n" + file + sum, at + "asset_paths", "err_pval_field_required"},
		{"blank_asset_path", url + "asset_paths = [\"x\", \"\"]\n" + file + sum, at + "asset_paths.1", "err_pval_field_required"},
		{"unknown_placeholder", url + "asset_paths = [\"x\", \"${pin}\"]\n" + file + sum, at + "asset_paths.1", "err_pval_unknown_placeholder"},
		{"no_asset_field", url + paths + sum, at + "asset_field", "err_pval_field_required"},
		{"no_checksum_field", url + paths + file, at + "checksum_field", "err_pval_field_required"},
		{"arch_table_missing", url + "asset_paths = [\"x-${arch}\"]\n" + file + sum, "version.source.arch", "err_pval_arch_required"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			requireLoads(t, head+tc.body, tc.wantLoc, tc.wantCode)
		})
	}
}

// TestValidate_JSONListLatest pins what latest.type = "json-list" needs of itself
// and of the checksum whose list it reads.
func TestValidate_JSONListLatest(t *testing.T) {
	t.Parallel()
	const head = "[metadata]\nname = \"x\"\ndescription = \"y\"\nurl = \"https://example.com/x\"\n" +
		"[install]\nrequires_root = false\ndefault_method = \"archive\"\n[install.methods.archive]\ndescription = \"a\"\n" +
		"[version]\nversion_capable = true\n[version.source.latest]\ntype = \"json-list\"\n"
	const (
		version  = "version_field = \"version\"\n"
		channel  = "channel_field = \"channel\"\n"
		channels = "channels = [\"Release\", \"Patch\"]\n"
		list     = "[version.source.checksum]\ntype = \"json-list\"\nmanifest_url = \"https://example.com/list.json\"\n" +
			"asset_field = \"file\"\nchecksum_field = \"sum\"\n"
		onePath = "asset_paths = [\"${version_before_dash}/x-${version_after_dash}.tgz\"]\n"
		at      = "version.source.latest."
		pathsAt = "version.source.checksum.asset_paths"
	)
	cases := []struct {
		name, body, wantLoc, wantCode string
	}{
		{"ok", version + channel + channels + list + onePath, "", ""},
		{"no_version_field", channel + channels + list + onePath, at + "version_field", "err_pval_field_required"},
		{"no_channel_field", version + channels + list + onePath, at + "channel_field", "err_pval_field_required"},
		{"no_channels", version + channel + list + onePath, at + "channels", "err_pval_field_required"},
		{"empty_channels", version + channel + "channels = []\n" + list + onePath, at + "channels", "err_pval_field_required"},
		{"blank_channel", version + channel + "channels = [\"Release\", \"\"]\n" + list + onePath, at + "channels.1", "err_pval_field_required"},
		{
			"checksum_of_another_type", version + channel + channels + "[version.source.checksum]\ntype = \"none\"\n",
			at + "type", "err_pval_latest_list_needs_checksum",
		},
		{"two_asset_paths", version + channel + channels + list + "asset_paths = [\"a-${version}\", \"b-${version}\"]\n", pathsAt, "err_pval_latest_list_asset_paths"},
		{
			"arch_in_asset_path", version + channel + channels + list + "asset_paths = [\"${arch}-${version}\"]\n" +
				"[version.source.arch]\namd64 = \"x86_64\"\narm64 = \"aarch64\"\n", pathsAt, "err_pval_latest_list_asset_paths",
		},
		{"no_asset_paths", version + channel + channels + list, pathsAt, "err_pval_field_required"},
		{"date_field", version + channel + channels + "date_field = \"date\"\n" + list + onePath, "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			requireLoads(t, head+tc.body, tc.wantLoc, tc.wantCode)
		})
	}
}

// TestValidate_SDKRepositoryLatest pins what latest.type = "sdk-repository" needs
// of itself and of the checksum whose asset_url names the file.
func TestValidate_SDKRepositoryLatest(t *testing.T) {
	t.Parallel()
	const head = "[metadata]\nname = \"x\"\ndescription = \"y\"\nurl = \"https://example.com/x\"\n" +
		"[install]\nrequires_root = false\ndefault_method = \"archive\"\n[install.methods.archive]\ndescription = \"a\"\n" +
		"[version]\nversion_capable = true\n[version.source.latest]\ntype = \"sdk-repository\"\n"
	const (
		listURL = "url = \"https://example.com/list.xml\"\n"
		field   = "field = \"tools;latest\"\n"
		sum     = "[version.source.checksum]\ntype = \"download\"\nasset_url = "
		file    = sum + "\"https://example.com/x-${version}.zip\"\n"
		at      = "version.source.latest."
		assetAt = "version.source.checksum.asset_url"
		needs   = "err_pval_latest_sdk_needs_asset_url"
	)
	cases := []struct {
		name, body, wantLoc, wantCode string
	}{
		{"ok", listURL + field + file, "", ""},
		{"sidecar", listURL + field + strings.Replace(file, "download", "sidecar", 1), "", ""},
		{"no_url", field + file, at + "url", "err_pval_field_required"},
		{"http_url", "url = \"http://example.com/list.xml\"\n" + field + file, at + "url", "err_pval_field_https"},
		{"no_field", listURL + file, at + "field", "err_pval_latest_field_required"},
		{"no_version_in_asset_url", listURL + field + sum + "\"https://example.com/x.zip\"\n", assetAt, needs},
		{"version_only_in_the_directory", listURL + field + sum + "\"https://example.com/${version}/x.zip\"\n", assetAt, needs},
		{"version_twice", listURL + field + sum + "\"https://example.com/${version}-${version}.zip\"\n", assetAt, needs},
		{
			"arch_in_asset_url", listURL + field + sum + "\"https://example.com/${arch}-${version}.zip\"\n" +
				"[version.source.arch]\namd64 = \"x64\"\narm64 = \"arm64\"\n", assetAt, needs,
		},
		{"checksum_without_asset_url", listURL + field + "[version.source.checksum]\ntype = \"none\"\n", assetAt, needs},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			requireLoads(t, head+tc.body, tc.wantLoc, tc.wantCode)
		})
	}
}

// TestValidate_DateFieldNeedsJSONList pins that the other types, which would
// ignore date_field, reject it.
func TestValidate_DateFieldNeedsJSONList(t *testing.T) {
	t.Parallel()
	src := plugin.VersionSource{
		Latest:   plugin.LatestSpec{Type: plugin.LatestText, URL: "https://x.test/v", DateField: "date"},
		Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumNone},
	}
	require.ErrorContains(t, versionSourcePlugin(true, "", &src).Validate("test/plugin.toml"), `is only for latest.type = "json-list"`)
}

// TestValidate_SharedChecksum pins where [version].shared_checksum may be
// written: on a version-capable, checksum-verified plugin whose source, if
// any, fetches one file for every architecture (no ${arch}).
func TestValidate_SharedChecksum(t *testing.T) {
	t.Parallel()
	const head = "[metadata]\nname = \"x\"\ndescription = \"y\"\nurl = \"https://example.com/x\"\n" +
		"[install]\nrequires_root = false\ndefault_method = \"archive\"\n[install.methods.archive]\ndescription = \"a\"\n"
	const latest = "[version.source.latest]\ntype = \"github-release\"\nrepo = \"o/r\"\n"
	const oneFile = latest + "[version.source.checksum]\ntype = \"shasums-file\"\n" +
		"manifest_url = \"https://example.com/${version}/SHA256SUMS\"\nasset_name = \"x.tar.xz\"\n"
	const perArch = latest + "[version.source.checksum]\ntype = \"shasums-file\"\n" +
		"manifest_url = \"https://example.com/${version}/SHA256SUMS\"\nasset_name = \"x-${arch}.tar.xz\"\n" +
		"[version.source.arch]\namd64 = \"x86_64\"\narm64 = \"aarch64\"\n"
	const perArchURL = latest + "[version.source.checksum]\ntype = \"shasums-file\"\n" +
		"manifest_url = \"https://example.com/${arch}/SHA256SUMS\"\nasset_name = \"x.tar.xz\"\n" +
		"[version.source.arch]\namd64 = \"x86_64\"\narm64 = \"aarch64\"\n"
	const perArchPath = "[version.source.checksum]\ntype = \"json-list\"\nmanifest_url = \"https://example.com/list.json\"\n" +
		"asset_paths = [\"x-${arch}.tgz\"]\nasset_field = \"file\"\nchecksum_field = \"sum\"\n" +
		"[version.source.arch]\namd64 = \"x86_64\"\narm64 = \"aarch64\"\n"
	cases := []struct {
		name     string
		version  string
		wantCode string // "" = accepted
		wantSet  bool   // SharesChecksum when accepted
	}{
		{"absent", "version_capable = true\n", "", false},
		{"true_sourceless", "version_capable = true\nshared_checksum = true\n", "", true},
		{"true_one_file_source", "version_capable = true\nshared_checksum = true\n" + oneFile, "", true},
		{"false_one_file_source", "version_capable = true\nshared_checksum = false\n" + oneFile, "", false},
		{"true_arch_source", "version_capable = true\nshared_checksum = true\n" + perArch, "err_pval_shared_checksum_with_arch_source", false},
		{"true_arch_manifest_url", "version_capable = true\nshared_checksum = true\n" + perArchURL, "err_pval_shared_checksum_with_arch_source", false},
		{"true_arch_asset_path", "version_capable = true\nshared_checksum = true\n" + perArchPath, "err_pval_shared_checksum_with_arch_source", false},
		{"true_pgp", "version_capable = true\nverify = \"pgp\"\nshared_checksum = true\n", "err_pval_shared_checksum_for_pgp", false},
		{"true_not_capable", "version_capable = false\nshared_checksum = true\n", "err_pval_shared_checksum_needs_capable", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			path := dir + "/plugin.toml"
			require.NoError(t, os.WriteFile(path, []byte(head+"[version]\n"+tc.version), 0o600))
			require.NoError(t, os.WriteFile(dir+"/install.archive.sh", []byte("#!/usr/bin/env bash\n"), 0o600))
			p, err := plugin.Load(path)
			if tc.wantCode == "" {
				require.NoError(t, err)
				require.Equal(t, tc.wantSet, p.Version.SharesChecksum())
				return
			}
			var ve *config.ValidationError
			require.ErrorAs(t, err, &ve)
			require.Len(t, ve.Errors, 1, "errors: %v", ve.Errors)
			require.Equal(t, tc.wantCode, ve.Errors[0].Code)
			require.Equal(t, "version.shared_checksum", ve.Errors[0].LocString())
			for _, lang := range []i18n.Lang{i18n.LangEN, i18n.LangJA} {
				require.NotContains(t, ve.Errors[0].Localize(i18n.New(lang)), "%!")
			}
		})
	}
}
