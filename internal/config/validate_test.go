package config_test

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/i18n"
)

// tomlQuote returns s as a TOML basic-string literal (`"..."`) suitable
// for embedding adversarial test inputs into a workspace.toml body. The
// callers in this file only feed characters whose Go-style escape from
// strconv.Quote happens to overlap with TOML basic-string escapes:
// \n \t \r \\ \" plus printable ASCII passed verbatim. Callers must
// not pass arbitrary bytes here — strconv.Quote also emits \a, \v, \f
// and \xNN hex escapes for other control / non-ASCII bytes, none of
// which TOML basic strings accept, and the resulting body would fail to
// parse before validate even runs.
func tomlQuote(s string) string { return strconv.Quote(s) }

// minimalWorkspace returns a TOML string for a syntactically valid workspace
// with the smallest possible content. Tests append extra sections to it.
func minimalWorkspace() string {
	return `
[container]
service_name = "dev"
username = "developer"
image = "ubuntu"
image_version = "24.04"

[plugins]
enable = []
`
}

func loadWS(t *testing.T, body string) error {
	t.Helper()
	tmp := t.TempDir() + "/ws.toml"
	require.NoError(t, os.WriteFile(tmp, []byte(body), 0o600))
	_, err := config.LoadWorkspace(tmp)
	return err
}

func TestValidate_ContainerInvalidServiceName(t *testing.T) {
	t.Parallel()
	body := strings.ReplaceAll(minimalWorkspace(), `service_name = "dev"`, `service_name = "Dev"`)
	err := loadWS(t, body)
	require.Error(t, err)
	var v *config.ValidationError
	require.ErrorAs(t, err, &v)
	require.Contains(t, v.Errors[0].Localize(i18n.English()), "service_name does not match")
}

func TestValidate_ServiceNameLength(t *testing.T) {
	t.Parallel()
	load := func(name string) error {
		return loadWS(t, strings.ReplaceAll(minimalWorkspace(), `service_name = "dev"`, `service_name = "`+name+`"`))
	}
	var v *config.ValidationError
	require.ErrorAs(t, load("s"), &v)
	require.Contains(t, v.Errors[0].Localize(i18n.English()), "use 2 or more characters")
	for _, name := range []string{"sv", "s1", "s-", "s_"} {
		require.NoError(t, load(name), name)
	}
}

// A sidecar gets no container_name, so compose accepts a one-character name.
func TestValidate_OneCharacterSidecarName(t *testing.T) {
	t.Parallel()
	require.NoError(t, loadWS(t, minimalWorkspace()+"\n[services.d]\nimage = \"redis:7\"\n"))
}

// TestValidate_LegacyOsRejected pins the migration error message so the
// rewrite snippet does not silently regress. A workspace.toml that still
// uses the pre-v0.3 `os = "..." / os_version = "..."` fields must emit a
// container.os error containing both the new field names (image /
// image_version) and the original values, so the user can copy the snippet
// straight from the error and re-run.
func TestValidate_LegacyOsRejected(t *testing.T) {
	t.Parallel()
	body := strings.ReplaceAll(
		minimalWorkspace(),
		`image = "ubuntu"
image_version = "24.04"`,
		`os = "ubuntu"
os_version = "24.04"`,
	)
	err := loadWS(t, body)
	require.Error(t, err)
	var v *config.ValidationError
	require.ErrorAs(t, err, &v)
	var got *config.FieldError
	for i := range v.Errors {
		if len(v.Errors[i].Loc) > 0 && v.Errors[i].Loc[len(v.Errors[i].Loc)-1] == "os" {
			got = &v.Errors[i]
			break
		}
	}
	require.NotNilf(t, got, "no os deprecation error in: %v", v.Errors)
	for _, want := range []string{
		"os / os_version are no longer supported",
		`image = "ubuntu"`,
		`image_version = "24.04"`,
	} {
		require.Containsf(t, got.Localize(i18n.English()), want, "migration error must contain %q", want)
	}
}

// TestValidate_LegacyOsVersionOnlyListsImages covers os_version without os:
// the migration snippet's image placeholder lists every supported image.
func TestValidate_LegacyOsVersionOnlyListsImages(t *testing.T) {
	t.Parallel()
	body := strings.ReplaceAll(
		minimalWorkspace(),
		`image = "ubuntu"
image_version = "24.04"`,
		`os_version = "24.04"`,
	)
	err := loadWS(t, body)
	var v *config.ValidationError
	require.ErrorAs(t, err, &v)
	var got *config.FieldError
	for i := range v.Errors {
		if v.Errors[i].Code == "err_field_os_version_migration" {
			got = &v.Errors[i]
			break
		}
	}
	require.NotNilf(t, got, "no os migration error in: %v", v.Errors)
	msg := got.Localize(i18n.English())
	require.Contains(t, msg, `image = "<fill in: debian | ubuntu | node | python | golang | rust>"`)
	require.Contains(t, msg, `image_version = "24.04"`)
}

// TestValidate_LegacyOsSuppressesImageErrors verifies that when the legacy
// `os` / `os_version` fields are present (and image / image_version are
// therefore missing), the migration error is the only container-image
// error emitted. Stacking "image is required" / "image_version is required"
// on top of the migration snippet would bury the actionable rewrite.
func TestValidate_LegacyOsSuppressesImageErrors(t *testing.T) {
	t.Parallel()
	body := strings.ReplaceAll(
		minimalWorkspace(),
		`image = "ubuntu"
image_version = "24.04"`,
		`os = "ubuntu"
os_version = "24.04"`,
	)
	err := loadWS(t, body)
	require.Error(t, err)
	var v *config.ValidationError
	require.ErrorAs(t, err, &v)
	for i := range v.Errors {
		loc := v.Errors[i].Loc
		if len(loc) == 0 {
			continue
		}
		last := loc[len(loc)-1]
		if last == "image" && !strings.Contains(v.Errors[i].Localize(i18n.English()), "no longer supported") {
			t.Errorf("validateImage error must be suppressed while os/os_version is set, got %v: %q", loc, v.Errors[i].Localize(i18n.English()))
		}
		if last == "image_version" {
			t.Errorf("validateImage error must be suppressed while os/os_version is set, got %v: %q", loc, v.Errors[i].Localize(i18n.English()))
		}
	}
}

func TestValidate_DuplicatePlugins(t *testing.T) {
	t.Parallel()
	body := strings.ReplaceAll(minimalWorkspace(), "enable = []", `enable = ["go", "go"]`)
	err := loadWS(t, body)
	var v *config.ValidationError
	require.ErrorAs(t, err, &v)
	require.Contains(t, v.Error(), "duplicate")
}

// TestValidate_ImageWhitelist exercises validateImage across all
// supported images and every entry in their per-image SupportedImageVersions
// list. The point is two-fold: catch a future SupportedImageVersions edit
// that desynchronises from validateImage's lookup, and catch a future
// SupportedImages edit that adds an entry without the corresponding
// SupportedImageVersions row. The closed set is small enough that exhausting
// it here costs <1ms but keeps the validator and the whitelist in lockstep.
func TestValidate_ImageWhitelist(t *testing.T) {
	t.Parallel()
	for _, image := range config.SupportedImages {
		image := image
		// Assert the SupportedImageVersions row exists and is non-empty
		// *before* iterating it. A bare `for _, v := range nil` would
		// silently iterate zero times and let the test pass even when
		// SupportedImages and SupportedImageVersions go out of sync —
		// exactly the desync this test exists to catch.
		versions, hit := config.SupportedImageVersions[image]
		require.Truef(t, hit, "SupportedImageVersions has no row for image %q", image)
		require.NotEmptyf(t, versions, "SupportedImageVersions[%q] is empty", image)
		for _, version := range versions {
			version := version
			t.Run(image+"/"+version, func(t *testing.T) {
				t.Parallel()
				body := strings.ReplaceAll(
					strings.ReplaceAll(
						minimalWorkspace(),
						`image = "ubuntu"`,
						`image = "`+image+`"`,
					),
					`image_version = "24.04"`,
					`image_version = "`+version+`"`,
				)
				require.NoError(t, loadWS(t, body))
			})
		}
	}
}

// TestValidate_ImageRejected covers every way validateImage emits an
// error: unknown image id, missing version when the image is set, badly
// formatted version (slash, space, colon — anything outside
// rxImageVersion), and missing image with a version set. Each case
// asserts on the message substring users actually see (not on a
// sentinel — validate.go uses FieldError, not exported sentinels).
//
// Note: an off-whitelist but well-formed tag (e.g. "1.26.4-bookworm")
// is intentionally NOT rejected — that's TestValidate_ImageAcceptsOffWhitelist.
func TestValidate_ImageRejected(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name        string
		imageLine   string
		versionLine string
		mustContain string
	}{
		{
			name:        "unknown_image",
			imageLine:   `image = "alpine"`,
			versionLine: `image_version = "3.20"`,
			mustContain: "image must be one of",
		},
		{
			name:        "removed_image_denoland_deno",
			imageLine:   `image = "denoland/deno"`,
			versionLine: `image_version = "debian-2.8.2"`,
			mustContain: "image must be one of",
		},
		{
			name:        "image_version_bad_format_slash",
			imageLine:   `image = "node"`,
			versionLine: `image_version = "library/node:24"`,
			mustContain: "does not match",
		},
		{
			name:        "image_version_bad_format_space",
			imageLine:   `image = "node"`,
			versionLine: `image_version = "with space"`,
			mustContain: "does not match",
		},
		{
			name:        "image_version_bad_format_colon",
			imageLine:   `image = "node"`,
			versionLine: `image_version = "24:bookworm"`,
			mustContain: "does not match",
		},
		{
			name:        "image_version_missing",
			imageLine:   `image = "node"`,
			versionLine: `image_version = ""`,
			mustContain: "image_version is required for image=node",
		},
		{
			name:        "image_missing",
			imageLine:   `image = ""`,
			versionLine: `image_version = "26.04"`,
			mustContain: "image is required",
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			body := strings.ReplaceAll(
				strings.ReplaceAll(minimalWorkspace(),
					`image = "ubuntu"`, tc.imageLine),
				`image_version = "24.04"`, tc.versionLine)
			err := loadWS(t, body)
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.mustContain)
		})
	}
}

// TestValidate_ImageAcceptsOffWhitelist pins the relaxed behavior: any
// tag matching rxImageVersion is accepted even when SupportedImageVersions
// does not list it. That lets users pin patches / new minors the day
// upstream publishes them, instead of waiting for a cocoon release to
// extend the whitelist.
func TestValidate_ImageAcceptsOffWhitelist(t *testing.T) {
	t.Parallel()
	cases := []struct {
		image   string
		version string
	}{
		{"golang", "1.26.4-bookworm"}, // hypothetical future patch
		{"golang", "1.99-bookworm"},   // hypothetical future minor
		{"node", "27-bookworm-slim"},  // hypothetical future major
		{"python", "3.15-slim-bookworm"},
		{"ubuntu", "27.04"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.image+"_"+tc.version, func(t *testing.T) {
			t.Parallel()
			body := strings.ReplaceAll(
				strings.ReplaceAll(minimalWorkspace(),
					`image = "ubuntu"`,
					`image = "`+tc.image+`"`),
				`image_version = "24.04"`,
				`image_version = "`+tc.version+`"`)
			require.NoError(t, loadWS(t, body))
		})
	}
}

