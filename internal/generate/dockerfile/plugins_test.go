package dockerfile //nolint:testpackage // exercises unexported generatePluginInstalls / userDirsBlockTmpl directly.

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/fsx"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/i18n"
	"github.com/sukekyo26/cocoon/internal/plugin"
	"github.com/sukekyo26/cocoon/internal/warn"
)

// errFS is a minimal fs.FS that fails every Open with the configured
// error. fs.Stat falls back to opening the file when the underlying FS
// does not implement StatFS, so this is enough to exercise non-ENOENT
// error propagation in fileExistsInFS without needing a real
// permission-denied fixture (hard to set up portably in CI).
type errFS struct{ err error }

func (e errFS) Open(string) (fs.File, error) { return nil, e.err }

// TestGeneratePluginInstalls_NoRedundantUserToggle pins down the CODE-02 fix:
// when the user-dirs mkdir block and a root-requiring plugin install run
// back-to-back, we must not emit `USER ${USERNAME}` followed immediately by
// `USER root`. The block stays in `USER root` until non-root work begins.
func TestGeneratePluginInstalls_NoRedundantUserToggle(t *testing.T) {
	t.Parallel()

	plugins := map[string]*plugin.Plugin{
		"needs-root": {
			Metadata: plugin.Metadata{Name: "Needs Root"},
			Install: plugin.Install{
				RequiresRoot: true,
			},
		},
	}
	enabled := []string{"needs-root"}
	pluginsDir := t.TempDir()
	seedPluginInstall(t, pluginsDir, "needs-root")

	out, _, err := generatePluginInstalls(
		plugins, enabled, os.DirFS(pluginsDir),
		[]string{"/home/${USERNAME}/.cache/needs-root"},
		map[string]config.PluginVersionOverride{},
		nil,
		shellEnv{rcFileAbs: "/home/${USERNAME}/.bashrc", rcSyntax: "posix", loginShell: "bash"},
	)
	if err != nil {
		t.Fatalf("generatePluginInstalls: %v", err)
	}

	if strings.Contains(out, "USER ${USERNAME}\nUSER root") {
		t.Errorf("output contains a redundant USER ${USERNAME} -> USER root toggle pair:\n%s", out)
	}
	if !strings.Contains(out, "USER ${USERNAME}") {
		t.Errorf("output missing the closing USER ${USERNAME} switch:\n%s", out)
	}
	if !strings.Contains(out, "# Prepare mount point directories and their parents with correct ownership") {
		t.Errorf("output missing user-dirs block:\n%s", out)
	}
	if !strings.Contains(out, "# Install Needs Root") {
		t.Errorf("output missing root-bucket install snippet:\n%s", out)
	}
}

// TestGeneratePluginInstalls_ScriptsMatchMounts pins that the Dockerfile mounts
// exactly the scripts returned: the selected method and install_user.sh of
// each enabled plugin, each at the fixed target bash runs.
func TestGeneratePluginInstalls_ScriptsMatchMounts(t *testing.T) {
	t.Parallel()
	two := &plugin.Plugin{Install: plugin.Install{
		DefaultMethod: "binary",
		Methods:       map[string]plugin.InstallMethod{"binary": {}, "apt": {}},
	}}
	fsys := fstest.MapFS{
		"a/install.binary.sh": {Data: []byte("#!/bin/bash\necho a\n")},
		"a/install.apt.sh":    {Data: []byte("echo a-apt\n")},
		"a/install_user.sh":   {Data: []byte("echo a-user\n")},
		"a/extra.sh":          {Data: []byte("echo extra\n")},
		"b/install.binary.sh": {Data: []byte("echo b\n")},
		"b/install.apt.sh":    {Data: []byte("COCOON_PLUGIN_EOF\n")},
		"c/install.binary.sh": {Data: []byte("echo disabled\n")},
	}
	out, scripts, err := generatePluginInstalls(
		map[string]*plugin.Plugin{"a": two, "b": two, "c": two}, []string{"a", "b"}, fsys, nil,
		map[string]config.PluginVersionOverride{},
		map[string]string{"b": "apt"},
		shellEnv{rcFileAbs: "/r", rcSyntax: "posix", loginShell: "bash"},
	)
	if err != nil {
		t.Fatal(err)
	}
	want := []Script{
		{"a/install.binary.sh", "#!/bin/bash\n" + scriptMarker + "\necho a\n"},
		{"a/install_user.sh", scriptMarker + "\necho a-user\n"},
		{"b/install.apt.sh", scriptMarker + "\nCOCOON_PLUGIN_EOF\n"},
	}
	if !slices.Equal(scripts, want) {
		t.Errorf("scripts = %q, want %q", scripts, want)
	}
	for _, s := range want {
		mount := "--mount=type=bind,from=plugin-scripts,source=" + s.Path + ",target=/run/cocoon-install.sh \\\n"
		if n := strings.Count(out, mount); n != 1 {
			t.Errorf("%d mounts of %s, want 1:\n%s", n, s.Path, out)
		}
	}
	if n := strings.Count(out, " bash /run/cocoon-install.sh"); n != len(want) {
		t.Errorf("%d RUNs, want %d:\n%s", n, len(want), out)
	}
}

// TestGeneratePluginInstalls_RCAdd pins that a plugin script calling
// cocoon_rc_add, from any layer, runs with its definition in both the file
// gen writes and the inline heredoc, adding its line to the rc file once
// however often it runs, and that a script that does not call it is left as
// it was.
func TestGeneratePluginInstalls_RCAdd(t *testing.T) {
	t.Parallel()
	one := &plugin.Plugin{Install: plugin.Install{
		DefaultMethod: "binary",
		Methods:       map[string]plugin.InstallMethod{"binary": {}},
	}}
	const calls = "#!/bin/bash\nset -euo pipefail\ncocoon_rc_add 'export P=1'\n"
	const mentions = "# TODO: cocoon_rc_add a line\n:\n"
	fsys := fstest.MapFS{
		"p/install.binary.sh": {Data: []byte(calls)},
		"q/install.binary.sh": {Data: []byte(mentions)},
	}
	_, scripts, err := generatePluginInstalls(
		map[string]*plugin.Plugin{"p": one, "q": one}, []string{"p", "q"}, fsys, nil,
		map[string]config.PluginVersionOverride{}, map[string]string{},
		shellEnv{rcFileAbs: "/r", rcSyntax: "posix", loginShell: "bash"},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(scripts) != 2 || scripts[0].Path != "p/install.binary.sh" || scripts[1].Path != "q/install.binary.sh" {
		t.Fatalf("scripts = %q", scripts)
	}
	if want := scriptMarker + "\n" + mentions; scripts[1].Body != want {
		t.Errorf("script that only mentions cocoon_rc_add = %q, want %q", scripts[1].Body, want)
	}
	inline, err := scriptCopies(scripts, true)
	if err != nil {
		t.Fatal(err)
	}
	head := "COPY --chmod=755 <<'" + scriptHeredocDelim + "' /p/install.binary.sh\n"
	_, heredoc, ok := strings.Cut(inline, head)
	if !ok {
		t.Fatalf("no heredoc for p in:\n%s", inline)
	}
	heredoc, _, _ = strings.Cut(heredoc, "\n"+scriptHeredocDelim+"\n")
	for name, body := range map[string]string{"files": scripts[0].Body, "inline": heredoc + "\n"} {
		rc := filepath.Join(t.TempDir(), ".bashrc")
		for range 2 {
			cmd := exec.CommandContext(t.Context(), "bash", "-c", body)
			cmd.Env = append(os.Environ(), "RC_FILE="+rc)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%s: run p's script: %v\n%s", name, err, out)
			}
		}
		got, err := os.ReadFile(rc)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != "export P=1\n" {
			t.Errorf("%s: rc after two runs = %q, want the line once", name, got)
		}
	}
}

