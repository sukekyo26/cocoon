//nolint:testpackage // internal test swaps the unexported defaultFetcher seam.
package lockcli

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	gencli "github.com/sukekyo26/cocoon/internal/cli/gen"
	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/fsx/fsxtest"
	"github.com/sukekyo26/cocoon/internal/i18n"
	"github.com/sukekyo26/cocoon/internal/lockfile"
	"github.com/sukekyo26/cocoon/internal/plugin/resolve"
)

const (
	hexA = "a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6c7d8e9f0a1b2"
	hexB = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"
)

// countingFetcher is an offline Fetcher that records how many GETs it served
// so a test can assert the idempotent-reuse path made zero network calls.
type countingFetcher struct {
	mu     sync.Mutex
	bodies map[string]string
	calls  int
	sizes  map[string]int64
	// modified holds the dates of the files, by URL.
	modified map[string]time.Time
	// downloads lists the URLs hashed, also counted in calls.
	downloads []string
}

func (f *countingFetcher) Get(_ context.Context, url string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if b, ok := f.bodies[url]; ok {
		return []byte(b), nil
	}
	return nil, fmt.Errorf("countingFetcher: no stub for %s", url)
}

// SHA256 serves the digest stubbed in bodies for url.
func (f *countingFetcher) SHA256(ctx context.Context, url string) (string, error) {
	f.mu.Lock()
	f.downloads = append(f.downloads, url)
	f.mu.Unlock()
	b, err := f.Get(ctx, url)
	return string(b), err
}

// Size serves the size stubbed in sizes for url; 0 is a file that does not exist.
func (f *countingFetcher) Size(_ context.Context, url string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if n, ok := f.sizes[url]; ok {
		if n == 0 {
			return 0, fmt.Errorf("%w: %s", resolve.ErrNotFound, url)
		}
		return n, nil
	}
	return 0, fmt.Errorf("countingFetcher: no size for %s", url)
}

// Modified serves the date stubbed in modified for url.
func (f *countingFetcher) Modified(_ context.Context, url string) (time.Time, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if date, ok := f.modified[url]; ok {
		return date, nil
	}
	return time.Time{}, fmt.Errorf("countingFetcher: no date for %s", url)
}

func demoFetcher() *countingFetcher {
	return &countingFetcher{bodies: map[string]string{
		"https://api.github.com/repos/acme/demo/releases/latest": `{"tag_name":"1.2.3"}`,
		"https://dl.acme.test/demo-1.2.3-amd64.bin.sha256":       hexA,
		"https://dl.acme.test/demo-1.2.3-arm64.bin.sha256":       hexB,
	}}
}

func swapFetcher(t *testing.T, f resolve.Fetcher) {
	t.Helper()
	prev := defaultFetcher
	defaultFetcher = f
	t.Cleanup(func() { defaultFetcher = prev })
}

const demoPluginTOML = `[metadata]
name = "demo"
description = "lock test fixture"
url = "https://example.test"

[install]
requires_root = false
default_method = "binary"

[install.methods.binary]
description = "binary download"

[version]
version_capable = true

[version.source.latest]
type = "github-release"
repo = "acme/demo"

[version.source.checksum]
type = "sidecar"
asset_url = "https://dl.acme.test/demo-${version}-${arch}.bin"
suffix = ".sha256"

[version.source.arch]
amd64 = "amd64"
arm64 = "arm64"
`

// noSourcePluginTOML is version_capable but declares no [version.source], so a
// "latest" request cannot be resolved to a reproducible version and is skipped
// by `cocoon lock` (the sourceless degradation case).
const noSourcePluginTOML = `[metadata]
name = "nosrc"
description = "no source fixture"
url = "https://example.test"

[install]
requires_root = false
default_method = "binary"

[install.methods.binary]
description = "binary download"

[version]
version_capable = true
`

// extraSourcePluginTOML is demoPluginTOML plus a declared [install.extra_versions]
// knob, so a workspace can set [plugins.options].demo.build_tools and have it
// carried into the lock entry's Extra.
const extraSourcePluginTOML = demoPluginTOML + `
[install.extra_versions]
build_tools = { env = "DEMO_BUILD_TOOLS", default = "35.0.0" }
`

// seedProject writes an isolated HOME, a cocoon.toml enabling the named
// plugins, and a project-overlay plugin per (id → plugin.toml) entry. It
// chdirs into the project so config.Discover finds the workspace. Returns the
// default cocoon.lock path.
func seedProject(t *testing.T, enable string, plugins map[string]string) string {
	t.Helper()
	return filepath.Join(seedProjectExtra(t, enable, "", plugins), config.DefaultLockFileName)
}

// seedProjectExtra is seedProject with an extra block of top-level TOML
// appended after [plugins] (e.g. a [lockfile] section). It returns the project
// directory so callers can assert on arbitrary output paths.
func seedProjectExtra(t *testing.T, enable, extraTOML string, plugins map[string]string) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	proj := t.TempDir()
	ws := "[container]\nservice_name = \"dev\"\nusername = \"dev\"\nimage = \"ubuntu\"\nimage_version = \"24.04\"\n\n" +
		"[plugins]\nenable = [" + enable + "]\n" + extraTOML
	require.NoError(t, os.WriteFile(filepath.Join(proj, "cocoon.toml"), []byte(ws), 0o600))
	for id, toml := range plugins {
		dir := filepath.Join(proj, ".cocoon", "plugins", id)
		require.NoError(t, os.MkdirAll(dir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "plugin.toml"), []byte(toml), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "install.binary.sh"), []byte("#!/usr/bin/env bash\necho "+id+"\n"), 0o600))
	}
	t.Chdir(proj)
	return proj
}

// TestLock_RespectsCustomLockFileName pins that `cocoon lock` writes the
// configured [lockfile].name (and not the default cocoon.lock).
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_RespectsCustomLockFileName(t *testing.T) {
	proj := seedProjectExtra(t, `"demo"`, "\n[lockfile]\nname = \"custom.lock\"\n",
		map[string]string{"demo": demoPluginTOML})
	swapFetcher(t, demoFetcher())

	_, err := runLockCmd(t)
	require.NoError(t, err)

	l, err := lockfile.Load(filepath.Join(proj, "custom.lock"))
	require.NoError(t, err, "custom.lock should be written and valid")
	_, ok := l.Find("demo")
	require.True(t, ok)
	_, defErr := os.Stat(filepath.Join(proj, "cocoon.lock"))
	require.True(t, os.IsNotExist(defErr), "default cocoon.lock must not be written")
}

// TestLock_CheckPassesWithNoVersionCapablePlugins pins that `cocoon lock --check`
// succeeds (no lock required) when the workspace enables no version-capable
// plugins, so it stays usable as a generic CI gate.
func TestLock_CheckPassesWithNoVersionCapablePlugins(t *testing.T) {
	t.Setenv("COCOON_LANG", "en") // pin locale so the English assertion is deterministic
	seedProject(t, "", nil)       // no plugins enabled → nothing to lock
	out, err := runLockCmd(t, "--check")
	require.NoError(t, err, "out=%s", out)
	require.Contains(t, out, "nothing to lock")
}

// TestLock_ConfigFlagNotAConfigFile pins that lock, like gen, takes a
// --config value that is a directory or a named pipe as a usage error
// naming --config, without waiting on the pipe.
func TestLock_ConfigFlagNotAConfigFile(t *testing.T) {
	for _, shape := range []string{"directory", "named pipe"} {
		t.Run(shape, func(t *testing.T) {
			work := t.TempDir()
			t.Setenv("HOME", filepath.Join(work, "home"))
			t.Setenv("COCOON_LANG", "en")
			t.Chdir(work)
			p := filepath.Join(work, "cfg")
			if shape == "directory" {
				require.NoError(t, os.Mkdir(p, 0o755))
			} else if err := syscall.Mkfifo(p, 0o600); err != nil {
				t.Skipf("mkfifo: %v", err)
			}
			done := make(chan error, 1)
			go func() {
				_, err := runLockCmd(t, "--config", p)
				done <- err
			}()
			select {
			case err := <-done:
				require.ErrorIs(t, err, clihelpers.ErrUsage)
				require.Contains(t, err.Error(), "--config")
				require.Contains(t, err.Error(), p)
			case <-time.After(10 * time.Second):
				t.Fatal("lock did not return: it waits on the named pipe")
			}
		})
	}
}

