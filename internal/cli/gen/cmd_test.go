package gencli_test

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	gencli "github.com/sukekyo26/cocoon/internal/cli/gen"
	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/i18n"
	"github.com/sukekyo26/cocoon/internal/lockfile"
)

// pinEnglish forces the i18n catalog to English for assertion stability.
// The cocoon binary picks Japanese when LANG / LC_* / COCOON_LANG starts
// with "ja"; CI machines and Japanese developer hosts both fit that profile.
func pinEnglish(t *testing.T) {
	t.Helper()
	for _, k := range []string{"COCOON_LANG", "LC_ALL", "LC_MESSAGES", "LANG"} {
		t.Setenv(k, "")
	}
	t.Setenv("COCOON_LANG", "en")
}

const minimalWorkspaceTOML = `[workspace]
mount_root = "."
devcontainer = true

[container]
service_name = "demo"
username = "alice"
image = "ubuntu"
image_version = "24.04"

[plugins]
enable = []

[apt]
packages = []
`

// TestGen_DefaultRun runs `cocoon gen` with no flags inside a tempdir
// containing cocoon.toml. It asserts that the three .devcontainer/
// artifacts land on disk and that the next-step message points the user
// at docker compose.
func TestGen_DefaultRun(t *testing.T) {
	// No t.Parallel(): t.Setenv blocks parallel execution.
	work := t.TempDir()
	home := filepath.Join(work, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatalf("mkdir home: %v", err)
	}
	t.Setenv("HOME", home)
	pinEnglish(t)
	t.Chdir(work)

	if err := os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte(minimalWorkspaceTOML), 0o600); err != nil {
		t.Fatalf("write cocoon.toml: %v", err)
	}

	var stdout, stderr bytes.Buffer
	cmd := gencli.NewCommand(&stdout, &stderr)
	cmd.SetArgs(nil)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("gen: %v\nstderr:\n%s", err, stderr.String())
	}

	for _, rel := range []string{
		".devcontainer/Dockerfile",
		".devcontainer/docker-compose.yml",
		".devcontainer/devcontainer.json",
		".devcontainer/manage.sh",
	} {
		if _, statErr := os.Stat(filepath.Join(work, rel)); statErr != nil {
			t.Errorf("expected %s to exist: %v", rel, statErr)
		}
	}

	if info, statErr := os.Stat(filepath.Join(work, ".devcontainer/manage.sh")); statErr == nil {
		if perm := info.Mode().Perm(); perm != 0o755 {
			t.Errorf("manage.sh mode = %o, want 0755", perm)
		}
	}

	out := stdout.String()
	for _, want := range []string{
		"wrote .devcontainer/Dockerfile",
		"wrote .devcontainer/docker-compose.yml",
		"wrote .devcontainer/devcontainer.json",
		"wrote .devcontainer/manage.sh",
		"To start the container:",
		"./.devcontainer/manage.sh up\n",
		`Reopen in Container`,
		"./.devcontainer/manage.sh -h",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout missing %q\n--- got ---\n%s", want, out)
		}
	}
	if strings.Contains(out, "docker compose") {
		t.Errorf("stdout still tells the user to run docker compose, which ignores the .env project name when the shell sets one:\n%s", out)
	}
}

// TestGen_LoadFailureHasSingleFailurePrefix pins that a workspace load
// failure surfaces with a single "failure:" prefix. LoadContext already
// wraps with ErrFailure, so the caller must not wrap again (defensive-coding
// §3: wrap once per call chain).
func TestGen_LoadFailureHasSingleFailurePrefix(t *testing.T) {
	work := t.TempDir()
	home := filepath.Join(work, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatalf("mkdir home: %v", err)
	}
	t.Setenv("HOME", home)
	pinEnglish(t)
	t.Chdir(work)

	// Invalid service_name → workspace validation fails inside LoadContext.
	bad := strings.ReplaceAll(minimalWorkspaceTOML, `service_name = "demo"`, `service_name = "Demo"`)
	if err := os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte(bad), 0o600); err != nil {
		t.Fatalf("write cocoon.toml: %v", err)
	}

	var stdout, stderr bytes.Buffer
	cmd := gencli.NewCommand(&stdout, &stderr)
	cmd.SetArgs(nil)
	err := cmd.Execute()
	if err == nil {
		t.Fatal("expected an error for an invalid cocoon.toml")
	}
	if !errors.Is(err, clihelpers.ErrFailure) {
		t.Errorf("expected ErrFailure, got %v", err)
	}
	if strings.Contains(err.Error(), "failure: failure") {
		t.Errorf("doubled \"failure:\" prefix in error: %q", err.Error())
	}
}

// TestGen_RejectsSkelPathDollar pins that a config value the Dockerfile would
// expand ($HOME in a [[container.skel]] source) stops gen before any file is
// written, naming the entry.
func TestGen_RejectsSkelPathDollar(t *testing.T) {
	work := t.TempDir()
	home := filepath.Join(work, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatalf("mkdir home: %v", err)
	}
	t.Setenv("HOME", home)
	pinEnglish(t)
	t.Chdir(work)

	bad := minimalWorkspaceTOML + "\n[[container.skel]]\nsource = \"dot/$HOME\"\ntarget = \".x\"\n"
	if err := os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte(bad), 0o600); err != nil {
		t.Fatalf("write cocoon.toml: %v", err)
	}

	var stdout, stderr bytes.Buffer
	cmd := gencli.NewCommand(&stdout, &stderr)
	cmd.SetArgs(nil)
	err := cmd.Execute()
	if !errors.Is(err, clihelpers.ErrFailure) {
		t.Fatalf("expected ErrFailure, got %v", err)
	}
	if !strings.Contains(err.Error(), `container.skel.0.source: "dot/$HOME" has a character`) {
		t.Errorf("error does not name the entry and value: %q", err.Error())
	}
	if _, statErr := os.Stat(filepath.Join(work, ".devcontainer")); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf(".devcontainer written despite the error (stat err = %v)", statErr)
	}
}

// TestGen_ProjectNameFromDottedDir pins that cocoon gen in a directory whose
// name compose would refuse writes the name compose itself would pick.
func TestGen_ProjectNameFromDottedDir(t *testing.T) {
	work := filepath.Join(t.TempDir(), "W.dot")
	home := filepath.Join(work, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatalf("mkdir home: %v", err)
	}
	t.Setenv("HOME", home)
	pinEnglish(t)
	t.Chdir(work)
	if err := os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte(minimalWorkspaceTOML), 0o600); err != nil {
		t.Fatalf("write cocoon.toml: %v", err)
	}

	var stdout, stderr bytes.Buffer
	cmd := gencli.NewCommand(&stdout, &stderr)
	cmd.SetArgs(nil)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("gen: %v", err)
	}
	env, err := os.ReadFile(filepath.Join(work, ".devcontainer", ".env"))
	if err != nil {
		t.Fatalf("read .env: %v", err)
	}
	if !strings.Contains(string(env), "COMPOSE_PROJECT_NAME=wdot\n") {
		t.Errorf(".env lacks COMPOSE_PROJECT_NAME=wdot:\n%s", env)
	}
}

// TestGen_RejectsDirNameWithoutProjectName pins that a directory name keeping
// nothing of a compose project name stops cocoon gen, naming the directory
// and the way out, before .devcontainer/ is created.
func TestGen_RejectsDirNameWithoutProjectName(t *testing.T) {
	work := filepath.Join(t.TempDir(), "日本語")
	home := filepath.Join(work, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatalf("mkdir home: %v", err)
	}
	t.Setenv("HOME", home)
	pinEnglish(t)
	t.Chdir(work)
	if err := os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte(minimalWorkspaceTOML), 0o600); err != nil {
		t.Fatalf("write cocoon.toml: %v", err)
	}

	var stdout, stderr bytes.Buffer
	cmd := gencli.NewCommand(&stdout, &stderr)
	cmd.SetArgs(nil)
	err := cmd.Execute()
	if !errors.Is(err, clihelpers.ErrFailure) {
		t.Fatalf("expected ErrFailure, got %v", err)
	}
	for _, want := range []string{`"日本語"`, work, "rename the directory", "cocoon gen"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error missing %q: %q", want, err.Error())
		}
	}
	if _, statErr := os.Stat(filepath.Join(work, ".devcontainer")); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf(".devcontainer created despite the error (stat err = %v)", statErr)
	}
}

// TestGen_RejectsEnvComposeName pins that a COMPOSE_* name in [env] stops
// cocoon gen at config validation, naming the table and the way out, before
// anything under .devcontainer/ is written.
func TestGen_RejectsEnvComposeName(t *testing.T) {
	work := t.TempDir()
	home := filepath.Join(work, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatalf("mkdir home: %v", err)
	}
	t.Setenv("HOME", home)
	pinEnglish(t)
	t.Chdir(work)

	bad := minimalWorkspaceTOML + "\n[env]\nCOMPOSE_PROJECT_NAME = \"outer\"\n"
	if err := os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte(bad), 0o600); err != nil {
		t.Fatalf("write cocoon.toml: %v", err)
	}

	var stdout, stderr bytes.Buffer
	cmd := gencli.NewCommand(&stdout, &stderr)
	cmd.SetArgs(nil)
	err := cmd.Execute()
	if !errors.Is(err, clihelpers.ErrFailure) {
		t.Fatalf("expected ErrFailure, got %v", err)
	}
	for _, want := range []string{"env.COMPOSE_PROJECT_NAME", "[env]", "before the command"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error missing %q: %q", want, err.Error())
		}
	}
	if _, statErr := os.Stat(filepath.Join(work, ".devcontainer")); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf(".devcontainer written despite the error (stat err = %v)", statErr)
	}
}

// TestGen_RejectsEnvPath pins that PATH in [env] stops cocoon gen at config
// validation, naming where to write it, before anything under .devcontainer/
// is written.
func TestGen_RejectsEnvPath(t *testing.T) {
	work := t.TempDir()
	home := filepath.Join(work, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatalf("mkdir home: %v", err)
	}
	t.Setenv("HOME", home)
	pinEnglish(t)
	t.Chdir(work)

	bad := minimalWorkspaceTOML + "\n[env]\nPATH = \"$PATH:/opt/x\"\n"
	if err := os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte(bad), 0o600); err != nil {
		t.Fatalf("write cocoon.toml: %v", err)
	}

	var stdout, stderr bytes.Buffer
	cmd := gencli.NewCommand(&stdout, &stderr)
	cmd.SetArgs(nil)
	err := cmd.Execute()
	if !errors.Is(err, clihelpers.ErrFailure) {
		t.Fatalf("expected ErrFailure, got %v", err)
	}
	for _, want := range []string{"env.PATH", "[container.env]"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error missing %q: %q", want, err.Error())
		}
	}
	if _, statErr := os.Stat(filepath.Join(work, ".devcontainer")); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf(".devcontainer written despite the error (stat err = %v)", statErr)
	}
}

// TestGen_RejectsOptionsNotEnabled pins that a [plugins.options] key missing
// from [plugins].enable stops cocoon gen at config validation, naming the
// entry, before anything under .devcontainer/ is written.
func TestGen_RejectsOptionsNotEnabled(t *testing.T) {
	work := t.TempDir()
	home := filepath.Join(work, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatalf("mkdir home: %v", err)
	}
	t.Setenv("HOME", home)
	pinEnglish(t)
	t.Chdir(work)

	bad := minimalWorkspaceTOML + "\n[plugins.options.nosuch]\nfoo = \"x\"\n"
	if err := os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte(bad), 0o600); err != nil {
		t.Fatalf("write cocoon.toml: %v", err)
	}

	var stdout, stderr bytes.Buffer
	cmd := gencli.NewCommand(&stdout, &stderr)
	cmd.SetArgs(nil)
	err := cmd.Execute()
	if !errors.Is(err, clihelpers.ErrFailure) {
		t.Fatalf("expected ErrFailure, got %v", err)
	}
	if !strings.Contains(err.Error(), `plugins.options.nosuch: plugin "nosuch" is not in [plugins].enable`) {
		t.Errorf("error does not name the entry: %q", err.Error())
	}
	if _, statErr := os.Stat(filepath.Join(work, ".devcontainer")); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf(".devcontainer written despite the error (stat err = %v)", statErr)
	}
}