func seedPluginInstall(t *testing.T, pluginsDir, id string) {
	t.Helper()
	dir := filepath.Join(pluginsDir, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.toml"), []byte("# stub\n"), 0o600); err != nil {
		t.Fatalf("write plugin.toml: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "install.sh"), []byte("#!/usr/bin/env bash\n"), 0o600); err != nil {
		t.Fatalf("write install.sh: %v", err)
	}
}

// TestGeneratePluginInstalls_EnvOnlyPluginEmitsEnv covers the case
// where a plugin defines [install.env] but ships no install.sh. Before
// the fix the env block sat inside the hasInstall branch and was
// silently dropped, even though buildPluginSnippets reported the
// plugin as non-empty. The output must contain the rendered ENV lines
// in [install.env] declaration order.
func TestGeneratePluginInstalls_EnvOnlyPluginEmitsEnv(t *testing.T) {
	t.Parallel()

	plugins := map[string]*plugin.Plugin{
		"env-only": {
			Metadata: plugin.Metadata{Name: "Env Only"},
			Install: plugin.Install{
				Env: map[string]string{
					"PATH":   "/opt/env-only/bin:$PATH",
					"FOO":    "bar",
					"PYPATH": "/opt/env-only/lib",
				},
			},
		},
	}
	enabled := []string{"env-only"}
	pluginsDir := t.TempDir()
	seedEnvOnlyPlugin(t, pluginsDir, "env-only")

	out, _, err := generatePluginInstalls(
		plugins, enabled, os.DirFS(pluginsDir), nil,
		map[string]config.PluginVersionOverride{},
		nil,
		shellEnv{rcFileAbs: "/home/${USERNAME}/.bashrc", rcSyntax: "posix", loginShell: "bash"},
	)
	if err != nil {
		t.Fatalf("generatePluginInstalls: %v", err)
	}

	for _, want := range []string{
		`ENV PATH="/opt/env-only/bin:$PATH"`,
		`ENV FOO="bar"`,
		`ENV PYPATH="/opt/env-only/lib"`,
		"# Configure Env Only (env)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q\n--- got ---\n%s", want, out)
		}
	}
	// And the env-only snippet must NOT introduce a stray script RUN
	// (that would imply the renderer emitted a script for a plugin that
	// has no script).
	if strings.Contains(out, "bash /run/cocoon-install.sh") {
		t.Errorf("env-only plugin should not run a script:\n%s", out)
	}
}

// TestGeneratePluginInstalls_BuildArgsWithoutInstallSh pins the
// install_user.sh + build_args path: when a plugin declares
// build_args but ships only install_user.sh (no install.sh), the
// generator must still emit the matching `ARG <name>` line so the
// per-RUN env prefix `<name>="${<name>}"` resolves to the build-arg
// value. This was previously broken — renderUserInstallSnippet
// passed nil for argLines so ARGs declared by build_args-only
// plugins or install_user.sh-only plugins never reached the
// Dockerfile.
func TestGeneratePluginInstalls_BuildArgsWithoutInstallSh(t *testing.T) {
	t.Parallel()

	plugins := map[string]*plugin.Plugin{
		"user-only-with-arg": {
			Metadata: plugin.Metadata{Name: "User Only With Arg"},
			Install: plugin.Install{
				RequiresRoot: false,
				BuildArgs:    []string{"MY_GID"},
			},
		},
	}
	enabled := []string{"user-only-with-arg"}
	pluginsDir := t.TempDir()
	dir := filepath.Join(pluginsDir, "user-only-with-arg")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.toml"), []byte("# stub\n"), 0o600); err != nil {
		t.Fatalf("write plugin.toml: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "install_user.sh"),
		[]byte("#!/usr/bin/env bash\necho \"gid=${MY_GID}\"\n"), 0o600); err != nil {
		t.Fatalf("write install_user.sh: %v", err)
	}

	out, _, err := generatePluginInstalls(
		plugins, enabled, os.DirFS(pluginsDir), nil,
		map[string]config.PluginVersionOverride{},
		nil,
		shellEnv{rcFileAbs: "/home/${USERNAME}/.bashrc", rcSyntax: "posix", loginShell: "bash"},
	)
	if err != nil {
		t.Fatalf("generatePluginInstalls: %v", err)
	}

	for _, want := range []string{
		"# Configure User Only With Arg (user)",
		"\nARG MY_GID\n",
		`MY_GID="${MY_GID}" bash /run/cocoon-install.sh`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q\n--- got ---\n%s", want, out)
		}
	}
}

// TestGeneratePluginInstalls_BuildArgsDeclaredOnce pins down that
// when a plugin has BOTH install.sh and install_user.sh and declares
// build_args, the matching `ARG <name>` line is emitted exactly
// once — next to install.sh — and is NOT redeclared before the
// install_user.sh RUN. ARGs are stage-scoped, so a second
// declaration would be a redundant duplicate.
func TestGeneratePluginInstalls_BuildArgsDeclaredOnce(t *testing.T) {
	t.Parallel()

	plugins := map[string]*plugin.Plugin{
		"both-hooks-with-arg": {
			Metadata: plugin.Metadata{Name: "Both Hooks"},
			Install: plugin.Install{
				RequiresRoot: true,
				BuildArgs:    []string{"SOME_GID"},
			},
		},
	}
	enabled := []string{"both-hooks-with-arg"}
	pluginsDir := t.TempDir()
	dir := filepath.Join(pluginsDir, "both-hooks-with-arg")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	for _, fixture := range []struct{ name, body string }{
		{"plugin.toml", "# stub\n"},
		{"install.sh", "#!/usr/bin/env bash\necho root=${SOME_GID}\n"},
		{"install_user.sh", "#!/usr/bin/env bash\necho user=${SOME_GID}\n"},
	} {
		if err := os.WriteFile(filepath.Join(dir, fixture.name), []byte(fixture.body), 0o600); err != nil {
			t.Fatalf("write %s: %v", fixture.name, err)
		}
	}

	out, _, err := generatePluginInstalls(
		plugins, enabled, os.DirFS(pluginsDir), nil,
		map[string]config.PluginVersionOverride{},
		nil,
		shellEnv{rcFileAbs: "/home/${USERNAME}/.bashrc", rcSyntax: "posix", loginShell: "bash"},
	)
	if err != nil {
		t.Fatalf("generatePluginInstalls: %v", err)
	}

	// ARG line should appear exactly once (next to install.sh) — not
	// redeclared near install_user.sh's RUN.
	if got := strings.Count(out, "\nARG SOME_GID\n"); got != 1 {
		t.Errorf("ARG SOME_GID count: got %d, want 1\n--- got ---\n%s", got, out)
	}
	// The single ARG line must precede the user-configure block so it
	// is in scope for both RUNs (ARG is stage-scoped).
	argIdx := strings.Index(out, "\nARG SOME_GID\n")
	userBlockIdx := strings.Index(out, "# Configure Both Hooks (user)")
	if argIdx < 0 || userBlockIdx < 0 || argIdx >= userBlockIdx {
		t.Errorf("ARG SOME_GID must appear before # Configure Both Hooks (user)\n--- got ---\n%s", out)
	}
	// Both RUN lines must still carry the per-RUN env prefix so bash
	// sees SOME_GID as an env var.
	wantPrefix := `SOME_GID="${SOME_GID}" bash /run/cocoon-install.sh`
	if got := strings.Count(out, wantPrefix); got != 2 {
		t.Errorf("per-RUN SOME_GID prefix count: got %d, want 2 (one per hook)\n--- got ---\n%s", got, out)
	}
}