// TestLock_ResourcesRefusesBrokenValue pins that lock and lock --check stop on
// a [container.resources] value, at the field written.
func TestLock_ResourcesRefusesBrokenValue(t *testing.T) {
	for _, args := range [][]string{nil, {"--check"}} {
		t.Run(strings.Join(append([]string{"lock"}, args...), " "), func(t *testing.T) {
			t.Setenv("COCOON_LANG", "en")
			seedProjectExtra(t, "", "\n[container.resources]\nnofile_hard = 1\n", nil)
			_, err := runLockCmd(t, args...)
			require.ErrorIs(t, err, clihelpers.ErrFailure)
			require.Contains(t, err.Error(), "container.resources.nofile_hard: nofile_soft 65536 is above nofile_hard 1")
		})
	}
}

// TestLock_DevcontainerSettingsWithDevcontainerFalse pins that lock and
// lock --check stop on [devcontainer] settings with devcontainer = false.
func TestLock_DevcontainerSettingsWithDevcontainerFalse(t *testing.T) {
	for _, args := range [][]string{nil, {"--check"}} {
		t.Run(strings.Join(append([]string{"lock"}, args...), " "), func(t *testing.T) {
			t.Setenv("COCOON_LANG", "en")
			lockPath := filepath.Join(seedProjectExtra(t, "",
				"\n[workspace]\ndevcontainer = false\n\n[devcontainer.customizations.vscode]\nextensions = [\"a.b\"]\n",
				nil), config.DefaultLockFileName)
			_, err := runLockCmd(t, args...)
			require.ErrorIs(t, err, clihelpers.ErrFailure)
			require.Contains(t, err.Error(), "workspace.devcontainer: [devcontainer] settings cannot be combined")
			require.Contains(t, err.Error(), "devcontainer = true")
			_, statErr := os.Stat(lockPath)
			require.ErrorIs(t, statErr, os.ErrNotExist)
		})
	}
}

// TestLock_DevcontainerRefusedKeys pins that lock and lock --check stop on each
// refused [devcontainer] key.
func TestLock_DevcontainerRefusedKeys(t *testing.T) {
	cases := []struct{ name, extra, want string }{
		{"settings", "\n[devcontainer.customizations.settings]\n", "as devcontainer.customizations.vscode.settings."},
		{"extensions", "\n[devcontainer.customizations]\nextensions = []\n", "as devcontainer.customizations.vscode.extensions."},
		{"devPort", "\n[devcontainer.customizations]\ndevPort = 1\n", "as devcontainer.customizations.vscode.devPort."},
		{"mcp", "\n[devcontainer.customizations.mcp]\n", "as devcontainer.customizations.vscode.mcp."},
		{"image", "\n[devcontainer]\nimage = \"node:22\"\n", "use image and image_version in [container]"},
		{"build", "\n[devcontainer.build]\ntarget = \"dev\"\n", "in [dockerfile]"},
		{"dockerFile", "\n[devcontainer]\ndockerFile = \"Dockerfile\"\n", "in [dockerfile]"},
	}
	for _, tc := range cases {
		for _, args := range [][]string{nil, {"--check"}} {
			t.Run(strings.Join(append([]string{tc.name, "lock"}, args...), " "), func(t *testing.T) {
				t.Setenv("COCOON_LANG", "en")
				lockPath := filepath.Join(seedProjectExtra(t, "", tc.extra, nil), config.DefaultLockFileName)
				_, err := runLockCmd(t, args...)
				require.ErrorIs(t, err, clihelpers.ErrFailure)
				require.Contains(t, err.Error(), tc.want)
				_, statErr := os.Stat(lockPath)
				require.ErrorIs(t, statErr, os.ErrNotExist)
			})
		}
	}
}

// TestLock_DevcontainerKeyWarningsLeftToGen pins that lock, which writes no
// devcontainer.json, is quiet on a key gen warns about.
func TestLock_DevcontainerKeyWarningsLeftToGen(t *testing.T) {
	t.Setenv("COCOON_LANG", "en")
	seedProjectExtra(t, "", "\n[devcontainer]\nforwardPort = [3000]\n", nil)
	out, err := runLockCmd(t)
	require.NoError(t, err)
	require.NotContains(t, out, "forwardPort")
}

// runLockCmd runs cocoon lock on a fake clock, on which the waits between the
// attempts of a failing request take no time.
func runLockCmd(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	var err error
	synctest.Test(t, func(*testing.T) {
		cmd := NewCommand(&stdout, &stderr)
		cmd.SetArgs(args)
		err = cmd.Execute()
	})
	return stdout.String() + stderr.String(), err
}

//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_WritesResolvedLock(t *testing.T) {
	lockPath := seedProject(t, `"demo"`, map[string]string{"demo": demoPluginTOML})
	swapFetcher(t, demoFetcher())

	_, err := runLockCmd(t)
	require.NoError(t, err)

	l, err := lockfile.Load(lockPath)
	require.NoError(t, err)
	entry, ok := l.Find("demo")
	require.True(t, ok)
	require.Equal(t, "1.2.3", entry.Version)
	require.Equal(t, "latest", entry.Requested)
	require.Equal(t, hexA, entry.ChecksumAMD64)
	require.Equal(t, hexB, entry.ChecksumARM64)
}

//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_IdempotentReuseNoNetwork(t *testing.T) {
	seedProject(t, `"demo"`, map[string]string{"demo": demoPluginTOML})
	f := demoFetcher()
	swapFetcher(t, f)

	_, err := runLockCmd(t)
	require.NoError(t, err)
	firstCalls := f.calls
	require.Positive(t, firstCalls)

	// A second run with an up-to-date lock must reuse entries: zero new GETs.
	_, err = runLockCmd(t)
	require.NoError(t, err)
	require.Equal(t, firstCalls, f.calls, "second lock run should make no network calls")
}

//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_UpgradeReResolves(t *testing.T) {
	seedProject(t, `"demo"`, map[string]string{"demo": demoPluginTOML})
	f := demoFetcher()
	swapFetcher(t, f)

	_, err := runLockCmd(t)
	require.NoError(t, err)
	firstCalls := f.calls

	_, err = runLockCmd(t, "--upgrade")
	require.NoError(t, err)
	require.Greater(t, f.calls, firstCalls, "--upgrade should re-resolve the latest constraint")
}

//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_CheckUpToDateAndDrift(t *testing.T) {
	lockPath := seedProject(t, `"demo"`, map[string]string{"demo": demoPluginTOML})
	swapFetcher(t, demoFetcher())

	// --check before any lock exists: missing → out of date.
	_, err := runLockCmd(t, "--check")
	require.ErrorIs(t, err, clihelpers.ErrOutOfDate)

	// Write the lock, then --check passes.
	_, err = runLockCmd(t)
	require.NoError(t, err)
	_, err = runLockCmd(t, "--check")
	require.NoError(t, err)

	// Pin demo inline in the enable array (changes inputs_hash) → drift.
	wsPath := filepath.Join(filepath.Dir(lockPath), "cocoon.toml")
	body, rerr := os.ReadFile(wsPath)
	require.NoError(t, rerr)
	mutated := bytes.Replace(body, []byte(`["demo"]`), []byte(`["demo=9.9.9"]`), 1)
	require.NotEqual(t, string(body), string(mutated), "enable rewrite must change the file")
	//nolint:gosec // test path under t.TempDir
	require.NoError(t, os.WriteFile(wsPath, mutated, 0o600))
	_, err = runLockCmd(t, "--check")
	require.ErrorIs(t, err, clihelpers.ErrOutOfDate)
}

// TestLock_MalformedExistingLock pins the recovery contract: `cocoon lock`
// (write) regenerates over a corrupt existing lock instead of refusing, while
// `cocoon lock --check` reports it as a failure CI can gate on.
func TestLock_MalformedExistingLock(t *testing.T) {
	t.Setenv("COCOON_LANG", "en") // pin locale so the English "malformed" assertions are deterministic
	lockPath := seedProject(t, `"demo"`, map[string]string{"demo": demoPluginTOML})
	swapFetcher(t, demoFetcher())

	// A lock with lock_version omitted (decoded as 0) is malformed.
	require.NoError(t, os.WriteFile(lockPath, []byte("inputs_hash = \"x\"\n"), 0o600))

	// --check: malformed is a failure (not silently treated as up to date).
	out, err := runLockCmd(t, "--check")
	require.ErrorIs(t, err, clihelpers.ErrFailure, "out=%s", out)
	require.Contains(t, errOrOut(err, out), "malformed")

	// write: regenerates from scratch (warns, succeeds) and replaces the file.
	out, err = runLockCmd(t)
	require.NoError(t, err, "out=%s", out)
	require.Contains(t, out, "malformed")
	l, lerr := lockfile.Load(lockPath)
	require.NoError(t, lerr, "the regenerated lock must be valid")
	_, ok := l.Find("demo")
	require.True(t, ok)
	_, err = runLockCmd(t, "--check")
	require.NoError(t, err, "after regeneration --check passes")
}