// TestValidate_ImagePluginConflict exercises the cross-section check
// that rejects workspace.toml files combining a language-runtime base
// image with the matching cocoon plugin. The conflict pairs come from
// ImageProvidesPlugin (image="golang" ↔ plugin "go", image="rust" ↔
// plugin "rust", image="node" ↔ plugin "node"); other combinations (image="python" + uv plugin,
// image="ubuntu" + go plugin) must remain accepted because they
// coexist cleanly.
func TestValidate_ImagePluginConflict(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name        string
		image       string
		version     string
		enable      string
		wantErr     bool
		mustContain string
	}{
		{
			name:  "golang_image_plus_go_plugin",
			image: "golang", version: "1.26-bookworm",
			enable:      `["go"]`,
			wantErr:     true,
			mustContain: `image = "golang" already provides go`,
		},
		{
			name:  "rust_image_plus_rust_plugin",
			image: "rust", version: "1.95-bookworm",
			enable:      `["rust"]`,
			wantErr:     true,
			mustContain: `image = "rust" already provides rust`,
		},
		{
			name:  "node_image_plus_node_plugin",
			image: "node", version: "24-bookworm-slim",
			enable:      `["node"]`,
			wantErr:     true,
			mustContain: `image = "node" already provides node`,
		},
		{
			name:  "ubuntu_image_plus_go_plugin_ok",
			image: "ubuntu", version: "24.04",
			enable:  `["go"]`,
			wantErr: false,
		},
		{
			name:  "python_image_plus_uv_plugin_ok",
			image: "python", version: "3.13-slim-bookworm",
			enable:  `["uv"]`,
			wantErr: false,
		},
		{
			name:  "golang_image_alone_ok",
			image: "golang", version: "1.26-bookworm",
			enable:  `[]`,
			wantErr: false,
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			body := strings.ReplaceAll(
				strings.ReplaceAll(
					strings.ReplaceAll(minimalWorkspace(),
						`image = "ubuntu"`,
						`image = "`+tc.image+`"`),
					`image_version = "24.04"`,
					`image_version = "`+tc.version+`"`),
				"enable = []",
				"enable = "+tc.enable)
			err := loadWS(t, body)
			if tc.wantErr {
				require.Error(t, err)
				require.Contains(t, err.Error(), tc.mustContain)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestValidate_InvalidEnvKey(t *testing.T) {
	t.Parallel()
	err := loadWS(t, minimalWorkspace()+"\n[env]\n\"123BAD\" = \"v\"\n")
	require.Error(t, err)
}

func TestValidate_ShellInvalidAliasKey(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() + "\n[container.shell]\naliases = { \"$bad$\" = \"ls\" }\nenv = {}\n"
	err := loadWS(t, body)
	require.Error(t, err)
}

func TestValidate_LegacyShellSectionGivesMigrationHint(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() + "\n[shell]\naliases = { ll = \"ls -lah\" }\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "[container.shell]")
}

func TestValidate_ContainerShellInvalidDefault(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() + "\n[container.shell]\ndefault = \"nu\"\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "default")
}

func TestValidate_ContainerShellAcceptsFish(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() + "\n[container.shell]\ndefault = \"fish\"\nenv = { EDITOR = \"vim\" }\n"
	err := loadWS(t, body)
	require.NoError(t, err)
}

func TestValidate_ShellValueRejectsNewline(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		spec string
	}{
		{"env newline", `env = { EDITOR = "a\nb" }`},
		{"env carriage return", `env = { EDITOR = "a\rb" }`},
		{"alias newline", `aliases = { gs = "git status\nRUN echo pwned" }`},
		{"alias carriage return", `aliases = { gs = "a\rb" }`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			body := minimalWorkspace() + "\n[container.shell]\n" + tc.spec + "\n"
			err := loadWS(t, body)
			require.Error(t, err)
			require.Contains(t, err.Error(), "unsafe character")
		})
	}
}

// TestValidate_ShellValueAcceptsExpansion pins that $-expansion and command
// substitution stay legal in shell env/alias values — only newlines are
// rejected — so the documented $HOME / $(cmd) usage keeps working.
func TestValidate_ShellValueAcceptsExpansion(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() + "\n[container.shell]\n" +
		`env = { NPM_CONFIG_PREFIX = "$HOME/.local" }` + "\n" +
		`aliases = { ll = "ls -la $(pwd)" }` + "\n"
	require.NoError(t, loadWS(t, body))
}

func TestValidate_SidecarCollidesWithMain(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() + "\n[services.dev]\nimage = \"redis:7\"\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "collides")
}

func TestValidate_DependsOnMain(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() + "\n[services.redis]\nimage = \"redis:7\"\ndepends_on = [\"dev\"]\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "main service")
}

func TestValidate_DependsOnUndefined(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() + "\n[services.redis]\nimage = \"redis:7\"\ndepends_on = [\"ghost\"]\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "undefined sidecar")
}

func TestValidate_DependsOnSelf(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() + "\n[services.redis]\nimage = \"redis:7\"\ndepends_on = [\"redis\"]\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "references itself")
}

func TestValidate_ReservedLocalVolume(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() + "\n[services.redis]\nimage = \"redis:7\"\nvolumes = { local = \"/data\" }\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), `reserved name "local"`)
}

func TestValidate_SidecarInvalidEnvKey(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() + "\n[services.redis]\nimage = \"redis:7\"\nenv = { \"1BAD\" = \"v\" }\n"
	err := loadWS(t, body)
	require.Error(t, err)
}

func TestValidate_SidecarDuplicateDepends(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[services.a]\nimage = \"x:1\"\n" +
		"\n[services.b]\nimage = \"y:1\"\ndepends_on = [\"a\", \"a\"]\n"
	err := loadWS(t, body)
	require.Error(t, err)
}

func TestValidate_HomeFilesValid(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[home_files]\nfiles = [\".claude.json\", \".gemini/oauth_creds.json\"]\n"
	err := loadWS(t, body)
	require.NoError(t, err)
}

func TestValidate_HomeFilesRejectsTrailingSlash(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() + "\n[home_files]\nfiles = [\".config/\"]\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "files only")
}

func TestValidate_HomeFilesRejectsDuplicate(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[home_files]\nfiles = [\".claude.json\", \".claude.json\"]\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "duplicate")
}

// TestValidate_HomeFilesRejectsShellMetacharacters table-drives the
// shell-injection guard: each [home_files].files entry is interpolated
// raw into the generated initializeCommand snippet, so the validator
// must reject any path segment that carries shell-special meaning.
// Covers the obvious vectors (command substitution, separators, pipes,
// redirections, globs, history expansion, quoting, escapes, whitespace,
// embedded newlines, tilde, brace and bracket expansion).
func TestValidate_HomeFilesRejectsShellMetacharacters(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		entry string
	}{
		{"dollar_command_subst", ".cfg/$(whoami).json"},
		{"backtick_command_subst", ".cfg/`whoami`.json"},
		{"semicolon", ".cfg/a;b.json"},
		{"ampersand", ".cfg/a&b.json"},
		{"pipe", ".cfg/a|b.json"},
		{"redirect_lt", ".cfg/a<b.json"},
		{"redirect_gt", ".cfg/a>b.json"},
		{"glob_star", ".cfg/*.json"},
		{"glob_question", ".cfg/a?.json"},
		{"bang_history", ".cfg/a!b.json"},
		{"bracket", ".cfg/[a].json"},
		{"brace", ".cfg/{a,b}.json"},
		{"double_quote", ".cfg/a\"b.json"},
		{"single_quote", ".cfg/a'b.json"},
		{"backslash", ".cfg/a\\b.json"},
		{"space", ".cfg/a b.json"},
		{"tab", ".cfg/a\tb.json"},
		{"newline", ".cfg/a\nb.json"},
		{"paren_open", ".cfg/(a).json"},
		{"paren_close", ".cfg/a).json"},
		{"tilde_mid", ".cfg/~user/foo.json"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			body := minimalWorkspace() + "\n[home_files]\nfiles = [" +
				tomlQuote(tc.entry) + "]\n"
			err := loadWS(t, body)
			require.Error(t, err, "entry %q should be rejected", tc.entry)
			require.Contains(t, err.Error(), "[A-Za-z0-9._+-]")
		})
	}
}

// TestValidate_HomeFilesAcceptsBenignPaths pins the whitelist's positive
// side: typical config-file paths that the docs encourage must continue
// to validate, including nested dotdirs (.gemini/oauth_creds.json) and
// hyphen-bearing names (.local/share/foo-bar.json).
func TestValidate_HomeFilesAcceptsBenignPaths(t *testing.T) {
	t.Parallel()
	cases := []string{
		".gitconfig",
		".claude.json",
		".gemini/oauth_creds.json",
		".local/share/foo-bar.json",
		".config/git/config",
		"plain_file_no_dot",
	}
	for _, p := range cases {
		t.Run(p, func(t *testing.T) {
			t.Parallel()
			body := minimalWorkspace() + "\n[home_files]\nfiles = [" +
				tomlQuote(p) + "]\n"
			require.NoError(t, loadWS(t, body), "entry %q should be accepted", p)
		})
	}
}

func TestValidate_ContainerHostsAcceptsValid(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[container.hosts]\n\"db.local\" = \"host-gateway\"\n\"corp.example\" = \"10.0.0.42\"\n"
	require.NoError(t, loadWS(t, body))
}

func TestValidate_ContainerHostsRejectsBadHostname(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[container.hosts]\n\"bad host name\" = \"127.0.0.1\"\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "hostname does not match")
}

func TestValidate_ContainerHostsRejectsBadIP(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[container.hosts]\n\"host.local\" = \"not-an-ip\"\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "host-gateway")
}

func TestValidate_ContainerDNSAcceptsValid(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[container.dns]\nservers = [\"10.0.0.53\", \"1.1.1.1\"]\nsearch = [\"corp.example.com\"]\n"
	require.NoError(t, loadWS(t, body))
}

func TestValidate_ContainerDNSRejectsBadServer(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[container.dns]\nservers = [\"not-an-ip\"]\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "valid IPv4/IPv6")
}

func TestValidate_ContainerDNSRejectsDuplicate(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[container.dns]\nservers = [\"1.1.1.1\", \"1.1.1.1\"]\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "duplicate")
}

func TestValidate_ContainerSysctlsAcceptsIntAndString(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[container.sysctls]\n\"vm.max_map_count\" = 262144\n\"kernel.shmmax\" = \"68719476736\"\n"
	require.NoError(t, loadWS(t, body))
}

func TestValidate_ContainerSysctlsRejectsBadKey(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[container.sysctls]\n\"BadKey\" = 1\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "sysctl key does not match")
}

func TestValidate_ContainerSysctlsRejectsBoolValue(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[container.sysctls]\n\"vm.swappiness\" = true\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "must be int or string")
}

func TestValidate_ContainerCapabilitiesAcceptsValid(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[container.capabilities]\nadd = [\"SYS_PTRACE\"]\ndrop = [\"AUDIT_WRITE\"]\n"
	require.NoError(t, loadWS(t, body))
}

func TestValidate_ContainerCapabilitiesRejectsLowercase(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[container.capabilities]\nadd = [\"sys_ptrace\"]\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "capability does not match")
}

func TestValidate_ContainerCapabilitiesRejectsAddDropConflict(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[container.capabilities]\nadd = [\"NET_ADMIN\"]\ndrop = [\"NET_ADMIN\"]\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "appears in both add and drop")
}

func TestValidate_ContainerCapabilitiesRejectsEntrypointRequiredDrop(t *testing.T) {
	t.Parallel()
	for _, capName := range []string{
		"ALL", "CHOWN", "SETUID", "SETGID",
		"CAP_CHOWN", "CAP_SETUID", "CAP_SETGID",
	} {
		t.Run(capName, func(t *testing.T) {
			t.Parallel()
			body := minimalWorkspace() +
				"\n[container.capabilities]\ndrop = [\"" + capName + "\"]\n"
			err := loadWS(t, body)
			require.Error(t, err)
			require.Contains(t, err.Error(), "cannot be dropped")
		})
	}
}

func TestValidate_ContainerSecurityOptAcceptsValid(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[container.security_opt]\nseccomp = \"unconfined\"\nno_new_privileges = true\n"
	require.NoError(t, loadWS(t, body))
}

func TestValidate_ContainerSecurityOptRejectsEmptySeccomp(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[container.security_opt]\nseccomp = \"\"\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "seccomp must not be empty")
}

func TestValidate_ContainerSkelAcceptsValid(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[[container.skel]]\nsource = \".cocoon/skel/.editorconfig\"\ntarget = \".editorconfig\"\n"
	require.NoError(t, loadWS(t, body))
}

func TestValidate_ContainerSkelRejectsTrailingSlashTarget(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[[container.skel]]\nsource = \"a\"\ntarget = \".cfg/\"\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "files only")
}

func TestValidate_ContainerSkelRejectsLeadingDash(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[[container.skel]]\nsource = \"-x\"\ntarget = \".x\"\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "Dockerfile flag")
}

func TestValidate_ContainerHostsRejectsUnderscore(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[container.hosts]\n\"db_local\" = \"127.0.0.1\"\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "hostname does not match")
}

func TestValidate_ContainerHostsRejectsDoubleDot(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[container.hosts]\n\"db..local\" = \"127.0.0.1\"\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "hostname does not match")
}

func TestValidate_ContainerSkelRejectsDuplicateTarget(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[[container.skel]]\nsource = \"a\"\ntarget = \".x\"\n" +
		"\n[[container.skel]]\nsource = \"b\"\ntarget = \".x\"\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "duplicates entry")
}

func TestValidate_AptMirrorAcceptsHTTP(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[apt.mirror]\nurl = \"http://jp.archive.ubuntu.com/ubuntu/\"\n"
	require.NoError(t, loadWS(t, body))
}

func TestValidate_AptMirrorRejectsBadScheme(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[apt.mirror]\nurl = \"ftp://example.com\"\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "must start with http")
}

func TestValidate_AptMirrorRejectsSedDelimiter(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{
		"http://example.com/x|y",
		"http://example.com/x'y",
		"http://example.com/x&y",
		"http://example.com/x\\y",
		"http://example.com/x y",
		"http://example.com/x\ty",
		"http://example.com/x\ny",
	} {
		bad := bad
		t.Run(bad, func(t *testing.T) {
			t.Parallel()
			body := minimalWorkspace() +
				"\n[apt.mirror]\nurl = " + tomlString(bad) + "\n"
			err := loadWS(t, body)
			require.Error(t, err, "expected %q to be rejected", bad)
			require.Contains(t, err.Error(), "url must not contain")
		})
	}
}

// TestValidate_AptPackages pins the [apt].packages gate: each "|" candidate is
// one apt-get install argument, anything else (shell syntax, options, empty
// candidates) is rejected at the entry's index.
func TestValidate_AptPackages(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		entry string
		code  string // "" = accepted
	}{
		{name: "single", entry: "fonts-noto-cjk"},
		{name: "plus-and-dot", entry: "libstdc++6"},
		{name: "alternatives", entry: "libasound2t64 | libasound2"},
		{name: "alternatives-no-space", entry: "libasound2t64|libasound2"},
		{name: "arch", entry: "libc6:amd64"},
		{name: "version", entry: "curl=7.88.1-10+deb12u5"},
		{name: "version-epoch-tilde", entry: "foo=1:2.0~rc1"},
		{name: "release", entry: "golang/bookworm-backports"},
		{name: "arch-and-version", entry: "libc6:arm64=2.36-9"},
		{name: "trailing-empty", entry: "a1 |", code: "err_field_apt_package_empty_alternative"},
		{name: "leading-empty", entry: "| b1", code: "err_field_apt_package_empty_alternative"},
		{name: "double-bar", entry: "a1 || b1", code: "err_field_apt_package_empty_alternative"},
		{name: "empty", entry: "", code: "err_field_apt_package_empty_alternative"},
		{name: "semicolon", entry: "jq; touch /x", code: "err_field_apt_package_pattern"},
		{name: "dollar", entry: "jq$(id)", code: "err_field_apt_package_pattern"},
		{name: "newline", entry: "jq\nRUN echo pwn", code: "err_field_apt_package_pattern"},
		{name: "inner-space", entry: "jq curl", code: "err_field_apt_package_pattern"},
		{name: "option", entry: "-t", code: "err_field_apt_package_pattern"},
		{name: "uppercase", entry: "Jq", code: "err_field_apt_package_pattern"},
		{name: "one-char", entry: "a", code: "err_field_apt_package_pattern"},
		{name: "bad-candidate-in-group", entry: "a1 | b&c", code: "err_field_apt_package_pattern"},
		{name: "version-not-digit", entry: "jq=~1", code: "err_field_apt_package_pattern"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			body := minimalWorkspace() +
				"\n[apt]\npackages = [\"git\", " + tomlQuote(tc.entry) + "]\n"
			err := loadWS(t, body)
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

func TestSplitAptAlternatives(t *testing.T) {
	t.Parallel()
	require.Equal(t, []string{"jq"}, config.SplitAptAlternatives("jq"))
	require.Equal(t, []string{"a1", "b1", "c1"}, config.SplitAptAlternatives(" a1 |b1|  c1 "))
	require.Equal(t, []string{"a1", ""}, config.SplitAptAlternatives("a1 |"))
}

// tomlString escapes s for embedding inside a TOML basic-string literal so
// the parser can round-trip control characters that we want to send through
// validation.
func tomlString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\t':
			b.WriteString(`\t`)
		case '\r':
			b.WriteString(`\r`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func TestValidate_AptProxyRejectsBadScheme(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[apt.proxy]\nhttp = \"socks5://x\"\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "must start with http")
}

func TestValidate_AptSourcesAcceptsValid(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[[apt.sources]]\nname = \"fish-stable\"\nsuite = \"noble\"\ncomponents = [\"main\"]\n" +
		"url = \"https://example.com/repo/\"\nkey_url = \"https://example.com/repo/key.gpg\"\n"
	require.NoError(t, loadWS(t, body))
}

func TestValidate_AptSourcesRejectsBadName(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[[apt.sources]]\nname = \"BadName\"\nsuite = \"noble\"\ncomponents = [\"main\"]\n" +
		"url = \"https://example.com/repo/\"\nkey_url = \"https://example.com/repo/key.gpg\"\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "name does not match")
}

func TestValidate_AptSourcesRejectsEmptyComponents(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[[apt.sources]]\nname = \"foo\"\nsuite = \"noble\"\ncomponents = []\n" +
		"url = \"https://example.com/repo/\"\nkey_url = \"https://example.com/repo/key.gpg\"\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "components must not be empty")
}

func TestValidate_LocaleInvalid(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[locale]\nlang = \"NotALocale\"\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "lang does not match")
}

func TestValidate_LocaleAccepts(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[locale]\nlang = \"en_US.UTF-8\"\n"
	require.NoError(t, loadWS(t, body))
}

func TestValidate_SecurityOptSeccompEmpty(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[container.security_opt]\nseccomp = \"\"\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "seccomp must not be empty")
}

func TestValidate_SecurityOptApparmorEmpty(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[container.security_opt]\napparmor = \"\"\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "apparmor must not be empty")
}

func TestValidate_AptProxyHTTPSBadScheme(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[apt.proxy]\nhttps = \"file:///etc\"\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "https must start with http")
}

func TestValidate_MountEmptySource(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[[mounts]]\nsource = \"\"\ntarget = \"/abs/path\"\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "source must not be empty")
}

func TestValidate_MountAccepts(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[[mounts]]\nsource = \"./local\"\ntarget = \"/etc/profile\"\n"
	require.NoError(t, loadWS(t, body))
}

func TestValidate_MountTargetAcceptsUsernamePlaceholder(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[[mounts]]\nsource = \"./local\"\ntarget = \"/home/${USERNAME}/.ssh\"\n"
	require.NoError(t, loadWS(t, body))
}

// TestValidate_ContainerPaths runs one table of container paths through every
// entry that writes one unquoted into the Dockerfile or the compose file, so
// an entry that skips the shared check fails here.
func TestValidate_ContainerPaths(t *testing.T) {
	t.Parallel()
	entries := []struct {
		name string
		toml func(v string) string
		loc  []string
	}{
		{
			"volumes", func(v string) string { return "\n[volumes]\nv = " + v + "\n" },
			[]string{"volumes", "v"},
		},
		{
			"mounts", func(v string) string { return "\n[[mounts]]\nsource = \"./local\"\ntarget = " + v + "\n" },
			[]string{"mounts", "0", "target"},
		},
		{"sidecar-volumes", func(v string) string {
			return "\n[services.app]\nimage = \"nginx\"\n[services.app.volumes]\nv = " + v + "\n"
		}, []string{"services", "app", "volumes", "v"}},
		{"sidecar-mounts", func(v string) string {
			return "\n[services.app]\nimage = \"nginx\"\n[[services.app.mounts]]\nsource = \"./x\"\ntarget = " + v + "\n"
		}, []string{"services", "app", "mounts", "0", "target"}},
	}
	const (
		abs   = "err_field_container_path_absolute"
		empty = "err_field_container_path_empty_segment"
		chars = "err_field_container_path_charset"
		dot   = "err_field_container_path_dot_segment"
	)
	cases := []struct {
		value string
		code  string // "" = accepted
	}{
		{"/home/${USERNAME}/.my-tool", ""},
		{"/opt/data", ""},
		{"/etc", ""},
		{"/var/lib/postgresql/data", ""},
		{"/home/${USERNAME}/x/", ""},
		{"/home/${USERNAME}x", ""},
		{"/home/${USERNAME}/.a..b", ""},
		{"/home/${USERNAME}/v+p", ""},
		{"relative/dir", abs},
		{"", abs},
		{"~/x", abs},
		{"$HOME/x", abs},
		{"/", empty},
		{"//x", empty},
		{"/x//", empty},
		{"/a//b", empty},
		{"/home/${USERNAME}/a b", chars},
		{"/x\ty", chars},
		{"/x;y", chars},
		{`/x"y`, chars},
		{"/x'y", chars},
		{"/x`y", chars},
		{`/x\y`, chars},
		{"/x*", chars},
		{"/x\nRUN touch /tmp/p", chars},
		{"/home/$HOME/d", chars},
		{"/home/${HOME}/d", chars},
		{"/home/${USERNAME:-dev}/d", chars},
		{"/c:ro", chars},
		{"/home/${USERNAME}/../srv", dot},
		{"/home/./x", dot},
		{"/x/.", dot},
		{"/x/..", dot},
		{"/x/./", dot},
	}
	// [volumes] takes only dirs below the home, so these valid paths are its
	// one error there (TestValidate_VolumeBelowHome).
	outsideHome := map[string]bool{
		"/opt/data": true, "/etc": true, "/var/lib/postgresql/data": true, "/home/${USERNAME}x": true,
	}
	for _, e := range entries {
		for _, tc := range cases {
			t.Run(e.name+"/"+tc.value, func(t *testing.T) {
				t.Parallel()
				err := loadWS(t, minimalWorkspace()+e.toml(tomlString(tc.value)))
				code, args := tc.code, []any{tc.value}
				if code == "" && e.name == "volumes" && outsideHome[tc.value] {
					code, args = "err_field_volume_outside_home", []any{tc.value, "developer"}
				}
				if code == "" {
					require.NoError(t, err)
					return
				}
				var verr *config.ValidationError
				require.ErrorAs(t, err, &verr)
				require.Len(t, verr.Errors, 1, "%v", verr.Errors)
				require.Equal(t, code, verr.Errors[0].Code)
				require.Equal(t, e.loc, verr.Errors[0].Loc)
				require.Equal(t, args, verr.Errors[0].Args)
			})
		}
	}
}

// TestValidate_RelPaths runs one table of relative paths through every entry
// whose path goes unquoted into a generated file, so an entry that skips the
// shared RelPathProblem check fails here.
func TestValidate_RelPaths(t *testing.T) {
	t.Parallel()
	entries := []struct {
		name    string
		toml    func(v string) string
		loc     []string
		emptyOK bool // "" means "use the default" for this entry
	}{
		{"skel-source", func(v string) string {
			return "\n[[container.skel]]\nsource = " + v + "\ntarget = \".x\"\n"
		}, []string{"container", "skel", "0", "source"}, false},
		{"skel-target", func(v string) string {
			return "\n[[container.skel]]\nsource = \"dot\"\ntarget = " + v + "\n"
		}, []string{"container", "skel", "0", "target"}, false},
		{"home-files", func(v string) string {
			return "\n[home_files]\nfiles = [" + v + "]\n"
		}, []string{"home_files", "files", "0"}, false},
		{"workspace-dir", func(v string) string {
			return "\n[workspace]\ndir = " + v + "\n"
		}, []string{"workspace", "dir"}, true},
	}
	const (
		empty    = "err_field_rel_path_empty"
		abs      = "err_field_rel_path_absolute"
		emptySeg = "err_field_rel_path_empty_segment"
		chars    = "err_field_rel_path_charset"
		dot      = "err_field_rel_path_dot_segment"
	)
	cases := []struct {
		value string
		code  string // "" = accepted
	}{
		{".config/tool.toml", ""},
		{"a", ""},
		{".cocoon/skel/c++rc", ""},
		{".a..b", ""},
		{"x-y_z.1", ""},
		{"", empty},
		{"/abs", abs},
		{"a//b", emptySeg},
		{"dot/$HOME", chars},
		{"${USERNAME}/x", chars},
		{"x*", chars},
		{"x?", chars},
		{"[x]", chars},
		{`a"b`, chars},
		{`a\b`, chars},
		{"~/x", chars},
		{"a~b", chars},
		{"a:b", chars},
		{"a b", chars},
		{"a\nb", chars},
		{"a#b", chars},
		{"a@b", chars},
		{"a,b", chars},
		{"a=b", chars},
		{"a%b", chars},
		{"a!b", chars},
		{"a&b", chars},
		{"(x)", chars},
		{"é", chars},
		{"a/./b", dot},
		{".", dot},
		{"..", dot},
		{"a/..", dot},
	}
	for _, e := range entries {
		for _, tc := range cases {
			t.Run(e.name+"/"+tc.value, func(t *testing.T) {
				t.Parallel()
				err := loadWS(t, minimalWorkspace()+e.toml(tomlString(tc.value)))
				if tc.code == "" || (tc.value == "" && e.emptyOK) {
					require.NoError(t, err)
					return
				}
				var verr *config.ValidationError
				require.ErrorAs(t, err, &verr)
				require.Len(t, verr.Errors, 1, "%v", verr.Errors)
				require.Equal(t, tc.code, verr.Errors[0].Code)
				require.Equal(t, e.loc, verr.Errors[0].Loc)
				require.Equal(t, []any{tc.value}, verr.Errors[0].Args)
			})
		}
	}
}

// TestValidate_VolumeKeys pins the [volumes] key rule: a key goes bare in
// front of the compose short volume syntax, where a leading . reads as a host
// path, while a sidecar key follows "<sidecar>_" and may start with a dot.
func TestValidate_VolumeKeys(t *testing.T) {
	t.Parallel()
	entries := []struct {
		name     string
		toml     func(k string) string
		loc      func(k string) []string
		dotStart bool // a leading . is accepted
	}{
		{"main", func(k string) string {
			return "\n[volumes]\n" + k + " = \"/home/${USERNAME}/data\"\n"
		}, func(k string) []string { return []string{"volumes", k} }, false},
		{"sidecar", func(k string) string {
			return "\n[services.app]\nimage = \"nginx\"\n[services.app.volumes]\n" + k + " = \"/data\"\n"
		}, func(k string) []string { return []string{"services", "app", "volumes", k} }, true},
	}
	cases := []struct {
		key      string
		ok       bool
		dotStart bool
	}{
		{"my-data", true, false},
		{"9data", true, false},
		{"a.b-c_d", true, false},
		{"_y", true, false},
		{"-x", true, false},
		{".x", false, true},
		{"..x", false, true},
		{"a b", false, false},
		{"a:b", false, false},
		{"a$X", false, false},
		{"~x", false, false},
		{"a/b", false, false},
	}
	for _, e := range entries {
		for _, tc := range cases {
			t.Run(e.name+"/"+tc.key, func(t *testing.T) {
				t.Parallel()
				err := loadWS(t, minimalWorkspace()+e.toml(tomlString(tc.key)))
				if tc.ok || (tc.dotStart && e.dotStart) {
					require.NoError(t, err)
					return
				}
				var verr *config.ValidationError
				require.ErrorAs(t, err, &verr)
				require.Len(t, verr.Errors, 1, "%v", verr.Errors)
				require.Equal(t, "err_field_map_key_pattern", verr.Errors[0].Code)
				require.Equal(t, e.loc(tc.key), verr.Errors[0].Loc)
			})
		}
	}
}

// TestValidate_MountSources pins the bind source rule shared by [[mounts]]
// and sidecar mounts: a : ends the host path in the compose short syntax, and
// a source that does not start like a path reads as a volume name.
func TestValidate_MountSources(t *testing.T) {
	t.Parallel()
	entries := []struct {
		name string
		toml func(v string) string
		loc  []string
	}{
		{"mounts", func(v string) string {
			return "\n[[mounts]]\nsource = " + v + "\ntarget = \"/m\"\n"
		}, []string{"mounts", "0", "source"}},
		{"sidecar-mounts", func(v string) string {
			return "\n[services.app]\nimage = \"nginx\"\n[[services.app.mounts]]\nsource = " + v + "\ntarget = \"/m\"\n"
		}, []string{"services", "app", "mounts", "0", "source"}},
	}
	const (
		colon   = "err_field_mount_source_colon"
		notPath = "err_field_mount_source_not_path"
	)
	cases := []struct {
		value string
		code  string // "" = accepted
		args  []any
	}{
		{"~/.ssh", "", nil},
		{"./x", "", nil},
		{"../x", "", nil},
		{"/abs/x", "", nil},
		{"$HOME/x", "", nil},
		{"${HOME}/x", "", nil},
		{"${HOME:?x}/a", "", nil},
		{"${HOME:?HOME must be set on the host}/a", "", nil},
		{"${D:-./d}", "", nil},
		{"${D:-${E:-./a}}/x", "", nil},
		{"${D:-./a:b}", "", nil}, // a : the expansion brings in is left to the user
		{"$HOME:x", colon, []any{"$HOME:x"}},
		{"${HOME:?x}/a:b", colon, []any{"${HOME:?x}/a:b"}},
		{"${HOME:?x", colon, []any{"${HOME:?x"}},
		{"$${D}:x", colon, []any{"$${D}:x"}},
		{"./$${D:x}", colon, []any{"./$${D:x}"}}, // $$ is a literal $, so no ${…} here
		{"$$HOME/x", notPath, []any{"$$HOME/x", "$$HOME/x"}},
		{"", "err_field_source_empty", nil},
		{"./a:b", colon, []any{"./a:b"}},
		{`C:\x`, colon, []any{`C:\x`}},
		{"data", notPath, []any{"data", "data"}},
		{"cocoon", notPath, []any{"cocoon", "cocoon"}},
	}
	for _, e := range entries {
		for _, tc := range cases {
			t.Run(e.name+"/"+tc.value, func(t *testing.T) {
				t.Parallel()
				err := loadWS(t, minimalWorkspace()+e.toml(tomlString(tc.value)))
				if tc.code == "" {
					require.NoError(t, err)
					return
				}
				var verr *config.ValidationError
				require.ErrorAs(t, err, &verr)
				require.Len(t, verr.Errors, 1, "%v", verr.Errors)
				require.Equal(t, tc.code, verr.Errors[0].Code)
				require.Equal(t, e.loc, verr.Errors[0].Loc)
				require.Equal(t, tc.args, verr.Errors[0].Args)
			})
		}
	}
}

func TestValidate_AptSourcesBadComponent(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[[apt.sources]]\nname = \"foo\"\nsuite = \"noble\"\ncomponents = [\"BAD comp\"]\n" +
		"url = \"https://example.com/repo/\"\nkey_url = \"https://example.com/repo/key.gpg\"\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "component does not match")
}

func TestValidate_AptSourcesBadURL(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[[apt.sources]]\nname = \"foo\"\nsuite = \"noble\"\ncomponents = [\"main\"]\n" +
		"url = \"ftp://bad/url\"\nkey_url = \"https://example.com/repo/key.gpg\"\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "url must start with http")
}

func TestValidate_AptSourcesBadKeyURL(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[[apt.sources]]\nname = \"foo\"\nsuite = \"noble\"\ncomponents = [\"main\"]\n" +
		"url = \"https://example.com/repo/\"\nkey_url = \"ftp://bad\"\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "key_url must start with http")
}

func TestValidate_AptSourcesBadArch(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[[apt.sources]]\nname = \"foo\"\nsuite = \"noble\"\ncomponents = [\"main\"]\n" +
		"url = \"https://example.com/repo/\"\nkey_url = \"https://example.com/repo/key.gpg\"\n" +
		"arch = \"riscv-32\"\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "arch must be")
}

func TestValidate_AptSourcesDuplicateNames(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[[apt.sources]]\nname = \"foo\"\nsuite = \"noble\"\ncomponents = [\"main\"]\n" +
		"url = \"https://example.com/repo/\"\nkey_url = \"https://example.com/repo/key.gpg\"\n" +
		"\n[[apt.sources]]\nname = \"foo\"\nsuite = \"noble\"\ncomponents = [\"main\"]\n" +
		"url = \"https://example.com/repo/\"\nkey_url = \"https://example.com/repo/key.gpg\"\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "duplicates entry")
}

func TestValidate_PluginsBadIDChar(t *testing.T) {
	t.Parallel()
	body := strings.ReplaceAll(minimalWorkspace(), "enable = []", `enable = ["BAD/id"]`)
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "plugin id does not match")
}

// TestValidate_PluginVersionEmptyConstraint pins that a trailing "=" with no
// version ("go=") is rejected (the user almost certainly meant a bare "go"),
// not silently treated as "no pin".
func TestValidate_PluginVersionEmptyConstraint(t *testing.T) {
	t.Parallel()
	body := strings.ReplaceAll(minimalWorkspace(), "enable = []", `enable = ["go="]`)
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), `the version after "=" is empty`)
}

// TestParseVersion covers the bare-version grammar by category: exact pins
// and every reject class, classified by sentinel via errors.Is.
func TestParseVersion(t *testing.T) {
	t.Parallel()
	t.Run("accepted", func(t *testing.T) {
		t.Parallel()
		for _, in := range []string{"1.23.4", "v1.2.3", "1.23.4-rc1", "0", "_x", "latest1", "LATESTX"} {
			t.Run(in, func(t *testing.T) {
				t.Parallel()
				ov, err := config.ParseVersion(in)
				require.NoError(t, err)
				require.Equal(t, "="+in, ov.Spec)
				require.Equal(t, in, ov.Pin)
			})
		}
	})
	t.Run("rejected", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			name, in string
			want     error
		}{
			{"empty", "", config.ErrVersionSpecEmpty},
			{"space_only", "   ", config.ErrVersionSpecSpace},
			{"space_inside", "1.0 0", config.ErrVersionSpecSpace},
			{"space_leading", " 1.0", config.ErrVersionSpecSpace},
			{"tab", "1.0\t", config.ErrVersionSpecSpace},
			{"fullwidth_space", "1.0\u3000", config.ErrVersionSpecSpace},
			{"latest", "latest", config.ErrVersionSpecLatest},
			{"latest_upper", "LATEST", config.ErrVersionSpecLatest},
			{"latest_mixed", "Latest", config.ErrVersionSpecLatest},
			{"star", "*", config.ErrVersionSpecLatest},
			{"eq_latest", "=latest", config.ErrVersionSpecLatest},
			{"eq_star", "==*", config.ErrVersionSpecLatest},
			{"eq_version", "=1.23.4", config.ErrVersionSpecEquals},
			{"eq_only", "=", config.ErrVersionSpecEquals},
			{"eq_eq", "==", config.ErrVersionSpecEquals},
			{"range_gte", ">=1.20", config.ErrVersionSpecRange},
			{"range_gt", ">1.0", config.ErrVersionSpecRange},
			{"range_lte", "<=2.0", config.ErrVersionSpecRange},
			{"range_lt", "<2.0", config.ErrVersionSpecRange},
			{"range_caret", "^1.2.3", config.ErrVersionSpecRange},
			{"range_tilde", "~1.2", config.ErrVersionSpecRange},
			{"range_neq", "!=1.0", config.ErrVersionSpecRange},
			{"charset_bang", "!1.0", config.ErrVersionSpecCharset},
			{"charset_slash", "1.2/3", config.ErrVersionSpecCharset},
			{"charset_dollar", "$(x)", config.ErrVersionSpecCharset},
			{"charset_leading_dot", ".1", config.ErrVersionSpecCharset},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				_, err := config.ParseVersion(tc.in)
				require.ErrorIs(t, err, tc.want)
			})
		}
	})
}

// TestVersionReasonKey pins one reason key per ParseVersion failure, found
// through wrapping.
func TestVersionReasonKey(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"1 0": "version_reason_space", "": "version_reason_empty", "*": "version_reason_latest",
		"=1.0": "version_reason_equals", ">=1.0": "version_reason_range", "1/0": "version_reason_charset",
	} {
		_, err := config.ParseVersion(in)
		require.Equalf(t, want, config.VersionReasonKey(err), "VersionReasonKey(ParseVersion(%q))", in)
	}
}

// TestIsLatestWord pins that the CLI's "do not pin" word matches in any case
// and nothing else.
func TestIsLatestWord(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]bool{
		"latest": true, "LATEST": true, "Latest": true,
		"*": false, "latest1": false, "latest\t": false, "": false, "=latest": false,
	} {
		require.Equalf(t, want, config.IsLatestWord(in), "IsLatestWord(%q)", in)
	}
}

// TestValidate_PluginsMethodsAccepted pins the happy path: a
// well-formed [plugins.methods] table passes validation.
func TestValidate_PluginsMethodsAccepted(t *testing.T) {
	t.Parallel()
	body := strings.Replace(minimalWorkspace(), "enable = []", `enable = ["copilot-cli", "github-cli"]`, 1) +
		"\n[plugins.methods]\ncopilot-cli = \"binary\"\ngithub-cli = \"apt\"\n"
	require.NoError(t, loadWS(t, body))
}

// TestValidate_PluginsMethodsBadPluginID pins that a key in
// [plugins.methods] is validated against the plugin id regex.
func TestValidate_PluginsMethodsBadPluginID(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[plugins.methods]\n\"BAD_ID\" = \"binary\"\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "plugin id does not match")
}

// TestValidate_PluginsMethodsBadMethodName pins that a value in
// [plugins.methods] is validated against the method name regex.
func TestValidate_PluginsMethodsBadMethodName(t *testing.T) {
	t.Parallel()
	body := strings.Replace(minimalWorkspace(), "enable = []", `enable = ["copilot-cli"]`, 1) +
		"\n[plugins.methods]\ncopilot-cli = \"BAD.METHOD\"\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "method name does not match")
}

// TestValidate_PluginsMethodsEmptyValueRejected pins that empty
// strings are rejected rather than silently treated as "no override":
// the user almost certainly meant to remove the entry.
func TestValidate_PluginsMethodsEmptyValueRejected(t *testing.T) {
	t.Parallel()
	body := strings.Replace(minimalWorkspace(), "enable = []", `enable = ["copilot-cli"]`, 1) +
		"\n[plugins.methods]\ncopilot-cli = \"\"\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "method name does not match")
}

// TestLockFileSpec_NameOrDefault pins the nil-safe accessor: a nil receiver,
// a nil Name, and an empty string all fall back to DefaultLockFileName; a set
// value is returned verbatim.
func TestLockFileSpec_NameOrDefault(t *testing.T) {
	t.Parallel()
	var nilSpec *config.LockFileSpec
	require.Equal(t, config.DefaultLockFileName, nilSpec.NameOrDefault())
	empty := ""
	require.Equal(t, config.DefaultLockFileName, (&config.LockFileSpec{Name: &empty}).NameOrDefault())
	custom := "my.lock"
	require.Equal(t, "my.lock", (&config.LockFileSpec{Name: &custom}).NameOrDefault())
}

// TestValidate_LockFileName pins the [lockfile].name guard by category: a
// basename ending in ".lock" in any letter case is accepted; a slash and
// "." / ".." keep their own errors; anything else not ending in ".lock" is
// rejected, whether it is a config filename in any letter case, another file
// cocoon keeps beside the config, or a plain name.
func TestValidate_LockFileName(t *testing.T) {
	t.Parallel()
	const suffix = "err_field_lockfile_name_suffix"
	cases := []struct {
		name, value, code string
	}{
		{"plain", "custom.lock", ""},
		{"default", "cocoon.lock", ""},
		{"my_lock", "my.lock", ""},
		{"upper_suffix", "Deps.LOCK", ""},
		{"config_name_prefix", "cocoon.toml.lock", ""},
		{"suffix_only", ".lock", ""},
		{"suffix_only_upper", ".LOCK", ""},
		{"dot_then_suffix", "..lock", ""},
		{"slash", "sub/custom.lock", "err_field_lockfile_name_charset"},
		{"space", "my lock.lock", "err_field_lockfile_name_charset"},
		{"dot", ".", "err_field_name_dot_dotdot"},
		{"dotdot", "..", "err_field_name_dot_dotdot"},
		{"cocoon_collision", "cocoon.toml", suffix},
		{"workspace_collision", "workspace.toml", suffix},
		{"cocoon_capital", "Cocoon.toml", suffix},
		{"workspace_upper", "WORKSPACE.toml", suffix},
		{"cocoon_upper_ext", "cocoon.TOML", suffix},
		{"code_workspace", "ws.code-workspace", suffix},
		{"dot_cocoon", ".cocoon", suffix},
		{"devcontainer", ".devcontainer", suffix},
		{"other_ext", "deps.lck", suffix},
		{"no_ext", "lockfile", suffix},
		{"lock_not_last", "cocoon.lock.bak", suffix},
		{"lock_without_dot", "cocoonlock", suffix},
		{"trailing_dot", "cocoon.lock.", suffix},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			body := minimalWorkspace() + "\n[lockfile]\nname = \"" + tc.value + "\"\n"
			err := loadWS(t, body)
			if tc.code == "" {
				require.NoError(t, err)
				return
			}
			var verr *config.ValidationError
			require.ErrorAs(t, err, &verr)
			require.Len(t, verr.Errors, 1)
			require.Equal(t, tc.code, verr.Errors[0].Code)
			require.Equal(t, []string{"lockfile", "name"}, verr.Errors[0].Loc)
		})
	}
}