// TestGeneratePluginInstalls_NilPluginsFSFailsFast pins down the
// fail-fast contract added after PR #12 review: a misconfigured
// WorkspaceContext (PluginsFS = nil) used to make every fileExistsInFS
// call silently report "no install.sh", emitting a Dockerfile that
// ignored the entire plugin set. Now generatePluginInstalls bails
// with plugin.ErrNilPluginsFS the moment any enabled plugin is also
// loaded into the plugins map.
//
// Two negative-control cases ensure the check is *narrow*:
//   - empty enable list — nil PluginsFS is fine when nothing needs it.
//   - enabled-but-not-loaded id — the existing "warn and skip" path
//     for a missing plugin TOML must still work, so the error fires
//     only when there is an actual plugin to render.
func TestGeneratePluginInstalls_NilPluginsFSFailsFast(t *testing.T) {
	t.Parallel()

	loaded := map[string]*plugin.Plugin{
		"loaded": {
			Metadata: plugin.Metadata{Name: "Loaded"},
			Install:  plugin.Install{},
		},
	}
	cases := []struct {
		name      string
		plugins   map[string]*plugin.Plugin
		enabled   []string
		wantError bool
	}{
		{
			name:      "loaded_plugin_with_nil_fs_errors",
			plugins:   loaded,
			enabled:   []string{"loaded"},
			wantError: true,
		},
		{
			name:      "empty_enable_list_with_nil_fs_is_fine",
			plugins:   loaded,
			enabled:   nil,
			wantError: false,
		},
		{
			name:      "enabled_but_unloaded_id_with_nil_fs_is_fine",
			plugins:   map[string]*plugin.Plugin{},
			enabled:   []string{"missing"},
			wantError: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, _, err := generatePluginInstalls(
				tc.plugins, tc.enabled, nil, nil,
				map[string]config.PluginVersionOverride{},
				nil,
				shellEnv{rcFileAbs: "/home/${USERNAME}/.bashrc", rcSyntax: "posix", loginShell: "bash"},
			)
			if tc.wantError {
				if !errors.Is(err, plugin.ErrNilPluginsFS) {
					t.Fatalf("err = %v, want errors.Is(.., plugin.ErrNilPluginsFS)", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

// TestFileExistsInFS_Contract pins the (bool, error) contract added
// in response to the PR #12 review: "not found" returns (false, nil)
// like os.Stat's ENOENT branch, but every other stat failure
// (permission, I/O, transient FS errors) is propagated up so the
// renderer doesn't silently emit an incomplete Dockerfile.
func TestFileExistsInFS_Contract(t *testing.T) {
	t.Parallel()

	t.Run("file_present_returns_true_nil", func(t *testing.T) {
		t.Parallel()
		fsys := fstest.MapFS{"plugins/foo/install.sh": &fstest.MapFile{Data: []byte("#!/bin/sh\n")}}
		ok, err := fileExistsInFS(fsys, "plugins/foo/install.sh")
		if err != nil || !ok {
			t.Fatalf("got (%v, %v), want (true, nil)", ok, err)
		}
	})

	t.Run("file_missing_returns_false_nil", func(t *testing.T) {
		t.Parallel()
		ok, err := fileExistsInFS(fstest.MapFS{}, "plugins/foo/install.sh")
		if err != nil || ok {
			t.Fatalf("got (%v, %v), want (false, nil)", ok, err)
		}
	})

	t.Run("directory_returns_false_nil", func(t *testing.T) {
		t.Parallel()
		// A directory entry must report "not a regular file" without
		// erroring — buildPluginSnippets relies on this to keep
		// emit-decision logic linear.
		fsys := fstest.MapFS{"plugins/foo/install.sh/marker": &fstest.MapFile{}}
		ok, err := fileExistsInFS(fsys, "plugins/foo/install.sh")
		if err != nil || ok {
			t.Fatalf("got (%v, %v), want (false, nil)", ok, err)
		}
	})

	t.Run("broken_link_returns_false_nil", func(t *testing.T) {
		t.Parallel()
		// A layer reports a broken link as a classified PathError, not as
		// fs.ErrNotExist; it cannot run, so it reads as missing too.
		link := filepath.Join(t.TempDir(), "install.sh")
		if err := os.Symlink("gone", link); err != nil {
			t.Fatal(err)
		}
		_, statErr := os.Stat(link)
		broken := fsx.Classify(link, fsx.OpRead, statErr)
		if !fsx.Is(broken, fsx.KindBrokenLink) {
			t.Fatalf("fixture: %v is not a broken link error", broken)
		}
		ok, err := fileExistsInFS(errFS{err: broken}, "plugins/foo/install.sh")
		if err != nil || ok {
			t.Fatalf("got (%v, %v), want (false, nil)", ok, err)
		}
	})

	t.Run("non_notexist_error_propagates", func(t *testing.T) {
		t.Parallel()
		ok, err := fileExistsInFS(errFS{err: fs.ErrPermission}, "plugins/foo/install.sh")
		if ok {
			t.Errorf("ok = true, want false")
		}
		if !errors.Is(err, fs.ErrPermission) {
			t.Fatalf("err = %v, want errors.Is(.., fs.ErrPermission)", err)
		}
	})
}

// TestCheckScriptBody pins the checkScriptBody contract: a plugin install
// script is rejected with ErrCRLFScript when it has CRLF / bare-CR line
// endings, and passes otherwise, empty and newline-free bodies included.
func TestCheckScriptBody(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		body    string
		wantErr error
		wantMsg string // substring of err.Error() when wantErr != nil
	}{
		{name: "clean_lf_body", body: "set -e\necho hi\n"},
		{name: "empty_body", body: ""},
		{name: "no_trailing_newline", body: "echo hi"},
		{name: "crlf_mid_script", body: "set -e\r\necho hi\r\n", wantErr: ErrCRLFScript, wantMsg: "LF"},
		{name: "crlf_at_eof", body: "echo hi\r\n", wantErr: ErrCRLFScript, wantMsg: "LF"},
		{name: "bare_cr", body: "set -e\recho hi\n", wantErr: ErrCRLFScript, wantMsg: "LF"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := checkScriptBody("my-plugin", []byte(tc.body))
			if tc.wantErr == nil {
				if err != nil {
					t.Fatalf("checkScriptBody() = %v, want nil", err)
				}
				return
			}
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("checkScriptBody() = %v, want errors.Is(.., %v)", err, tc.wantErr)
			}
			if !strings.Contains(err.Error(), "my-plugin") {
				t.Errorf("error must name the plugin: %v", err)
			}
			if !strings.Contains(err.Error(), tc.wantMsg) {
				t.Errorf("error must contain %q: %v", tc.wantMsg, err)
			}
		})
	}
}

// TestBuildPluginSnippets_RejectsUnsafeScript covers checkScriptBody wired
// through the full generatePluginInstalls path.
func TestBuildPluginSnippets_RejectsUnsafeScript(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		body    string
		wantErr error
	}{
		{name: "lf_passes", body: "set -e\necho hi\n", wantErr: nil},
		{name: "crlf_line_endings_fail", body: "set -e\r\necho hi\r\n", wantErr: ErrCRLFScript},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			plugins := map[string]*plugin.Plugin{
				"colliding": {
					Metadata: plugin.Metadata{Name: "Colliding"},
					Install:  plugin.Install{},
				},
			}
			pluginsDir := t.TempDir()
			seedPluginInstallBody(t, pluginsDir, "colliding", tc.body)

			_, _, err := generatePluginInstalls(
				plugins, []string{"colliding"}, os.DirFS(pluginsDir), nil,
				map[string]config.PluginVersionOverride{},
				nil,
				shellEnv{rcFileAbs: "/home/${USERNAME}/.bashrc", rcSyntax: "posix", loginShell: "bash"},
			)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want errors.Is(.., %v)", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

// seedPluginInstallBody is the body-controlled twin of seedPluginInstall:
// callers pass the literal install.sh contents so CRLF
// fixtures (and any future shape-sensitive tests) don't have to fight
// the default "#!/usr/bin/env bash\n" stub.
func seedPluginInstallBody(t *testing.T, pluginsDir, id, body string) {
	t.Helper()
	dir := filepath.Join(pluginsDir, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.toml"), []byte("# stub\n"), 0o600); err != nil {
		t.Fatalf("write plugin.toml: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "install.sh"), []byte(body), 0o600); err != nil {
		t.Fatalf("write install.sh: %v", err)
	}
}

// seedEnvOnlyPlugin lays down a plugin.toml whose [install.env] table
// preserves declaration order (PATH, FOO, PYPATH) so the rendered
// output is deterministic. No install.sh / install_user.sh is written,
// which is the whole point of the fixture.
func seedEnvOnlyPlugin(t *testing.T, pluginsDir, id string) {
	t.Helper()
	dir := filepath.Join(pluginsDir, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	body := "[install.env]\n" +
		"PATH = \"/opt/env-only/bin:$PATH\"\n" +
		"FOO = \"bar\"\n" +
		"PYPATH = \"/opt/env-only/lib\"\n"
	if err := os.WriteFile(filepath.Join(dir, "plugin.toml"), []byte(body), 0o600); err != nil {
		t.Fatalf("write plugin.toml: %v", err)
	}
}

// TestGeneratePluginInstalls_MethodOverride pins that workspace.toml's
// [plugins.methods] map selects which install.<method>.sh is embedded
// and injects the COCOON_INSTALL_METHOD env var into the RUN step.
func TestGeneratePluginInstalls_MethodOverride(t *testing.T) {
	t.Parallel()
	p := &plugin.Plugin{
		Metadata: plugin.Metadata{Name: "tester", URL: "https://example.com/x"},
		Install: plugin.Install{
			RequiresRoot:  false,
			DefaultMethod: "official",
			Methods: map[string]plugin.InstallMethod{
				"official": {Description: "Official"},
				"binary":   {Description: "Binary"},
			},
		},
	}
	plugins := map[string]*plugin.Plugin{"tester": p}
	enabled := []string{"tester"}
	pluginsDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(pluginsDir, "tester"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pluginsDir, "tester", "install.official.sh"), []byte("echo OFFICIAL\n"), 0o600); err != nil {
		t.Fatalf("write official: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pluginsDir, "tester", "install.binary.sh"), []byte("echo BINARY\n"), 0o600); err != nil {
		t.Fatalf("write binary: %v", err)
	}

	cases := []struct {
		name          string
		methods       map[string]string
		wantContains  string
		wantEnvMethod string
	}{
		{"no_override_uses_default", nil, "source=tester/install.official.sh,", "official"},
		{"override_to_binary", map[string]string{"tester": "binary"}, "source=tester/install.binary.sh,", "binary"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			out, _, err := generatePluginInstalls(
				plugins, enabled, os.DirFS(pluginsDir), nil,
				map[string]config.PluginVersionOverride{},
				tc.methods,
				shellEnv{rcFileAbs: "/home/${USERNAME}/.bashrc", rcSyntax: "posix", loginShell: "bash"},
			)
			if err != nil {
				t.Fatalf("generatePluginInstalls: %v", err)
			}
			if !strings.Contains(out, tc.wantContains) {
				t.Errorf("output missing %q:\n%s", tc.wantContains, out)
			}
			wantEnv := `COCOON_INSTALL_METHOD="` + tc.wantEnvMethod + `"`
			if !strings.Contains(out, wantEnv) {
				t.Errorf("output missing %q:\n%s", wantEnv, out)
			}
		})
	}
}

// TestGeneratePluginInstalls_LegacyPluginNoMethodEnv pins backward
// compatibility: a plugin without [install.methods] does not get a
// COCOON_INSTALL_METHOD env var (keeps existing-plugin golden output
// byte-identical).
func TestGeneratePluginInstalls_LegacyPluginNoMethodEnv(t *testing.T) {
	t.Parallel()
	p := &plugin.Plugin{
		Metadata: plugin.Metadata{Name: "legacy", URL: "https://example.com/x"},
		Install:  plugin.Install{RequiresRoot: false},
	}
	plugins := map[string]*plugin.Plugin{"legacy": p}
	enabled := []string{"legacy"}
	pluginsDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(pluginsDir, "legacy"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pluginsDir, "legacy", "install.sh"), []byte("echo LEGACY\n"), 0o600); err != nil {
		t.Fatalf("write install.sh: %v", err)
	}

	out, _, err := generatePluginInstalls(
		plugins, enabled, os.DirFS(pluginsDir), nil,
		map[string]config.PluginVersionOverride{},
		nil,
		shellEnv{rcFileAbs: "/home/${USERNAME}/.bashrc", rcSyntax: "posix", loginShell: "bash"},
	)
	if err != nil {
		t.Fatalf("generatePluginInstalls: %v", err)
	}
	if !strings.Contains(out, "source=legacy/install.sh,") {
		t.Errorf("output does not run the legacy install.sh:\n%s", out)
	}
	if strings.Contains(out, "COCOON_INSTALL_METHOD") {
		t.Errorf("legacy plugin must not carry COCOON_INSTALL_METHOD env:\n%s", out)
	}
}

// TestBuildInstallEnvPairs_VerifyGatesChecksum pins that CHECKSUM_AMD64 /
// CHECKSUM_ARM64 are injected only for checksum-verified version_capable plugins
// whose install method consumes them (binary / archive). A pgp plugin and an
// installer / apt method plugin get PIN but no CHECKSUM_*; a non-version_capable
// plugin gets neither.
func TestBuildInstallEnvPairs_VerifyGatesChecksum(t *testing.T) {
	t.Parallel()
	csum := "deadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeef"
	override := config.PluginVersionOverride{Pin: "1.2.3", ChecksumAmd64: &csum, ChecksumArm64: &csum}
	sh := shellEnv{rcFileAbs: "/home/${USERNAME}/.bashrc", rcSyntax: "posix", loginShell: "bash"}
	cases := []struct {
		name           string
		versionCapable bool
		checksumVerify bool
		method         string
		wantPIN        bool
		wantChecksum   bool
	}{
		{"binary_gets_pin_and_checksum", true, true, "binary", true, true},
		{"archive_gets_pin_and_checksum", true, true, "archive", true, true},
		{"legacy_empty_method_gets_pin_and_checksum", true, true, "", true, true},
		{"pgp_plugin_gets_pin_only", true, false, "binary", true, false},
		{"installer_method_gets_pin_only", true, true, "installer", true, false},
		{"apt_method_gets_pin_only", true, true, "apt", true, false},
		{"not_version_capable_gets_neither", false, true, "binary", false, false},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			pairs := buildInstallEnvPairs(tc.versionCapable, tc.checksumVerify, true, override, nil, nil, tc.method, sh)
			joined := strings.Join(pairs, " ")
			if gotPIN := strings.Contains(joined, `PIN="1.2.3"`); gotPIN != tc.wantPIN {
				t.Errorf("PIN present = %v, want %v\n%s", gotPIN, tc.wantPIN, joined)
			}
			gotChecksum := strings.Contains(joined, "CHECKSUM_AMD64=") || strings.Contains(joined, "CHECKSUM_ARM64=")
			if gotChecksum != tc.wantChecksum {
				t.Errorf("CHECKSUM_* present = %v, want %v\n%s", gotChecksum, tc.wantChecksum, joined)
			}
		})
	}
}

// TestBuildInstallEnvPairs_TarNoSameOwner pins that every install RUN tells GNU
// tar not to keep the archive's owner, whatever the method or pin: a root RUN
// would otherwise leave the tarball's uid (1000, 1001, ...) on what it unpacks.
func TestBuildInstallEnvPairs_TarNoSameOwner(t *testing.T) {
	t.Parallel()
	sh := shellEnv{rcFileAbs: "/home/${USERNAME}/.bashrc", rcSyntax: "posix", loginShell: "bash"}
	override := config.PluginVersionOverride{Pin: "1.2.3"}
	for _, method := range []string{"", "binary", "archive", "installer", "apt"} {
		for _, versionCapable := range []bool{false, true} {
			pairs := buildInstallEnvPairs(versionCapable, true, versionCapable, override, nil, nil, method, sh)
			if !slices.Contains(pairs, `TAR_OPTIONS="--no-same-owner"`) {
				t.Errorf("method=%q versionCapable=%v: no TAR_OPTIONS pair in %q", method, versionCapable, pairs)
			}
		}
	}
}

// TestBuildInstallEnvPairs_FixedNamesReserved keeps plugin validation's
// reserved names in step with the pairs cocoon itself puts in front of an
// install RUN: a build_args / extra_versions name equal to one of them would
// land after it and shadow it.
func TestBuildInstallEnvPairs_FixedNamesReserved(t *testing.T) {
	t.Parallel()
	csum := "deadbeef"
	override := config.PluginVersionOverride{Pin: "1.2.3", ChecksumAmd64: &csum, ChecksumArm64: &csum}
	sh := shellEnv{rcFileAbs: "/home/${USERNAME}/.bashrc", rcSyntax: "posix", loginShell: "bash"}
	pairs := buildInstallEnvPairs(true, true, true, override, nil, nil, "binary", sh)
	for _, p := range pairs {
		name, _, ok := strings.Cut(p, "=")
		if !ok {
			t.Fatalf("pair %q has no =", p)
		}
		if !plugin.InstallRunEnvKeyReserved(name) {
			t.Errorf("%s is set by cocoon but not reserved in plugin validation", name)
		}
	}
}

// TestWarnMissingChecksums_PinWithoutChecksumWarning pins the
// missing-checksum WARNING contract: it is suppressed for a pgp plugin (fully
// verified in-script) and for an installer / apt method plugin (whose install
// script ignores $CHECKSUM_*), and its wording tracks whether the source can
// auto-resolve a checksum — an auto-resolvable plugin still verifies and points
// at `cocoon lock`, while a none/no-source plugin warns that the install runs
// WITHOUT verification and points at [plugins.options].
func TestWarnMissingChecksums_PinWithoutChecksumWarning(t *testing.T) {
	t.Parallel()
	sidecar := &plugin.VersionSource{Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumSidecar}}
	noneSrc := &plugin.VersionSource{Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumNone}}
	cases := []struct {
		name     string
		verify   string
		src      *plugin.VersionSource
		method   string
		wantWarn bool
		wantCode string
	}{
		{"auto_resolvable_points_at_lock", plugin.VerifyChecksum, sidecar, "binary", true, warn.PinNoChecksum},
		{"none_type_warns_unverified", plugin.VerifyChecksum, noneSrc, "binary", true, warn.PinNoVerify},
		{"no_source_warns_unverified", plugin.VerifyChecksum, nil, "archive", true, warn.PinNoVerify},
		{"installer_method_silent", plugin.VerifyChecksum, noneSrc, "installer", false, ""},
		{"apt_method_silent", plugin.VerifyChecksum, noneSrc, "apt", false, ""},
		{"pgp_plugin_silent", plugin.VerifyPGP, nil, "binary", false, ""},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			plugins := map[string]*plugin.Plugin{
				"p": {
					Metadata: plugin.Metadata{Name: "p", URL: "https://example.com/x"},
					Install: plugin.Install{
						DefaultMethod: tc.method,
						Methods:       map[string]plugin.InstallMethod{tc.method: {Description: "x"}},
					},
					Version: plugin.Version{VersionCapable: true, Verify: tc.verify, Source: tc.src},
				},
			}
			sink := warn.New()
			warnMissingChecksums(
				plugins,
				map[string]config.PluginVersionOverride{"p": {Pin: "1.0.0"}},
				nil,
				false,
				sink,
			)
			if gotWarn := len(sink.All()) > 0; gotWarn != tc.wantWarn {
				t.Errorf("warning emitted = %v, want %v\n%v", gotWarn, tc.wantWarn, sink.All())
			}
			if tc.wantCode != "" &&
				!slices.ContainsFunc(sink.All(), func(w warn.Warning) bool { return w.Code == tc.wantCode }) {
				t.Errorf("want warning code %q, got %v", tc.wantCode, sink.All())
			}
		})
	}
}