// TestGen_RejectsUndeclaredPluginSettings pins that a [plugins.methods] value
// or a [plugins.options] key the enabled plugin does not declare stops cocoon
// gen with the entry's location, before the cocoon.lock drift check (whose
// "stale [plugins.options]" message would send the user to cocoon lock) and
// before anything under .devcontainer/ is written.
func TestGen_RejectsUndeclaredPluginSettings(t *testing.T) {
	cases := []struct{ name, extra, want string }{
		{"method", "\n[plugins.methods]\ngo = \"nosuch\"\n", `plugins.methods.go: plugin "go" declares no install method "nosuch"`},
		{"option", "\n[plugins.options.go]\nfoo = \"1\"\n", `plugins.options.go.foo: plugin "go" declares no options`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			work := t.TempDir()
			home := filepath.Join(work, "home")
			if err := os.MkdirAll(home, 0o755); err != nil {
				t.Fatalf("mkdir home: %v", err)
			}
			t.Setenv("HOME", home)
			pinEnglish(t)
			t.Chdir(work)

			ws := strings.ReplaceAll(minimalWorkspaceTOML, "enable = []", `enable = ["go"]`) + tc.extra
			if err := os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte(ws), 0o600); err != nil {
				t.Fatalf("write cocoon.toml: %v", err)
			}
			lock := "lock_version = 1\ninputs_hash = 'x'\n\n[[plugins]]\nid = 'go'\nrequested = 'latest'\nversion = '1.27.5'\n"
			if err := os.WriteFile(filepath.Join(work, "cocoon.lock"), []byte(lock), 0o600); err != nil {
				t.Fatalf("write cocoon.lock: %v", err)
			}

			var stdout, stderr bytes.Buffer
			cmd := gencli.NewCommand(&stdout, &stderr)
			cmd.SetArgs(nil)
			err := cmd.Execute()
			if !errors.Is(err, clihelpers.ErrFailure) {
				t.Fatalf("expected ErrFailure, got %v", err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error does not name the entry: %q", err.Error())
			}
			if _, statErr := os.Stat(filepath.Join(work, ".devcontainer")); !errors.Is(statErr, os.ErrNotExist) {
				t.Errorf(".devcontainer written despite the error (stat err = %v)", statErr)
			}
		})
	}
}

// TestGen_RejectsVolumeClash pins that two top-level compose volumes with
// one key or one Docker name, or a [volumes] key cocoon uses itself, stop
// cocoon gen with the entry's location in the user's language, before
// anything under .devcontainer/ is written.
func TestGen_RejectsVolumeClash(t *testing.T) {
	cases := []struct{ name, lang, extra, want string }{
		{
			"sidecar-key-en", "en",
			"\n[volumes]\ndb_a = \"/home/alice/a\"\n\n[services.db]\nimage = \"postgres\"\n[services.db.volumes]\na = \"/var/lib/a\"\n",
			`services.db.volumes.a: the volume key "db_a" is also used by volumes.db_a.`,
		},
		{
			"sidecar-name-ja", "ja",
			"\n[volumes]\ndb_a = \"/home/alice/a\"\n\n[services.demo_db]\nimage = \"postgres\"\n[services.demo_db.volumes]\na = \"/var/lib/a\"\n",
			`services.demo_db.volumes.a: Docker のボリューム "${COMPOSE_PROJECT_NAME}_demo_db_a" は volumes.db_a のボリュームでもあり`,
		},
		{
			"reserved-ja", "ja",
			"\n[volumes]\ncocoon = \"/home/alice/state\"\n",
			`volumes.cocoon: ボリュームのキー "cocoon" は cocoon (~/.cocoon) も使っています。`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			work := t.TempDir()
			home := filepath.Join(work, "home")
			if err := os.MkdirAll(home, 0o755); err != nil {
				t.Fatalf("mkdir home: %v", err)
			}
			t.Setenv("HOME", home)
			pinEnglish(t)
			t.Setenv("COCOON_LANG", tc.lang)
			t.Chdir(work)

			if err := os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte(minimalWorkspaceTOML+tc.extra), 0o600); err != nil {
				t.Fatalf("write cocoon.toml: %v", err)
			}
			var stdout, stderr bytes.Buffer
			cmd := gencli.NewCommand(&stdout, &stderr)
			cmd.SetArgs(nil)
			err := cmd.Execute()
			if !errors.Is(err, clihelpers.ErrFailure) {
				t.Fatalf("expected ErrFailure, got %v", err)
			}
			var ve *config.ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("err = %v, want *config.ValidationError", err)
			}
			if msg := ve.Localize(i18n.New(i18n.Lang(tc.lang))); !strings.Contains(msg, tc.want) {
				t.Errorf("error = %q, want it to contain %q", msg, tc.want)
			}
			if _, statErr := os.Stat(filepath.Join(work, ".devcontainer")); !errors.Is(statErr, os.ErrNotExist) {
				t.Errorf(".devcontainer written despite the error (stat err = %v)", statErr)
			}
		})
	}
}

// TestGen_RejectsMaliciousLockVersion pins that `cocoon gen` refuses a lock
// whose version embeds a Dockerfile/shell metacharacter, rather than
// interpolating it verbatim into the install step's PIN="..." env pair. A
// hand-tampered cocoon.lock with a newline-bearing version is the build-time
// RCE vector; gen must fail before writing any artifact.
func TestGen_RejectsMaliciousLockVersion(t *testing.T) {
	// No t.Parallel(): t.Setenv/t.Chdir block parallel execution.
	work := t.TempDir()
	home := filepath.Join(work, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatalf("mkdir home: %v", err)
	}
	t.Setenv("HOME", home)
	pinEnglish(t)
	t.Chdir(work)

	ws := strings.ReplaceAll(minimalWorkspaceTOML, "enable = []", `enable = ["go"]`)
	if err := os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte(ws), 0o600); err != nil {
		t.Fatalf("write cocoon.toml: %v", err)
	}
	// version's \n is a TOML basic-string escape: go-toml decodes it to a real
	// newline, which (unguarded) would split PIN="..." and inject a RUN.
	lock := "lock_version = 1\ninputs_hash = 'x'\n\n[[plugins]]\nid = 'go'\nrequested = 'latest'\n" +
		"version = \"1.0\\nRUN touch /tmp/pwned\"\n"
	if err := os.WriteFile(filepath.Join(work, "cocoon.lock"), []byte(lock), 0o600); err != nil {
		t.Fatalf("write cocoon.lock: %v", err)
	}

	var stdout, stderr bytes.Buffer
	cmd := gencli.NewCommand(&stdout, &stderr)
	cmd.SetArgs(nil)
	err := cmd.Execute()
	if err == nil {
		t.Fatal("expected gen to reject a lock with an unsafe version")
	}
	if !errors.Is(err, clihelpers.ErrFailure) {
		t.Errorf("expected ErrFailure (a malformed lock), got %v", err)
	}
	if !strings.Contains(err.Error(), "unsafe character") {
		t.Errorf("error should explain the unsafe version, got %q", err.Error())
	}
	// gen must fail before writing any artifact: assert no partial
	// .devcontainer/ output, not just the Dockerfile.
	for _, rel := range []string{
		".devcontainer/Dockerfile",
		".devcontainer/docker-compose.yml",
		".devcontainer/devcontainer.json",
		".devcontainer/manage.sh",
	} {
		if _, statErr := os.Stat(filepath.Join(work, rel)); !os.IsNotExist(statErr) {
			t.Errorf("%s must not be written when the lock is rejected (stat err = %v)", rel, statErr)
		}
	}
}

// certsEnabledWorkspaceTOML is `minimalWorkspaceTOML` plus an explicit
// `[certificates] enable = true` so cert auto-bake (mkdir + notice) is
// turned on for the test.
const certsEnabledWorkspaceTOML = minimalWorkspaceTOML + `
[certificates]
enable = true
`

// TestGen_CreatesUserCertsDir verifies that `cocoon gen` creates
// ~/.cocoon/certs (mode 0700) on first run, surfaces the notice
// messages, and stays quiet about creation when the directory already
// exists — but only when `[certificates] enable = true` opts in. Without
// the section, gen never touches $HOME (covered by
// TestGen_CertificatesDisabled_SkipsMkdirAndNotice).
func TestGen_CreatesUserCertsDir(t *testing.T) {
	// No t.Parallel(): t.Setenv blocks parallel execution.
	work := t.TempDir()
	home := filepath.Join(work, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatalf("mkdir home: %v", err)
	}
	t.Setenv("HOME", home)
	pinEnglish(t)
	t.Chdir(work)

	if err := os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte(certsEnabledWorkspaceTOML), 0o600); err != nil {
		t.Fatalf("write cocoon.toml: %v", err)
	}

	certsDir := filepath.Join(home, ".cocoon", "certs")
	if _, statErr := os.Stat(certsDir); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("certs dir should not exist before gen: %v", statErr)
	}

	// First run: directory is created and the "created" line surfaces.
	var stdout, stderr bytes.Buffer
	cmd := gencli.NewCommand(&stdout, &stderr)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("gen #1: %v\nstderr:\n%s", err, stderr.String())
	}
	info, err := os.Stat(certsDir)
	if err != nil {
		t.Fatalf("certs dir should exist after gen: %v", err)
	}
	if !info.IsDir() {
		t.Fatalf("%s should be a directory", certsDir)
	}
	if mode := info.Mode().Perm(); mode != 0o700 {
		t.Errorf("certs dir mode = %o, want 0700", mode)
	}
	out := stdout.String()
	for _, want := range []string{
		"created host directory",
		"cocoon_user_certs build context",
		"Host TLS certificates:",
		"Drop *.crt / *.cer files into ~/.cocoon/certs/",
		"Team members who skip VS Code Dev Containers",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("first-run stdout missing %q\n--- got ---\n%s", want, out)
		}
	}

	// Second run: directory already exists, "created" line must not
	// reappear, but the steady-state notice block still does.
	stdout.Reset()
	stderr.Reset()
	cmd2 := gencli.NewCommand(&stdout, &stderr)
	if err := cmd2.Execute(); err != nil {
		t.Fatalf("gen #2: %v\nstderr:\n%s", err, stderr.String())
	}
	out = stdout.String()
	if strings.Contains(out, "created host directory") {
		t.Errorf("re-run should not announce directory creation:\n%s", out)
	}
	if !strings.Contains(out, "Host TLS certificates:") {
		t.Errorf("re-run should still emit the cert notice header:\n%s", out)
	}
}

// TestGen_CertificatesDisabled_SkipsMkdirAndNotice verifies that when
// the workspace omits [certificates] (or sets enable=false), `cocoon
// gen` neither creates ~/.cocoon/certs on the host nor emits the TLS
// notice block. This is the opt-out invariant: cert-free teams get
// no host-side side effects and no cert wiring in their stdout.
func TestGen_CertificatesDisabled_SkipsMkdirAndNotice(t *testing.T) {
	// No t.Parallel(): t.Setenv blocks parallel execution.
	work := t.TempDir()
	home := filepath.Join(work, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatalf("mkdir home: %v", err)
	}
	t.Setenv("HOME", home)
	pinEnglish(t)
	t.Chdir(work)

	if err := os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte(minimalWorkspaceTOML), 0o600); err != nil {
		t.Fatalf("write cocoon.toml: %v", err)
	}

	var stdout, stderr bytes.Buffer
	cmd := gencli.NewCommand(&stdout, &stderr)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("gen: %v\nstderr:\n%s", err, stderr.String())
	}

	certsDir := filepath.Join(home, ".cocoon", "certs")
	if _, statErr := os.Stat(certsDir); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("certs dir should NOT exist when [certificates] is absent: stat err = %v", statErr)
	}

	out := stdout.String()
	for _, mustNot := range []string{
		"created host directory",
		"Host TLS certificates:",
		"~/.cocoon/certs",
	} {
		if strings.Contains(out, mustNot) {
			t.Errorf("disabled-cert stdout should not contain %q\n--- got ---\n%s", mustNot, out)
		}
	}
}