// TestValidate_LockFileMinReleaseAge pins the range of min_release_age_days.
// What is not an integer is refused by the TOML decoder, before the range.
func TestValidate_LockFileMinReleaseAge(t *testing.T) {
	t.Parallel()
	const outOfRange = "min_release_age_days must be between 1 and 365"
	cases := []struct {
		value, wantErr, notErr string
	}{
		{"1", "", ""},
		{"7", "", ""},
		{"365", "", ""},
		{"0", outOfRange, ""},
		{"-1", outOfRange, ""},
		{"366", outOfRange, ""},
		{"7.5", "cannot decode TOML float", outOfRange},
		{"\"7\"", "cannot decode TOML string", outOfRange},
	}
	for _, tc := range cases {
		t.Run(tc.value, func(t *testing.T) {
			t.Parallel()
			err := loadWS(t, minimalWorkspace()+"\n[lockfile]\nmin_release_age_days = "+tc.value+"\n")
			if tc.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.wantErr)
			if tc.notErr != "" {
				require.NotContains(t, err.Error(), tc.notErr)
			}
		})
	}
}

func TestLockFileSpec_MinReleaseAge(t *testing.T) {
	t.Parallel()
	var nilSpec *config.LockFileSpec
	require.Zero(t, nilSpec.MinReleaseAge())
	require.Zero(t, (&config.LockFileSpec{}).MinReleaseAge())
	days := 7
	require.Equal(t, 168*time.Hour, (&config.LockFileSpec{MinReleaseAgeDays: &days}).MinReleaseAge())
}