// TestWarnMissingChecksums_NamesTheLockCommand pins the advisory for a
// github-asset or download plugin, whose install step cannot verify by itself:
// it names the missing architectures and the command that records their
// checksum, which needs --download once a lock says GitHub has none, and always
// for a download plugin.
func TestWarnMissingChecksums_NamesTheLockCommand(t *testing.T) {
	t.Parallel()
	sum := strings.Repeat("a", 64)
	both := config.PluginVersionOverride{Pin: "1.0.0"}
	arm64Only := config.PluginVersionOverride{Pin: "1.0.0", ChecksumAmd64: &sum}
	cases := []struct {
		name     string
		kind     string
		override config.PluginVersionOverride
		locked   bool
		wantArgs []any
	}{
		{"download_no_lock", plugin.ChecksumDownload, both, false, []any{"p", "1.0.0", "amd64/arm64", "cocoon lock --download"}},
		{"download_locked", plugin.ChecksumDownload, both, true, []any{"p", "1.0.0", "amd64/arm64", "cocoon lock --download"}},
		{"no_lock", plugin.ChecksumGitHubAsset, both, false, []any{"p", "1.0.0", "amd64/arm64", "cocoon lock"}},
		{"locked", plugin.ChecksumGitHubAsset, both, true, []any{"p", "1.0.0", "amd64/arm64", "cocoon lock --download"}},
		{"locked_one_arch", plugin.ChecksumGitHubAsset, arm64Only, true, []any{"p", "1.0.0", "arm64", "cocoon lock --download"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := &plugin.Plugin{
				Install: plugin.Install{DefaultMethod: "binary", Methods: map[string]plugin.InstallMethod{"binary": {Description: "x"}}},
				Version: plugin.Version{VersionCapable: true, Source: &plugin.VersionSource{
					Checksum: plugin.ChecksumSpec{Type: tc.kind},
				}},
			}
			sink := warn.New()
			warnMissingChecksums(
				map[string]*plugin.Plugin{"p": p}, map[string]config.PluginVersionOverride{"p": tc.override}, nil, tc.locked, sink)
			got := sink.All()
			if len(got) != 1 || got[0].Code != warn.PinNotLocked || got[0].Level != warn.LevelWarn {
				t.Fatalf("want one %s, got %v", warn.PinNotLocked, got)
			}
			if !slices.Equal(got[0].Args, tc.wantArgs) {
				t.Errorf("args = %v, want %v", got[0].Args, tc.wantArgs)
			}
		})
	}
}