// TestLock_MalformedExistingLockInJapanese pins that the decode error inside
// the malformed-lock messages is rendered in the user's language, line window
// included, for both the --check error and the write warning.
func TestLock_MalformedExistingLockInJapanese(t *testing.T) {
	t.Setenv("COCOON_LANG", "ja")
	lockPath := seedProject(t, `"demo"`, map[string]string{"demo": demoPluginTOML})
	swapFetcher(t, demoFetcher())
	require.NoError(t, os.WriteFile(lockPath, []byte("lock_version = 1\nbogus = 2\n"), 0o600))
	const window = "2| bogus = 2\n | ~~~~~ このキーは使えません"

	_, err := runLockCmd(t, "--check")
	require.ErrorIs(t, err, clihelpers.ErrFailure)
	var loc i18n.Localizer
	require.ErrorAs(t, err, &loc)
	require.Contains(t, loc.Localize(i18n.New(i18n.LangJA)), window)

	out, err := runLockCmd(t)
	require.NoError(t, err, "out=%s", out)
	require.Contains(t, out, "使えないキーまたはテーブルがあります")
	require.Contains(t, out, window)
}

// TestLock_InvalidLockReasonInJapanese pins that the reason a lock's content is
// refused is in the user's language, in the --check error and the write warning.
func TestLock_InvalidLockReasonInJapanese(t *testing.T) {
	t.Setenv("COCOON_LANG", "ja")
	lockPath := seedProject(t, `"demo"`, map[string]string{"demo": demoPluginTOML})
	swapFetcher(t, demoFetcher())
	require.NoError(t, os.WriteFile(lockPath, []byte("lock_version = 1\n[[plugins]]\nid = \"demo\"\n"), 0o600))
	const reason = `プラグイン "demo": version が空です`

	_, err := runLockCmd(t, "--check")
	require.ErrorIs(t, err, clihelpers.ErrFailure)
	var loc i18n.Localizer
	require.ErrorAs(t, err, &loc)
	require.Contains(t, loc.Localize(i18n.New(i18n.LangJA)), reason)

	out, err := runLockCmd(t)
	require.NoError(t, err, "out=%s", out)
	require.Contains(t, out, reason)
}

// TestLock_StopsOnLockItMustNotReplace pins that a lock that cannot be read, or
// that a newer cocoon wrote, stops every command that uses it with the same
// error, before any network call and leaving the lock as it was: such a lock is
// not known to be corrupt.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_StopsOnLockItMustNotReplace(t *testing.T) {
	write := func(t *testing.T, path, body string, mode os.FileMode) {
		t.Helper()
		require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
		require.NoError(t, os.Chmod(path, mode))
	}
	const valid = "lock_version = 1\ninputs_hash = 'x'\n"
	cases := []struct {
		name       string
		make       func(t *testing.T, path string)
		class      error
		wantEN     string // %s is the lock path
		wantJA     string
		permission bool // relies on permissions, which root ignores
	}{
		{
			name: "no_permission", make: func(t *testing.T, path string) { t.Helper(); write(t, path, valid, 0) },
			class: clihelpers.ErrFailure,
			wantEN: "Your user cannot read %s (permission denied). So cocoon cannot read it as the lock file. " +
				"Let your user read it (`chmod u+r`, and `u+x` too for a directory; if root owns it, change its owner with `sudo chown`). " +
				"Then run `cocoon lock`.",
			wantJA: "あなたのユーザーは %s を読めません（permission denied）。そのため、cocoon はこれをロックファイルとして読めません。" +
				"あなたのユーザーが読めるようにしてください（`chmod u+r`、ディレクトリなら `u+x` も。root の持ち物なら `sudo chown` で持ち主を変える）。" +
				"その後 `cocoon lock` を実行してください。",
			permission: true,
		},
		{
			name: "directory", make: func(t *testing.T, path string) { t.Helper(); require.NoError(t, os.Mkdir(path, 0o755)) },
			class: clihelpers.ErrFailure,
			wantEN: "%s is a directory, not a file. So cocoon cannot read it as the lock file. Remove or rename it. " +
				"Then run `cocoon lock`.",
			wantJA: "%s はファイルでなく、ディレクトリです。そのため、cocoon はこれをロックファイルとして読めません。消すか、名前を変えてください。" +
				"その後 `cocoon lock` を実行してください。",
		},
		{
			name: "newer_cocoon", make: func(t *testing.T, path string) { t.Helper(); write(t, path, "lock_version = 3\n", 0o600) },
			class:  clihelpers.ErrFailure,
			wantEN: "%[1]s was written by a newer cocoon (%[1]s: unsupported lock_version: file is v3, this cocoon understands v2); upgrade cocoon",
			wantJA: "%[1]s は新しい cocoon が書いたものです (%[1]s: lock_version が v3 で、この cocoon が読めるのは v2 までです)。cocoon を更新してください",
		},
		{
			name: "newer_cocoon_with_unknown_key", make: func(t *testing.T, path string) {
				t.Helper()
				write(t, path, "lock_version = 3\nnew_key = 'x'\n", 0o600)
			},
			class:  clihelpers.ErrFailure,
			wantEN: "%[1]s was written by a newer cocoon (%[1]s: unsupported lock_version: file is v3, this cocoon understands v2); upgrade cocoon",
			wantJA: "%[1]s は新しい cocoon が書いたものです (%[1]s: lock_version が v3 で、この cocoon が読めるのは v2 までです)。cocoon を更新してください",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.permission && os.Geteuid() == 0 {
				t.Skip("root ignores file permissions")
			}
			lockPath := seedProject(t, `"demo"`, map[string]string{"demo": demoPluginTOML})
			f := demoFetcher()
			swapFetcher(t, f)
			tc.make(t, lockPath)
			before, err := os.Lstat(lockPath)
			require.NoError(t, err)

			lock := func(args ...string) func() error {
				return func() error { _, err := runLockCmd(t, args...); return err }
			}
			for name, run := range map[string]func() error{
				"lock": lock(), "lock --upgrade": lock("--upgrade"), "lock --check": lock("--check"),
				"gen": func() error { return runGenCmd() }, "gen --locked": func() error { return runGenCmd("--locked") },
			} {
				err := run()
				require.ErrorIs(t, err, tc.class, name)
				require.Equal(t, fmt.Sprintf(tc.wantEN, lockPath), err.Error(), name)
				var loc i18n.Localizer
				require.ErrorAs(t, err, &loc, name)
				require.Equal(t, fmt.Sprintf(tc.wantJA, lockPath), loc.Localize(i18n.New(i18n.LangJA)), name)
				after, err := os.Lstat(lockPath)
				require.NoError(t, err, name)
				require.True(t, os.SameFile(before, after), "%s replaced the lock", name)
				require.Equal(t, before.Mode(), after.Mode(), name)
				require.Equal(t, before.ModTime(), after.ModTime(), name)
			}
			require.Zero(t, f.calls, "must stop before the network")
		})
	}
}

// TestLock_SourcelessLatestIsSkipped pins that a sourceless version_capable
// plugin requesting "latest" is skipped (not a usage error): the lock is
// written with no entry for it and a skip notice is logged.
func TestLock_SourcelessLatestIsSkipped(t *testing.T) {
	t.Setenv("COCOON_LANG", "en") // pin locale for the English "cannot be locked" assertion
	lockPath := seedProject(t, `"nosrc"`, map[string]string{"nosrc": noSourcePluginTOML})
	swapFetcher(t, demoFetcher())

	out, err := runLockCmd(t)
	require.NoError(t, err, "out=%s", out)
	require.Contains(t, out, "cannot be locked")
	require.Contains(t, out, "nosrc=<version>") // actionable pin hint
	l, lerr := lockfile.Load(lockPath)
	require.NoError(t, lerr)
	_, ok := l.Find("nosrc")
	require.False(t, ok, "sourceless latest plugin must not be locked")
}