func TestValidate_PortsOutOfRange(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[ports]\nforward = [70000]\n"
	err := loadWS(t, body)
	require.Error(t, err)
}

func TestValidate_SidecarRestartInvalid(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[services.app]\nimage = \"nginx\"\nrestart = \"sometimes\"\n"
	err := loadWS(t, body)
	require.Error(t, err)
}

func TestValidate_SidecarRestartAccepted(t *testing.T) {
	t.Parallel()
	for _, v := range []string{"no", "always", "on-failure", "unless-stopped"} {
		body := minimalWorkspace() +
			"\n[services.app]\nimage = \"nginx\"\nrestart = \"" + v + "\"\n"
		if err := loadWS(t, body); err != nil {
			t.Errorf("restart=%q err = %v", v, err)
		}
	}
}

func TestValidate_SidecarMountInvalid(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[services.app]\nimage = \"nginx\"\n" +
		"\n[[services.app.mounts]]\nsource = \"\"\ntarget = \"relative/path\"\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "source must not be empty")
}

// containerWorkspace returns a minimal workspace.toml with extra lines
// injected inside the [container] section, for exercising flat [container]
// fields (group_add / devices / ipc / gpus).
func containerWorkspace(extra string) string {
	return `
[container]
service_name = "dev"
username = "developer"
image = "ubuntu"
image_version = "24.04"
` + extra + `
[plugins]
enable = []
`
}

