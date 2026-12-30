//nolint:testpackage // internal test swaps the unexported defaultFetcher seam.
package lockcli

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/i18n"
	"github.com/sukekyo26/cocoon/internal/lockfile"
	"github.com/sukekyo26/cocoon/internal/plugin/resolve"
)

const abcEnable = `"alpha", "beta", "gamma"`

// abcPlugins are three plugins, each released as acme/<id>. beta takes the option
// build_tools.
func abcPlugins() map[string]string {
	return map[string]string{
		"alpha": acmePlugin("alpha"),
		"beta":  strings.ReplaceAll(extraSourcePluginTOML, "demo", "beta"),
		"gamma": acmePlugin("gamma"),
	}
}

// lockedVersions returns the version of every entry of the lock at lockPath.
func lockedVersions(t *testing.T, lockPath string) map[string]string {
	t.Helper()
	l, err := lockfile.Load(lockPath)
	require.NoError(t, err)
	versions := map[string]string{}
	for _, p := range l.Plugins {
		versions[p.ID] = p.Version
	}
	return versions
}

// setEnable rewrites the [plugins].enable of the project of lockPath.
func setEnable(t *testing.T, lockPath, old, next string) {
	t.Helper()
	path := filepath.Join(filepath.Dir(lockPath), "cocoon.toml")
	body := readFile(t, path)
	require.Contains(t, body, "enable = ["+old+"]")
	body = strings.Replace(body, "enable = ["+old+"]", "enable = ["+next+"]", 1)
	require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
}

// requireStops checks that gen, gen --locked and lock --check all stop on the lock.
func requireStops(t *testing.T) {
	t.Helper()
	require.ErrorIs(t, runGenCmd(), clihelpers.ErrOutOfDate)
	require.ErrorIs(t, runGenCmd("--locked"), clihelpers.ErrOutOfDate)
	_, err := runLockCmd(t, "--check")
	require.ErrorIs(t, err, clihelpers.ErrOutOfDate)
}

// requirePasses checks that gen, gen --locked and lock --check all take the lock.
func requirePasses(t *testing.T) {
	t.Helper()
	require.NoError(t, runGenCmd())
	require.NoError(t, runGenCmd("--locked"))
	_, err := runLockCmd(t, "--check")
	require.NoError(t, err)
}

// TestLock_FailureDoesNotStopTheOthers pins that the plugins around one that
// fails are locked, that the lock without it stops gen, and that the next run
// asks only about it.
func TestLock_FailureDoesNotStopTheOthers(t *testing.T) {
	t.Setenv("COCOON_LANG", "en")
	lockPath := seedProject(t, abcEnable, abcPlugins())
	swapFetcher(t, acmeFetcher("1.0.0", "alpha", "gamma"))
	out, err := runLockCmd(t)
	require.ErrorIs(t, err, clihelpers.ErrFailure)
	require.Contains(t, out, "Could not lock beta\n")
	require.Equal(t, map[string]string{"alpha": "1.0.0", "gamma": "1.0.0"}, lockedVersions(t, lockPath))
	requireStops(t)

	f := acmeFetcher("1.0.0", "beta")
	swapFetcher(t, f)
	out, err = runLockCmd(t)
	require.NoError(t, err, out)
	require.Equal(t, 3, f.calls, "the latest version of beta and its two checksums")
	requirePasses(t)
}

// TestLock_ListsEveryFailure pins the whole error of two failures, as the binary
// renders it, in both languages.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_ListsEveryFailure(t *testing.T) {
	seedProject(t, abcEnable, abcPlugins())
	swapFetcher(t, acmeFetcher("1.0.0", "beta"))
	_, err := runLockCmd(t)
	require.ErrorIs(t, err, clihelpers.ErrFailure)
	var loc i18n.Localizer
	require.ErrorAs(t, err, &loc)
	const alpha, gamma = "https://api.github.com/repos/acme/alpha/releases/latest", "https://api.github.com/repos/acme/gamma/releases/latest"
	for lang, want := range map[i18n.Lang][2]string{
		i18n.LangEN: {
			"could not lock 2 of 3 plugin(s). Fix what is listed below, then run the same command again:",
			"To lock without the upstream, write this in the config file:",
		},
		i18n.LangJA: {
			"3 個のうち 2 個を lock できませんでした。下を直して、同じコマンドをもう一度実行してください:",
			"上流なしで lock するには、設定ファイルに次を書いてください:",
		},
	} {
		failure := func(id, url string) string {
			return "\n  " + id + ": countingFetcher: no stub for " + url + "\n  " + want[1] +
				"\n    [plugins].enable: \"" + id + "=<version>\"\n    [plugins.options]." + id + ": checksum_amd64, checksum_arm64"
		}
		require.Equal(t, want[0]+failure("alpha", alpha)+failure("gamma", gamma), loc.Localize(i18n.New(lang)))
	}
}