// TestLock_SourcelessSkippedWhileSourcedLocked pins that one sourceless latest
// plugin does not abort the whole lock: a co-enabled sourced plugin is still
// resolved and recorded.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_SourcelessSkippedWhileSourcedLocked(t *testing.T) {
	lockPath := seedProject(t, `"nosrc", "demo"`, map[string]string{
		"nosrc": noSourcePluginTOML,
		"demo":  demoPluginTOML,
	})
	swapFetcher(t, demoFetcher())

	_, err := runLockCmd(t)
	require.NoError(t, err)

	l, lerr := lockfile.Load(lockPath)
	require.NoError(t, lerr)
	entry, ok := l.Find("demo")
	require.True(t, ok, "sourced plugin must still be locked")
	require.Equal(t, "1.2.3", entry.Version)
	_, ok = l.Find("nosrc")
	require.False(t, ok, "sourceless latest plugin must be skipped")
}

func errOrOut(err error, out string) string {
	if err != nil {
		return err.Error() + out
	}
	return out
}

//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_ExactPinSkipsLatestFetch(t *testing.T) {
	lockPath := seedProject(t, `"nosrc"`, map[string]string{"nosrc": noSourcePluginTOML})
	// nosrc has no source, but an exact pin needs no latest resolution and no
	// checksum (checksum kind absent → none), so lock succeeds offline.
	wsPath := filepath.Join(filepath.Dir(lockPath), "cocoon.toml")
	body, rerr := os.ReadFile(wsPath)
	require.NoError(t, rerr)
	mutated := bytes.Replace(body, []byte(`["nosrc"]`), []byte(`["nosrc=2.0.0"]`), 1)
	require.NotEqual(t, string(body), string(mutated), "enable rewrite must change the file")
	//nolint:gosec // test path under t.TempDir
	require.NoError(t, os.WriteFile(wsPath, mutated, 0o600))
	swapFetcher(t, &countingFetcher{bodies: map[string]string{}})

	_, err := runLockCmd(t)
	require.NoError(t, err)
	l, err := lockfile.Load(lockPath)
	require.NoError(t, err)
	entry, ok := l.Find("nosrc")
	require.True(t, ok)
	require.Equal(t, "2.0.0", entry.Version)
	require.Empty(t, entry.ChecksumAMD64)
}

// TestLock_ExtraDriftRelocksWithoutNetwork pins two coupled contracts: --check
// flags a changed [plugins.options] knob even though the version spec (and thus
// inputs_hash) is unchanged, and re-locking refreshes the reused entry's Extra
// from the current workspace without re-resolving (no new network calls).
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_ExtraDriftRelocksWithoutNetwork(t *testing.T) {
	opt := func(v string) string {
		return "\n[plugins.options]\ndemo = { build_tools = \"" + v + "\" }\n"
	}
	proj := seedProjectExtra(t, `"demo=1.2.3"`, opt("34.0.0"),
		map[string]string{"demo": extraSourcePluginTOML})
	lockPath := filepath.Join(proj, config.DefaultLockFileName)
	f := demoFetcher()
	swapFetcher(t, f)

	// Initial lock records the [plugins.options] knob in Extra; --check passes.
	_, err := runLockCmd(t)
	require.NoError(t, err)
	firstCalls := f.calls
	require.Positive(t, firstCalls)
	l, err := lockfile.Load(lockPath)
	require.NoError(t, err)
	entry, ok := l.Find("demo")
	require.True(t, ok)
	require.Equal(t, "34.0.0", entry.Extra["build_tools"])
	_, err = runLockCmd(t, "--check")
	require.NoError(t, err)

	// Change only the knob (version spec unchanged → inputs_hash unaffected):
	// --check must still flag the drift.
	wsPath := filepath.Join(proj, "cocoon.toml")
	body, rerr := os.ReadFile(wsPath)
	require.NoError(t, rerr)
	mutated := bytes.Replace(body, []byte(`"34.0.0"`), []byte(`"35.0.0"`), 1)
	require.NotEqual(t, string(body), string(mutated), "options rewrite must change the file")
	//nolint:gosec // test path under t.TempDir
	require.NoError(t, os.WriteFile(wsPath, mutated, 0o600))
	_, err = runLockCmd(t, "--check")
	require.ErrorIs(t, err, clihelpers.ErrOutOfDate)

	// Re-locking reuses the resolved version + checksums (no new network) but
	// refreshes Extra from the current workspace; --check then passes again.
	_, err = runLockCmd(t)
	require.NoError(t, err)
	require.Equal(t, firstCalls, f.calls, "Extra-only drift must not trigger re-resolution")
	l, err = lockfile.Load(lockPath)
	require.NoError(t, err)
	entry, ok = l.Find("demo")
	require.True(t, ok)
	require.Equal(t, "35.0.0", entry.Extra["build_tools"])
	_, err = runLockCmd(t, "--check")
	require.NoError(t, err)
}

// TestLock_ManualChecksumIsNotFetched pins that an architecture whose checksum
// is in [plugins.options] is not fetched nor recorded, and that the lock goes
// stale once the key is removed, until cocoon lock fetches it.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_ManualChecksumIsNotFetched(t *testing.T) {
	options := "\n[plugins.options]\ndemo = { checksum_amd64 = \"" + strings.Repeat("c", 64) + "\" }\n"
	proj := seedProjectExtra(t, `"demo"`, options, map[string]string{"demo": demoPluginTOML})
	lockPath := filepath.Join(proj, config.DefaultLockFileName)
	f := demoFetcher()
	amd64URL := "https://dl.acme.test/demo-1.2.3-amd64.bin.sha256"
	amd64Body := f.bodies[amd64URL]
	delete(f.bodies, amd64URL)
	swapFetcher(t, f)

	out, err := runLockCmd(t)
	require.NoError(t, err, "out=%s", out)
	l, err := lockfile.Load(lockPath)
	require.NoError(t, err)
	entry, ok := l.Find("demo")
	require.True(t, ok)
	require.Empty(t, entry.ChecksumAMD64)
	require.Equal(t, hexB, entry.ChecksumARM64)
	_, err = runLockCmd(t, "--check")
	require.NoError(t, err)
	require.NoError(t, runGenCmd())
	dockerfile, err := os.ReadFile(filepath.Join(proj, ".devcontainer", "Dockerfile"))
	require.NoError(t, err)
	require.Contains(t, string(dockerfile), `CHECKSUM_AMD64="`+strings.Repeat("c", 64)+`"`)
	require.Contains(t, string(dockerfile), `CHECKSUM_ARM64="`+hexB+`"`)

	wsPath := filepath.Join(proj, "cocoon.toml")
	body, err := os.ReadFile(wsPath)
	require.NoError(t, err)
	//nolint:gosec // test path under t.TempDir
	require.NoError(t, os.WriteFile(wsPath, []byte(strings.Replace(string(body), options, "", 1)), 0o600))
	_, err = runLockCmd(t, "--check")
	require.ErrorIs(t, err, clihelpers.ErrOutOfDate)
	f.bodies[amd64URL] = amd64Body
	_, err = runLockCmd(t)
	require.NoError(t, err)
	_, err = runLockCmd(t, "--check")
	require.NoError(t, err)
}

// amd64OnlyDemoTOML is demoPluginTOML declaring arches = ["amd64"] and no
// arm64 URL token, so locking it never needs the arm64 sidecar.
func amd64OnlyDemoTOML(t *testing.T) string {
	t.Helper()
	out := strings.Replace(demoPluginTOML, "url = \"https://example.test\"\n", "url = \"https://example.test\"\narches = [\"amd64\"]\n", 1)
	out = strings.Replace(out, "arm64 = \"arm64\"\n", "", 1)
	require.NotEqual(t, demoPluginTOML, out)
	return out
}