// TestGen_NoDevcontainerSuppressesVSCodeHint covers the
// `[workspace] devcontainer = false` branch: devcontainer.json is not
// written and the VS Code line is suppressed, but the docker compose
// hint still appears.
func TestGen_NoDevcontainerSuppressesVSCodeHint(t *testing.T) {
	// No t.Parallel(): t.Setenv blocks parallel execution.
	work := t.TempDir()
	home := filepath.Join(work, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatalf("mkdir home: %v", err)
	}
	t.Setenv("HOME", home)
	pinEnglish(t)
	t.Chdir(work)

	body := strings.Replace(minimalWorkspaceTOML, "devcontainer = true", "devcontainer = false", 1)
	if err := os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte(body), 0o600); err != nil {
		t.Fatalf("write cocoon.toml: %v", err)
	}

	var stdout, stderr bytes.Buffer
	cmd := gencli.NewCommand(&stdout, &stderr)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("gen: %v\nstderr:\n%s", err, stderr.String())
	}

	if _, statErr := os.Stat(filepath.Join(work, ".devcontainer/devcontainer.json")); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("devcontainer.json should not exist when devcontainer=false: %v", statErr)
	}

	out := stdout.String()
	if !strings.Contains(out, "./.devcontainer/manage.sh up\n") {
		t.Errorf("manage.sh up hint missing in stdout:\n%s", out)
	}
	if strings.Contains(out, "docker compose") {
		t.Errorf("stdout still tells the user to run docker compose:\n%s", out)
	}
	if strings.Contains(out, "Reopen in Container") {
		t.Errorf("VS Code line should be suppressed when devcontainer=false:\n%s", out)
	}
}

// TestGen_RebuildHint pins the whole hint for applying a config change: build
// before up, except with shared_image, where up alone gets the new image.
func TestGen_RebuildHint(t *testing.T) {
	const (
		header = "To apply a config change to a container you already started:\n"
		vscode = "  (or in VS Code → \"Rebuild Container\")\n"
	)
	noDevcontainer := strings.Replace(minimalWorkspaceTOML, "devcontainer = true", "devcontainer = false", 1)
	for _, tc := range []struct {
		name, body, output string
		want               string
	}{
		{
			"default", minimalWorkspaceTOML, "",
			header + "  ./.devcontainer/manage.sh build && ./.devcontainer/manage.sh up\n" + vscode,
		},
		{
			"output with a space", minimalWorkspaceTOML, "my out",
			header + "  './my out/.devcontainer/manage.sh' build && './my out/.devcontainer/manage.sh' up\n" + vscode,
		},
		{
			"devcontainer = false", noDevcontainer, "",
			header + "  ./.devcontainer/manage.sh build && ./.devcontainer/manage.sh up\n",
		},
		{"shared_image", sharedImageTOML, "", header + "  ./.devcontainer/manage.sh up\n" + vscode},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work := t.TempDir()
			t.Setenv("HOME", filepath.Join(work, "home"))
			mustDo(t, os.MkdirAll(filepath.Join(work, "home"), 0o755))
			pinEnglish(t)
			t.Chdir(work)
			mustDo(t, os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte(tc.body), 0o600))
			var args []string
			if tc.output != "" {
				mustDo(t, os.MkdirAll(filepath.Join(work, tc.output), 0o755))
				args = []string{"--output", tc.output}
			}
			stdout, stderr, err := runGenArgs(t, args...)
			if err != nil {
				t.Fatalf("gen: %v\nstderr:\n%s", err, stderr)
			}
			_, after, found := strings.Cut(stdout, header)
			if got := header + after; !found || got != tc.want {
				t.Errorf("rebuild hint = %q, want %q\n--- stdout ---\n%s", got, tc.want, stdout)
			}
		})
	}
}

// TestGen_ResourcesRefusesBrokenValue pins that gen, gen --check and gen
// workspace stop on a [container.resources] value Compose does not read.
func TestGen_ResourcesRefusesBrokenValue(t *testing.T) {
	body := minimalWorkspaceTOML +
		"\n[container.resources]\nshm_size = \"abc\"\n" +
		"\n[code_workspace]\nfolders = [{ path = \".\" }]\n"
	for _, args := range [][]string{nil, {"--check"}, {"workspace"}} {
		t.Run(strings.Join(append([]string{"gen"}, args...), " "), func(t *testing.T) {
			work := t.TempDir()
			t.Setenv("HOME", filepath.Join(work, "home"))
			pinEnglish(t)
			t.Chdir(work)
			if err := os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte(body), 0o600); err != nil {
				t.Fatalf("write cocoon.toml: %v", err)
			}
			_, _, err := runGenArgs(t, args...)
			if !errors.Is(err, clihelpers.ErrFailure) {
				t.Fatalf("err = %v, want ErrFailure", err)
			}
			want := `container.resources.shm_size: "abc" is not a size above 0 that Compose reads`
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error %q does not contain %q", err.Error(), want)
			}
		})
	}
}

// TestGen_DevcontainerSettingsWithDevcontainerFalse pins that gen, gen --check
// and gen workspace stop on [devcontainer] settings with devcontainer = false,
// before writing anything.
func TestGen_DevcontainerSettingsWithDevcontainerFalse(t *testing.T) {
	body := strings.Replace(minimalWorkspaceTOML, "devcontainer = true", "devcontainer = false", 1) +
		"\n[devcontainer.customizations.vscode]\nextensions = [\"a.b\"]\n" +
		"\n[code_workspace]\nfolders = [{ path = \".\" }]\n"
	for _, args := range [][]string{nil, {"--check"}, {"workspace"}} {
		t.Run(strings.Join(append([]string{"gen"}, args...), " "), func(t *testing.T) {
			work := t.TempDir()
			t.Setenv("HOME", filepath.Join(work, "home"))
			pinEnglish(t)
			t.Chdir(work)
			if err := os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte(body), 0o600); err != nil {
				t.Fatalf("write cocoon.toml: %v", err)
			}

			var stdout, stderr bytes.Buffer
			cmd := gencli.NewCommand(&stdout, &stderr)
			cmd.SetArgs(args)
			err := cmd.Execute()
			if !errors.Is(err, clihelpers.ErrFailure) {
				t.Fatalf("err = %v, want ErrFailure", err)
			}
			for _, want := range []string{"workspace.devcontainer: [devcontainer] settings cannot be combined", "devcontainer = true"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not contain %q", err.Error(), want)
				}
			}
			entries, readErr := os.ReadDir(work)
			if readErr != nil {
				t.Fatalf("read work dir: %v", readErr)
			}
			for _, e := range entries {
				if e.Name() != "cocoon.toml" && e.Name() != "home" {
					t.Errorf("wrote %s although the config file is refused", e.Name())
				}
			}
		})
	}
}

// TestGen_ExplicitConfigAndOutput checks that --config and
// --output redirect both inputs and outputs without relying on cwd
// discovery.
func TestGen_ExplicitConfigAndOutput(t *testing.T) {
	// No t.Parallel(): t.Setenv blocks parallel execution.
	work := t.TempDir()
	home := filepath.Join(work, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatalf("mkdir home: %v", err)
	}
	t.Setenv("HOME", home)
	pinEnglish(t)

	wsPath := filepath.Join(work, "custom-cocoon.toml")
	if err := os.WriteFile(wsPath, []byte(minimalWorkspaceTOML), 0o600); err != nil {
		t.Fatalf("write cocoon.toml: %v", err)
	}
	outDir := filepath.Join(work, "out")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir out: %v", err)
	}

	var stdout, stderr bytes.Buffer
	cmd := gencli.NewCommand(&stdout, &stderr)
	cmd.SetArgs([]string{"--config", wsPath, "--output", outDir})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("gen: %v\nstderr:\n%s", err, stderr.String())
	}

	for _, rel := range []string{"Dockerfile", "docker-compose.yml", "devcontainer.json"} {
		path := filepath.Join(outDir, ".devcontainer", rel)
		if _, statErr := os.Stat(path); statErr != nil {
			t.Errorf("expected %s to exist: %v", path, statErr)
		}
	}
}

// homeFilesWorkspaceTOML is `minimalWorkspaceTOML` plus a [home_files]
// section listing a top-level file and a nested file, so gen exercises
// both the no-parent and parent-mkdir branches in ensureHomeFiles.
const homeFilesWorkspaceTOML = minimalWorkspaceTOML + `
[home_files]
files = [".claude.json", ".gemini/oauth_creds.json"]
`

// TestGen_HomeFiles_TouchesAndPrintsNotice verifies that `cocoon gen`
// touches each [home_files] entry on the host with mode 0o600 (creating
// parent dirs as needed), surfaces the per-file "created" line on the
// first run only, and prints the host-files notice both runs.
func TestGen_HomeFiles_TouchesAndPrintsNotice(t *testing.T) {
	// No t.Parallel(): t.Setenv blocks parallel execution.
	work := t.TempDir()
	home := filepath.Join(work, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatalf("mkdir home: %v", err)
	}
	t.Setenv("HOME", home)
	pinEnglish(t)
	t.Chdir(work)

	if err := os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte(homeFilesWorkspaceTOML), 0o600); err != nil {
		t.Fatalf("write cocoon.toml: %v", err)
	}

	var stdout, stderr bytes.Buffer
	cmd := gencli.NewCommand(&stdout, &stderr)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("gen #1: %v\nstderr:\n%s", err, stderr.String())
	}

	for _, rel := range []string{".claude.json", ".gemini/oauth_creds.json"} {
		path := filepath.Join(home, rel)
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("expected %s after gen: %v", path, err)
		}
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Errorf("%s mode = %o, want 0600", path, mode)
		}
		if info.IsDir() {
			t.Errorf("%s should be a regular file, not a directory", path)
		}
	}

	out := stdout.String()
	for _, want := range []string{
		"created " + filepath.Join(home, ".claude.json"),
		"created " + filepath.Join(home, ".gemini/oauth_creds.json"),
		"Host files for [home_files]:",
		"Verify these files exist on the host",
		"~/.claude.json",
		"~/.gemini/oauth_creds.json",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("first-run stdout missing %q\n--- got ---\n%s", want, out)
		}
	}

	stdout.Reset()
	stderr.Reset()
	cmd2 := gencli.NewCommand(&stdout, &stderr)
	if err := cmd2.Execute(); err != nil {
		t.Fatalf("gen #2: %v\nstderr:\n%s", err, stderr.String())
	}
	out = stdout.String()
	if strings.Contains(out, "created "+filepath.Join(home, ".claude.json")) {
		t.Errorf("re-run should not announce file creation:\n%s", out)
	}
	if !strings.Contains(out, "Host files for [home_files]:") {
		t.Errorf("re-run should still emit the home_files notice header:\n%s", out)
	}
}