func TestValidate_ContainerGroupAddAcceptsNamesAndGIDs(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		toml string
	}{
		{"name", `group_add = ["audio"]`},
		{"name-with-dash", `group_add = ["host-users"]`},
		{"name-trailing-dollar", `group_add = ["machine$"]`},
		{"numeric-gid", `group_add = ["992"]`},
		{"mixed", `group_add = ["audio", "992", "dialout"]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.NoError(t, loadWS(t, containerWorkspace(tc.toml+"\n")))
		})
	}
}

func TestValidate_ContainerGroupAddRejectsBadEntries(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, toml, want string
	}{
		{"uppercase", `group_add = ["Audio"]`, "must be a group name"},
		{"leading-digit-name", `group_add = ["9audio"]`, "must be a group name"},
		{"empty", `group_add = [""]`, "must not be empty"},
		{"duplicate", `group_add = ["audio", "audio"]`, "duplicate"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := loadWS(t, containerWorkspace(tc.toml+"\n"))
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestValidate_ContainerGroupAddDevice(t *testing.T) {
	t.Parallel()
	const notMapped = "is not mapped by [container].devices"
	cases := []struct {
		name, devices, entry string
		want                 string // "" means accepted
	}{
		{"same-path", `"/dev/kvm:/dev/kvm"`, "device:/dev/kvm", ""},
		{"with-perms", `"/dev/kvm:/dev/kvm:rw"`, "device:/dev/kvm", ""},
		{"second-entry", `"/dev/fuse:/dev/fuse", "/dev/kvm:/dev/kvm"`, "device:/dev/kvm", ""},
		{"below-a-directory", `"/dev/dri:/dev/dri"`, "device:/dev/dri/renderD128", ""},
		{"below-a-directory-with-slash", `"/dev/dri:/dev/dri/"`, "device:/dev/dri/renderD128", ""},
		{"directory", `"/dev/dri:/dev/dri"`, "device:/dev/dri", ""},
		{"trailing-slash", `"/dev/kvm:/dev/kvm"`, "device:/dev/kvm/", ""},
		{"container-side", `"/dev/ttyUSB0:/dev/modem"`, "device:/dev/modem", ""},
		{"host-side", `"/dev/ttyUSB0:/dev/modem"`, "device:/dev/ttyUSB0", notMapped},
		{"shared-name-prefix", `"/dev/dri:/dev/dri"`, "device:/dev/dri2", notMapped},
		{"above-the-mapped-path", `"/dev/dri/card0:/dev/dri/card0"`, "device:/dev/dri", notMapped},
		{"no-devices", "", "device:/dev/kvm", notMapped},
		{"broken-devices-entry", `"/dev/kvm"`, "device:/dev/kvm", notMapped},
		{"empty-path", `"/dev/kvm:/dev/kvm"`, "device:", "is not an absolute path"},
		{"relative", `"/dev/kvm:/dev/kvm"`, "device:dev/kvm", "is not an absolute path"},
		{"dot-dot", `"/dev/kvm:/dev/kvm"`, "device:/dev/dri/../kvm", "has a . or .. segment"},
		{"double-slash", `"/dev/kvm:/dev/kvm"`, "device:/dev//kvm", "has an empty segment"},
		{"colon", `"/dev/kvm:/dev/kvm"`, "device:/dev/kvm:/dev/fuse", "has a character"},
		{"space", `"/dev/kvm:/dev/kvm"`, "device:/dev/kvm ", "has a character"},
		{"newline", `"/dev/kvm:/dev/kvm"`, `device:/dev/kvm\n`, "has a character"},
		{"uppercase-prefix", `"/dev/kvm:/dev/kvm"`, "Device:/dev/kvm", "must be a group name"},
		{"space-after-prefix", `"/dev/kvm:/dev/kvm"`, "device: /dev/kvm", "is not an absolute path"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := loadWS(t, containerWorkspace("devices = ["+tc.devices+"]\ngroup_add = [\"audio\", \"992\", \""+tc.entry+"\"]\n"))
			if tc.want == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, "group_add.2")
			require.ErrorContains(t, err, tc.want)
		})
	}
}

// TestValidate_GroupAddDeviceIgnoresSidecarDevices pins that a device only a
// sidecar maps does not satisfy the main container's group_add.
func TestValidate_GroupAddDeviceIgnoresSidecarDevices(t *testing.T) {
	t.Parallel()
	err := loadWS(t, containerWorkspace("group_add = [\"device:/dev/kvm\"]\n")+
		"\n[services.emu]\nimage = \"redroid/redroid:13\"\ndevices = [\"/dev/kvm:/dev/kvm\"]\n")
	require.ErrorContains(t, err, "is not mapped by [container].devices")
}

func TestValidate_ContainerDevicesAcceptsValid(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, toml string
	}{
		{"two-part", `devices = ["/dev/dri:/dev/dri"]`},
		{"three-part-perms", `devices = ["/dev/sda:/dev/xvda:rwm"]`},
		{"multiple", `devices = ["/dev/dri:/dev/dri", "/dev/fuse:/dev/fuse:rw"]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.NoError(t, loadWS(t, containerWorkspace(tc.toml+"\n")))
		})
	}
}