// TestLock_FetchesOnlyDeclaredArches pins that `cocoon lock` resolves the
// checksum only for the architectures a plugin declares in
// [metadata].arches: an amd64-only plugin locks without its arm64 sidecar
// being fetched (the stub has none, so fetching it would fail the lock).
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_FetchesOnlyDeclaredArches(t *testing.T) {
	lockPath := seedProject(t, `"demo"`, map[string]string{"demo": amd64OnlyDemoTOML(t)})
	f := demoFetcher()
	delete(f.bodies, "https://dl.acme.test/demo-1.2.3-arm64.bin.sha256")
	swapFetcher(t, f)

	out, err := runLockCmd(t)
	require.NoError(t, err, "out=%s", out)

	l, err := lockfile.Load(lockPath)
	require.NoError(t, err)
	entry, ok := l.Find("demo")
	require.True(t, ok)
	require.Equal(t, hexA, entry.ChecksumAMD64)
	require.Empty(t, entry.ChecksumARM64)
}

// TestLock_WidenedArchesRefetchAtLockedVersion pins that once a plugin adds
// an architecture to [metadata].arches, `cocoon lock --check` reports the
// entry without that checksum as stale, and `cocoon lock` fetches the missing
// checksum at the locked version instead of reusing the entry or moving a
// "latest" entry to a newer release.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_WidenedArchesRefetchAtLockedVersion(t *testing.T) {
	for _, enable := range []string{`"demo=1.2.3"`, `"demo"`} {
		t.Run(enable, func(t *testing.T) {
			lockPath := seedProject(t, enable, map[string]string{"demo": amd64OnlyDemoTOML(t)})
			f := demoFetcher()
			delete(f.bodies, "https://dl.acme.test/demo-1.2.3-arm64.bin.sha256")
			swapFetcher(t, f)
			out, err := runLockCmd(t)
			require.NoError(t, err, "out=%s", out)

			// Widen to both architectures; upstream has meanwhile released 1.3.0,
			// whose sidecars are not stubbed, so resolving "latest" would fail.
			pluginToml := filepath.Join(filepath.Dir(lockPath), ".cocoon", "plugins", "demo", "plugin.toml")
			require.NoError(t, os.WriteFile(pluginToml, []byte(demoPluginTOML), 0o600))
			f = demoFetcher()
			f.bodies["https://api.github.com/repos/acme/demo/releases/latest"] = `{"tag_name":"1.3.0"}`
			swapFetcher(t, f)

			_, err = runLockCmd(t, "--check")
			require.ErrorIs(t, err, clihelpers.ErrOutOfDate)
			require.Contains(t, err.Error(), "arm64")

			out, err = runLockCmd(t)
			require.NoError(t, err, "out=%s", out)
			l, err := lockfile.Load(lockPath)
			require.NoError(t, err)
			entry, ok := l.Find("demo")
			require.True(t, ok)
			require.Equal(t, "1.2.3", entry.Version)
			require.Equal(t, hexA, entry.ChecksumAMD64)
			require.Equal(t, hexB, entry.ChecksumARM64)

			_, err = runLockCmd(t, "--check")
			require.NoError(t, err)
		})
	}
}

// TestLock_NarrowedArchesDropChecksum pins that once a plugin drops an
// architecture from [metadata].arches, `cocoon lock` drops its checksum from the
// reused entry without fetching anything, and that `cocoon lock --check` passes
// before and after.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_NarrowedArchesDropChecksum(t *testing.T) {
	cases := []struct{ enable, arch, wantAMD64, wantARM64 string }{
		{`"demo=1.2.3"`, "amd64", hexA, ""},
		{`"demo"`, "amd64", hexA, ""},
		{`"demo"`, "arm64", "", hexB},
	}
	for _, tc := range cases {
		t.Run(tc.enable+"/"+tc.arch, func(t *testing.T) {
			lockPath := seedProject(t, tc.enable, map[string]string{"demo": demoPluginTOML})
			swapFetcher(t, demoFetcher())
			out, err := runLockCmd(t)
			require.NoError(t, err, "out=%s", out)

			narrowed := strings.Replace(demoPluginTOML, "url = \"https://example.test\"\n", "url = \"https://example.test\"\narches = [\""+tc.arch+"\"]\n", 1)
			require.NotEqual(t, demoPluginTOML, narrowed)
			pluginToml := filepath.Join(filepath.Dir(lockPath), ".cocoon", "plugins", "demo", "plugin.toml")
			require.NoError(t, os.WriteFile(pluginToml, []byte(narrowed), 0o600))
			f := &countingFetcher{bodies: map[string]string{}}
			swapFetcher(t, f)

			_, err = runLockCmd(t, "--check")
			require.NoError(t, err)
			out, err = runLockCmd(t)
			require.NoError(t, err, "out=%s", out)
			l, err := lockfile.Load(lockPath)
			require.NoError(t, err)
			entry, ok := l.Find("demo")
			require.True(t, ok)
			require.Equal(t, "1.2.3", entry.Version)
			require.Equal(t, tc.wantAMD64, entry.ChecksumAMD64)
			require.Equal(t, tc.wantARM64, entry.ChecksumARM64)
			_, err = runLockCmd(t, "--check")
			require.NoError(t, err)
			require.Zero(t, f.calls)
		})
	}
}

// TestLock_StopsOnSharedChecksumMismatch pins that lock and lock --check stop,
// as gen does, on two different hand-typed checksums of a shared_checksum
// plugin, with the location and in the user's language, without writing the lock.
func TestLock_StopsOnSharedChecksumMismatch(t *testing.T) {
	options := "[plugins.options.android-sdk]\nchecksum_amd64 = \"" + hexA + "\"\nchecksum_arm64 = \"" + hexB + "\"\n"
	for lang, want := range map[string]string{
		"en": `plugins.options.android-sdk.checksum_arm64: plugin "android-sdk" downloads the same file on every architecture`,
		"ja": `plugins.options.android-sdk.checksum_arm64: プラグイン "android-sdk" は、どのアーキテクチャでも同じファイルをダウンロードします`,
	} {
		for _, args := range [][]string{nil, {"--check"}} {
			t.Run(strings.Join(append([]string{lang, "lock"}, args...), " "), func(t *testing.T) {
				t.Setenv("COCOON_LANG", lang)
				proj := seedProjectExtra(t, `"android-sdk=14742923"`, options, nil)
				out, err := runLockCmd(t, args...)
				require.ErrorIs(t, err, clihelpers.ErrFailure, "out=%s", out)
				var loc i18n.Localizer
				require.ErrorAs(t, err, &loc)
				require.Contains(t, loc.Localize(i18n.New(i18n.Detect())), want)
				_, statErr := os.Stat(filepath.Join(proj, config.DefaultLockFileName))
				require.True(t, os.IsNotExist(statErr), "cocoon.lock must not be written")
			})
		}
	}
}

// TestLock_SourcelessPinReusedWithoutChecksums pins that an exact-pinned
// plugin with no [version.source] is reused offline: its entry never carries
// a checksum, which must not count as missing.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_SourcelessPinReusedWithoutChecksums(t *testing.T) {
	seedProject(t, `"nosrc=2.0.0"`, map[string]string{"nosrc": noSourcePluginTOML})
	f := &countingFetcher{bodies: map[string]string{}}
	swapFetcher(t, f)
	_, err := runLockCmd(t)
	require.NoError(t, err)
	_, err = runLockCmd(t)
	require.NoError(t, err)
	_, err = runLockCmd(t, "--check")
	require.NoError(t, err)
	require.Zero(t, f.calls)
}

// TestLock_StopsOnUnknownPlugin pins that cocoon lock and lock --check stop on
// an enable entry no layer resolves, instead of writing or passing an empty lock.
func TestLock_StopsOnUnknownPlugin(t *testing.T) {
	for _, args := range [][]string{nil, {"--check"}} {
		t.Run(strings.Join(append([]string{"lock"}, args...), " "), func(t *testing.T) {
			t.Setenv("COCOON_LANG", "en")
			lockPath := seedProject(t, `"nosuch=1.0.0"`, nil)
			out, err := runLockCmd(t, args...)
			require.ErrorIs(t, err, clihelpers.ErrFailure, "out=%s", out)
			require.NotErrorIs(t, err, clihelpers.ErrUsage)
			require.Contains(t, err.Error(), `plugins.enable.0: unknown plugin "nosuch"`)
			_, statErr := os.Stat(lockPath)
			require.True(t, os.IsNotExist(statErr), "cocoon.lock must not be written")
		})
	}
}