// TestLock_UpgradeFailureKeepsTheVersion pins that --upgrade records the versions
// it found and keeps the one of the plugin that failed, a lock gen takes.
func TestLock_UpgradeFailureKeepsTheVersion(t *testing.T) {
	t.Setenv("COCOON_LANG", "en")
	lockPath := seedProject(t, abcEnable, abcPlugins())
	swapFetcher(t, acmeFetcher("1.0.0", "alpha", "beta", "gamma"))
	_, err := runLockCmd(t)
	require.NoError(t, err)
	swapFetcher(t, acmeFetcher("2.0.0", "alpha", "gamma"))
	out, err := runLockCmd(t, "--upgrade")
	require.ErrorIs(t, err, clihelpers.ErrFailure)
	require.Contains(t, out, "Could not lock beta; 1.0.0 stays recorded, as before\n")
	require.Equal(t, map[string]string{"alpha": "2.0.0", "beta": "1.0.0", "gamma": "2.0.0"}, lockedVersions(t, lockPath))
	requirePasses(t)
}

// TestLock_KeptEntryFollowsTheConfig pins that the entry kept after a failure takes
// a changed [plugins.options], so that gen takes the lock.
func TestLock_KeptEntryFollowsTheConfig(t *testing.T) {
	t.Setenv("COCOON_LANG", "en")
	proj := seedProjectExtra(t, `"beta"`, "\n[plugins.options]\nbeta = { build_tools = \"35.0.0\" }\n", abcPlugins())
	swapFetcher(t, acmeFetcher("1.0.0", "beta"))
	_, err := runLockCmd(t)
	require.NoError(t, err)
	path := filepath.Join(proj, "cocoon.toml")
	require.NoError(t, os.WriteFile(path, []byte(strings.Replace(readFile(t, path), "35.0.0", "36.0.0", 1)), 0o600))
	swapFetcher(t, acmeFetcher("2.0.0"))
	_, err = runLockCmd(t, "--upgrade")
	require.ErrorIs(t, err, clihelpers.ErrFailure)
	l, err := lockfile.Load(filepath.Join(proj, "cocoon.lock"))
	require.NoError(t, err)
	entry, ok := l.Find("beta")
	require.True(t, ok)
	require.Equal(t, "1.0.0", entry.Version)
	require.Equal(t, map[string]string{"build_tools": "36.0.0"}, entry.Extra)
	requirePasses(t)
}

// TestLock_KeptEntryUnverifiedWarns pins that an entry without a checksum, kept
// after a failure, is warned about as a reused one is.
func TestLock_KeptEntryUnverifiedWarns(t *testing.T) {
	t.Setenv("COCOON_LANG", "en")
	seedProject(t, `"demo"`, map[string]string{"demo": githubAssetPluginTOML(t)})
	swapFetcher(t, undigestedFetcher())
	_, err := runLockCmd(t)
	require.NoError(t, err)
	swapFetcher(t, &countingFetcher{})
	out, err := runLockCmd(t, "--upgrade")
	require.ErrorIs(t, err, clihelpers.ErrFailure)
	require.Contains(t, out, "demo 1.2.3 stays unverified for amd64/arm64")
}

// TestLock_FailedPinCanBeTakenBack pins that after a pin that fails, the config file
// as it was before matches the lock again.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_FailedPinCanBeTakenBack(t *testing.T) {
	lockPath := seedProject(t, abcEnable, abcPlugins())
	swapFetcher(t, acmeFetcher("1.0.0", "alpha", "beta", "gamma"))
	_, err := runLockCmd(t)
	require.NoError(t, err)
	before := readFile(t, lockPath)

	const pinned = `"alpha", "beta=9.9.9", "gamma"`
	setEnable(t, lockPath, abcEnable, pinned)
	_, err = runLockCmd(t)
	require.ErrorIs(t, err, clihelpers.ErrFailure)
	requireStops(t)
	setEnable(t, lockPath, pinned, abcEnable)
	requirePasses(t)
	require.Equal(t, before, readFile(t, lockPath))
}