func TestValidate_ContainerDevicesRejectsBadEntries(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, toml, want string
	}{
		{"relative-host", `devices = ["dev/dri:/dev/dri"]`, "host path must be absolute"},
		{"relative-container", `devices = ["/dev/dri:dev/dri"]`, "container path must be absolute"},
		{"missing-container", `devices = ["/dev/dri"]`, "must be HOST:CONTAINER"},
		{"too-many-parts", `devices = ["/dev/dri:/dev/dri:rwm:x"]`, "must be HOST:CONTAINER"},
		{"bad-perms", `devices = ["/dev/dri:/dev/dri:xyz"]`, "cgroup permissions"},
		{"duplicate", `devices = ["/dev/dri:/dev/dri", "/dev/dri:/dev/dri"]`, "duplicate"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := loadWS(t, containerWorkspace(tc.toml+"\n"))
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestValidate_ServiceAcceptsPrivilegedDevicesCaps(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[services.emu]\nimage = \"redroid/redroid:13\"\nprivileged = true\ndevices = [\"/dev/binder:/dev/binder\"]\n" +
		"\n[services.emu.capabilities]\nadd = [\"SYS_ADMIN\"]\n" +
		"\n[services.emu.security_opt]\nseccomp = \"unconfined\"\n"
	require.NoError(t, loadWS(t, body))
}

func TestValidate_ServiceRejectsBadDevice(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[services.emu]\nimage = \"redroid/redroid:13\"\ndevices = [\"dev/binder:/dev/binder\"]\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "host path must be absolute")
}

func TestValidate_ServiceRejectsLowercaseCapability(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[services.emu]\nimage = \"redroid/redroid:13\"\n" +
		"\n[services.emu.capabilities]\nadd = [\"sys_admin\"]\n"
	err := loadWS(t, body)
	require.Error(t, err)
	require.Contains(t, err.Error(), "capability does not match")
}

// A sidecar runs its own image without cocoon's docker-entrypoint.sh, so the
// entrypoint-required-drop rule that guards the main container does NOT apply:
// dropping CHOWN on a sidecar is accepted.
func TestValidate_ServiceAllowsDroppingEntrypointCaps(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[services.emu]\nimage = \"redroid/redroid:13\"\n" +
		"\n[services.emu.capabilities]\ndrop = [\"CHOWN\"]\n"
	require.NoError(t, loadWS(t, body))
}

func TestValidate_ContainerIPCAcceptsValid(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{
		"none", "host", "private", "shareable",
		"container:other", "container:my-db.1",
	} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			require.NoError(t, loadWS(t, containerWorkspace("ipc = "+strconv.Quote(mode)+"\n")))
		})
	}
}

// ipc = "service:<name>" resolves against generated service names: the main
// service and any defined [services.<name>] sidecar. A typo must fail here
// rather than at `docker compose` time.
func TestValidate_ContainerIPCServiceTargetResolvesAgainstServices(t *testing.T) {
	t.Parallel()
	withSidecar := func(ipc string) string {
		return containerWorkspace("ipc = "+strconv.Quote(ipc)+"\n") + `
[services.db]
image = "postgres:16"
`
	}
	t.Run("defined-sidecar", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, loadWS(t, withSidecar("service:db")))
	})
	t.Run("main-service", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, loadWS(t, withSidecar("service:dev")))
	})
	t.Run("undefined-service", func(t *testing.T) {
		t.Parallel()
		err := loadWS(t, withSidecar("service:typo"))
		require.Error(t, err)
		require.Contains(t, err.Error(), `references undefined service "typo"`)
	})
}