// TestLock_StopsOnVolumeOutsideHome pins that lock and lock --check stop on a
// [volumes] value not below the home, or inside a volume of cocoon's or of an
// enabled plugin, as gen does, without writing the lock.
func TestLock_StopsOnVolumeOutsideHome(t *testing.T) {
	cases := []struct{ name, value, enable, want string }{
		{name: "outside", value: "/opt/data", want: "volumes.data: /opt/data is not below the home /home/dev"},
		{name: "inside-local", value: "/home/${USERNAME}/.local/share", want: "volumes.data: /home/${USERNAME}/.local/share is inside ~/.local, a volume of cocoon's"},
		{name: "inside-plugin", value: "/home/${USERNAME}/.bun/install/cache", enable: `"bun"`, want: "volumes.data: /home/${USERNAME}/.bun/install/cache is inside ~/.bun, the volume of plugin"},
	}
	for _, args := range [][]string{nil, {"--check"}} {
		for _, tc := range cases {
			t.Run(strings.Join(append([]string{"lock"}, args...), " ")+"/"+tc.name, func(t *testing.T) {
				t.Setenv("COCOON_LANG", "en")
				proj := seedProjectExtra(t, tc.enable, "\n[volumes]\ndata = \""+tc.value+"\"\n", nil)
				out, err := runLockCmd(t, args...)
				require.ErrorIs(t, err, clihelpers.ErrFailure, "out=%s", out)
				require.NotErrorIs(t, err, clihelpers.ErrUsage)
				require.Contains(t, err.Error(), tc.want)
				_, statErr := os.Stat(filepath.Join(proj, config.DefaultLockFileName))
				require.True(t, os.IsNotExist(statErr), "cocoon.lock must not be written")
			})
		}
	}
}

// TestLock_StopsOnMountOverlap pins that lock and lock --check stop, as gen
// does, on two mounts at one place or a mount at a place cocoon keeps, with
// one error and without writing the lock.
func TestLock_StopsOnMountOverlap(t *testing.T) {
	cases := []struct{ name, extra, want string }{
		{
			name:  "mounts-reserved",
			extra: "\n[[mounts]]\nsource = \"./x\"\ntarget = \"/home/${USERNAME}/.local\"\n",
			want:  "mounts.0.target: /home/dev/.local is a place cocoon mounts itself",
		},
		{
			name:  "home_files-mounts",
			extra: "\n[home_files]\nfiles = [\".gitconfig\"]\n\n[[mounts]]\nsource = \"./x\"\ntarget = \"/home/${USERNAME}/.gitconfig\"\n",
			want:  "home_files.files.0: /home/dev/.gitconfig is also mounted by mounts.0.target. Docker Compose keeps one mount per place and silently drops the other: remove one of the two entries",
		},
		{
			name:  "volumes-workspace",
			extra: "\n[volumes]\ndata = \"/home/${USERNAME}/workspace/dev\"\n",
			want:  "volumes.data: /home/dev/workspace/dev is also mounted by workspace.dir. Docker Compose keeps one mount per place and silently drops the other: remove one of the two entries",
		},
		{
			name:  "home_files-in-cocoon-dir",
			extra: "\n[home_files]\nfiles = [\".cocoon/certs\"]\n\n[certificates]\nenable = true\n",
			want:  "home_files.files.0: " + "~/.cocoon/certs is inside ~/.cocoon, where cocoon keeps its own files on the host (your plugins in ~/.cocoon/plugins, the certificates of [certificates] in ~/.cocoon/certs): `cocoon gen` would put a file among them. Choose a file outside ~/.cocoon, or use [[mounts]] to put a host file at that place in the container",
		},
		{
			name:  "home_files-in-cocoon-dir-case",
			extra: "\n[home_files]\nfiles = [\".Cocoon/certs\"]\n\n[certificates]\nenable = true\n",
			want:  "home_files.files.0: " + "~/.Cocoon/certs differs from ~/.cocoon or a path inside it only in letter case: on a host whose file system ignores case (the macOS default) it is that path, where cocoon keeps its own files (your plugins in ~/.cocoon/plugins, the certificates of [certificates] in ~/.cocoon/certs), and `cocoon gen` would put a file there. Choose a file outside ~/.cocoon (another letter case does not take it outside), or use [[mounts]] to put a host file at that place in the container",
		},
	}
	for _, args := range [][]string{nil, {"--check"}} {
		for _, tc := range cases {
			t.Run(strings.Join(append([]string{"lock"}, args...), " ")+"/"+tc.name, func(t *testing.T) {
				t.Setenv("COCOON_LANG", "en")
				proj := seedProjectExtra(t, "", tc.extra, nil)
				out, err := runLockCmd(t, args...)
				require.ErrorIs(t, err, clihelpers.ErrFailure, "out=%s", out)
				require.Contains(t, err.Error(), tc.want)
				var verr *config.ValidationError
				require.ErrorAs(t, err, &verr)
				require.Len(t, verr.Errors, 1)
				_, statErr := os.Stat(filepath.Join(proj, config.DefaultLockFileName))
				require.True(t, os.IsNotExist(statErr), "cocoon.lock must not be written")
			})
		}
	}
}

// TestLock_StopsOnVolumeNameClash pins that lock and lock --check stop, as gen
// does, on two volumes with one key or Docker name and on a plugin volume at a
// place cocoon mounts itself, without writing the lock.
func TestLock_StopsOnVolumeNameClash(t *testing.T) {
	const badVolTOML = "[metadata]\nname = \"Bad Vol\"\ndescription = \"x\"\nurl = \"https://example.test\"\n\n" +
		"[install]\nrequires_root = false\nvolumes = [\"/home/${USERNAME}/.local\"]\ndefault_method = \"binary\"\n\n" +
		"[install.methods.binary]\ndescription = \"x\"\n"
	cases := []struct {
		name, enable, extra, want string
		plugins                   map[string]string
	}{
		{
			name:  "volumes-key-local",
			extra: "\n[volumes]\nlocal = \"/home/${USERNAME}/.x\"\n",
			want:  `volumes.local: the volume key "local" is also used by cocoon (~/.local)`,
		},
		{
			name:  "docker-name",
			extra: "\n[volumes]\nx_y = \"/home/${USERNAME}/.y\"\n\n[services.dev_x]\nimage = \"busybox\"\nvolumes = { y = \"/var/lib/y\" }\n",
			want:  `services.dev_x.volumes.y: the Docker volume "${COMPOSE_PROJECT_NAME}_dev_x_y" is also the volume of volumes.x_y`,
		},
		{
			name:    "plugin-volume-reserved",
			enable:  `"badvol"`,
			want:    "plugins.enable: plugin 'badvol' puts a volume on /home/${USERNAME}/.local",
			plugins: map[string]string{"badvol": badVolTOML},
		},
	}
	for _, args := range [][]string{nil, {"--check"}} {
		for _, tc := range cases {
			t.Run(strings.Join(append([]string{"lock"}, args...), " ")+"/"+tc.name, func(t *testing.T) {
				t.Setenv("COCOON_LANG", "en")
				proj := seedProjectExtra(t, tc.enable, tc.extra, tc.plugins)
				out, err := runLockCmd(t, args...)
				require.ErrorIs(t, err, clihelpers.ErrFailure, "out=%s", out)
				require.Contains(t, err.Error(), tc.want)
				var verr *config.ValidationError
				require.ErrorAs(t, err, &verr)
				require.Len(t, verr.Errors, 1)
				_, statErr := os.Stat(filepath.Join(proj, config.DefaultLockFileName))
				require.True(t, os.IsNotExist(statErr), "cocoon.lock must not be written")
			})
		}
	}
}

// TestLock_PassesWithHomeFilesAndInsideWorkspace pins that the [volumes] check
// lock now runs leaves alone what only gen looked at before: [home_files]
// entries and a volume inside the workspace.
//
//nolint:paralleltest // mutates cwd/HOME.
func TestLock_PassesWithHomeFilesAndInsideWorkspace(t *testing.T) {
	seedProjectExtra(t, "", "\n[home_files]\nfiles = [\".gitconfig\"]\n\n[volumes]\nnm = \"/home/${USERNAME}/workspace/dev/node_modules\"\n", nil)
	for _, args := range [][]string{nil, {"--check"}} {
		out, err := runLockCmd(t, args...)
		require.NoError(t, err, "lock %v: out=%s", args, out)
	}
}