// TestWarnMissingChecksums_PinNoVerifyNamesMissingArches pins the advisory
// for a pin whose checksum `cocoon lock` cannot record: it asks only for the
// checksums of the architectures the plugin declares in [metadata].arches,
// names just the missing ones, and renders cleanly in every catalog. A plugin
// declaring upstream_checksum = true gets an info note instead of the
// unverified-download warning, with or without a checksum-type-none source.
func TestWarnMissingChecksums_PinNoVerifyNamesMissingArches(t *testing.T) {
	t.Parallel()
	sum := strings.Repeat("a", 64)
	amd64Only := []string{plugin.ArchAMD64}
	yes, no := true, false
	noneSource := &plugin.VersionSource{Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumNone}}
	modes := []struct {
		name      string
		source    *plugin.VersionSource
		upstream  *bool
		wantLevel warn.Level
		wantCode  string
	}{
		{"sourceless", nil, nil, warn.LevelWarn, warn.PinNoVerify},
		{"sourceless_upstream_false", nil, &no, warn.LevelWarn, warn.PinNoVerify},
		{"type_none", noneSource, nil, warn.LevelWarn, warn.PinNoVerify},
		{"sourceless_upstream", nil, &yes, warn.LevelInfo, warn.PinUpstreamChecksum},
		{"type_none_upstream", noneSource, &yes, warn.LevelInfo, warn.PinUpstreamChecksum},
	}
	cases := []struct {
		name     string
		arches   []string
		amd64    bool
		arm64    bool
		wantArgs []any // nil = nothing emitted
	}{
		{"undeclared_none", nil, false, false, []any{"p", "1.0.0", "amd64/arm64", "checksum_amd64/checksum_arm64", "p"}},
		{"undeclared_amd64_only", nil, true, false, []any{"p", "1.0.0", "arm64", "checksum_arm64", "p"}},
		{"undeclared_arm64_only", nil, false, true, []any{"p", "1.0.0", "amd64", "checksum_amd64", "p"}},
		{"undeclared_both", nil, true, true, nil},
		{"amd64_only_plugin_amd64_set", amd64Only, true, false, nil},
		{"amd64_only_plugin_none", amd64Only, false, false, []any{"p", "1.0.0", "amd64", "checksum_amd64", "p"}},
		{"amd64_only_plugin_unused_arm64", amd64Only, false, true, []any{"p", "1.0.0", "amd64", "checksum_amd64", "p"}},
		{"amd64_only_plugin_both", amd64Only, true, true, nil},
	}
	for _, m := range modes {
		for _, tc := range cases {
			t.Run(m.name+"/"+tc.name, func(t *testing.T) {
				t.Parallel()
				plugins := map[string]*plugin.Plugin{
					"p": {
						Metadata: plugin.Metadata{Name: "p", URL: "https://example.com/x", Arches: tc.arches},
						Install: plugin.Install{
							DefaultMethod: "archive",
							Methods:       map[string]plugin.InstallMethod{"archive": {Description: "x"}},
						},
						Version: plugin.Version{VersionCapable: true, Source: m.source, UpstreamChecksum: m.upstream},
					},
				}
				ov := config.PluginVersionOverride{Pin: "1.0.0"}
				if tc.amd64 {
					ov.ChecksumAmd64 = &sum
				}
				if tc.arm64 {
					ov.ChecksumArm64 = &sum
				}
				sink := warn.New()
				warnMissingChecksums(plugins, map[string]config.PluginVersionOverride{"p": ov}, nil, false, sink)
				got := sink.All()
				if tc.wantArgs == nil {
					if len(got) != 0 {
						t.Fatalf("want nothing emitted, got %v", got)
					}
					return
				}
				if len(got) != 1 || got[0].Code != m.wantCode || got[0].Level != m.wantLevel {
					t.Fatalf("want one %s (level %d), got %v", m.wantCode, m.wantLevel, got)
				}
				if !slices.Equal(got[0].Args, tc.wantArgs) {
					t.Errorf("args = %v, want %v", got[0].Args, tc.wantArgs)
				}
				arches, keys := tc.wantArgs[2], tc.wantArgs[3]
				want := map[i18n.Lang]string{
					i18n.LangEN: fmt.Sprintf("WARNING: 'p' is pinned to \"1.0.0\" but its upstream publishes no checksum,"+
						" so when building for %s the install step downloads it WITHOUT verification."+
						" Set %s in [plugins.options].p to verify.", arches, keys),
					i18n.LangJA: fmt.Sprintf("警告: 'p' は \"1.0.0\" へ pin されていますが upstream が checksum を公開していないため、"+
						"%s 向けにビルドする場合、install ステップは検証なしでダウンロードします。"+
						"検証するには %s を [plugins.options].p に設定してください。", arches, keys),
				}
				if m.wantCode == warn.PinUpstreamChecksum {
					want = map[i18n.Lang]string{
						i18n.LangEN: fmt.Sprintf("INFO: 'p' is pinned to \"1.0.0\" without a recorded checksum;"+
							" when building for %s the install step verifies the download against the checksum the"+
							" upstream publishes for this release, and fails if the upstream no longer lists one."+
							" Set %s in [plugins.options].p to record it, so the build keeps working if the upstream drops it.",
							arches, keys),
						i18n.LangJA: fmt.Sprintf("情報: 'p' は \"1.0.0\" へ pin されていますが checksum が記録されていません。"+
							"%s 向けにビルドする場合、install ステップはこのリリースについて upstream が公開する checksum で"+
							"ダウンロードを検証し、upstream が載せなくなっていれば失敗します。"+
							"upstream が値を載せなくなってもビルドできるように記録するには、%s を [plugins.options].p に設定してください。",
							arches, keys),
					}
				}
				for lang, w := range want {
					if msg := i18n.New(lang).Msg(got[0].Code, got[0].Args...); msg != w {
						t.Errorf("%s message:\n got %s\nwant %s", lang, msg, w)
					}
				}
			})
		}
	}
}