func TestValidate_ContainerIPCRejectsBadValues(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, value, want string
	}{
		{"bogus", "bogus", "ipc must be one of"},
		{"service-no-name", "service:", "requires a target name"},
		{"container-no-name", "container:", "requires a target name"},
		{"container-space", "container:bad name", "not a valid Docker container name"},
		{"container-newline", "container:bad\nname", "not a valid Docker container name"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := loadWS(t, containerWorkspace("ipc = "+strconv.Quote(tc.value)+"\n"))
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestValidate_ContainerGpusAcceptsAll(t *testing.T) {
	t.Parallel()
	require.NoError(t, loadWS(t, containerWorkspace("gpus = \"all\"\n")))
}

func TestValidate_ContainerGpusRejectsNonAll(t *testing.T) {
	t.Parallel()
	for _, v := range []string{"2", "none", "ALL"} {
		t.Run(v, func(t *testing.T) {
			t.Parallel()
			err := loadWS(t, containerWorkspace("gpus = "+strconv.Quote(v)+"\n"))
			require.Error(t, err)
			require.Contains(t, err.Error(), `gpus must be "all"`)
		})
	}
}

// TestAccumulator_ZeroValueUsable pins the documented contract that the
// exported Accumulator works without NewAccumulator: At/AddCode lazily
// allocate the shared slice instead of nil-panicking, and an error
// recorded through a child created by At surfaces on the parent.
func TestAccumulator_ZeroValueUsable(t *testing.T) {
	t.Parallel()

	var a config.Accumulator
	require.Nil(t, a.Errors(), "fresh zero-value Errors() should be nil")

	a.At("container").AddCode("err_field_must_not_be_empty", nil, "service_name")
	a.AddCode("err_field_duplicate_entries", nil)

	errs := a.Errors()
	require.Len(t, errs, 2, "child (via At) and parent writes must share one slice")
	require.Equal(t, "err_field_must_not_be_empty", errs[0].Code)
	require.Equal(t, []string{"container", "service_name"}, errs[0].Loc)
}

// TestValidate_SudoMode pins the [container.sudo].mode enum: only the two
// sudoers policies are accepted; "none" is NOT a sudo mode (disabling sudo is
// no_new_privileges), and the check is case-sensitive.
func TestValidate_SudoMode(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		mode    string
		wantErr bool
	}{
		{"nopasswd", "nopasswd", false},
		{"password", "password", false},
		{"empty_string_rejected", "", true},
		{"none_is_not_a_sudo_mode", "none", true},
		{"bogus", "bogus", true},
		{"wrong_case", "Password", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			body := minimalWorkspace() + "\n[container.sudo]\nmode = " + tomlQuote(tc.mode) + "\n"
			err := loadWS(t, body)
			if !tc.wantErr {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			var v *config.ValidationError
			require.ErrorAs(t, err, &v)
			require.Contains(t, v.Errors[0].Localize(i18n.English()), "mode must be")
		})
	}
}

// TestValidate_PasswordSudoVsNoNewPrivileges pins the cross-field rejection:
// password sudo and no_new_privileges are mutually exclusive (the latter would
// make the password unusable). The error is reported on container.sudo.mode.
func TestValidate_PasswordSudoVsNoNewPrivileges(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[container.sudo]\nmode = \"password\"\n" +
		"\n[container.security_opt]\nno_new_privileges = true\n"
	err := loadWS(t, body)
	require.Error(t, err)
	var v *config.ValidationError
	require.ErrorAs(t, err, &v)
	var found bool
	for i := range v.Errors {
		loc := v.Errors[i].Loc
		if len(loc) > 0 && loc[len(loc)-1] == "mode" &&
			strings.Contains(v.Errors[i].Localize(i18n.English()), "cannot be combined") {
			found = true
		}
	}
	require.Truef(t, found, "expected a container.sudo.mode mutual-exclusion error, got: %v", v.Errors)
}

// TestValidate_ContainerEnv pins the [container.env] rules: values become a
// Dockerfile ENV, so anything the build cannot expand (runtime-only variables,
// command substitution, ~) or that would break the quoted ENV line is
// rejected, and a PATH must keep the image's PATH.
func TestValidate_ContainerEnv(t *testing.T) {
	t.Parallel()
	const (
		codeRuntimeVar = "err_field_container_env_value_runtime_var"
		codeCommand    = "err_field_container_env_value_command"
		codeTilde      = "err_field_container_env_value_tilde"
		codeUnsafe     = "err_field_map_value_unsafe_char"
		codeReplace    = "err_field_container_env_path_replaces"
		codeReserved   = "err_field_env_key_reserved"
		codeKey        = "err_field_map_key_pattern"
		codeBrace      = "err_field_container_env_value_brace"
	)
	// raw, when set, is the TOML literal of the value: strconv.Quote
	// writes control chars as \xNN, which TOML rejects.
	cases := []struct {
		name, key, value, raw, code string
	}{
		{name: "append-path", key: "PATH", value: "$PATH:/home/${USERNAME}/bin"},
		{name: "braced-path", key: "PATH", value: "${PATH}:/x"},
		{name: "prepend-path", key: "PATH", value: "/opt/x/bin:$PATH"},
		{name: "homebrew-prefix", key: "TOOL_DIR", value: "$HOMEBREW_PREFIX/bin"},
		{name: "username", key: "TOOL_DIR", value: "/home/$USERNAME/x"},
		{name: "braced-username", key: "TOOL_DIR", value: "/home/${USERNAME}/x"},
		{name: "plain", key: "lower_case", value: "plain text"},
		{name: "empty", key: "EMPTY", value: ""},
		{name: "home", key: "TOOL_DIR", value: "$HOME/x", code: codeRuntimeVar},
		{name: "braced-home", key: "TOOL_DIR", value: "${HOME}/x", code: codeRuntimeVar},
		{name: "home-default", key: "TOOL_DIR", value: "${HOME:-/root}/x", code: codeRuntimeVar},
		{name: "user", key: "TOOL_DIR", value: "/home/$USER/x", code: codeRuntimeVar},
		{name: "braced-user", key: "TOOL_DIR", value: "/home/${USER}/x", code: codeRuntimeVar},
		{name: "command", key: "UID_DIR", value: "/run/$(id -u)", code: codeCommand},
		{name: "backtick", key: "UID_DIR", value: "/run/`id -u`", code: codeCommand},
		{name: "leading-tilde", key: "TOOL_DIR", value: "~/x", code: codeTilde},
		{name: "path-tilde", key: "PATH", value: "$PATH:~/bin", code: codeTilde},
		{name: "quote", key: "TOOL_DIR", value: `a"b`, code: codeUnsafe},
		{name: "backslash", key: "TOOL_DIR", value: `a\b`, code: codeUnsafe},
		{name: "newline", key: "TOOL_DIR", value: "a\nRUN id", code: codeUnsafe},
		{name: "carriage-return", key: "TOOL_DIR", value: "a\rb", code: codeUnsafe},
		{name: "path-replaced", key: "PATH", value: "/home/${USERNAME}/bin", code: codeReplace},
		{name: "path-lookalike", key: "PATH", value: "$PATHS:/x", code: codeReplace},
		{name: "tab", key: "TOOL_DIR", raw: `"a\tb"`},
		{name: "nul", key: "TOOL_DIR", raw: `"a\u0000b"`, code: codeUnsafe},
		{name: "c0", key: "TOOL_DIR", raw: `"a\u0001b"`, code: codeUnsafe},
		{name: "del", key: "TOOL_DIR", raw: `"a\u007fb"`, code: codeUnsafe},
		{name: "default-modifier", key: "PATH", value: "${PATH:-/usr/bin}:/x"},
		{name: "alt-modifier", key: "TOOL_FLAGS", value: "${TOOL_FLAGS:+$TOOL_FLAGS }-v"},
		{name: "unclosed-brace", key: "PATH", value: "${PATH", code: codeBrace},
		{name: "unclosed-modifier", key: "PATH", value: "$PATH:${X:-/a", code: codeBrace},
		{name: "empty-brace", key: "TOOL_DIR", value: "${}/x", code: codeBrace},
		{name: "digit-brace", key: "TOOL_DIR", value: "${1}/x", code: codeBrace},
		{name: "other-modifier", key: "TOOL_DIR", value: "${X#pre}", code: codeBrace},
		{name: "key-home", key: "HOME", value: "/x", code: codeReserved},
		{name: "key-username", key: "USERNAME", value: "other", code: codeReserved},
		{name: "key-user", key: "USER", value: "x", code: codeReserved},
		{name: "key-cocoon", key: "COCOON_X", value: "x", code: codeReserved},
		{name: "key-service-name", key: "CONTAINER_SERVICE_NAME", value: "x", code: codeReserved},
		{name: "key-compose", key: "COMPOSE_PROJECT_NAME", value: "x", code: "err_field_env_key_compose"},
		{name: "key-digit", key: "1BAD", value: "x", code: codeKey},
		{name: "key-dash", key: "BAD-KEY", value: "x", code: codeKey},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			lit := tc.raw
			if lit == "" {
				lit = tomlQuote(tc.value)
			}
			body := minimalWorkspace() + "\n[container.env]\n" +
				tomlQuote(tc.key) + " = " + lit + "\n"
			err := loadWS(t, body)
			if tc.code == "" {
				require.NoError(t, err)
				return
			}
			var verr *config.ValidationError
			require.ErrorAs(t, err, &verr)
			require.Len(t, verr.Errors, 1)
			require.Equal(t, tc.code, verr.Errors[0].Code)
			require.Equal(t, []string{"container", "env", tc.key}, verr.Errors[0].Loc)
		})
	}
}

// TestValidate_ContainerEnvLoads pins that [container.env] decodes into
// ContainerSpec.Env next to an unrelated [container.shell.env].
func TestValidate_ContainerEnvLoads(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() +
		"\n[container.shell.env]\nPATH = \"$HOME/bin:$PATH\"\n" +
		"\n[container.env]\nPATH = \"$PATH:/home/${USERNAME}/bin\"\nB = \"2\"\n"
	tmp := t.TempDir() + "/ws.toml"
	require.NoError(t, os.WriteFile(tmp, []byte(body), 0o600))
	ws, err := config.LoadWorkspace(tmp)
	require.NoError(t, err)
	require.Equal(t, map[string]string{"PATH": "$PATH:/home/${USERNAME}/bin", "B": "2"}, ws.Container.Env)
	require.Equal(t, "$HOME/bin:$PATH", ws.Container.Shell.Env["PATH"])
}

// TestValidate_ContainerEnvMessagesLocalized pins that every [container.env]
// code renders from both catalogs instead of falling back to the key.
func TestValidate_ContainerEnvMessagesLocalized(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() + "\n[container.env]\n" +
		"A = \"$HOME/x\"\nB = \"$(id)\"\nC = \"~/x\"\nD = \"${X\"\nHOME = \"/x\"\nPATH = \"/x\"\n"
	err := loadWS(t, body)
	var verr *config.ValidationError
	require.ErrorAs(t, err, &verr)
	require.Len(t, verr.Errors, 6)
	for _, lang := range []i18n.Lang{i18n.LangEN, i18n.LangJA} {
		cat := i18n.New(lang)
		for _, fe := range verr.Errors {
			msg := fe.Localize(cat)
			require.NotContains(t, msg, fe.Code, "%s: %s", lang, fe.Code)
			require.NotEmpty(t, msg)
		}
	}
}

// TestValidate_ContainerEnvKeyNames pins that every table that becomes the
// container's environment refuses the names cocoon or the container user set
// and the COMPOSE_* names docker compose reads, by prefix and case-sensitively,
// and that sidecar env, another container's, is left alone.
func TestValidate_ContainerEnvKeyNames(t *testing.T) {
	t.Parallel()
	const (
		reserved = "err_field_env_key_reserved"
		compose  = "err_field_env_key_compose"
		shape    = "err_field_map_key_pattern"
	)
	tables := []struct {
		header string
		name   string
		loc    []string
	}{
		{"[env]", "[env]", []string{"env"}},
		{"[container.env]", "[container.env]", []string{"container", "env"}},
		{"[container.shell.env]", "[container.shell.env]", []string{"container", "shell", "env"}},
	}
	cases := []struct {
		key, code string
	}{
		{"COMPOSE_PROJECT_NAME", compose},
		{"COMPOSE_MENU", compose},
		{"COMPOSE_", compose},
		{"HOME", reserved},
		{"USER", reserved},
		{"USERNAME", reserved},
		{"COCOON_USER", reserved},
		{"CONTAINER_SERVICE_NAME", reserved},
		{"COMPOSE", ""},
		{"XCOMPOSE_A", ""},
		{"CONTAINER_SERVICE_NAME_X", ""},
		{"DOCKER_HOST", ""},
		{"IMAGE", ""},
		{"HOST_UID", ""},
		{"COMPOSE_-X", shape},
	}
	for _, tb := range tables {
		for _, tc := range cases {
			t.Run(tb.name+"/"+tc.key, func(t *testing.T) {
				t.Parallel()
				body := minimalWorkspace() + "\n" + tb.header + "\n" + tomlQuote(tc.key) + " = \"1\"\n"
				err := loadWS(t, body)
				if tc.code == "" {
					require.NoError(t, err)
					return
				}
				var verr *config.ValidationError
				require.ErrorAs(t, err, &verr)
				require.Len(t, verr.Errors, 1)
				require.Equal(t, tc.code, verr.Errors[0].Code)
				require.Equal(t, append(slices.Clone(tb.loc), tc.key), verr.Errors[0].Loc)
				if tc.code != shape {
					require.Equal(t, []any{tc.key, tb.name}, verr.Errors[0].Args)
				}
			})
		}
	}
	// Lower case passes [env] (docker compose reads only upper case); the
	// shell table refuses it for its shape alone.
	require.NoError(t, loadWS(t, minimalWorkspace()+"\n[env]\ncompose_project_name = \"x\"\n"))
}