// TestLock_RelockClearsDrift pins that every stop on a drifted lock is cleared
// by running cocoon lock: before it, gen, gen --locked and lock --check all stop;
// after it, all three pass (a sourceless "latest" left unlocked still fails
// gen --locked, which asks for a pin rather than cocoon lock).
func TestLock_RelockClearsDrift(t *testing.T) {
	cases := []struct {
		name, before, after  string
		lockedStillFailsWith string
	}{
		{name: "pin_changed", before: `"demo"`, after: `"demo=1.2.3"`},
		{name: "plugin_removed", before: `"demo", "demo2"`, after: `"demo"`},
		{name: "no_lockable_plugin_left", before: `"demo"`, after: ""},
		{name: "sourceless_unpinned", before: `"nosrc=1.0.0"`, after: `"nosrc"`, lockedStillFailsWith: `determined automatically: nosrc; set a version in [plugins].enable`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("COCOON_LANG", "en")
			plugins := map[string]string{"demo": demoPluginTOML, "demo2": demoPluginTOML, "nosrc": noSourcePluginTOML}
			lockPath := seedProject(t, tc.before, plugins)
			swapFetcher(t, demoFetcher())
			_, err := runLockCmd(t)
			require.NoError(t, err)

			wsPath := filepath.Join(filepath.Dir(lockPath), "cocoon.toml")
			body, rerr := os.ReadFile(wsPath)
			require.NoError(t, rerr)
			mutated := strings.Replace(string(body), "enable = ["+tc.before+"]", "enable = ["+tc.after+"]", 1)
			require.NotEqual(t, string(body), mutated)
			//nolint:gosec // test path under t.TempDir
			require.NoError(t, os.WriteFile(wsPath, []byte(mutated), 0o600))

			for _, args := range [][]string{nil, {"--locked"}} {
				require.ErrorIs(t, runGenCmd(args...), clihelpers.ErrOutOfDate, "gen %v before relock", args)
			}
			_, err = runLockCmd(t, "--check")
			require.ErrorIs(t, err, clihelpers.ErrOutOfDate, "lock --check before relock")

			_, err = runLockCmd(t)
			require.NoError(t, err)
			_, err = runLockCmd(t, "--check")
			require.NoError(t, err, "lock --check after relock")
			require.NoError(t, runGenCmd(), "gen after relock")
			err = runGenCmd("--locked")
			if tc.lockedStillFailsWith == "" {
				require.NoError(t, err, "gen --locked after relock")
			} else {
				require.ErrorIs(t, err, clihelpers.ErrFailure)
				require.Contains(t, err.Error(), tc.lockedStillFailsWith)
			}
		})
	}
}

func runGenCmd(args ...string) error {
	var stdout, stderr bytes.Buffer
	cmd := gencli.NewCommand(&stdout, &stderr)
	cmd.SetArgs(args)
	return cmd.Execute()
}

// TestLock_SymlinkedProjectPlugin pins that cocoon lock resolves a project
// plugin directory placed as a symlink to a directory outside the layer.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_SymlinkedProjectPlugin(t *testing.T) {
	lockPath := seedProject(t, `"demo"`, map[string]string{"demo": demoPluginTOML})
	pluginDir := filepath.Join(filepath.Dir(lockPath), ".cocoon", "plugins", "demo")
	target := filepath.Join(t.TempDir(), "demo")
	require.NoError(t, os.Rename(pluginDir, target))
	require.NoError(t, os.Symlink(target, pluginDir))
	swapFetcher(t, demoFetcher())

	out, err := runLockCmd(t)
	require.NoError(t, err, "out=%s", out)
	l, err := lockfile.Load(lockPath)
	require.NoError(t, err)
	entry, ok := l.Find("demo")
	require.True(t, ok, "the linked plugin must be locked")
	require.Equal(t, "1.2.3", entry.Version)
}

// TestLock_NotDirectoryProjectPlugin pins that cocoon lock stops, naming the
// entry, when the enabled id's project entry is a file, and writes no lock.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_NotDirectoryProjectPlugin(t *testing.T) {
	lockPath := seedProject(t, `"demo"`, map[string]string{"demo": demoPluginTOML})
	pluginDir := filepath.Join(filepath.Dir(lockPath), ".cocoon", "plugins", "demo")
	require.NoError(t, os.RemoveAll(pluginDir))
	require.NoError(t, os.WriteFile(pluginDir, []byte("x\n"), 0o600))
	swapFetcher(t, demoFetcher())

	out, err := runLockCmd(t)
	require.ErrorIs(t, err, clihelpers.ErrFailure, "out=%s", out)
	require.ErrorContains(t, err, pluginDir+" is not a directory")
	require.NoFileExists(t, lockPath)
}

// TestLock_StopsOnEnvComposeName pins that lock and lock --check read the
// config through the same validation as gen, so a COMPOSE_* name in [env]
// stops them before cocoon.lock is written.
func TestLock_StopsOnEnvComposeName(t *testing.T) {
	for _, args := range [][]string{nil, {"--check"}} {
		t.Run(strings.Join(append([]string{"lock"}, args...), " "), func(t *testing.T) {
			t.Setenv("COCOON_LANG", "en")
			proj := seedProjectExtra(t, "", "\n[env]\nCOMPOSE_PROJECT_NAME = \"outer\"\n", nil)
			out, err := runLockCmd(t, args...)
			require.ErrorIs(t, err, clihelpers.ErrFailure, "out=%s", out)
			require.Contains(t, err.Error(), "env.COMPOSE_PROJECT_NAME: COMPOSE_PROJECT_NAME is read by docker compose")
			_, statErr := os.Stat(filepath.Join(proj, config.DefaultLockFileName))
			require.True(t, os.IsNotExist(statErr), "cocoon.lock must not be written")
		})
	}
}

// TestLock_RejectsMethodsNotEnabled pins that cocoon lock stops on a
// [plugins.methods] key missing from [plugins].enable and writes no lock.
func TestLock_RejectsMethodsNotEnabled(t *testing.T) {
	t.Setenv("COCOON_LANG", "en")
	proj := seedProjectExtra(t, "", "\n[plugins.methods]\nnosuch = \"binary\"\n", nil)
	for _, args := range [][]string{nil, {"--check"}} {
		out, err := runLockCmd(t, args...)
		require.ErrorIs(t, err, clihelpers.ErrFailure, "args=%v out=%s", args, out)
		require.Contains(t, err.Error(), `plugins.methods.nosuch: plugin "nosuch" is not in [plugins].enable`)
	}
	_, statErr := os.Stat(filepath.Join(proj, config.DefaultLockFileName))
	require.ErrorIs(t, statErr, os.ErrNotExist)
}

// TestLock_RejectsUndeclaredPluginSettings pins that cocoon lock and lock
// --check stop on a [plugins.methods] value or a [plugins.options] key the
// enabled plugin does not declare, with the entry's location, and write no
// lock (lock used to record the undeclared key).
func TestLock_RejectsUndeclaredPluginSettings(t *testing.T) {
	cases := []struct{ name, extra, want string }{
		{"method", "\n[plugins.methods]\ndemo = \"nosuch\"\n", `plugins.methods.demo: plugin "demo" declares no install method "nosuch"; use one of: binary`},
		{"option", "\n[plugins.options.demo]\nfoo = \"1\"\n", `plugins.options.demo.foo: plugin "demo" declares no options`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("COCOON_LANG", "en")
			proj := seedProjectExtra(t, `"demo"`, tc.extra, map[string]string{"demo": demoPluginTOML})
			swapFetcher(t, demoFetcher())
			for _, args := range [][]string{nil, {"--check"}} {
				out, err := runLockCmd(t, args...)
				require.ErrorIs(t, err, clihelpers.ErrFailure, "args=%v out=%s", args, out)
				require.Contains(t, err.Error(), tc.want, "args=%v", args)
			}
			_, statErr := os.Stat(filepath.Join(proj, config.DefaultLockFileName))
			require.ErrorIs(t, statErr, os.ErrNotExist)
		})
	}
}

// failingFetcher fails the test on any GET: the path under test must not touch
// the network.
type failingFetcher struct{ t *testing.T }

func (f failingFetcher) Get(_ context.Context, url string) ([]byte, error) {
	f.t.Errorf("unexpected network call: %s", url)
	return nil, fmt.Errorf("failingFetcher: %s", url)
}

func (f failingFetcher) SHA256(ctx context.Context, url string) (string, error) {
	b, err := f.Get(ctx, url)
	return string(b), err
}