// TestGen_HomeFiles_PreservesExistingFileMode verifies that an existing
// home_files entry with mode 0644 (e.g. user wrote it themselves) is left
// untouched on subsequent gen runs. ensureHomeFiles must be idempotent
// against existing files.
func TestGen_HomeFiles_PreservesExistingFileMode(t *testing.T) {
	// No t.Parallel(): t.Setenv blocks parallel execution.
	work := t.TempDir()
	home := filepath.Join(work, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatalf("mkdir home: %v", err)
	}
	t.Setenv("HOME", home)
	pinEnglish(t)
	t.Chdir(work)

	target := filepath.Join(home, ".claude.json")
	// 0644 is deliberate: the test pins that ensureHomeFiles leaves the
	// mode of an existing file untouched (i.e. does not narrow it to 0600).
	if err := os.WriteFile(target, []byte(`{"keep":"me"}`), 0o644); err != nil { //nolint:gosec // see comment above
		t.Fatalf("seed existing file: %v", err)
	}

	if err := os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte(homeFilesWorkspaceTOML), 0o600); err != nil {
		t.Fatalf("write cocoon.toml: %v", err)
	}

	var stdout, stderr bytes.Buffer
	cmd := gencli.NewCommand(&stdout, &stderr)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("gen: %v\nstderr:\n%s", err, stderr.String())
	}

	info, err := os.Stat(target)
	if err != nil {
		t.Fatalf("stat %s: %v", target, err)
	}
	if mode := info.Mode().Perm(); mode != 0o644 {
		t.Errorf("existing file mode = %o, want 0644 (unchanged)", mode)
	}
	body, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read %s: %v", target, err)
	}
	if string(body) != `{"keep":"me"}` {
		t.Errorf("existing file body was modified: %q", body)
	}
	if strings.Contains(stdout.String(), "created "+target) {
		t.Errorf("gen should not announce creation of an existing file:\n%s", stdout.String())
	}
}

// homeFileIsDirEN and homeFileIsDirJA are the error on the [home_files]
// entry i of cfg whose host path p is a directory.
func homeFileIsDirEN(cfg string, i int, p string) string {
	return cfg + ": home_files.files." + strconv.Itoa(i) + ": " + p +
		" is a directory, but a [home_files] entry is a single file: to share a directory, use [[mounts]] instead of this entry." +
		" If it is an empty directory Docker made, delete it with `rmdir` (`sudo rmdir` if root owns it), then run `cocoon gen`"
}

func homeFileIsDirJA(cfg string, i int, p string) string {
	return cfg + ": home_files.files." + strconv.Itoa(i) + ": " + p +
		" はディレクトリですが、[home_files] の項は 1 つのファイルです。ディレクトリを共有するなら、この項の代わりに [[mounts]] を使ってください。" +
		"Docker が作った空のディレクトリなら、`rmdir`（root の持ち物なら `sudo rmdir`）で消してから `cocoon gen` を実行してください"
}

// localizeJA renders err as the CLI does in Japanese.
func localizeJA(t *testing.T, err error) string {
	t.Helper()
	var loc i18n.Localizer
	if !errors.As(err, &loc) {
		t.Fatalf("err = %v (%T), want an i18n.Localizer", err, err)
	}
	return loc.Localize(i18n.New(i18n.LangJA))
}

// TestGen_HomeFiles_RejectsExistingDirectory pins that when a [home_files]
// entry is a directory on the host, empty or not, cocoon gen fails with
// ErrFailure on that entry, by its own number, before it writes .devcontainer,
// saying that an entry is a single file and pointing to [[mounts]], and leaves
// the directory as it is.
func TestGen_HomeFiles_RejectsExistingDirectory(t *testing.T) {
	for _, tc := range []struct {
		name  string
		rel   string
		entry int
		full  bool
	}{
		{"empty", ".claude.json", 0, false},
		{"full", ".claude.json", 0, true},
		{"second entry", ".gemini/oauth_creds.json", 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// No t.Parallel(): t.Setenv blocks parallel execution.
			work := t.TempDir()
			home := filepath.Join(work, "home")
			t.Setenv("HOME", home)
			pinEnglish(t)
			t.Chdir(work)
			target := filepath.Join(home, filepath.FromSlash(tc.rel))
			mustDo(t, os.MkdirAll(target, 0o755))
			if tc.full {
				mustDo(t, os.WriteFile(filepath.Join(target, "note"), []byte("keep"), 0o600))
			}
			cfg := filepath.Join(work, "cocoon.toml")
			mustDo(t, os.WriteFile(cfg, []byte(homeFilesWorkspaceTOML), 0o600))

			_, _, err := runGenArgs(t)
			if !errors.Is(err, clihelpers.ErrFailure) || errors.Is(err, clihelpers.ErrUsage) {
				t.Fatalf("err = %v, want ErrFailure", err)
			}
			if want := homeFileIsDirEN(cfg, tc.entry, target); err.Error() != want {
				t.Errorf("err = %q, want %q", err.Error(), want)
			}
			if got, want := localizeJA(t, err), homeFileIsDirJA(cfg, tc.entry, target); got != want {
				t.Errorf("ja = %q, want %q", got, want)
			}
			if _, statErr := os.Lstat(filepath.Join(work, ".devcontainer")); !errors.Is(statErr, os.ErrNotExist) {
				t.Errorf(".devcontainer was written before gen failed (lstat err = %v)", statErr)
			}
			if tc.full {
				if body, readErr := os.ReadFile(filepath.Join(target, "note")); readErr != nil || string(body) != "keep" {
					t.Errorf("the file in the directory changed: %q, %v", body, readErr)
				}
			}
		})
	}
}

// TestGen_HomeFiles_ParentNotDirNamesEntry pins that when something other
// than a directory is on the way to a [home_files] entry on the host (a file, a
// symlink to a file, a dangling symlink), cocoon gen fails on that entry before
// it writes anything, saying what to fix there, and does not touch it.
func TestGen_HomeFiles_ParentNotDirNamesEntry(t *testing.T) {
	for _, tc := range []struct {
		name         string
		make         func(t *testing.T, home, p string)
		isEN, isJA   string // what the blocking path is
		fixEN, fixJA string // with B for the blocking path
	}{
		{
			"file", func(t *testing.T, _, p string) {
				t.Helper()
				mustDo(t, os.WriteFile(p, []byte("keep"), 0o600))
			}, " is not a directory.", " はディレクトリではありません。",
			" Remove or rename B, or make it a directory.", "B を消すか名前を変えるか、ディレクトリにしてください。",
		},
		{
			"symlink to a file", func(t *testing.T, home, p string) {
				t.Helper()
				mustDo(t, os.WriteFile(filepath.Join(home, "real"), []byte("keep"), 0o600))
				mustDo(t, os.Symlink("real", p))
			}, " is a symbolic link to real, which is a file, not a directory.",
			" は real へのシンボリックリンクですが、リンク先はディレクトリでなくファイルです。",
			" Fix the link, or remove it.", "リンクを直すか、消してください。",
		},
		{
			"dangling symlink", func(t *testing.T, _, p string) {
				t.Helper()
				mustDo(t, os.Symlink("gone", p))
			}, " is a symbolic link to gone, which does not exist.", " は gone へのシンボリックリンクですが、リンク先がありません。",
			" Fix the link, or remove it.", "リンクを直すか、消してください。",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// No t.Parallel(): t.Setenv blocks parallel execution.
			work := t.TempDir()
			home := filepath.Join(work, "home")
			mustDo(t, os.MkdirAll(home, 0o755))
			t.Setenv("HOME", home)
			pinEnglish(t)
			t.Chdir(work)
			blocked := filepath.Join(home, ".config")
			tc.make(t, home, blocked)
			cfg := filepath.Join(work, "cocoon.toml")
			mustDo(t, os.WriteFile(cfg, []byte(minimalWorkspaceTOML+"\n[home_files]\nfiles = [\".config/gh/hosts.yml\"]\n"), 0o600))
			before := snapshot(t, work)

			_, _, err := runGenArgs(t)
			if !errors.Is(err, clihelpers.ErrFailure) || errors.Is(err, clihelpers.ErrUsage) {
				t.Fatalf("err = %v, want ErrFailure", err)
			}
			entry := filepath.Join(home, ".config", "gh", "hosts.yml")
			wantEN := cfg + ": home_files.files.0: " + blocked + tc.isEN + " So cocoon cannot write the [home_files] file " + entry + "." +
				strings.ReplaceAll(tc.fixEN, "B", blocked) + " Or change this entry. Then run `cocoon gen`."
			if err.Error() != wantEN {
				t.Errorf("err = %q, want %q", err.Error(), wantEN)
			}
			wantJA := cfg + ": home_files.files.0: " + blocked + tc.isJA + "そのため、cocoon はホームに共有するファイル（[home_files]） " + entry + " を書けません。" +
				strings.ReplaceAll(tc.fixJA, "B", blocked) + "または、この項を直してください。その後 `cocoon gen` を実行してください。"
			if got := localizeJA(t, err); got != wantJA {
				t.Errorf("ja = %q, want %q", got, wantJA)
			}
			if after := snapshot(t, work); !maps.Equal(after, before) {
				t.Errorf("gen wrote or removed something before failing:\n%v\nhad:\n%v", after, before)
			}
		})
	}
}

// TestGen_HomeFiles_DirMadeByEarlierEntry pins that a [home_files] entry that
// an earlier entry's parent made a directory, after gen checked the host, stops
// gen on the later entry, by its own number.
func TestGen_HomeFiles_DirMadeByEarlierEntry(t *testing.T) {
	// No t.Parallel(): t.Setenv blocks parallel execution.
	work := t.TempDir()
	home := filepath.Join(work, "home")
	mustDo(t, os.MkdirAll(home, 0o755))
	mustDo(t, os.Symlink(".", filepath.Join(home, ".l")))
	t.Setenv("HOME", home)
	pinEnglish(t)
	t.Chdir(work)
	cfg := filepath.Join(work, "cocoon.toml")
	mustDo(t, os.WriteFile(cfg, []byte(minimalWorkspaceTOML+"\n[home_files]\nfiles = [\".a/x\", \".l/.a\"]\n"), 0o600))

	_, _, err := runGenArgs(t)
	if !errors.Is(err, clihelpers.ErrFailure) {
		t.Fatalf("err = %v, want ErrFailure", err)
	}
	if want := homeFileIsDirEN(cfg, 1, filepath.Join(home, ".l", ".a")); err.Error() != want {
		t.Errorf("err = %q, want %q", err.Error(), want)
	}
}

// TestGen_HomeFiles_RejectsEntryUnderAnother pins that gen stops, before it
// writes .devcontainer or any [home_files] file, on an entry below another:
// the outer one is a single file, so nothing can be mounted inside it.
func TestGen_HomeFiles_RejectsEntryUnderAnother(t *testing.T) {
	// No t.Parallel(): t.Setenv blocks parallel execution.
	work := t.TempDir()
	home := filepath.Join(work, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatalf("mkdir home: %v", err)
	}
	t.Setenv("HOME", home)
	pinEnglish(t)
	t.Chdir(work)
	toml := minimalWorkspaceTOML + "\n[home_files]\nfiles = [\".foo\", \".foo/bar\"]\n"
	if err := os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte(toml), 0o600); err != nil {
		t.Fatalf("write cocoon.toml: %v", err)
	}

	var stdout, stderr bytes.Buffer
	cmd := gencli.NewCommand(&stdout, &stderr)
	err := cmd.Execute()
	if !errors.Is(err, clihelpers.ErrFailure) {
		t.Fatalf("err = %v, want ErrFailure", err)
	}
	if !strings.Contains(err.Error(), "home_files.files.1: ") || !strings.Contains(err.Error(), "is under home_files.files.0 (") {
		t.Errorf("err = %q, want it to say home_files.files.1 is under home_files.files.0", err.Error())
	}
	for _, p := range []string{filepath.Join(work, ".devcontainer"), filepath.Join(home, ".foo")} {
		if _, statErr := os.Lstat(p); !errors.Is(statErr, os.ErrNotExist) {
			t.Errorf("%s was written before gen failed (lstat err = %v)", p, statErr)
		}
	}
}