// TestValidate_EnvKeyOwnedByOtherTable pins that the tables every process sees
// refuse the names [locale] sets, whether or not [locale] is written, that
// [env] also refuses any PATH, and that [container.shell.env], which changes
// only the user's shells, takes them all.
func TestValidate_EnvKeyOwnedByOtherTable(t *testing.T) {
	t.Parallel()
	const (
		locale = "err_field_env_key_locale"
		path   = "err_field_env_path"
	)
	localeKeys := []string{"TZ", "LANG", "LANGUAGE", "LC_ALL", "LC_TIME", "LC_MESSAGES", "LC_", "LC_FOO"}
	otherKeys := []string{"LC", "XLC_ALL", "LANG_X", "LANGUAGES", "TZDIR", "MANPATH", "PATH_X"}
	type testCase struct {
		header, key, value, code string
	}
	cases := make([]testCase, 0, 64)
	cases = append(cases,
		testCase{"[env]", "PATH", "/usr/bin:/bin", path},
		testCase{"[env]", "PATH", "$PATH:/opt/x", path},
		testCase{"[env]", "PATH", "", path},
		testCase{"[container.env]", "PATH", "$PATH:/opt/x", ""},
		testCase{"[container.env]", "PATH", "/opt/x", "err_field_container_env_path_replaces"},
		testCase{"[container.shell.env]", "PATH", "$HOME/bin:$PATH", ""},
		testCase{"[env]", "lang", "x", ""},
		testCase{"[env]", "lc_all", "x", ""},
		testCase{"[env]", "tz", "x", ""},
		testCase{"[env]", "path", "x", ""},
	)
	for _, header := range []string{"[env]", "[container.env]", "[container.shell.env]"} {
		for _, k := range localeKeys {
			code := locale
			if header == "[container.shell.env]" {
				code = ""
			}
			cases = append(cases, testCase{header, k, "C", code})
		}
		for _, k := range otherKeys {
			cases = append(cases, testCase{header, k, "x", ""})
		}
	}
	for _, withLocale := range []bool{false, true} {
		for _, tc := range cases {
			t.Run(fmt.Sprintf("locale=%t/%s/%s=%s", withLocale, tc.header, tc.key, tc.value), func(t *testing.T) {
				t.Parallel()
				body := minimalWorkspace() + "\n" + tc.header + "\n" + tomlQuote(tc.key) + " = " + tomlQuote(tc.value) + "\n"
				if withLocale {
					body += "\n[locale]\nlang = \"ja_JP.UTF-8\"\ntimezone = \"UTC\"\n"
				}
				err := loadWS(t, body)
				if tc.code == "" {
					require.NoError(t, err)
					return
				}
				var verr *config.ValidationError
				require.ErrorAs(t, err, &verr)
				require.Len(t, verr.Errors, 1)
				require.Equal(t, tc.code, verr.Errors[0].Code)
				require.Equal(t, tc.key, verr.Errors[0].Loc[len(verr.Errors[0].Loc)-1])
				if tc.code == locale {
					require.Equal(t, []any{tc.key, tc.header}, verr.Errors[0].Args)
				}
			})
		}
	}
}

// TestValidate_EnvKeyOwnedByOtherTableMessages pins that the errors name the
// place to write the value, in both languages.
func TestValidate_EnvKeyOwnedByOtherTableMessages(t *testing.T) {
	t.Parallel()
	var verr *config.ValidationError
	require.ErrorAs(t, loadWS(t, minimalWorkspace()+"\n[env]\nPATH = \"/x\"\nTZ = \"UTC\"\n"), &verr)
	require.Len(t, verr.Errors, 2)
	for _, lang := range []i18n.Lang{i18n.LangEN, i18n.LangJA} {
		cat := i18n.New(lang)
		pathMsg, tzMsg := verr.Errors[0].Localize(cat), verr.Errors[1].Localize(cat)
		for _, want := range []string{"PATH", "[env]", "[container.env]", "$PATH:<dir>"} {
			require.Contains(t, pathMsg, want, "%s", lang)
		}
		for _, want := range []string{"TZ", "[env]", "[locale]", "timezone", "lang", "[container.shell.env]"} {
			require.Contains(t, tzMsg, want, "%s", lang)
		}
	}
}

// TestValidate_ContainerEnvKeyOrder pins one error per key in sorted key order,
// so the first-error summary is the same on every run.
func TestValidate_ContainerEnvKeyOrder(t *testing.T) {
	t.Parallel()
	for _, header := range []string{"[env]", "[container.shell.env]"} {
		body := minimalWorkspace() + "\n" + header + "\nHOME = \"/x\"\nCOMPOSE_FILE = \"x\"\nCOCOON_X = \"x\"\nA_B = \"x\"\n"
		for range 5 {
			var verr *config.ValidationError
			require.ErrorAs(t, loadWS(t, body), &verr)
			keys := make([]string, 0, len(verr.Errors))
			for _, fe := range verr.Errors {
				keys = append(keys, fe.Loc[len(fe.Loc)-1])
			}
			require.Equal(t, []string{"COCOON_X", "COMPOSE_FILE", "HOME"}, keys, header)
		}
	}
}

// TestValidate_SidecarEnvKeepsRefusedNames pins that a sidecar's env, which
// goes into another image's container, may set the names the main container's
// tables refuse.
func TestValidate_SidecarEnvKeepsRefusedNames(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() + "\n[services.db]\nimage = \"postgres:16\"\n[services.db.env]\nCOMPOSE_PROJECT_NAME = \"z\"\nHOME = \"/z\"\n" +
		"PATH = \"/z\"\nTZ = \"UTC\"\nLANG = \"C\"\nLC_ALL = \"C\"\n"
	require.NoError(t, loadWS(t, body))
}

// TestValidate_EnvKeyMessagesLocalized pins that the env key codes render
// from both catalogs, with the table's name, instead of the key.
func TestValidate_EnvKeyMessagesLocalized(t *testing.T) {
	t.Parallel()
	for _, header := range []string{"[env]", "[container.env]", "[container.shell.env]"} {
		var verr *config.ValidationError
		require.ErrorAs(t, loadWS(t, minimalWorkspace()+"\n"+header+"\nHOME = \"/x\"\nCOMPOSE_X = \"x\"\n"), &verr)
		require.Len(t, verr.Errors, 2)
		for _, lang := range []i18n.Lang{i18n.LangEN, i18n.LangJA} {
			cat := i18n.New(lang)
			for _, fe := range verr.Errors {
				msg := fe.Localize(cat)
				require.NotContains(t, msg, fe.Code, "%s: %s", lang, fe.Code)
				require.Contains(t, msg, header, "%s: %s", lang, fe.Code)
				require.Contains(t, msg, fe.Loc[len(fe.Loc)-1], "%s: %s", lang, fe.Code)
			}
		}
	}
}

// TestBelowHome pins the home rule of a container path: ${USERNAME} expanded,
// cleaned, then a dir below /home/<user> compared by whole segments.
func TestBelowHome(t *testing.T) {
	t.Parallel()
	cases := []struct {
		p    string
		want bool
	}{
		{"/home/u/x", true},
		{"/home/${USERNAME}/x", true},
		{"/home/${USERNAME}/a/b/c/", true},
		{"/home/u", false},
		{"/home/u/", false},
		{"/home/${USERNAME}", false},
		{"/home", false},
		{"/home/ux", false},
		{"/home/${USERNAME}x", false},
		{"/home/other/x", false},
		{"/homex/u/x", false},
		{"/opt/data", false},
	}
	for _, tc := range cases {
		require.Equal(t, tc.want, config.BelowHome(tc.p, "u"), tc.p)
	}
}

// TestValidate_VolumeBelowHome pins that a [volumes] value must be a dir below
// the home, written with ${USERNAME} or the literal user name, and that a
// path error is the only error of a value (no home error on top).
func TestValidate_VolumeBelowHome(t *testing.T) {
	t.Parallel()
	const outside = "err_field_volume_outside_home"
	cases := []struct {
		value, code string // "" = accepted
	}{
		{"/home/${USERNAME}/.my-tool", ""},
		{"/home/alice/x", ""},
		{"/home/${USERNAME}/a/b/c", ""},
		{"/home/${USERNAME}/.my-tool/", ""},
		{"/home/${USERNAME}", outside},
		{"/home/${USERNAME}/", outside},
		{"/home/alice", outside},
		{"/home", outside},
		{"/home/bob/x", outside},
		{"/home/${USERNAME}x", outside},
		{"/home/alicex/y", outside},
		{"/homex/alice/x", outside},
		{"/var/lib/docker", outside},
		{"/opt/data", outside},
		{"/data", outside},
		{"/tmp", outside},
		{"/root", outside},
		{"/etc", outside},
		{"/", "err_field_container_path_empty_segment"},
		{"/home/$USERNAME/x", "err_field_container_path_charset"},
		{"/home/${USERNAME}/../srv", "err_field_container_path_dot_segment"},
		{"relative/dir", "err_field_container_path_absolute"},
	}
	ws := strings.ReplaceAll(minimalWorkspace(), `username = "developer"`, `username = "alice"`)
	for _, tc := range cases {
		t.Run(tc.value, func(t *testing.T) {
			t.Parallel()
			err := loadWS(t, ws+"\n[volumes]\nv = "+tomlString(tc.value)+"\n")
			if tc.code == "" {
				require.NoError(t, err)
				return
			}
			var verr *config.ValidationError
			require.ErrorAs(t, err, &verr)
			require.Len(t, verr.Errors, 1, "%v", verr.Errors)
			require.Equal(t, tc.code, verr.Errors[0].Code)
			require.Equal(t, []string{"volumes", "v"}, verr.Errors[0].Loc)
			want := []any{tc.value}
			if tc.code == outside {
				want = append(want, "alice")
			}
			require.Equal(t, want, verr.Errors[0].Args)
		})
	}
}

// TestValidate_VolumeHomeCheckSkipsBadUsername pins that an empty or invalid
// username reports only the username error: the home it would name is wrong.
func TestValidate_VolumeHomeCheckSkipsBadUsername(t *testing.T) {
	t.Parallel()
	for _, user := range []string{"", "Bad"} {
		t.Run("username="+user, func(t *testing.T) {
			t.Parallel()
			ws := strings.ReplaceAll(minimalWorkspace(), `username = "developer"`, `username = "`+user+`"`)
			err := loadWS(t, ws+"\n[volumes]\nv = \"/home/${USERNAME}/.tool\"\n")
			var verr *config.ValidationError
			require.ErrorAs(t, err, &verr)
			require.Len(t, verr.Errors, 1, "%v", verr.Errors)
			require.Equal(t, "err_field_username_pattern", verr.Errors[0].Code)
		})
	}
}