func (f failingFetcher) Size(ctx context.Context, url string) (int64, error) {
	_, err := f.Get(ctx, url)
	return 0, err
}

func (f failingFetcher) Modified(ctx context.Context, url string) (time.Time, error) {
	_, err := f.Get(ctx, url)
	return time.Time{}, err
}

// rewriteDemoPlugin replaces old with next in the project-layer demo plugin.toml.
func rewriteDemoPlugin(t *testing.T, lockPath, old, next string) {
	t.Helper()
	path := filepath.Join(filepath.Dir(lockPath), ".cocoon", "plugins", "demo", "plugin.toml")
	body, err := os.ReadFile(path)
	require.NoError(t, err)
	mutated := strings.Replace(string(body), old, next, 1)
	require.NotEqual(t, string(body), mutated)
	//nolint:gosec // test path under t.TempDir
	require.NoError(t, os.WriteFile(path, []byte(mutated), 0o600))
}

// TestLock_ChecksumSourceChangeRefetchesAtLockedVersion pins that after the
// plugin's checksum source changes, gen --locked and lock --check stop, and
// cocoon lock fetches the checksums from the new source at the locked version
// (not a newer "latest"); the lock it writes then passes lock --check.
func TestLock_ChecksumSourceChangeRefetchesAtLockedVersion(t *testing.T) {
	for _, enable := range []string{`"demo=1.2.3"`, `"demo"`} {
		t.Run(enable, func(t *testing.T) {
			t.Setenv("COCOON_LANG", "en")
			lockPath := seedProject(t, enable, map[string]string{"demo": demoPluginTOML})
			swapFetcher(t, demoFetcher())
			_, err := runLockCmd(t)
			require.NoError(t, err)

			rewriteDemoPlugin(t, lockPath, "demo-${version}-${arch}.bin", "demo-${version}-${arch}.tar.gz")
			// Upstream has meanwhile released 1.3.0, whose sidecars are not stubbed.
			f := &countingFetcher{bodies: map[string]string{
				"https://api.github.com/repos/acme/demo/releases/latest": `{"tag_name":"1.3.0"}`,
				"https://dl.acme.test/demo-1.2.3-amd64.tar.gz.sha256":    hexB,
				"https://dl.acme.test/demo-1.2.3-arm64.tar.gz.sha256":    hexA,
			}}
			swapFetcher(t, f)

			require.ErrorIs(t, runGenCmd("--locked"), clihelpers.ErrOutOfDate)
			_, err = runLockCmd(t, "--check")
			require.ErrorIs(t, err, clihelpers.ErrOutOfDate)
			require.Contains(t, err.Error(), `entry for "demo" has no record of its checksum source, or one that differs`)

			out, err := runLockCmd(t)
			require.NoError(t, err, "out=%s", out)
			l, err := lockfile.Load(lockPath)
			require.NoError(t, err)
			entry, ok := l.Find("demo")
			require.True(t, ok)
			require.Equal(t, "1.2.3", entry.Version)
			require.Equal(t, hexB, entry.ChecksumAMD64)
			require.Equal(t, hexA, entry.ChecksumARM64)
			require.Len(t, entry.ChecksumSourceHash, 64)
			require.Equal(t, 2, f.calls, "only the two new sidecars are fetched")

			_, err = runLockCmd(t, "--check")
			require.NoError(t, err)
			require.NoError(t, runGenCmd("--locked"))
		})
	}
}

// TestLock_ChecksumSourceToNoneDropsChecksumsWithoutNetwork pins that when the
// plugin stops fetching checksums ([version.source.checksum] type = "none"),
// the entry's old checksums are stale, also when the entry records no source
// digest, and cocoon lock rewrites it at the locked version with no checksum
// and no network call.
func TestLock_ChecksumSourceToNoneDropsChecksumsWithoutNetwork(t *testing.T) {
	for _, tc := range []struct{ enable, digest string }{
		{`"demo=1.2.3"`, "kept"}, {`"demo"`, "kept"}, {`"demo=1.2.3"`, "absent"},
	} {
		t.Run(tc.enable+"/"+tc.digest, func(t *testing.T) {
			t.Setenv("COCOON_LANG", "en")
			lockPath := seedProject(t, tc.enable, map[string]string{"demo": demoPluginTOML})
			swapFetcher(t, demoFetcher())
			_, err := runLockCmd(t)
			require.NoError(t, err)
			if tc.digest == "absent" {
				l, lerr := lockfile.Load(lockPath)
				require.NoError(t, lerr)
				l.Plugins[0].ChecksumSourceHash = ""
				require.NoError(t, lockfile.Save(lockPath, l))
			}

			rewriteDemoPlugin(t, lockPath, `type = "sidecar"`, `type = "none"`)
			swapFetcher(t, failingFetcher{t: t})

			_, err = runLockCmd(t, "--check")
			require.ErrorIs(t, err, clihelpers.ErrOutOfDate)
			require.Contains(t, err.Error(), `entry for "demo" has no record of its checksum source, or one that differs`)

			out, err := runLockCmd(t)
			require.NoError(t, err, "out=%s", out)
			l, err := lockfile.Load(lockPath)
			require.NoError(t, err)
			entry, ok := l.Find("demo")
			require.True(t, ok)
			require.Equal(t, "1.2.3", entry.Version)
			require.Empty(t, entry.ChecksumAMD64)
			require.Empty(t, entry.ChecksumARM64)
			require.Empty(t, entry.ChecksumSourceHash)

			_, err = runLockCmd(t, "--check")
			require.NoError(t, err)
		})
	}
}

// TestLock_DotCocoonConfigLocksBesideIt pins that a config in <proj>/.cocoon/
// reads the project plugin layer at <proj>/.cocoon/plugins and writes / checks
// cocoon.lock beside the config (<proj>/.cocoon/cocoon.lock), not in <proj>,
// from <proj>, from inside .cocoon/ and from .COCOON where the file system
// says it is .cocoon.
func TestLock_DotCocoonConfigLocksBesideIt(t *testing.T) {
	for _, cwd := range []string{".", ".cocoon", ".COCOON"} {
		t.Run(cwd, func(t *testing.T) {
			proj := seedProjectExtra(t, `"demo"`, "", map[string]string{"demo": demoPluginTOML})
			require.NoError(t, os.Rename(filepath.Join(proj, "cocoon.toml"), filepath.Join(proj, ".cocoon", "cocoon.toml")))
			fsxtest.LinkOtherCase(t, proj, ".cocoon", ".COCOON")
			t.Chdir(filepath.Join(proj, cwd))
			swapFetcher(t, demoFetcher())

			lockPath := filepath.Join(proj, ".cocoon", config.DefaultLockFileName)
			out, err := runLockCmd(t)
			require.NoError(t, err, "out=%s", out)
			require.Contains(t, out, lockPath)
			l, err := lockfile.Load(lockPath)
			require.NoError(t, err)
			_, ok := l.Find("demo")
			require.True(t, ok)
			_, rootErr := os.Stat(filepath.Join(proj, config.DefaultLockFileName))
			require.True(t, os.IsNotExist(rootErr), "cocoon.lock must not be written in the project root")

			out, err = runLockCmd(t, "--check")
			require.NoError(t, err, "out=%s", out)
		})
	}
}

// TestLock_StopsOnTwoConfigs pins that lock stops with ErrTwoConfigs (exit 1)
// and writes no lock when the project holds two config files.
//
//nolint:paralleltest // mutates cwd/HOME.
func TestLock_StopsOnTwoConfigs(t *testing.T) {
	proj := seedProjectExtra(t, `"demo"`, "", map[string]string{"demo": demoPluginTOML})
	body, err := os.ReadFile(filepath.Join(proj, "cocoon.toml"))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(proj, ".cocoon", "cocoon.toml"), body, 0o600)) //nolint:gosec // under t.TempDir

	_, err = runLockCmd(t)
	require.ErrorIs(t, err, config.ErrTwoConfigs)
	require.ErrorIs(t, err, clihelpers.ErrFailure)
	for _, p := range []string{filepath.Join(proj, config.DefaultLockFileName), filepath.Join(proj, ".cocoon", config.DefaultLockFileName)} {
		_, statErr := os.Stat(p)
		require.True(t, os.IsNotExist(statErr), "%s must not be written", p)
	}
}