// TestLock_UnconfirmedPinIsNotRecorded pins that a pin that could not be asked about
// is not written when another plugin failed, as the next run would reuse it
// without asking: that run finds that the version does not exist.
func TestLock_UnconfirmedPinIsNotRecorded(t *testing.T) {
	tagURL := demoReleases + "tags/v99.0.0"
	const other = "https://api.github.com/repos/acme/alpha/releases/latest"
	for name, locked := range map[string]string{"new": "", "recorded_before": "1.2.3"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("COCOON_LANG", "en")
			t.Setenv("GITHUB_TOKEN", "")
			const enable = `"nosrc=1", "demo=99.0.0", "alpha"`
			lockPath := seedProject(t, enable, map[string]string{
				"nosrc": noSourcePluginTOML, "demo": noChecksumTOML(t), "alpha": acmePlugin("alpha"),
			})
			want := map[string]string{"nosrc": "1"}
			if locked != "" {
				want["demo"] = locked
				require.NoError(t, lockfile.Save(lockPath, &lockfile.Lock{
					LockVersion: lockfile.Version, InputsHash: hexB,
					Plugins: []lockfile.LockPlugin{{ID: "demo", Requested: "=" + locked, Version: locked}},
				}))
			}
			swapRecorder(t, upstream{"GET " + tagURL: 0, "GET " + other: 0})
			out, err := runLockCmd(t)
			require.ErrorIs(t, err, clihelpers.ErrFailure)
			require.Contains(t, err.Error(), "could not lock 2 of 3 plugin(s)")
			require.Contains(t, err.Error(), "\n  demo: not recorded, as it is not known whether version 99.0.0 exists: demo: the request to the upstream failed: ")
			require.NotContains(t, out, "Locked demo")
			require.Equal(t, want, lockedVersions(t, lockPath))

			swapRecorder(t, nil)
			_, err = runLockCmd(t)
			require.ErrorContains(t, err, "demo: version 99.0.0 was not found upstream")
		})
	}
}

// TestLock_UnconfirmedPinsHaveTheirOwnReason pins that each pin that could not be
// asked about is listed with the request for it.
func TestLock_UnconfirmedPinsHaveTheirOwnReason(t *testing.T) {
	demoURL := demoReleases + "tags/v9.9.9"
	const otherURL = "https://api.github.com/repos/acme/other/releases/tags/v1.0.0"
	for name, code := range map[string]int{"no_connection": 0, "403": 403} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("COCOON_LANG", "en")
			t.Setenv("GITHUB_TOKEN", "")
			seedProject(t, `"demo=9.9.9", "other=1.0.0", "alpha"`, map[string]string{
				"demo": noChecksumTOML(t), "other": strings.ReplaceAll(noChecksumTOML(t), "demo", "other"), "alpha": acmePlugin("alpha"),
			})
			swapRecorder(t, upstream{
				"GET " + demoURL: code, "GET " + otherURL: code, "GET https://api.github.com/repos/acme/alpha/releases/latest": code,
			})
			_, err := runLockCmd(t)
			require.ErrorIs(t, err, clihelpers.ErrFailure)
			for id, url := range map[string]string{"demo": demoURL, "other": otherURL} {
				_, reason, ok := strings.Cut(err.Error(), "\n  "+id+": not recorded")
				require.True(t, ok, err.Error())
				reason, _, _ = strings.Cut(reason, "\n")
				require.Contains(t, reason, "exists: "+id+": ")
				require.Contains(t, reason, url)
			}
		})
	}
}

// TestLock_WarnsOfTheUnconfirmedPinsItRecorded pins the warning about a pin that was
// recorded, and only about that, when one after it then fails.
func TestLock_WarnsOfTheUnconfirmedPinsItRecorded(t *testing.T) {
	t.Setenv("COCOON_LANG", "en")
	lockPath := seedProject(t, `"demo=1.2.3", "other=v"`, map[string]string{
		"demo": noChecksumTOML(t), "other": strings.ReplaceAll(noChecksumTOML(t), "demo", "other"),
	})
	swapRecorder(t, upstream{
		"GET " + demoReleases + "tags/v1.2.3":                         500,
		"GET https://api.github.com/repos/acme/other/releases/tags/v": 500,
	})
	out, err := runLockCmd(t)
	require.ErrorIs(t, err, lockfile.ErrEmptyVersion)
	require.Equal(t, map[string]string{"demo": "1.2.3"}, lockedVersions(t, lockPath))
	require.Contains(t, out, "Locked without confirming that the version exists: demo 1.2.3. ")
}

// TestLock_UpgradeFailureStillSaysWhatWasNotUpgraded pins that the warning about a
// named plugin whose version is pinned comes also when another one failed.
func TestLock_UpgradeFailureStillSaysWhatWasNotUpgraded(t *testing.T) {
	t.Setenv("COCOON_LANG", "en")
	seedProject(t, `"alpha=1.0.0", "beta"`, abcPlugins())
	swapFetcher(t, acmeFetcher("1.0.0", "alpha", "beta"))
	_, err := runLockCmd(t)
	require.NoError(t, err)
	swapFetcher(t, acmeFetcher("2.0.0"))
	out, err := runLockCmd(t, "--upgrade", "alpha", "beta")
	require.ErrorIs(t, err, clihelpers.ErrFailure)
	require.Contains(t, out, `"alpha" was not upgraded: [plugins].enable pins its version`)
}

