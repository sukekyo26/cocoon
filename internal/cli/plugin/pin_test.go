package plugincli_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	plugincli "github.com/sukekyo26/cocoon/internal/cli/plugin"
	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/i18n"
)

// runPinCmd is the pin-flavored peer of runCmd that scopes args to the pin
// subcommand. It avoids depending on PATH expansion or the full root CLI.
func runPinCmd(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	cmd := plugincli.NewCommand(&stdout, &stderr)
	cmd.SetArgs(append([]string{"pin"}, args...))
	err := cmd.Execute()
	return stdout.String(), stderr.String(), err
}

// seedWorkspace writes a minimal workspace.toml at <dir>/workspace.toml so
// config.Discover() finds it from cwd and pin --write has a target.
func seedWorkspace(t *testing.T, dir, body string) string {
	t.Helper()
	path := filepath.Join(dir, "workspace.toml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("seed workspace: %v", err)
	}
	return path
}

// Without --write, pin should print the snippet to stdout and leave the
// filesystem untouched. Locks the legacy behavior.
func TestPin_StdoutOnlyByDefault(t *testing.T) {
	withIsolatedHome(t)
	dir := t.TempDir()
	path := seedWorkspace(t, dir, "[plugins]\nenable = []\n")
	t.Chdir(dir)

	stdout, stderr, err := runPinCmd(t, "go", "1.23.4")
	if err != nil {
		t.Fatalf("pin: err=%v stderr=%s", err, stderr)
	}
	if !strings.Contains(stdout, "[plugins].enable") || !strings.Contains(stdout, `"go=1.23.4"`) {
		t.Errorf("stdout missing enable entry:\n%s", stdout)
	}
	body, rerr := os.ReadFile(path)
	if rerr != nil {
		t.Fatalf("read: %v", rerr)
	}
	if string(body) != "[plugins]\nenable = []\n" {
		t.Errorf("workspace.toml was modified despite --write absent:\n%s", body)
	}
}

// --write happy path: the bare "go" enable entry gets its version pinned in
// place, stdout reports the path that was edited.
func TestPin_WriteAppendsInlineLineInPlace(t *testing.T) {
	withIsolatedHome(t)
	dir := t.TempDir()
	path := seedWorkspace(t, dir, "[plugins]\nenable = [\"go\"]\n")
	t.Chdir(dir)

	stdout, stderr, err := runPinCmd(t, "go", "1.23.4", "--write")
	if err != nil {
		t.Fatalf("pin --write: err=%v stderr=%s", err, stderr)
	}
	if !strings.Contains(stdout, "Updated") || !strings.Contains(stdout, `"go=1.23.4"`) {
		t.Errorf("stdout missing Updated marker:\n%s", stdout)
	}
	got, rerr := os.ReadFile(path)
	if rerr != nil {
		t.Fatalf("read: %v", rerr)
	}
	if !strings.Contains(string(got), `"go=1.23.4"`) {
		t.Errorf("workspace.toml missing pinned enable entry:\n%s", got)
	}
}

// --write on a symlinked cocoon.toml rewrites the file the link leads to,
// keeps the link, and reports the path in the project.
func TestPin_WriteThroughSymlink(t *testing.T) {
	withIsolatedHome(t)
	target := seedWorkspace(t, t.TempDir(), "[plugins]\nenable = [\"go\"]\n")
	dir := t.TempDir()
	link := filepath.Join(dir, "cocoon.toml")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink not supported: %v", err)
	}
	t.Chdir(dir)

	stdout, stderr, err := runPinCmd(t, "go", "1.23.4", "--write")
	if err != nil {
		t.Fatalf("pin --write: err=%v stderr=%s", err, stderr)
	}
	if !strings.Contains(stdout, filepath.Join(filepath.Base(dir), "cocoon.toml")) || strings.Contains(stdout, target) {
		t.Errorf("stdout must name the project's cocoon.toml, not its target:\n%s", stdout)
	}
	if got, rerr := os.Readlink(link); rerr != nil || got != target {
		t.Errorf("readlink = %q, %v; want %q", got, rerr, target)
	}
	got, rerr := os.ReadFile(target)
	if rerr != nil {
		t.Fatalf("read: %v", rerr)
	}
	if want := "[plugins]\nenable = [\"go=1.23.4\"]\n"; string(got) != want {
		t.Errorf("target = %q, want %q", got, want)
	}
}