// TestGen_HomeFilesAbsent_NoNotice verifies the opt-out invariant: a
// workspace without [home_files] gets no host-files notice and no
// host-side file creation.
func TestGen_HomeFilesAbsent_NoNotice(t *testing.T) {
	// No t.Parallel(): t.Setenv blocks parallel execution.
	work := t.TempDir()
	home := filepath.Join(work, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatalf("mkdir home: %v", err)
	}
	t.Setenv("HOME", home)
	pinEnglish(t)
	t.Chdir(work)

	if err := os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte(minimalWorkspaceTOML), 0o600); err != nil {
		t.Fatalf("write cocoon.toml: %v", err)
	}

	var stdout, stderr bytes.Buffer
	cmd := gencli.NewCommand(&stdout, &stderr)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("gen: %v\nstderr:\n%s", err, stderr.String())
	}

	out := stdout.String()
	for _, mustNot := range []string{
		"Host files for [home_files]:",
		"Verify these files exist on the host",
	} {
		if strings.Contains(out, mustNot) {
			t.Errorf("home_files-absent stdout should not contain %q\n--- got ---\n%s", mustNot, out)
		}
	}
}

// dockerCLINoSocketWorkspaceTOML enables the docker-cli plugin but leaves
// docker_socket unset — the misconfiguration warnDockerCLIWithoutSocket flags.
const dockerCLINoSocketWorkspaceTOML = `[workspace]
mount_root = "."
devcontainer = true

[container]
service_name = "demo"
username = "alice"
image = "ubuntu"
image_version = "24.04"

[plugins]
enable = ["docker-cli"]

[apt]
packages = []
`

// runGenForWarn runs `cocoon gen` over body in an isolated tempdir and
// returns captured stderr. It fails the test if gen itself errors.
// runGenForWarn runs `cocoon gen` in an isolated tempdir and returns stderr.
// Pass an optional envLocal to seed .devcontainer/.env.local before gen (""
// seeds an empty file); omit it to leave the secret absent.
func runGenForWarn(t *testing.T, body string, envLocal ...string) string {
	t.Helper()
	work := t.TempDir()
	home := filepath.Join(work, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatalf("mkdir home: %v", err)
	}
	t.Setenv("HOME", home)
	pinEnglish(t)
	t.Chdir(work)

	if err := os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte(body), 0o600); err != nil {
		t.Fatalf("write cocoon.toml: %v", err)
	}
	if len(envLocal) > 0 {
		devDir := filepath.Join(work, ".devcontainer")
		if err := os.MkdirAll(devDir, 0o755); err != nil {
			t.Fatalf("mkdir .devcontainer: %v", err)
		}
		if err := os.WriteFile(filepath.Join(devDir, ".env.local"), []byte(envLocal[0]), 0o600); err != nil {
			t.Fatalf("seed .env.local: %v", err)
		}
	}
	var stdout, stderr bytes.Buffer
	cmd := gencli.NewCommand(&stdout, &stderr)
	cmd.SetArgs(nil)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("gen: %v\nstderr:\n%s", err, stderr.String())
	}
	return stderr.String()
}

const dockerCLIWarnSubstr = "docker-cli plugin is enabled"

// TestGen_DockerCLIWithoutSocket_Warns asserts gen flags the docker-cli
// plugin enabled without docker_socket — the in-container client has no
// daemon to reach.
//
//nolint:paralleltest // runGenForWarn uses t.Setenv + t.Chdir
func TestGen_DockerCLIWithoutSocket_Warns(t *testing.T) {
	// No t.Parallel(): t.Setenv blocks parallel execution.
	stderr := runGenForWarn(t, dockerCLINoSocketWorkspaceTOML)
	if !strings.Contains(stderr, dockerCLIWarnSubstr) {
		t.Errorf("expected docker_socket warning on stderr\n--- got ---\n%s", stderr)
	}
}

// TestGen_DockerCLIWithSocket_NoWarn asserts the warning stays silent once
// docker_socket = true is set alongside the docker-cli plugin.
//
//nolint:paralleltest // runGenForWarn uses t.Setenv + t.Chdir
func TestGen_DockerCLIWithSocket_NoWarn(t *testing.T) {
	// No t.Parallel(): t.Setenv blocks parallel execution.
	body := strings.Replace(dockerCLINoSocketWorkspaceTOML,
		`image_version = "24.04"`,
		"image_version = \"24.04\"\ndocker_socket = true", 1)
	stderr := runGenForWarn(t, body)
	if strings.Contains(stderr, dockerCLIWarnSubstr) {
		t.Errorf("docker_socket warning should be silent when docker_socket = true\n--- got ---\n%s", stderr)
	}
}

// TestGen_NoDockerCLI_NoWarn asserts the warning does not fire when the
// docker-cli plugin is absent, even without docker_socket.
//
//nolint:paralleltest // runGenForWarn uses t.Setenv + t.Chdir
func TestGen_NoDockerCLI_NoWarn(t *testing.T) {
	// No t.Parallel(): t.Setenv blocks parallel execution.
	stderr := runGenForWarn(t, minimalWorkspaceTOML)
	if strings.Contains(stderr, dockerCLIWarnSubstr) {
		t.Errorf("docker_socket warning should not fire without docker-cli\n--- got ---\n%s", stderr)
	}
}

// passwordSudoWorkspaceTOML selects password sudo so gen wires the compose
// secret and (when .env.local is absent) warns.
//
//nolint:gosec // G101 false positive: a cocoon.toml fixture, not a credential.
const passwordSudoWorkspaceTOML = `[workspace]
mount_root = "."
devcontainer = false

[container]
service_name = "demo"
username = "alice"
image = "ubuntu"
image_version = "24.04"

[container.sudo]
mode = "password"

[plugins]
enable = []

[apt]
packages = []
`

const passwordSudoWarnSubstr = "password sudo is enabled"

// TestGen_PasswordSudoMissingSecret_Warns asserts gen flags password mode when
// .devcontainer/.env.local is absent (the container would not start without it).
//
//nolint:paralleltest // runGenForWarn uses t.Setenv + t.Chdir
func TestGen_PasswordSudoMissingSecret_Warns(t *testing.T) {
	// No t.Parallel(): t.Setenv blocks parallel execution.
	stderr := runGenForWarn(t, passwordSudoWorkspaceTOML)
	if !strings.Contains(stderr, passwordSudoWarnSubstr) {
		t.Errorf("expected password-sudo missing-secret warning on stderr\n--- got ---\n%s", stderr)
	}
}

// genPasswordSudoDir runs `cocoon gen` over passwordSudoWorkspaceTOML in an
// isolated tempdir and returns the work dir so callers can inspect generated
// files. preGitignore, when non-empty, seeds .devcontainer/.gitignore first.
func genPasswordSudoDir(t *testing.T, preGitignore string) string {
	t.Helper()
	work := t.TempDir()
	home := filepath.Join(work, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatalf("mkdir home: %v", err)
	}
	t.Setenv("HOME", home)
	pinEnglish(t)
	t.Chdir(work)
	if err := os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte(passwordSudoWorkspaceTOML), 0o600); err != nil {
		t.Fatalf("write cocoon.toml: %v", err)
	}
	if preGitignore != "" {
		if err := os.MkdirAll(filepath.Join(work, ".devcontainer"), 0o755); err != nil {
			t.Fatalf("mkdir .devcontainer: %v", err)
		}
		if err := os.WriteFile(filepath.Join(work, ".devcontainer", ".gitignore"), []byte(preGitignore), 0o644); err != nil { //nolint:gosec // test fixture
			t.Fatalf("seed .gitignore: %v", err)
		}
	}
	var stdout, stderr bytes.Buffer
	cmd := gencli.NewCommand(&stdout, &stderr)
	cmd.SetArgs(nil)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("gen: %v\nstderr:\n%s", err, stderr.String())
	}
	return work
}

// TestGen_PasswordSudoWritesGitignore pins that `cocoon gen` in password mode
// writes .devcontainer/.gitignore ignoring the .env.local secret.
//
//nolint:paralleltest // t.Setenv + t.Chdir
func TestGen_PasswordSudoWritesGitignore(t *testing.T) {
	work := genPasswordSudoDir(t, "")
	body, err := os.ReadFile(filepath.Join(work, ".devcontainer", ".gitignore"))
	if err != nil {
		t.Fatalf("read .gitignore: %v", err)
	}
	if !strings.Contains(string(body), ".env.local") {
		t.Errorf(".gitignore does not ignore .env.local:\n%s", body)
	}
}

// TestGenCheck_PasswordSudoBrokenGitignoreIsMissing pins that gen --check
// reads a .devcontainer/.gitignore that is a broken symbolic link as missing:
// a difference (exit 3), not a failure.
//
//nolint:paralleltest // t.Setenv + t.Chdir
func TestGenCheck_PasswordSudoBrokenGitignoreIsMissing(t *testing.T) {
	work := genPasswordSudoDir(t, "")
	gi := filepath.Join(work, ".devcontainer", ".gitignore")
	mustDo(t, os.Remove(gi))
	mustDo(t, os.Symlink("gone", gi))
	_, _, err := runGenArgs(t, "--check")
	if !errors.Is(err, clihelpers.ErrOutOfDate) || !strings.Contains(err.Error(), ".devcontainer/.gitignore (missing)") {
		t.Fatalf("err = %v, want an out-of-date error listing .devcontainer/.gitignore (missing)", err)
	}
}

// TestGen_PasswordSudoPreservesExistingGitignore pins that an existing
// user-managed .devcontainer/.gitignore keeps its rules — gen upserts the
// .env.local line rather than overwriting the file.
//
//nolint:paralleltest // t.Setenv + t.Chdir
func TestGen_PasswordSudoPreservesExistingGitignore(t *testing.T) {
	work := genPasswordSudoDir(t, "# user rules\n*.log\nscratch/\n")
	body, err := os.ReadFile(filepath.Join(work, ".devcontainer", ".gitignore"))
	if err != nil {
		t.Fatalf("read .gitignore: %v", err)
	}
	for _, want := range []string{"*.log", "scratch/", ".env.local"} {
		if !strings.Contains(string(body), want) {
			t.Errorf(".gitignore missing %q (user rules must be preserved):\n%s", want, body)
		}
	}
}

// TestGen_PasswordSudoEmptySecret_Warns asserts the warning also fires when
// .devcontainer/.env.local exists but is empty (size 0). manage.sh prepare stops the start in that case too, so gen
// surfaces it early — matching the "missing or empty" wording.
//
//nolint:paralleltest // runGenForWarn uses t.Setenv + t.Chdir
func TestGen_PasswordSudoEmptySecret_Warns(t *testing.T) {
	// No t.Parallel(): t.Setenv blocks parallel execution.
	stderr := runGenForWarn(t, passwordSudoWorkspaceTOML, "")
	if !strings.Contains(stderr, passwordSudoWarnSubstr) {
		t.Errorf("expected password-sudo warning for empty .env.local\n--- got ---\n%s", stderr)
	}
}

// TestGen_PasswordSudoWithSecret_NoWarn asserts the warning stays silent once
// .devcontainer/.env.local has content (size > 0). gen never reads that file's
// contents, so a non-empty file is trusted (manage.sh prepare rejects an unusable one).
//
//nolint:paralleltest // runGenForWarn uses t.Setenv + t.Chdir
func TestGen_PasswordSudoWithSecret_NoWarn(t *testing.T) {
	// No t.Parallel(): t.Setenv blocks parallel execution.
	stderr := runGenForWarn(t, passwordSudoWorkspaceTOML, "SUDO_PASSWORD=x\n")
	if strings.Contains(stderr, passwordSudoWarnSubstr) {
		t.Errorf("warning should be silent when .env.local has content\n--- got ---\n%s", stderr)
	}
}