// TestGeneratePluginInstalls_UnknownMethodFails pins that a workspace
// override naming an undeclared method surfaces ErrUnknownMethod (not
// a silently dropped plugin).
func TestGeneratePluginInstalls_UnknownMethodFails(t *testing.T) {
	t.Parallel()
	p := &plugin.Plugin{
		Metadata: plugin.Metadata{Name: "tester", URL: "https://example.com/x"},
		Install: plugin.Install{
			DefaultMethod: "official",
			Methods: map[string]plugin.InstallMethod{
				"official": {Description: "Official"},
			},
		},
	}
	plugins := map[string]*plugin.Plugin{"tester": p}
	pluginsDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(pluginsDir, "tester"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pluginsDir, "tester", "install.official.sh"), []byte("echo OFFICIAL\n"), 0o600); err != nil {
		t.Fatalf("write official: %v", err)
	}

	_, _, err := generatePluginInstalls(
		plugins, []string{"tester"}, os.DirFS(pluginsDir), nil,
		map[string]config.PluginVersionOverride{},
		map[string]string{"tester": "ghost"},
		shellEnv{rcFileAbs: "/home/${USERNAME}/.bashrc", rcSyntax: "posix", loginShell: "bash"},
	)
	if !errors.Is(err, plugin.ErrUnknownMethod) {
		t.Fatalf("err = %v, want errors.Is(.., plugin.ErrUnknownMethod)", err)
	}
}