// --write on a workspace.toml whose enable array already pins another id must
// append the new entry alongside (within the same array), not at EOF or under
// a new section, leaving later sections intact.
func TestPin_WriteAppendsAlongsideExisting(t *testing.T) {
	withIsolatedHome(t)
	dir := t.TempDir()
	path := seedWorkspace(t, dir, `[plugins]
enable = [
    "go=1.23.4",
]

[env]
HOST = "./src"
`)
	t.Chdir(dir)

	if _, stderr, err := runPinCmd(t, "uv", "0.5.7", "--write"); err != nil {
		t.Fatalf("pin --write: err=%v stderr=%s", err, stderr)
	}
	got, rerr := os.ReadFile(path)
	if rerr != nil {
		t.Fatalf("read: %v", rerr)
	}
	body := string(got)
	// Exactly one [plugins] header, both ids in the array, [env] intact.
	if strings.Count(body, "[plugins]") != 1 {
		t.Errorf("expected exactly one [plugins] section header:\n%s", body)
	}
	goIdx := strings.Index(body, `"go=1.23.4"`)
	uvIdx := strings.Index(body, `"uv=0.5.7"`)
	envIdx := strings.Index(body, "[env]")
	if goIdx < 0 || uvIdx < 0 {
		t.Fatalf("expected both pins present:\n%s", body)
	}
	if goIdx >= uvIdx || uvIdx >= envIdx {
		t.Errorf("expected order: go < uv < env; got %d / %d / %d\n%s", goIdx, uvIdx, envIdx, body)
	}
	if !strings.Contains(body, "HOST = \"./src\"") {
		t.Errorf("[env] body lost in append:\n%s", body)
	}
}

// --write on a workspace.toml whose enable array already pins the same id must
// replace the existing entry rather than append a duplicate.
func TestPin_WriteReplacesExistingBlock(t *testing.T) {
	withIsolatedHome(t)
	dir := t.TempDir()
	path := seedWorkspace(t, dir, `[plugins]
enable = [
    "go=1.22.0",
]
`)
	t.Chdir(dir)

	if _, stderr, err := runPinCmd(t, "go", "1.23.4", "--write"); err != nil {
		t.Fatalf("pin --write: err=%v stderr=%s", err, stderr)
	}
	got, rerr := os.ReadFile(path)
	if rerr != nil {
		t.Fatalf("read: %v", rerr)
	}
	if strings.Contains(string(got), "1.22.0") {
		t.Errorf("old pin not replaced:\n%s", got)
	}
	if strings.Count(string(got), `"go=`) != 1 {
		t.Errorf("expected exactly one go enable entry:\n%s", got)
	}
}