// TestGen_MissingWorkspaceReturnsUsage covers the discovery-miss path
// when cocoon.toml is absent and no --config flag is given.
func TestGen_MissingWorkspaceReturnsUsage(t *testing.T) {
	// No t.Parallel(): t.Setenv blocks parallel execution.
	work := t.TempDir()
	home := filepath.Join(work, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatalf("mkdir home: %v", err)
	}
	t.Setenv("HOME", home)
	pinEnglish(t)
	t.Chdir(work)

	var stdout, stderr bytes.Buffer
	cmd := gencli.NewCommand(&stdout, &stderr)
	err := cmd.Execute()
	if err == nil {
		t.Fatalf("expected ErrUsage, got nil")
	}
	if !errors.Is(err, clihelpers.ErrUsage) {
		t.Errorf("expected ErrUsage, got %v", err)
	}
}

const lockedTestWorkspaceTOML = `[workspace]
mount_root = "."
devcontainer = false

[container]
service_name = "demo"
username = "alice"
image = "ubuntu"
image_version = "24.04"

[plugins]
enable = ["zig"]
`

// TestGen_LockedFailsOnUnlockedLatest pins the --locked reproducibility gate:
// an enabled plugin without a version that cocoon lock cannot freeze (zig has no
// [version.source.latest], so nothing is lockable and no lock is required) is a
// failure under --locked, and a warning (but success) without it. Both say to
// set a version, as running cocoon lock alone does not record it.
func TestGen_LockedFailsOnUnlockedLatest(t *testing.T) {
	work := t.TempDir()
	home := filepath.Join(work, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatalf("mkdir home: %v", err)
	}
	t.Setenv("HOME", home)
	pinEnglish(t)
	t.Chdir(work)
	if err := os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte(lockedTestWorkspaceTOML), 0o600); err != nil {
		t.Fatalf("write cocoon.toml: %v", err)
	}

	// --locked: zig is on "latest" with no cocoon.lock entry → failure naming it.
	var stdout, stderr bytes.Buffer
	cmd := gencli.NewCommand(&stdout, &stderr)
	cmd.SetArgs([]string{"--locked"})
	if err := cmd.Execute(); !errors.Is(err, clihelpers.ErrFailure) {
		t.Fatalf("gen --locked err = %v, want ErrFailure", err)
	} else if !strings.Contains(err.Error(), "zig") || !strings.Contains(err.Error(), "set a version in [plugins].enable") {
		t.Errorf("err should name the unlocked plugin and say to set its version: %v", err)
	}

	// Default gen: warns but succeeds.
	stdout.Reset()
	stderr.Reset()
	cmd = gencli.NewCommand(&stdout, &stderr)
	cmd.SetArgs(nil)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("gen (default) should succeed: %v\nstderr: %s", err, stderr.String())
	}
	out := stdout.String() + stderr.String()
	if !strings.Contains(out, `set a version in [plugins].enable ("zig=<version>")`) || strings.Contains(out, "Run `cocoon lock` to record") {
		t.Errorf("gen should warn to set zig's version, not only to run cocoon lock;\nstdout:\n%s\nstderr:\n%s", stdout.String(), stderr.String())
	}
}

// TestGen_UnlockedWarningPerKind pins that without a lock, each plugin without
// a version gets the warning of its kind: go, which cocoon lock records, says to
// run cocoon lock; aws-cli, which it skips, says to set a version. The lockable
// ones come first whatever the enable order.
func TestGen_UnlockedWarningPerKind(t *testing.T) {
	work := t.TempDir()
	t.Setenv("HOME", filepath.Join(work, "home"))
	pinEnglish(t)
	t.Chdir(work)
	ws := strings.Replace(lockedTestWorkspaceTOML, `enable = ["zig"]`, `enable = ["aws-cli", "go"]`, 1)
	if err := os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte(ws), 0o600); err != nil {
		t.Fatalf("write cocoon.toml: %v", err)
	}
	var stdout, stderr bytes.Buffer
	cmd := gencli.NewCommand(&stdout, &stderr)
	cmd.SetArgs(nil)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("gen: %v\nstderr:\n%s", err, stderr.String())
	}
	var warnings []string
	for line := range strings.Lines(stdout.String() + stderr.String()) {
		if strings.HasPrefix(line, "WARNING: plugin ") {
			warnings = append(warnings, line)
		}
	}
	if len(warnings) != 2 {
		t.Fatalf("want 2 plugin warnings, got %d:\n%s", len(warnings), strings.Join(warnings, ""))
	}
	if !strings.Contains(warnings[0], `"go"`) || !strings.Contains(warnings[0], "Run `cocoon lock` to record one") {
		t.Errorf("first warning should tell go to run cocoon lock: %s", warnings[0])
	}
	if !strings.Contains(warnings[1], `"aws-cli"`) || !strings.Contains(warnings[1], `set a version in [plugins].enable ("aws-cli=<version>")`) {
		t.Errorf("second warning should tell aws-cli to set a version: %s", warnings[1])
	}
}

// TestGen_PinnedSourcelessPasses pins that doing what the warning says clears
// it: aws-cli pinned, with the lock cocoon lock writes for the pin, passes
// gen --locked, and gen warns no more.
func TestGen_PinnedSourcelessPasses(t *testing.T) {
	work := t.TempDir()
	t.Setenv("HOME", filepath.Join(work, "home"))
	pinEnglish(t)
	t.Chdir(work)
	ws := strings.Replace(lockedTestWorkspaceTOML, `enable = ["zig"]`, `enable = ["aws-cli=2.17.0"]`, 1)
	if err := os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte(ws), 0o600); err != nil {
		t.Fatalf("write cocoon.toml: %v", err)
	}
	hash := lockfile.ComputeInputsHash(map[string]string{"aws-cli": "=2.17.0"})
	lock := "lock_version = 1\ninputs_hash = '" + hash + "'\n\n[[plugins]]\nid = 'aws-cli'\nrequested = '=2.17.0'\nversion = '2.17.0'\n"
	if err := os.WriteFile(filepath.Join(work, "cocoon.lock"), []byte(lock), 0o600); err != nil {
		t.Fatalf("write cocoon.lock: %v", err)
	}
	for _, args := range [][]string{{"--locked"}, nil} {
		var stdout, stderr bytes.Buffer
		cmd := gencli.NewCommand(&stdout, &stderr)
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil {
			t.Fatalf("gen %v: %v\nstderr:\n%s", args, err, stderr.String())
		}
		if out := stdout.String() + stderr.String(); strings.Contains(out, "WARNING: plugin") {
			t.Errorf("gen %v should not warn:\n%s", args, out)
		}
	}
}

// TestGen_LockedMessageUsesCustomLockName pins that the unlocked-latest error
// and warning name the configured [lockfile].name, not the default basename, so
// they point a user with a renamed lock file at the right file.
func TestGen_LockedMessageUsesCustomLockName(t *testing.T) {
	work := t.TempDir()
	home := filepath.Join(work, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatalf("mkdir home: %v", err)
	}
	t.Setenv("HOME", home)
	pinEnglish(t)
	t.Chdir(work)
	ws := lockedTestWorkspaceTOML + "\n[lockfile]\nname = \"deps.lock\"\n"
	if err := os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte(ws), 0o600); err != nil {
		t.Fatalf("write cocoon.toml: %v", err)
	}

	// --locked error names deps.lock, never the default cocoon.lock.
	var stdout, stderr bytes.Buffer
	cmd := gencli.NewCommand(&stdout, &stderr)
	cmd.SetArgs([]string{"--locked"})
	err := cmd.Execute()
	if !errors.Is(err, clihelpers.ErrFailure) {
		t.Fatalf("gen --locked err = %v, want ErrFailure", err)
	}
	if !strings.Contains(err.Error(), "deps.lock") || strings.Contains(err.Error(), "cocoon.lock") {
		t.Errorf("error should name deps.lock and not cocoon.lock: %v", err)
	}

	// Default gen warning also names deps.lock.
	stdout.Reset()
	stderr.Reset()
	cmd = gencli.NewCommand(&stdout, &stderr)
	cmd.SetArgs(nil)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("gen (default) should succeed: %v\nstderr: %s", err, stderr.String())
	}
	if out := stdout.String() + stderr.String(); !strings.Contains(out, "deps.lock") {
		t.Errorf("warning should name deps.lock;\nout:\n%s", out)
	}
}

// TestGen_PinChecksumNoticeFollowsDeclaredArches runs `cocoon gen` on an
// amd64-only project plugin pinned through cocoon.lock whose checksum `cocoon
// lock` cannot record and that declares upstream_checksum = true: without a
// checksum it gets an info note naming amd64 only and no unverified-download
// warning; with checksum_amd64 set, nothing.
func TestGen_PinChecksumNoticeFollowsDeclaredArches(t *testing.T) {
	const (
		id         = "upstreamed"
		pin        = "1.2.3"
		infoAmd64  = "when building for amd64 the install step verifies the download against the checksum the upstream publishes"
		unverified = "WITHOUT verification"
		pluginTOML = "[metadata]\nname = \"U\"\ndescription = \"d\"\nurl = \"https://example.com\"\narches = [\"amd64\"]\n" +
			"[install]\nrequires_root = false\ndefault_method = \"archive\"\n[install.methods.archive]\ndescription = \"a\"\n" +
			"[version]\nversion_capable = true\nupstream_checksum = true\n"
	)
	cases := []struct {
		name, options string
		want, notWant []string
	}{
		{
			"checksum_amd64_set", "\n[plugins.options]\n" + id + " = { checksum_amd64 = \"" + strings.Repeat("a", 64) + "\" }\n",
			nil,
			[]string{"INFO: '" + id + "'", unverified},
		},
		{"no_checksum", "", []string{"INFO: '" + id + "'", infoAmd64}, []string{unverified, "arm64"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// No t.Parallel(): t.Setenv/t.Chdir block parallel execution.
			work := t.TempDir()
			home := filepath.Join(work, "home")
			if err := os.MkdirAll(home, 0o755); err != nil {
				t.Fatalf("mkdir home: %v", err)
			}
			t.Setenv("HOME", home)
			pinEnglish(t)
			t.Chdir(work)
			pluginDir := filepath.Join(work, ".cocoon", "plugins", id)
			if err := os.MkdirAll(pluginDir, 0o755); err != nil {
				t.Fatalf("mkdir plugin: %v", err)
			}
			for name, body := range map[string]string{"plugin.toml": pluginTOML, "install.archive.sh": "#!/usr/bin/env bash\n"} {
				if err := os.WriteFile(filepath.Join(pluginDir, name), []byte(body), 0o600); err != nil {
					t.Fatalf("write %s: %v", name, err)
				}
			}

			ws := strings.ReplaceAll(minimalWorkspaceTOML, "enable = []", `enable = ["`+id+"="+pin+`"]`) + tc.options
			if err := os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte(ws), 0o600); err != nil {
				t.Fatalf("write cocoon.toml: %v", err)
			}
			hash := lockfile.ComputeInputsHash(map[string]string{id: "=" + pin})
			lock := "lock_version = 1\ninputs_hash = '" + hash + "'\n\n[[plugins]]\nid = '" + id + "'\nrequested = '=" + pin +
				"'\nversion = '" + pin + "'\n"
			if err := os.WriteFile(filepath.Join(work, "cocoon.lock"), []byte(lock), 0o600); err != nil {
				t.Fatalf("write cocoon.lock: %v", err)
			}

			var stdout, stderr bytes.Buffer
			cmd := gencli.NewCommand(&stdout, &stderr)
			cmd.SetArgs(nil)
			if err := cmd.Execute(); err != nil {
				t.Fatalf("gen: %v\nstderr:\n%s", err, stderr.String())
			}
			out := stdout.String() + stderr.String()
			for _, w := range tc.want {
				if !strings.Contains(out, w) {
					t.Errorf("output missing %q\n--- got ---\n%s", w, out)
				}
			}
			for _, w := range tc.notWant {
				if strings.Contains(out, w) {
					t.Errorf("output must not contain %q\n--- got ---\n%s", w, out)
				}
			}
		})
	}
}