// TestBuildInstallEnvPairs_ExtraVersions pins that [install.extra_versions]
// keys surface in the env prefix block: defaults are used when no
// workspace override exists, the override wins when both are present,
// and the env-pair order is stable (sorted by key) so the generated
// Dockerfile does not drift.
func TestBuildInstallEnvPairs_ExtraVersions(t *testing.T) {
	t.Parallel()
	sh := shellEnv{rcFileAbs: "/home/${USERNAME}/.bashrc", rcSyntax: "posix", loginShell: "bash"}
	extras := map[string]plugin.ExtraVersionSpec{
		"api_level":   {Env: "ANDROID_SDK_API_LEVEL", Default: "35"},
		"build_tools": {Env: "ANDROID_SDK_BUILD_TOOLS", Default: "35.0.0"},
	}
	t.Run("defaults_when_no_override", func(t *testing.T) {
		t.Parallel()
		pairs := buildInstallEnvPairs(false, false, false, config.PluginVersionOverride{}, nil, extras, "", sh)
		joined := strings.Join(pairs, " ")
		if !strings.Contains(joined, `ANDROID_SDK_API_LEVEL="35"`) {
			t.Errorf("missing default api_level env: %s", joined)
		}
		if !strings.Contains(joined, `ANDROID_SDK_BUILD_TOOLS="35.0.0"`) {
			t.Errorf("missing default build_tools env: %s", joined)
		}
	})
	t.Run("override_wins_over_default", func(t *testing.T) {
		t.Parallel()
		override := config.PluginVersionOverride{
			Pin:   "14742923",
			Extra: map[string]string{"api_level": "36"},
		}
		pairs := buildInstallEnvPairs(true, true, true, override, nil, extras, "", sh)
		joined := strings.Join(pairs, " ")
		if !strings.Contains(joined, `ANDROID_SDK_API_LEVEL="36"`) {
			t.Errorf("override did not take effect for api_level: %s", joined)
		}
		// build_tools has no override; default must still appear.
		if !strings.Contains(joined, `ANDROID_SDK_BUILD_TOOLS="35.0.0"`) {
			t.Errorf("build_tools fell out of env: %s", joined)
		}
	})
	t.Run("sort_order_stable", func(t *testing.T) {
		t.Parallel()
		pairs := buildInstallEnvPairs(false, false, false, config.PluginVersionOverride{}, nil, extras, "", sh)
		apiIdx, buildIdx := -1, -1
		for i, p := range pairs {
			if strings.HasPrefix(p, "ANDROID_SDK_API_LEVEL=") {
				apiIdx = i
			}
			if strings.HasPrefix(p, "ANDROID_SDK_BUILD_TOOLS=") {
				buildIdx = i
			}
		}
		if apiIdx < 0 || buildIdx < 0 {
			t.Fatalf("expected both extra envs to appear; pairs=%v", pairs)
		}
		if apiIdx >= buildIdx {
			t.Errorf("expected api_level (sorted first) before build_tools; api=%d build=%d", apiIdx, buildIdx)
		}
	})
}

// TestCollectImageSyncDirs pins ~/.local first, enabled order, dedup across
// plugins naming the same volume, and that a missing plugin is skipped.
func TestCollectImageSyncDirs(t *testing.T) {
	t.Parallel()
	plugins := map[string]*plugin.Plugin{
		"a": {Install: plugin.Install{RefreshVolumes: []string{"/home/${USERNAME}/.x", "/home/${USERNAME}/go"}}},
		"b": {Install: plugin.Install{RefreshVolumes: []string{"/home/${USERNAME}/.x"}}},
		"c": {Install: plugin.Install{Volumes: []string{"/home/${USERNAME}/.c"}}},
	}
	noMounts := &generate.WorkspaceContext{}
	got := ImageSyncDirs(noMounts, plugins, []string{"b", "missing", "a", "c"})
	if want := []string{".local", ".x", "go"}; !slices.Equal(got, want) {
		t.Errorf("ImageSyncDirs = %v, want %v", got, want)
	}
	if got := ImageSyncDirs(noMounts, nil, nil); !slices.Equal(got, []string{".local"}) {
		t.Errorf("ImageSyncDirs(nil, nil) = %v, want [.local]", got)
	}
}

// TestImageSyncDirsSkipsReplaced pins that a refresh_volumes dir a [[mounts]]
// target names (spelled with a trailing /) is left out and reported once,
// while a mount inside a refresh dir and one at a plugin volume that is not
// refreshed change nothing.
func TestImageSyncDirsSkipsReplaced(t *testing.T) {
	t.Parallel()
	plugins := map[string]*plugin.Plugin{
		"a": {Install: plugin.Install{RefreshVolumes: []string{"/home/${USERNAME}/.x", "/home/${USERNAME}/go"}}},
		"b": {Install: plugin.Install{Volumes: []string{"/home/${USERNAME}/.c"}}},
	}
	ctx := &generate.WorkspaceContext{WS: &config.Workspace{
		Container: config.ContainerSpec{Username: "dev"},
		Mounts: []config.Mount{
			{Source: "/h/sub", Target: "/home/dev/go/sub"},
			{Source: "/h/x", Target: "/home/${USERNAME}/.x/"},
			{Source: "/h/c", Target: "/home/dev/.c"},
		},
	}}
	enabled := []string{"a", "b"}
	if got, want := ImageSyncDirs(ctx, plugins, enabled), []string{".local", "go"}; !slices.Equal(got, want) {
		t.Errorf("ImageSyncDirs = %v, want %v", got, want)
	}
	want := []ReplacedRefreshDir{{PluginID: "a", Dir: ".x", Mount: 1}}
	if got := ReplacedRefreshDirs(ctx, plugins, enabled); !slices.Equal(got, want) {
		t.Errorf("ReplacedRefreshDirs = %v, want %v", got, want)
	}
}