// --write on a config file gen's decode refuses must fail as gen does (exit 1,
// gen's error in English and Japanese) and leave the file untouched.
func TestPin_WriteRefusesWhatGenRefuses(t *testing.T) {
	cases := []struct{ name, body string }{
		{"unknown_table", "[plugins]\nenable = [\"go\"]\n\n[containr]\nx = 1\n"},
		{"top_level_shell", "[plugins]\nenable = [\"go\"]\n\n[shell]\naliases = { ll = \"ls -l\" }\n"},
		{"legacy_versions", "[plugins]\nenable = [\"go\"]\n\n[plugins.versions]\ngo = \"=1.22.5\"\n"},
		{"invalid_toml", "[plugins]\nenable = [\"go\"\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			withIsolatedHome(t)
			dir := t.TempDir()
			path := seedWorkspace(t, dir, tc.body)
			t.Chdir(dir)

			_, _, err := runPinCmd(t, "go", "1.23.4", "--write")
			if !errors.Is(err, clihelpers.ErrFailure) {
				t.Fatalf("err = %v, want ErrFailure", err)
			}
			_, genErr := config.LoadWorkspace(path)
			var loc, genLoc i18n.Localizer
			if !errors.As(err, &loc) || !errors.As(genErr, &genLoc) {
				t.Fatalf("err = %T, gen err = %T, want i18n.Localizers", err, genErr)
			}
			for _, cat := range []*i18n.Catalog{i18n.English(), i18n.New(i18n.LangJA)} {
				if got, want := loc.Localize(cat), genLoc.Localize(cat); got != want {
					t.Errorf("err = %q, want gen's %q", got, want)
				}
			}
			got, rerr := os.ReadFile(path)
			if rerr != nil {
				t.Fatalf("read: %v", rerr)
			}
			if string(got) != tc.body {
				t.Errorf("workspace.toml modified despite refusal:\n--- got ---\n%s", got)
			}
		})
	}
}

// --write with no discoverable workspace.toml from cwd must surface ErrUsage
// with an actionable message rather than silently writing somewhere odd.
func TestPin_WriteRequiresWorkspace(t *testing.T) {
	withIsolatedHome(t)
	dir := t.TempDir()
	t.Chdir(dir)

	_, _, err := runPinCmd(t, "go", "1.23.4", "--write")
	if !errors.Is(err, clihelpers.ErrUsage) {
		t.Fatalf("err = %v, want ErrUsage", err)
	}
	if !strings.Contains(err.Error(), "cocoon.toml") {
		t.Errorf("err should mention cocoon.toml: %v", err)
	}
}

// seedMethodPlugin drops a user-overlay plugin with two declared
// [install.methods] entries so pin --method has something to validate
// against. Install scripts are intentionally omitted — pin only reads
// plugin.toml; the loader's exclusivity check (install.sh forbidden
// when [install.methods] declared) is exercised by loader_test.go.
func seedMethodPlugin(t *testing.T, home string) {
	t.Helper()
	dir := filepath.Join(home, ".cocoon", "plugins", "multi-method")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	body := `[metadata]
name = "multi-method"
description = "fixture with two install methods"
url = "https://example.test"
default = false

[install]
requires_root = false
default_method = "official"

[install.methods.official]
description = "Install via official upstream installer"

[install.methods.binary]
description = "Direct binary download from releases"

[version]
version_capable = true
`
	if err := os.WriteFile(filepath.Join(dir, "plugin.toml"), []byte(body), 0o600); err != nil {
		t.Fatalf("write plugin.toml: %v", err)
	}
}

// --method on a plugin that declares methods, stdout (no --write): both
// the [plugins.methods] line and the enable entry must appear, and the
// workspace.toml on disk stays untouched.
func TestPin_MethodStdoutEmitsBothBlocks(t *testing.T) {
	home := withIsolatedHome(t)
	seedMethodPlugin(t, home)
	dir := t.TempDir()
	path := seedWorkspace(t, dir, "[plugins]\nenable = [\"multi-method\"]\n")
	t.Chdir(dir)

	stdout, stderr, err := runPinCmd(t, "multi-method", "1.2.3", "--method", "binary")
	if err != nil {
		t.Fatalf("pin: err=%v stderr=%s", err, stderr)
	}
	for _, want := range []string{
		"Under [plugins.methods]:",
		`multi-method = "binary"`,
		"In the [plugins].enable array:",
		`"multi-method=1.2.3"`,
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout missing %q:\n%s", want, stdout)
		}
	}
	body, rerr := os.ReadFile(path)
	if rerr != nil {
		t.Fatalf("read: %v", rerr)
	}
	if string(body) != "[plugins]\nenable = [\"multi-method\"]\n" {
		t.Errorf("workspace.toml was modified despite --write absent:\n%s", body)
	}
}