// TestGen_SharedChecksum runs `cocoon gen` on plugins declaring
// shared_checksum = true. android-sdk, without a lock, with one hand-typed checksum
// gets no warning and the value on both CHECKSUM_* halves; with none it keeps
// the unverified-download warning, naming cocoon lock --download; two different values stop gen with their
// location, also on nerd-fonts, whose checksum cocoon lock resolves.
func TestGen_SharedChecksum(t *testing.T) {
	const sdkPin = "13114758"
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	cases := []struct {
		name, id, pin, options string
		wantErr                string // "" = gen succeeds
		want, notWant          []string
	}{
		{
			name: "android-sdk/amd64_only", id: "android-sdk", pin: sdkPin,
			options: "android-sdk = { checksum_amd64 = \"" + a + "\" }",
			want:    []string{`CHECKSUM_AMD64="` + a + `" CHECKSUM_ARM64="` + a + `"`},
			notWant: []string{"WARNING:"},
		},
		{
			name: "android-sdk/arm64_only", id: "android-sdk", pin: sdkPin,
			options: "android-sdk = { checksum_arm64 = \"" + b + "\" }",
			want:    []string{`CHECKSUM_AMD64="` + b + `" CHECKSUM_ARM64="` + b + `"`},
			notWant: []string{"WARNING:"},
		},
		{
			name: "android-sdk/none", id: "android-sdk", pin: sdkPin,
			want: []string{"WARNING: 'android-sdk'", "amd64/arm64", "Run `cocoon lock --download`", `CHECKSUM_AMD64="" CHECKSUM_ARM64=""`},
		},
		{
			name: "android-sdk/differ", id: "android-sdk", pin: sdkPin,
			options: "android-sdk = { checksum_amd64 = \"" + a + "\", checksum_arm64 = \"" + b + "\" }",
			wantErr: "plugins.options.android-sdk.checksum_arm64: plugin \"android-sdk\" downloads the same file",
		},
		{
			name: "nerd-fonts/differ_hand_typed", id: "nerd-fonts", pin: "3.5.1",
			options: "nerd-fonts = { checksum_amd64 = \"" + a + "\", checksum_arm64 = \"" + b + "\" }",
			wantErr: "plugins.options.nerd-fonts.checksum_arm64: plugin \"nerd-fonts\" downloads the same file",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// No t.Parallel(): t.Setenv/t.Chdir block parallel execution.
			work := t.TempDir()
			home := filepath.Join(work, "home")
			if err := os.MkdirAll(home, 0o755); err != nil {
				t.Fatalf("mkdir home: %v", err)
			}
			t.Setenv("HOME", home)
			pinEnglish(t)
			t.Chdir(work)

			ws := strings.ReplaceAll(minimalWorkspaceTOML, "enable = []", `enable = ["`+tc.id+"="+tc.pin+`"]`)
			if tc.options != "" {
				ws += "\n[plugins.options]\n" + tc.options + "\n"
			}
			if err := os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte(ws), 0o600); err != nil {
				t.Fatalf("write cocoon.toml: %v", err)
			}

			var stdout, stderr bytes.Buffer
			cmd := gencli.NewCommand(&stdout, &stderr)
			cmd.SetArgs(nil)
			err := cmd.Execute()
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want it to contain %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("gen: %v\nstderr:\n%s", err, stderr.String())
			}
			dockerfile, rerr := os.ReadFile(filepath.Join(work, ".devcontainer", "Dockerfile"))
			if rerr != nil {
				t.Fatalf("read Dockerfile: %v", rerr)
			}
			out := stdout.String() + stderr.String() + string(dockerfile)
			for _, w := range tc.want {
				if !strings.Contains(out, w) {
					t.Errorf("output missing %q\n--- got ---\n%s", w, stdout.String()+stderr.String())
				}
			}
			for _, w := range tc.notWant {
				if strings.Contains(stdout.String()+stderr.String(), w) {
					t.Errorf("output must not contain %q\n--- got ---\n%s", w, stdout.String()+stderr.String())
				}
			}
		})
	}
}

// skelDirWorkspaceTOML seeds ~/.config/gh from a skel directory and also
// shares ~/.config/gh/hosts.yml from the host.
const skelDirWorkspaceTOML = minimalWorkspaceTOML + `
[[container.skel]]
source = "s/gh"
target = ".config/gh"

[home_files]
files = [".config/gh/hosts.yml"]
`

// TestGen_OutputReadsSkelSourceFromBuildContext pins that gen looks for a
// skel source's files in the build context, which --output moves away from
// the project root: the overlap is refused only when the output
// directory holds the file.
func TestGen_OutputReadsSkelSourceFromBuildContext(t *testing.T) {
	cases := []struct {
		name    string
		fileIn  string // "out" or "config"
		wantLoc string // the entry the refusal names
	}{
		{name: "file-in-output-dir", fileIn: "out", wantLoc: "home_files.files.0"},
		// The image build reads the source from the build context, the
		// output directory, so one only beside the config file is not there.
		{name: "file-only-beside-config", fileIn: "config", wantLoc: "container.skel.0.source"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// No t.Parallel(): t.Setenv blocks parallel execution.
			work := t.TempDir()
			home := filepath.Join(work, "home")
			outDir := filepath.Join(work, "out")
			for _, d := range []string{home, outDir} {
				if err := os.MkdirAll(d, 0o755); err != nil {
					t.Fatalf("mkdir %s: %v", d, err)
				}
			}
			t.Setenv("HOME", home)
			pinEnglish(t)
			wsPath := filepath.Join(work, "cocoon.toml")
			if err := os.WriteFile(wsPath, []byte(skelDirWorkspaceTOML), 0o600); err != nil {
				t.Fatalf("write config: %v", err)
			}
			src := filepath.Join(work, "s", "gh")
			if tc.fileIn == "out" {
				src = filepath.Join(outDir, "s", "gh")
			}
			if err := os.MkdirAll(src, 0o755); err != nil {
				t.Fatalf("mkdir skel source: %v", err)
			}
			if err := os.WriteFile(filepath.Join(src, "hosts.yml"), nil, 0o600); err != nil {
				t.Fatalf("write skel file: %v", err)
			}

			var stdout, stderr bytes.Buffer
			cmd := gencli.NewCommand(&stdout, &stderr)
			cmd.SetArgs([]string{"--config", wsPath, "--output", outDir})
			err := cmd.Execute()
			if !errors.Is(err, clihelpers.ErrFailure) {
				t.Fatalf("gen err = %v, want ErrFailure", err)
			}
			if !strings.Contains(err.Error(), tc.wantLoc) {
				t.Errorf("gen err = %v, want it to name %s", err, tc.wantLoc)
			}
			if _, statErr := os.Stat(filepath.Join(outDir, ".devcontainer")); !errors.Is(statErr, os.ErrNotExist) {
				t.Errorf("gen wrote .devcontainer/ before failing: %v", statErr)
			}
		})
	}
}

// TestGen_RejectsVolumeOutsideHome pins that a [volumes] value not below the
// home, or inside a volume of cocoon's or of an enabled plugin, stops gen and
// gen workspace (which loads the same config) before any file is written,
// naming the entry and the value.
func TestGen_RejectsVolumeOutsideHome(t *testing.T) {
	cases := []struct{ name, value, enable, want string }{
		{name: "home", value: "/home/${USERNAME}", want: "volumes.data: /home/${USERNAME} is not below the home /home/alice"},
		{name: "outside", value: "/var/lib/docker", want: "volumes.data: /var/lib/docker is not below the home /home/alice"},
		{name: "inside-local", value: "/home/${USERNAME}/.local/share", want: "volumes.data: /home/${USERNAME}/.local/share is inside ~/.local, a volume of cocoon's"},
		{name: "inside-plugin", value: "/home/${USERNAME}/.bun/install/cache", enable: `"bun"`, want: "volumes.data: /home/${USERNAME}/.bun/install/cache is inside ~/.bun, the volume of plugin"},
	}
	for _, args := range [][]string{nil, {"workspace"}} {
		for _, tc := range cases {
			t.Run(strings.Join(append([]string{"gen"}, args...), " ")+"/"+tc.name, func(t *testing.T) {
				work := t.TempDir()
				home := filepath.Join(work, "home")
				if err := os.MkdirAll(home, 0o755); err != nil {
					t.Fatalf("mkdir home: %v", err)
				}
				t.Setenv("HOME", home)
				pinEnglish(t)
				t.Chdir(work)

				bad := strings.Replace(minimalWorkspaceTOML, "enable = []", "enable = ["+tc.enable+"]", 1) + "\n[volumes]\ndata = \"" + tc.value + "\"\n"
				if err := os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte(bad), 0o600); err != nil {
					t.Fatalf("write cocoon.toml: %v", err)
				}

				var stdout, stderr bytes.Buffer
				cmd := gencli.NewCommand(&stdout, &stderr)
				cmd.SetArgs(args)
				err := cmd.Execute()
				if !errors.Is(err, clihelpers.ErrFailure) {
					t.Fatalf("expected ErrFailure, got %v", err)
				}
				if !strings.Contains(err.Error(), tc.want) {
					t.Errorf("error does not name the entry, value and home: %q", err.Error())
				}
				entries, readErr := os.ReadDir(work)
				if readErr != nil {
					t.Fatalf("read work dir: %v", readErr)
				}
				for _, e := range entries {
					if e.Name() != "home" && e.Name() != "cocoon.toml" {
						t.Errorf("%s written despite the error", e.Name())
					}
				}
			})
		}
	}
}