// TestRenderEnvBlock_Forms pins that every TOML form of [install.env]
// renders the same ENV lines in declaration order (sukekyo26/lair#110).
func TestRenderEnvBlock_Forms(t *testing.T) {
	t.Parallel()
	env := map[string]string{"B": "2", "A": "1"}
	want := "ENV B=\"2\"\nENV A=\"1\""
	cases := []struct{ name, toml string }{
		{"header", "[install]\nrequires_root = true\n\n[install.env]\nB = \"2\"\nA = \"1\"\n"},
		{"header-trailing-comment", "[install.env] # note\nB = \"2\"\nA = \"1\"\n"},
		{"inline", "[install]\nenv = { B = \"2\", A = \"1\" }\n"},
		{"dotted", "[install]\nenv.B = \"2\"\nenv.A = \"1\"\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fsys := fstest.MapFS{"p/plugin.toml": {Data: []byte(tc.toml)}}
			got, err := renderEnvBlock(env, fsys, "p")
			if err != nil {
				t.Fatalf("renderEnvBlock: %v", err)
			}
			if got != want {
				t.Errorf("renderEnvBlock =\n%s\nwant\n%s", got, want)
			}
		})
	}
}

// TestRenderEnvBlock_MismatchFails pins that a key the declaration order
// and the decoded table disagree on stops generation instead of being
// dropped or doubled.
func TestRenderEnvBlock_MismatchFails(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		toml string
		env  map[string]string
	}{
		{"decoded-key-not-declared", "[install.env]\nA = \"1\"\n", map[string]string{"A": "1", "B": "2"}},
		{"declared-key-not-decoded", "[install.env]\nA = \"1\"\nB = \"2\"\n", map[string]string{"A": "1"}},
		{"same-count-different-key", "[install.env]\nA = \"1\"\n", map[string]string{"B": "2"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fsys := fstest.MapFS{"p/plugin.toml": {Data: []byte(tc.toml)}}
			_, err := renderEnvBlock(tc.env, fsys, "p")
			if !errors.Is(err, ErrEnvKeyOrderMismatch) {
				t.Fatalf("err = %v, want ErrEnvKeyOrderMismatch", err)
			}
			for _, want := range []string{`plugin "p"`, "declare each key once", "[install.env]"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("err = %q, want it to contain %q", err, want)
				}
			}
		})
	}
}

// TestGeneratePluginInstalls_InlineEnvFromLoader runs a plugin.toml with an
// inline [install.env] through the real loader, so the env map comes from
// decoding rather than a literal.
func TestGeneratePluginInstalls_InlineEnvFromLoader(t *testing.T) {
	t.Parallel()
	pluginsDir := t.TempDir()
	dir := filepath.Join(pluginsDir, "inl")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	body := "[metadata]\nname = \"Inline\"\ndescription = \"d\"\nurl = \"https://example.com\"\n\n" +
		"[install]\nrequires_root = true\ndefault_method = \"binary\"\nenv = { INL_B = \"2\", INL_A = \"1\" }\n\n" +
		"[install.methods.binary]\ndescription = \"b\"\n\n[version]\nversion_capable = false\n"
	if err := os.WriteFile(filepath.Join(dir, "plugin.toml"), []byte(body), 0o600); err != nil {
		t.Fatalf("write plugin.toml: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "install.binary.sh"), []byte("echo hi\n"), 0o600); err != nil {
		t.Fatalf("write install.binary.sh: %v", err)
	}
	p, err := plugin.Load(filepath.Join(dir, "plugin.toml"))
	if err != nil {
		t.Fatalf("plugin.Load: %v", err)
	}

	out, _, err := generatePluginInstalls(
		map[string]*plugin.Plugin{"inl": p}, []string{"inl"}, os.DirFS(pluginsDir), nil,
		map[string]config.PluginVersionOverride{},
		nil,
		shellEnv{rcFileAbs: "/home/${USERNAME}/.bashrc", rcSyntax: "posix", loginShell: "bash"},
	)
	if err != nil {
		t.Fatalf("generatePluginInstalls: %v", err)
	}
	want := "ENV INL_B=\"2\"\nENV INL_A=\"1\""
	if !strings.Contains(out, want) {
		t.Errorf("output missing %q\n--- got ---\n%s", want, out)
	}
}

// TestShareChecksums pins that a plugin declaring shared_checksum = true gets
// its lone checksum on both architectures, two different checksums are
// rejected, a plugin without the declaration is untouched, and the input map
// is not modified.
func TestShareChecksums(t *testing.T) {
	t.Parallel()
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	yes := true
	shared := &plugin.Plugin{Version: plugin.Version{VersionCapable: true, SharedChecksum: &yes}}
	perArch := &plugin.Plugin{Version: plugin.Version{VersionCapable: true}}
	cases := []struct {
		name                 string
		plug                 *plugin.Plugin
		amd64, arm64         *string
		wantAmd64, wantArm64 *string
		wantErr              bool
	}{
		{"shared_amd64_only", shared, &a, nil, &a, &a, false},
		{"shared_arm64_only", shared, nil, &b, &b, &b, false},
		{"shared_none", shared, nil, nil, nil, nil, false},
		{"shared_same", shared, &a, &a, &a, &a, false},
		{"shared_differ", shared, &a, &b, nil, nil, true},
		{"per_arch_amd64_only", perArch, &a, nil, &a, nil, false},
		{"per_arch_differ", perArch, &a, &b, &a, &b, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			in := map[string]config.PluginVersionOverride{"x": {Pin: "1", ChecksumAmd64: tc.amd64, ChecksumArm64: tc.arm64}}
			got, err := shareChecksums(map[string]*plugin.Plugin{"x": tc.plug}, in)
			if tc.wantErr {
				if !errors.Is(err, ErrInvalidVersionOverride) {
					t.Fatalf("err = %v, want errors.Is(.., ErrInvalidVersionOverride)", err)
				}
				if !strings.Contains(err.Error(), "in cocoon.lock differ") {
					t.Errorf("err = %v, want it to point at cocoon.lock", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			ov, ok := got["x"]
			if !ok {
				t.Fatal("override for x missing from the result")
			}
			if !samePtrValue(ov.ChecksumAmd64, tc.wantAmd64) || !samePtrValue(ov.ChecksumArm64, tc.wantArm64) {
				t.Errorf("checksums = (%v, %v), want (%v, %v)", deref(ov.ChecksumAmd64), deref(ov.ChecksumArm64), deref(tc.wantAmd64), deref(tc.wantArm64))
			}
			if in["x"].ChecksumAmd64 != tc.amd64 || in["x"].ChecksumArm64 != tc.arm64 {
				t.Error("shareChecksums modified its input map")
			}
		})
	}
}

func samePtrValue(got, want *string) bool {
	if got == nil || want == nil {
		return got == want
	}
	return *got == *want
}

func deref(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return *s
}