// --method + --write: the enable entry is pinned in place and a new
// [plugins.methods] line is appended in the same file.
func TestPin_MethodWriteUpdatesBothSections(t *testing.T) {
	home := withIsolatedHome(t)
	seedMethodPlugin(t, home)
	dir := t.TempDir()
	path := seedWorkspace(t, dir, "[plugins]\nenable = [\"multi-method\"]\n")
	t.Chdir(dir)

	stdout, stderr, err := runPinCmd(t, "multi-method", "1.2.3", "--method", "binary", "--write")
	if err != nil {
		t.Fatalf("pin --write --method: err=%v stderr=%s", err, stderr)
	}
	for _, want := range []string{
		`[plugins].enable "multi-method=1.2.3"`,
		`[plugins.methods] multi-method = "binary"`,
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout missing %q:\n%s", want, stdout)
		}
	}
	got, rerr := os.ReadFile(path)
	if rerr != nil {
		t.Fatalf("read: %v", rerr)
	}
	body := string(got)
	for _, want := range []string{
		`"multi-method=1.2.3"`,
		"[plugins.methods]",
		`multi-method = "binary"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("workspace.toml missing %q:\n%s", want, body)
		}
	}
}

// --method with a method name the plugin does not declare: ErrUsage and
// the error must list the declared methods so the user can fix the typo
// without grepping plugin.toml.
func TestPin_MethodUnknownNameFails(t *testing.T) {
	home := withIsolatedHome(t)
	seedMethodPlugin(t, home)
	dir := t.TempDir()
	seedWorkspace(t, dir, "[plugins]\nenable = [\"multi-method\"]\n")
	t.Chdir(dir)

	_, _, err := runPinCmd(t, "multi-method", "1.2.3", "--method", "nonexistent")
	if !errors.Is(err, clihelpers.ErrUsage) {
		t.Fatalf("err = %v, want ErrUsage", err)
	}
	if !strings.Contains(err.Error(), "binary, official") {
		t.Errorf("err should list declared methods, got: %v", err)
	}
}

// seedPGPPlugin drops a user-overlay plugin declaring verify = "pgp" so
// pin can be exercised against a pgp-verified plugin.
func seedPGPPlugin(t *testing.T, home string) {
	t.Helper()
	dir := filepath.Join(home, ".cocoon", "plugins", "pgp-plugin")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	body := `[metadata]
name = "pgp-plugin"
description = "fixture verified by a bundled pgp signature"
url = "https://example.test"
default = false

[install]
requires_root = false
default_method = "archive"

[install.methods.archive]
description = "Extract a signed archive"

[version]
version_capable = true
verify = "pgp"
`
	if err := os.WriteFile(filepath.Join(dir, "plugin.toml"), []byte(body), 0o600); err != nil {
		t.Fatalf("write plugin.toml: %v", err)
	}
}

// A verify = "pgp" plugin is pinned the same way as any other
// version_capable plugin — checksums are no longer a workspace concern
// (cocoon lock records them), so there is no per-plugin checksum vocabulary
// to reject. The pin line is the plain constraint form.
func TestPin_PgpPluginPins(t *testing.T) {
	home := withIsolatedHome(t)
	seedPGPPlugin(t, home)
	dir := t.TempDir()
	seedWorkspace(t, dir, "[plugins]\nenable = [\"pgp-plugin\"]\n")
	t.Chdir(dir)

	stdout, stderr, err := runPinCmd(t, "pgp-plugin", "2.0.0")
	if err != nil {
		t.Fatalf("pin: err=%v stderr=%s", err, stderr)
	}
	if !strings.Contains(stdout, `"pgp-plugin=2.0.0"`) {
		t.Errorf("stdout missing pin line:\n%s", stdout)
	}
}

// pin against a plugin that is not version_capable must fail with ErrUsage
// rather than emit a pinned enable entry that cocoon gen would later
// hard-reject. docker-cli is an embedded non-versioned plugin.
func TestPin_RejectsNonVersionCapablePlugin(t *testing.T) {
	withIsolatedHome(t)
	dir := t.TempDir()
	seedWorkspace(t, dir, "[plugins]\nenable = [\"docker-cli\"]\n")
	t.Chdir(dir)

	_, _, err := runPinCmd(t, "docker-cli", "1.0.0")
	if !errors.Is(err, clihelpers.ErrUsage) {
		t.Fatalf("err = %v, want ErrUsage", err)
	}
	if !strings.Contains(err.Error(), "not version_capable") {
		t.Errorf("err should explain the plugin is not version_capable: %v", err)
	}
}

// pin reads <ref> as a bare version or the word "latest" (any case), which
// drops the pin and prints the bare id; "*", a leading "=" and a range
// operator are rejected with ErrUsage.
//
//nolint:paralleltest // t.Chdir mutates process cwd.
func TestPin_RefForms(t *testing.T) {
	withIsolatedHome(t)
	dir := t.TempDir()
	seedWorkspace(t, dir, "[plugins]\nenable = [\"go\"]\n")
	t.Chdir(dir)

	for _, tc := range []struct{ name, ref, want string }{
		{"exact", "1.23.4", `"go=1.23.4"`},
		{"latest", "latest", `"go"`},
		{"latest_upper", "LATEST", `"go"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stdout, stderr, err := runPinCmd(t, "go", tc.ref)
			if err != nil {
				t.Fatalf("pin %s: err=%v stderr=%s", tc.ref, err, stderr)
			}
			if !strings.Contains(stdout, tc.want) || strings.Contains(stdout, "go=latest") {
				t.Errorf("stdout wants %s:\n%s", tc.want, stdout)
			}
		})
	}
	for _, tc := range []struct{ name, ref, want string }{
		{"star", "*", `"*": "latest" and "*" are not versions`},
		{"leading_eq", "=1.23.4", `"=1.23.4": the version starts with "="`},
		{"range", ">=1.20", "ranges are not supported"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := runPinCmd(t, "go", tc.ref)
			if !errors.Is(err, clihelpers.ErrUsage) {
				t.Fatalf("err = %v, want ErrUsage", err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err should say %q: %v", tc.want, err)
			}
		})
	}
}