// TestLock_UnlockableVersionFailsAlone pins that a version the lock file does not
// take, as an upstream can publish anything, does not keep the others out of it.
func TestLock_UnlockableVersionFailsAlone(t *testing.T) {
	t.Setenv("COCOON_LANG", "en")
	lockPath := seedProject(t, abcEnable, abcPlugins())
	f := acmeFetcher("1.0.0", "alpha", "gamma")
	maps.Copy(f.bodies, acmeFetcher("1$x", "beta").bodies)
	swapFetcher(t, f)
	out, err := runLockCmd(t)
	require.ErrorIs(t, err, lockfile.ErrUnsafeVersion)
	require.ErrorContains(t, err, `plugin "beta": version contains an unsafe character`)
	require.NotContains(t, out, "Locked beta")
	require.Equal(t, map[string]string{"alpha": "1.0.0", "gamma": "1.0.0"}, lockedVersions(t, lockPath))
}

// TestLock_NothingToRecord pins that no lock is written, and a malformed one is
// left as it is, when every plugin fails and none has an entry; a plugin that is
// locked replaces the malformed one.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_NothingToRecord(t *testing.T) {
	const malformed = "lock_version = [\n"
	for _, tc := range []struct {
		name, before string
		locked       []string
	}{
		{"no_lock", "", nil},
		{"malformed", malformed, nil},
		{"malformed_and_one_locked", malformed, []string{"alpha"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lockPath := seedProject(t, abcEnable, abcPlugins())
			if tc.before != "" {
				require.NoError(t, os.WriteFile(lockPath, []byte(tc.before), 0o600))
			}
			swapFetcher(t, acmeFetcher("1.0.0", tc.locked...))
			_, err := runLockCmd(t)
			require.ErrorIs(t, err, clihelpers.ErrFailure)
			if tc.locked != nil {
				require.Equal(t, map[string]string{"alpha": "1.0.0"}, lockedVersions(t, lockPath))
				return
			}
			require.Equal(t, tc.before, readLock(t, lockPath))
			if tc.before == "" {
				require.NoFileExists(t, lockPath)
			}
		})
	}
}

// TestLock_SaveFailureKeepsTheOthers pins that when the lock cannot be written, the
// error still lists the plugins that failed.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_SaveFailureKeepsTheOthers(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes anywhere")
	}
	t.Setenv("COCOON_LANG", "en")
	for name, locked := range map[string][]string{"one_failed": {"alpha", "gamma"}, "none_failed": {"alpha", "beta", "gamma"}} {
		t.Run(name, func(t *testing.T) {
			lockPath := seedProject(t, abcEnable, abcPlugins())
			swapFetcher(t, acmeFetcher("1.0.0", locked...))
			dir := filepath.Dir(lockPath)
			require.NoError(t, os.Chmod(dir, 0o500))
			t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) //nolint:errcheck // for the removal of t.TempDir
			out, err := runLockCmd(t)
			require.ErrorIs(t, err, clihelpers.ErrFailure)
			require.ErrorIs(t, err, os.ErrPermission)
			require.NotContains(t, out, "Wrote")
			if name == "one_failed" {
				require.ErrorContains(t, err, "could not lock 1 of 3 plugin(s)")
				require.ErrorContains(t, err, "\n  beta: ")
			} else {
				require.NotContains(t, err.Error(), "could not lock")
			}
		})
	}
}

// TestLock_UnreachableHostIsAskedOnce pins that a host that does not answer the first
// plugin is not asked for the next, whose failure names its own URL.
func TestLock_UnreachableHostIsAskedOnce(t *testing.T) {
	t.Setenv("COCOON_LANG", "en")
	t.Setenv("GITHUB_TOKEN", "")
	const alpha, gamma = "https://api.github.com/repos/acme/alpha/releases/latest", "https://api.github.com/repos/acme/gamma/releases/latest"
	seedProject(t, `"alpha", "gamma"`, abcPlugins())
	up := swapRecorder(t, upstream{"GET " + alpha: 0, "GET " + gamma: 0})
	_, err := runLockCmd(t)
	require.ErrorIs(t, err, clihelpers.ErrFailure)
	require.Equal(t, []string{alpha, alpha, alpha}, up.asked)
	require.Equal(t, 1, strings.Count(err.Error(), alpha), err.Error())
	require.Equal(t, 1, strings.Count(err.Error(), gamma), err.Error())
	var status *resolve.StatusError
	require.NotErrorAs(t, err, &status)
}