// TestGen_RejectsHomeFileInCocoonDir pins that gen stops on a [home_files]
// entry inside ~/.cocoon, in any letter case, with the config error, before it
// writes anything: neither .devcontainer/ nor ~/.cocoon/certs, and a
// certificate already there stays. The whole error is compared, so a check in
// gen's host checks (which names no config key) fails it too.
func TestGen_RejectsHomeFileInCocoonDir(t *testing.T) {
	msgs := map[string]map[string]string{
		".cocoon/certs": {
			"en": "~/.cocoon/certs is inside ~/.cocoon, where cocoon keeps its own files on the host (your plugins in ~/.cocoon/plugins, the certificates of [certificates] in ~/.cocoon/certs): `cocoon gen` would put a file among them. Choose a file outside ~/.cocoon, or use [[mounts]] to put a host file at that place in the container",
			"ja": "~/.cocoon/certs は ~/.cocoon の中にあります。~/.cocoon はホストで cocoon が自分のファイル（~/.cocoon/plugins の自作プラグイン、[certificates] の ~/.cocoon/certs の証明書）を置く場所で、`cocoon gen` がその中にファイルを作ってしまいます。~/.cocoon の外のファイルにするか、コンテナのその場所にホストのファイルを置くなら [[mounts]] を使ってください",
		},
		".Cocoon/certs": {
			"en": "~/.Cocoon/certs differs from ~/.cocoon or a path inside it only in letter case: on a host whose file system ignores case (the macOS default) it is that path, where cocoon keeps its own files (your plugins in ~/.cocoon/plugins, the certificates of [certificates] in ~/.cocoon/certs), and `cocoon gen` would put a file there. Choose a file outside ~/.cocoon (another letter case does not take it outside), or use [[mounts]] to put a host file at that place in the container",
			"ja": "~/.Cocoon/certs は、~/.cocoon かその中のパスと大文字・小文字だけが違います。大文字と小文字を区別しないファイルシステム（macOS の既定）のホストでは同じ場所になり、そこは cocoon が自分のファイル（~/.cocoon/plugins の自作プラグイン、[certificates] の ~/.cocoon/certs の証明書）を置く場所なので、`cocoon gen` がそこにファイルを作ってしまいます。~/.cocoon の外のファイルにするか（大文字・小文字を変えても ~/.cocoon の外にはなりません）、コンテナのその場所にホストのファイルを置くなら [[mounts]] を使ってください",
		},
	}
	for entry, byLang := range msgs {
		extra := "\n[home_files]\nfiles = [\"" + entry + "\"]\n\n[certificates]\nenable = true\n"
		for _, lang := range []string{"en", "ja"} {
			for _, withCert := range []bool{false, true} {
				name := entry + "/" + lang + "/empty-home"
				if withCert {
					name = entry + "/" + lang + "/with-cert"
				}
				t.Run(name, func(t *testing.T) {
					work := t.TempDir()
					home := filepath.Join(work, "home")
					certs := filepath.Join(home, ".cocoon", "certs")
					if err := os.MkdirAll(home, 0o755); err != nil {
						t.Fatalf("mkdir home: %v", err)
					}
					if withCert {
						if err := os.MkdirAll(certs, 0o700); err != nil {
							t.Fatalf("mkdir certs: %v", err)
						}
						if err := os.WriteFile(filepath.Join(certs, "corp.crt"), []byte("cert"), 0o600); err != nil {
							t.Fatalf("write corp.crt: %v", err)
						}
					}
					t.Setenv("HOME", home)
					pinEnglish(t)
					t.Setenv("COCOON_LANG", lang)
					t.Chdir(work)
					if err := os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte(minimalWorkspaceTOML+extra), 0o600); err != nil {
						t.Fatalf("write cocoon.toml: %v", err)
					}

					var stdout, stderr bytes.Buffer
					cmd := gencli.NewCommand(&stdout, &stderr)
					cmd.SetArgs(nil)
					err := cmd.Execute()
					if !errors.Is(err, clihelpers.ErrFailure) {
						t.Fatalf("expected ErrFailure, got %v", err)
					}
					want := filepath.Join(work, "cocoon.toml") + ": home_files.files.0: " + byLang[lang]
					var loc i18n.Localizer
					if !errors.As(err, &loc) {
						t.Fatalf("error %v is not an i18n.Localizer", err)
					}
					if got := loc.Localize(i18n.New(i18n.Lang(lang))); got != want {
						t.Errorf("error = %q, want %q", got, want)
					}
					entries, readErr := os.ReadDir(work)
					if readErr != nil {
						t.Fatalf("read work dir: %v", readErr)
					}
					for _, e := range entries {
						if e.Name() != "home" && e.Name() != "cocoon.toml" {
							t.Errorf("%s written despite the error", e.Name())
						}
					}
					if !withCert {
						for _, dir := range []string{".cocoon", ".Cocoon"} {
							if _, statErr := os.Lstat(filepath.Join(home, dir)); !os.IsNotExist(statErr) {
								t.Errorf("~/%s made despite the error (lstat err = %v)", dir, statErr)
							}
						}
						return
					}
					got, readCertErr := os.ReadFile(filepath.Join(certs, "corp.crt"))
					if readCertErr != nil || string(got) != "cert" {
						t.Errorf("corp.crt = %q, %v; want it kept", got, readCertErr)
					}
				})
			}
		}
	}
}

// TestGen_RejectsMountOverlap pins that two mounts at one place, or a mount at
// a place cocoon keeps, stop gen and gen workspace (which never renders the
// compose file) with one error, before any file is written.
func TestGen_RejectsMountOverlap(t *testing.T) {
	cases := []struct{ name, extra, want string }{
		{
			name:  "mounts-reserved",
			extra: "\n[[mounts]]\nsource = \"./x\"\ntarget = \"/home/${USERNAME}/.local\"\n",
			want:  "mounts.0.target: /home/alice/.local is a place cocoon mounts itself",
		},
		{
			name:  "home_files-mounts",
			extra: "\n[home_files]\nfiles = [\".gitconfig\"]\n\n[[mounts]]\nsource = \"./x\"\ntarget = \"/home/${USERNAME}/.gitconfig\"\n",
			want:  "home_files.files.0: /home/alice/.gitconfig is also mounted by mounts.0.target. Docker Compose keeps one mount per place and silently drops the other: remove one of the two entries",
		},
		{
			name:  "volumes-workspace",
			extra: "\n[volumes]\ndata = \"/home/${USERNAME}/workspace/demo\"\n",
			want:  "volumes.data: /home/alice/workspace/demo is also mounted by workspace.dir. Docker Compose keeps one mount per place and silently drops the other: remove one of the two entries",
		},
	}
	for _, args := range [][]string{nil, {"workspace"}} {
		for _, tc := range cases {
			t.Run(strings.Join(append([]string{"gen"}, args...), " ")+"/"+tc.name, func(t *testing.T) {
				work := t.TempDir()
				home := filepath.Join(work, "home")
				if err := os.MkdirAll(home, 0o755); err != nil {
					t.Fatalf("mkdir home: %v", err)
				}
				t.Setenv("HOME", home)
				pinEnglish(t)
				t.Chdir(work)
				if err := os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte(minimalWorkspaceTOML+tc.extra), 0o600); err != nil {
					t.Fatalf("write cocoon.toml: %v", err)
				}

				var stdout, stderr bytes.Buffer
				cmd := gencli.NewCommand(&stdout, &stderr)
				cmd.SetArgs(args)
				err := cmd.Execute()
				if !errors.Is(err, clihelpers.ErrFailure) {
					t.Fatalf("expected ErrFailure, got %v", err)
				}
				if !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "more)") {
					t.Errorf("error = %q, want only %q", err.Error(), tc.want)
				}
				entries, readErr := os.ReadDir(work)
				if readErr != nil {
					t.Fatalf("read work dir: %v", readErr)
				}
				for _, e := range entries {
					if e.Name() != "home" && e.Name() != "cocoon.toml" {
						t.Errorf("%s written despite the error", e.Name())
					}
				}
			})
		}
	}
}

// TestGen_RejectsVolumeNameClash pins that two volumes with one key or Docker
// name stop gen and gen workspace (which never renders the compose file) with
// one error, before any file is written.
func TestGen_RejectsVolumeNameClash(t *testing.T) {
	cases := []struct{ name, extra, want string }{
		{
			name:  "volumes-key-local",
			extra: "\n[volumes]\nlocal = \"/home/${USERNAME}/.x\"\n",
			want:  `volumes.local: the volume key "local" is also used by cocoon (~/.local)`,
		},
		{
			name:  "docker-name",
			extra: "\n[volumes]\nx_y = \"/home/${USERNAME}/.y\"\n\n[services.demo_x]\nimage = \"busybox\"\nvolumes = { y = \"/var/lib/y\" }\n",
			want:  `services.demo_x.volumes.y: the Docker volume "${COMPOSE_PROJECT_NAME}_demo_x_y" is also the volume of volumes.x_y`,
		},
	}
	// gen workspace needs a folder; minimalWorkspaceTOML has none.
	for _, args := range [][]string{nil, {"workspace", "--folder", "."}} {
		for _, tc := range cases {
			t.Run(strings.Join(append([]string{"gen"}, args...), " ")+"/"+tc.name, func(t *testing.T) {
				work := t.TempDir()
				home := filepath.Join(work, "home")
				if err := os.MkdirAll(home, 0o755); err != nil {
					t.Fatalf("mkdir home: %v", err)
				}
				t.Setenv("HOME", home)
				pinEnglish(t)
				t.Chdir(work)
				if err := os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte(minimalWorkspaceTOML+tc.extra), 0o600); err != nil {
					t.Fatalf("write cocoon.toml: %v", err)
				}

				var stdout, stderr bytes.Buffer
				cmd := gencli.NewCommand(&stdout, &stderr)
				cmd.SetArgs(args)
				err := cmd.Execute()
				if !errors.Is(err, clihelpers.ErrFailure) {
					t.Fatalf("expected ErrFailure, got %v", err)
				}
				if !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "more)") {
					t.Errorf("error = %q, want only %q", err.Error(), tc.want)
				}
				entries, readErr := os.ReadDir(work)
				if readErr != nil {
					t.Fatalf("read work dir: %v", readErr)
				}
				for _, e := range entries {
					if e.Name() != "home" && e.Name() != "cocoon.toml" {
						t.Errorf("%s written despite the error", e.Name())
					}
				}
			})
		}
	}
}

// TestGen_WarnsSkelInVolume pins that a skel file in a [volumes] dir is a
// warning on stderr, and gen still writes the files.
func TestGen_WarnsSkelInVolume(t *testing.T) {
	work := t.TempDir()
	home := filepath.Join(work, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatalf("mkdir home: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(work, "skel"), 0o755); err != nil {
		t.Fatalf("mkdir skel: %v", err)
	}
	if err := os.WriteFile(filepath.Join(work, "skel", "a"), []byte("one\n"), 0o600); err != nil {
		t.Fatalf("write skel: %v", err)
	}
	t.Setenv("HOME", home)
	pinEnglish(t)
	t.Chdir(work)

	toml := minimalWorkspaceTOML + "\n[[container.skel]]\nsource = \"skel/a\"\ntarget = \".my-tool/a\"\n\n[volumes]\ntool = \"/home/${USERNAME}/.my-tool\"\n"
	if err := os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte(toml), 0o600); err != nil {
		t.Fatalf("write cocoon.toml: %v", err)
	}

	var stdout, stderr bytes.Buffer
	cmd := gencli.NewCommand(&stdout, &stderr)
	cmd.SetArgs(nil)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("gen: %v\nstderr: %s", err, stderr.String())
	}
	want := "the named volume of config volume 'tool' (/home/alice/.my-tool) holds what [[container.skel]][0] seeds at ~/.my-tool/a"
	if !strings.Contains(stderr.String(), want) {
		t.Errorf("stderr = %q, want it to contain %q", stderr.String(), want)
	}
	if _, statErr := os.Stat(filepath.Join(work, ".devcontainer", "docker-compose.yml")); statErr != nil {
		t.Errorf("docker-compose.yml not written: %v", statErr)
	}
}

// TestGen_StopsAtHomeWithTrailingSlash pins that gen and gen --check, run below
// a $HOME written with a trailing "/", stop at $HOME and say no config file was
// found, instead of reading the one above $HOME and writing beside it.
func TestGen_StopsAtHomeWithTrailingSlash(t *testing.T) {
	for _, args := range [][]string{{"--check"}, {}} {
		t.Run(strings.Join(append([]string{"gen"}, args...), " "), func(t *testing.T) {
			base := t.TempDir()
			cwd := filepath.Join(base, "home", "x")
			if err := os.MkdirAll(cwd, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(base, "cocoon.toml"), []byte(minimalWorkspaceTOML), 0o600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("HOME", filepath.Join(base, "home")+string(filepath.Separator))
			pinEnglish(t)
			t.Chdir(cwd)
			_, _, err := runGenArgs(t, args...)
			if !errors.Is(err, clihelpers.ErrUsage) {
				t.Fatalf("err = %v, want ErrUsage", err)
			}
			if want := "no cocoon.toml found in " + cwd + " "; !strings.Contains(err.Error(), want) {
				t.Errorf("err = %q, want it to contain %q", err.Error(), want)
			}
			if _, err := os.Stat(filepath.Join(base, ".devcontainer")); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("%s/.devcontainer: stat err = %v, want it absent", base, err)
			}
		})
	}
}