// pin --write latest drops a pin: it rewrites "go=1.22.0" and an old
// "node=latest" (which no longer loads) to the bare id, and leaves a bare id
// as it is, reporting the update the same way as a pin.
func TestPin_WriteLatestDropsPin(t *testing.T) {
	for _, tc := range []struct{ name, id, seed, want string }{
		{"pinned", "go", `enable = ["go=1.22.0", "node"]`, `enable = ["go", "node"]`},
		{"old_latest_element", "node", `enable = ["go", "node=latest"]`, `enable = ["go", "node"]`},
		{"already_bare", "go", `enable = ["go"]`, `enable = ["go"]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withIsolatedHome(t)
			dir := t.TempDir()
			path := seedWorkspace(t, dir, "[plugins]\n"+tc.seed+"\n")
			t.Chdir(dir)

			stdout, stderr, err := runPinCmd(t, tc.id, "latest", "--write")
			if err != nil {
				t.Fatalf("pin --write: err=%v stderr=%s", err, stderr)
			}
			if !strings.Contains(stdout, "Updated") || !strings.Contains(stdout, `"`+tc.id+`"`) {
				t.Errorf("stdout missing Updated marker:\n%s", stdout)
			}
			got, rerr := os.ReadFile(path)
			if rerr != nil {
				t.Fatalf("read: %v", rerr)
			}
			if want := "[plugins]\n" + tc.want + "\n"; string(got) != want {
				t.Errorf("file = %q, want %q", got, want)
			}
		})
	}
}

// pin gives the reason of a bad <ref> in the user's language.
func TestPin_RefReasonIsLocalized(t *testing.T) {
	withIsolatedHome(t)
	dir := t.TempDir()
	seedWorkspace(t, dir, "[plugins]\nenable = [\"go\"]\n")
	t.Chdir(dir)

	_, _, err := runPinCmd(t, "go", "*")
	if !errors.Is(err, clihelpers.ErrUsage) {
		t.Fatalf("err = %v, want ErrUsage", err)
	}
	var loc i18n.Localizer
	if !errors.As(err, &loc) {
		t.Fatalf("err %T is not localizable", err)
	}
	want := `"go" のバージョンが不正です: "*": "latest"・"*" は版ではありません`
	if got := loc.Localize(i18n.New(i18n.LangJA)); !strings.Contains(got, want) {
		t.Errorf("ja err should contain %q: %s", want, got)
	}
}

// pin on a plugin that is not version_capable stops even for "latest".
func TestPin_LatestOnNonVersionCapableFails(t *testing.T) {
	withIsolatedHome(t)
	dir := t.TempDir()
	seedWorkspace(t, dir, "[plugins]\nenable = [\"github-cli\"]\n")
	t.Chdir(dir)

	_, _, err := runPinCmd(t, "github-cli", "latest")
	if !errors.Is(err, clihelpers.ErrUsage) {
		t.Fatalf("err = %v, want ErrUsage", err)
	}
}

// --method on a user-overlay plugin whose plugin.toml declares no
// [install.methods] section at all: runPin loads it via loadPluginFromLayer
// (strict unmarshal only — the loader's catalog-wide `[install.methods]`
// enforcement is bypassed for user overlays at this call site), so an empty
// Methods map reaches validateMethodForPin. The user must see an actionable
// ErrUsage that explains --method is meaningless here rather than the
// misleading "declared: " empty-list message the next branch would produce.
func TestPin_MethodFailsWhenPluginDeclaresNoMethods(t *testing.T) {
	home := withIsolatedHome(t)
	pluginDir := filepath.Join(home, ".cocoon", "plugins", "no-methods")
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	body := `[metadata]
name = "no-methods"
description = "fixture without install.methods"
url = "https://example.test"
default = false

[install]
requires_root = false

[version]
version_capable = true
`
	if err := os.WriteFile(filepath.Join(pluginDir, "plugin.toml"), []byte(body), 0o600); err != nil {
		t.Fatalf("write plugin.toml: %v", err)
	}
	dir := t.TempDir()
	seedWorkspace(t, dir, "[plugins]\nenable = [\"no-methods\"]\n")
	t.Chdir(dir)

	_, _, err := runPinCmd(t, "no-methods", "1.2.3", "--method", "binary")
	if !errors.Is(err, clihelpers.ErrUsage) {
		t.Fatalf("err = %v, want ErrUsage", err)
	}
	if !strings.Contains(err.Error(), "declares no [install.methods]") {
		t.Errorf("err should explain --method needs declared methods, got: %v", err)
	}
	if strings.Contains(err.Error(), "declared: )") {
		t.Errorf("err should not show empty declared list, got: %v", err)
	}
}

// --method with a name that's not in the plugin's declared methods on a
// catalog plugin with a single declared method (e.g. `go` declares only
// "archive"): the error lists the declared keys so typos are easy to
// fix. Catalog-wide enforcement of [install.methods] (loader rule) means
// the legacy "no methods declared at all" scenario is unreachable for
// catalog plugins — the loader rejects them first.
func TestPin_MethodMismatchedNameListsDeclared(t *testing.T) {
	withIsolatedHome(t)
	dir := t.TempDir()
	seedWorkspace(t, dir, "[plugins]\nenable = [\"go\"]\n")
	t.Chdir(dir)

	// `go` is an embedded plugin whose only declared method is "archive".
	// Asking for --method binary should fail with a typo-friendly error
	// that names the declared keys.
	_, _, err := runPinCmd(t, "go", "1.23.4", "--method", "binary")
	if !errors.Is(err, clihelpers.ErrUsage) {
		t.Fatalf("err = %v, want ErrUsage", err)
	}
	if !strings.Contains(err.Error(), `no method "binary"`) {
		t.Errorf("err should name the missing method, got: %v", err)
	}
	if !strings.Contains(err.Error(), "declared: archive") {
		t.Errorf("err should list declared methods, got: %v", err)
	}
}

// --write --method on a cocoon.toml whose [plugins].methods is an inline
// table must refuse with ErrUsage, say which key and line to rewrite, and
// leave the file byte-for-byte unchanged (lair#111: it used to append a
// second [plugins.methods] and report success).
func TestPin_WriteRefusesInlineMethods(t *testing.T) {
	home := withIsolatedHome(t)
	seedMethodPlugin(t, home)
	dir := t.TempDir()
	original := "[plugins]\nenable = [\"multi-method\"]\nmethods = { multi-method = \"official\" }\n"
	path := seedWorkspace(t, dir, original)
	t.Chdir(dir)

	_, _, err := runPinCmd(t, "multi-method", "1.2.3", "--method", "binary", "--write")
	if !errors.Is(err, clihelpers.ErrUsage) {
		t.Fatalf("err = %v, want ErrUsage", err)
	}
	for _, want := range []string{"[plugins.methods]", "line 3"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("err should mention %q: %v", want, err)
		}
	}
	got, rerr := os.ReadFile(path)
	if rerr != nil {
		t.Fatalf("read: %v", rerr)
	}
	if string(got) != original {
		t.Errorf("workspace.toml modified despite refusal:\n--- got ---\n%s", got)
	}
}

// The refusal names the line and the form to write in the user's language:
// the whole sentence comes from the catalog, not only its frame.
func TestPin_WriteRefusalIsLocalized(t *testing.T) {
	home := withIsolatedHome(t)
	t.Setenv("WORKSPACE_LANG", "ja")
	seedMethodPlugin(t, home)
	dir := t.TempDir()
	seedWorkspace(t, dir, "[plugins]\nenable = [\"multi-method\"]\nmethods = { multi-method = \"official\" }\n")
	t.Chdir(dir)

	_, _, err := runPinCmd(t, "multi-method", "1.2.3", "--method", "binary", "--write")
	if !errors.Is(err, clihelpers.ErrUsage) {
		t.Fatalf("err = %v, want ErrUsage", err)
	}
	want := "3 行目が [plugins].methods をインラインの表で書いています。中身を [plugins.methods] の見出しの下に"
	if !strings.Contains(err.Error(), want) {
		t.Errorf("err should contain %q: %v", want, err)
	}
}

// TestPin_WriteTellsToRelockWhenLockExists pins that pin --write asks for
// cocoon lock when the project has a lock file (cocoon gen stops until the lock
// records the new pin) and stays quiet without one.
func TestPin_WriteTellsToRelockWhenLockExists(t *testing.T) {
	const ws = "[container]\nservice_name = \"dev\"\nusername = \"dev\"\nimage = \"ubuntu\"\nimage_version = \"24.04\"\n\n" +
		"[plugins]\nenable = [\"go\"]\n"
	const hint = "Run `cocoon lock` next"
	for _, withLock := range []bool{true, false} {
		name := "no_lock"
		if withLock {
			name = "with_lock"
		}
		t.Run(name, func(t *testing.T) {
			withIsolatedHome(t)
			t.Setenv("WORKSPACE_LANG", "en")
			dir := t.TempDir()
			seedWorkspace(t, dir, ws)
			if withLock {
				if err := os.WriteFile(filepath.Join(dir, "cocoon.lock"), []byte("lock_version = 1\ninputs_hash = 'x'\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			t.Chdir(dir)
			stdout, stderr, err := runPinCmd(t, "go", "1.23.4", "--write")
			if err != nil {
				t.Fatalf("pin --write: err=%v stderr=%s", err, stderr)
			}
			if got := strings.Contains(stdout+stderr, hint); got != withLock {
				t.Errorf("hint shown = %v, want %v\nstdout:\n%s", got, withLock, stdout)
			}
		})
	}
}
