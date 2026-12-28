//nolint:testpackage // internal test swaps the unexported defaultFetcher and clock.
package lockcli

import (
	"fmt"
	"maps"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/i18n"
	"github.com/sukekyo26/cocoon/internal/lockfile"
)

const (
	upgradeEnable = `"alpha", "beta", "pinned=1.0.0", "nosrc", "plain"`
	upgradeExtra  = "\n[plugins.options]\nbeta = { build_tools = \"36.0.0\" }\n"
)

// acmePlugin is demoPluginTOML released as acme/<id>.
func acmePlugin(id string) string { return strings.ReplaceAll(demoPluginTOML, "demo", id) }

func upgradePlugins() map[string]string {
	return map[string]string{
		"alpha":  acmePlugin("alpha"),
		"beta":   strings.ReplaceAll(extraSourcePluginTOML, "demo", "beta"),
		"pinned": acmePlugin("pinned"),
		"nosrc":  noSourcePluginTOML,
		"plain":  strings.Replace(noSourcePluginTOML, "version_capable = true", "version_capable = false", 1),
	}
}

// acmeFetcher serves version as the latest of every id, with its checksums.
func acmeFetcher(version string, ids ...string) *countingFetcher {
	f := &countingFetcher{bodies: map[string]string{}}
	for _, id := range ids {
		f.bodies["https://api.github.com/repos/acme/"+id+"/releases/latest"] = fmt.Sprintf(`{"tag_name":%q}`, version)
		f.bodies["https://dl.acme.test/"+id+"-"+version+"-amd64.bin.sha256"] = hexA
		f.bodies["https://dl.acme.test/"+id+"-"+version+"-arm64.bin.sha256"] = hexB
	}
	return f
}

// seedUpgrade locks every plugin of upgradePlugins at 1.0.0, then releases 2.0.0
// of all of them. It returns the lock path, the lock and the fetcher.
func seedUpgrade(t *testing.T) (string, string, *countingFetcher) {
	t.Helper()
	t.Setenv("COCOON_LANG", "en")
	lockPath := seedProjectExtra(t, upgradeEnable, upgradeExtra, upgradePlugins()) + "/cocoon.lock"
	swapFetcher(t, acmeFetcher("1.0.0", "alpha", "beta", "pinned"))
	out, err := runLockCmd(t)
	require.NoError(t, err, "out=%s", out)
	f := acmeFetcher("2.0.0", "alpha", "beta", "pinned")
	swapFetcher(t, f)
	return lockPath, readLock(t, lockPath), f
}

// lockBlocks splits a lock file into its header (key "") and its entries by id,
// byte for byte.
func lockBlocks(t *testing.T, lock string) map[string]string {
	t.Helper()
	parts := strings.Split(lock, "[[plugins]]\n")
	blocks := map[string]string{"": parts[0]}
	for _, p := range parts[1:] {
		id, _, ok := strings.Cut(strings.TrimPrefix(p, "id = '"), "'")
		require.True(t, ok, p)
		blocks[id] = strings.TrimRight(p, "\n")
	}
	return blocks
}

// TestLock_UpgradeIDs pins that --upgrade with ids changes the entries of those
// plugins and no byte of the others, and what it says about each.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_UpgradeIDs(t *testing.T) {
	const (
		pinnedWarning = `"pinned" was not upgraded: [plugins].enable pins its version ("pinned=1.0.0"). To upgrade it, ` +
			"change the version there and run `cocoon lock`"
		plainWarning = `"plain" was not upgraded: cocoon.lock does not record its version`
	)
	cases := []struct {
		name     string
		args     []string
		upgraded []string
		calls    int
		want     []string
		not      []string
	}{
		{
			"one",
			[]string{"--upgrade", "alpha"},
			[]string{"alpha"},
			3,
			[]string{"Locked alpha 2.0.0 (was 1.0.0)\n", "Reused beta 1.0.0\n", "Reused pinned 1.0.0\n"},
			[]string{"not upgraded"},
		},
		{"flag last", []string{"alpha", "--upgrade"}, []string{"alpha"}, 3, []string{"Locked alpha 2.0.0 (was 1.0.0)\n"}, nil},
		{"twice", []string{"--upgrade", "alpha", "alpha"}, []string{"alpha"}, 3, []string{"Locked alpha 2.0.0 (was 1.0.0)\n"}, nil},
		{
			"two",
			[]string{"--upgrade", "beta", "alpha"},
			[]string{"alpha", "beta"},
			6,
			[]string{"Locked alpha 2.0.0 (was 1.0.0)\n", "Locked beta 2.0.0 (was 1.0.0)\n"},
			nil,
		},
		{
			"mixed with ones that cannot move",
			[]string{"--upgrade", "plain", "pinned", "nosrc", "alpha", "pinned"},
			[]string{"alpha"},
			3,
			[]string{"Locked alpha 2.0.0 (was 1.0.0)\n", "Skipped nosrc", pinnedWarning, plainWarning},
			[]string{`"nosrc" was not upgraded`},
		},
		{"only ones that cannot move", []string{"--upgrade", "pinned", "plain"}, nil, 0, []string{pinnedWarning, plainWarning}, nil},
		{
			"no ids",
			[]string{"--upgrade"},
			[]string{"alpha", "beta"},
			6,
			[]string{"Locked alpha 2.0.0\n", "Locked beta 2.0.0\n"},
			[]string{"not upgraded"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			lockPath, before, f := seedUpgrade(t)
			out, err := runLockCmd(t, tc.args...)
			require.NoError(t, err)
			wrote := strings.Index(out, "Wrote ")
			require.Positive(t, wrote)
			for _, s := range tc.want {
				require.Equal(t, 1, strings.Count(out, s), "%q in\n%s", s, out)
				if strings.Contains(s, "not upgraded") {
					require.Greater(t, strings.Index(out, s), wrote, "the warning stands after the result")
				}
			}
			for _, s := range tc.not {
				require.NotContains(t, out, s)
			}
			want := lockBlocks(t, before)
			require.Len(t, want, 4) // the header, alpha, beta and pinned
			for _, id := range tc.upgraded {
				want[id] = strings.Replace(want[id], "version = '1.0.0'", "version = '2.0.0'", 1)
			}
			require.Equal(t, want, lockBlocks(t, readLock(t, lockPath)))
			require.Equal(t, tc.calls, f.calls, "only the upgraded plugins are asked about")
			_, err = runLockCmd(t, "--check")
			require.NoError(t, err)
		})
	}
}

// TestLock_UpgradeIDsRefused pins that a call that names no enabled plugin, or
// takes no ids, stops as a usage error before the network and the lock file.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_UpgradeIDsRefused(t *testing.T) {
	cases := []struct {
		name   string
		args   []string
		en, ja string
	}{
		{
			"not enabled, every one named",
			[]string{"--upgrade", "alpha", "Beta", "nope", "Beta"},
			`not in [plugins].enable: "Beta", "nope". Check the spelling (case matters)`,
			`[plugins].enable にありません: "Beta", "nope"。つづり（大文字と小文字は別）`,
		},
		{"not enabled first", []string{"--upgrade", "nope", "alpha"}, `enable: "nope". `, `ありません: "nope"。`},
		{"empty", []string{"--upgrade", ""}, `enable: "". `, `ありません: ""。`},
		{
			"with a version",
			[]string{"--upgrade", "nope", "pinned=1.0.0"},
			`not plugin ids in [plugins].enable: "nope", "pinned=1.0.0". Write only the id`,
			`id ではありません: "nope", "pinned=1.0.0"。`,
		},
		{
			"no --upgrade",
			[]string{"alpha", "beta"},
			"only with --upgrade: `cocoon lock --upgrade <id>...`", "付けたときだけです: `cocoon lock --upgrade <id>...`",
		},
		{"--upgrade=false", []string{"--upgrade=false", "alpha"}, "only with --upgrade", "付けたときだけです"},
		{"--check", []string{"--check", "alpha"}, "--check takes no plugin ids", "--check は id を取りません"},
		{"--check --upgrade", []string{"--check", "--upgrade", "alpha"}, "--check takes no plugin ids", "--check は id を取りません"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			lockPath, before, f := seedUpgrade(t)
			_, err := runLockCmd(t, tc.args...)
			require.ErrorIs(t, err, clihelpers.ErrUsage)
			require.Contains(t, err.Error(), tc.en)
			var loc i18n.Localizer
			require.ErrorAs(t, err, &loc)
			require.Contains(t, loc.Localize(i18n.New(i18n.LangJA)), tc.ja)
			require.Zero(t, f.calls)
			require.Equal(t, before, readLock(t, lockPath))
		})
	}
}

// TestLock_UpgradeIDsSameVersion pins that an upgrade that finds nothing newer
// says so and leaves the file as it is.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_UpgradeIDsSameVersion(t *testing.T) {
	lockPath, before, _ := seedUpgrade(t)
	swapFetcher(t, acmeFetcher("1.0.0", "alpha"))
	out, err := runLockCmd(t, "--upgrade", "alpha")
	require.NoError(t, err)
	require.Contains(t, out, "Locked alpha 1.0.0 (the same version as before)\n")
	require.Equal(t, before, readLock(t, lockPath))
}

// TestLock_UpgradeIDsLocksTheMissing pins that a plugin the lock lacks is locked,
// named or not, as cocoon lock does, while a locked one not named stays.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_UpgradeIDsLocksTheMissing(t *testing.T) {
	for _, tc := range []struct {
		name, id string
		locked   bool
		want     map[string]string
	}{
		{"the named one", "alpha", true, map[string]string{"alpha": "2.0.0", "beta": "1.0.0", "pinned": "1.0.0"}},
		{"another one", "beta", true, map[string]string{"alpha": "2.0.0", "beta": "2.0.0", "pinned": "1.0.0"}},
		{"no lock file", "alpha", false, map[string]string{"alpha": "2.0.0", "beta": "2.0.0", "pinned": "1.0.0"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lockPath, _, f := seedUpgrade(t)
			for _, arch := range []string{"amd64", "arm64"} {
				f.bodies["https://dl.acme.test/pinned-1.0.0-"+arch+".bin.sha256"] = hexA
			}
			l, err := lockfile.Load(lockPath)
			require.NoError(t, err)
			require.Equal(t, "alpha", l.Plugins[0].ID)
			l.Plugins = l.Plugins[1:]
			require.NoError(t, lockfile.Save(lockPath, l))
			if !tc.locked {
				require.NoError(t, os.Remove(lockPath))
			}
			out, err := runLockCmd(t, "--upgrade", tc.id)
			require.NoError(t, err)
			require.Contains(t, out, "Locked alpha 2.0.0\n", "nothing was locked to compare with")
			l, err = lockfile.Load(lockPath)
			require.NoError(t, err)
			got := map[string]string{}
			for _, p := range l.Plugins {
				got[p.ID] = p.Version
			}
			require.Equal(t, tc.want, got)
		})
	}
}

// TestLock_UpgradeIDsNewPin pins that a named plugin whose pin this run locks is
// not said to be left as it is, whatever the lock had for it before.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_UpgradeIDsNewPin(t *testing.T) {
	const moved = "Locked pinned 2.0.0 (was 1.0.0)\n"
	for _, tc := range []struct{ name, before, want string }{
		{"another pin", "=1.0.0", moved},
		{"no pin", "latest", moved},
		{"not locked", "", "Locked pinned 2.0.0\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lockPath, _, _ := seedUpgrade(t)
			l, err := lockfile.Load(lockPath)
			require.NoError(t, err)
			require.Equal(t, "pinned", l.Plugins[2].ID)
			l.Plugins[2].Requested = tc.before
			if tc.before == "" {
				l.Plugins = l.Plugins[:2]
			}
			require.NoError(t, lockfile.Save(lockPath, l))
			toml := strings.Replace(readLock(t, "cocoon.toml"), "pinned=1.0.0", "pinned=2.0.0", 1)
			require.NoError(t, os.WriteFile("cocoon.toml", []byte(toml), 0o600))

			out, err := runLockCmd(t, "--upgrade", "pinned")
			require.NoError(t, err)
			require.Contains(t, out, tc.want)
			require.NotContains(t, out, "not upgraded")

			out, err = runLockCmd(t, "--upgrade", "pinned")
			require.NoError(t, err)
			require.Contains(t, out, `"pinned" was not upgraded`, "now it is left as it is")
		})
	}
}

// TestLock_UpgradeIDsNamesTheLockFile pins that the warning has the name set in
// [lockfile].name.
func TestLock_UpgradeIDsNamesTheLockFile(t *testing.T) {
	t.Setenv("COCOON_LANG", "en")
	seedProjectExtra(t, `"plain"`, "\n[lockfile]\nname = \"custom.lock\"\n", upgradePlugins())
	out, err := runLockCmd(t, "--upgrade", "plain")
	require.NoError(t, err)
	require.Contains(t, out, `"plain" was not upgraded: custom.lock does not record its version`)
}

// TestLock_UpgradeIDsMalformedLock pins that ids stop on a malformed lock, which
// a run without them regenerates: that would move the other plugins too.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_UpgradeIDsMalformedLock(t *testing.T) {
	lockPath, _, f := seedUpgrade(t)
	require.NoError(t, os.WriteFile(lockPath, []byte("broken"), 0o600))
	_, err := runLockCmd(t, "--upgrade", "alpha")
	require.ErrorIs(t, err, clihelpers.ErrFailure)
	require.Contains(t, err.Error(), "is malformed")
	require.Contains(t, err.Error(), "run `cocoon lock` to regenerate it")
	require.Zero(t, f.calls)
	require.Equal(t, "broken", readLock(t, lockPath))
}

// TestLock_UpgradeIDsMinReleaseAge pins that the age limit holds for a named
// plugin, and how its notes read next to the version locked before.
func TestLock_UpgradeIDsMinReleaseAge(t *testing.T) {
	const tooNew = "the latest, 2.0.0, was published on 2026-12-16"
	for _, tc := range []struct {
		name, want string
		older      []string
	}{
		{"an older one is taken", "Locked demo 1.9.0 (was 1.2.3) (" + tooNew + ", less than 7 day(s) ago)\n", []string{"1.9.0"}},
		{"none is old enough", "Kept demo 1.2.3: " + tooNew + ", and no version published 7 day(s) ago or earlier was found\n", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			swapClock(t)
			t.Setenv("COCOON_LANG", "en")
			lockPath := seedProjectExtra(t, `"demo"`, minAgeTOML, map[string]string{"demo": demoPluginTOML}) + "/cocoon.lock"
			f := demoFetcher()
			f.bodies[demoReleases+"latest"] = `{"tag_name":"1.2.3","published_at":"2026-01-01T00:00:00Z"}`
			swapFetcher(t, f)
			lockVersion(t, lockPath, "latest", "1.2.3", demoPluginTOML)
			swapFetcher(t, agedFetcher(tc.older...))
			out, err := runLockCmd(t, "--upgrade", "demo")
			require.NoError(t, err)
			require.Contains(t, out, tc.want)
		})
	}
}

// TestLock_UpgradeIDsDownload pins that a computed checksum of a plugin not named
// survives, that --download is not limited to the ids, and that a computed
// checksum stands next to the version locked before.
func TestLock_UpgradeIDsDownload(t *testing.T) {
	t.Setenv("COCOON_LANG", "en")
	lockPath := seedProject(t, `"alpha", "demo"`, map[string]string{
		"alpha": acmePlugin("alpha"), "demo": githubAssetPluginTOML(t),
	})
	fetch := func(alpha string) *countingFetcher {
		f := undigestedFetcher()
		maps.Copy(f.bodies, acmeFetcher(alpha, "alpha").bodies)
		return f
	}
	swapFetcher(t, fetch("1.0.0"))
	_, err := runLockCmd(t)
	require.NoError(t, err)
	require.Empty(t, demoEntry(t, lockPath).ChecksumComputed)

	swapFetcher(t, fetch("2.0.0"))
	out, err := runLockCmd(t, "--upgrade", "alpha", "--download")
	require.NoError(t, err)
	require.Contains(t, out, "Locked alpha 2.0.0 (was 1.0.0)\n")
	require.Equal(t, "1.2.3", demoEntry(t, lockPath).Version)
	require.Equal(t, bothArches, demoEntry(t, lockPath).ChecksumComputed)

	demo := lockBlocks(t, readLock(t, lockPath))["demo"]
	swapFetcher(t, acmeFetcher("3.0.0", "alpha"))
	_, err = runLockCmd(t, "--upgrade", "alpha")
	require.NoError(t, err)
	require.Equal(t, demo, lockBlocks(t, readLock(t, lockPath))["demo"])

	swapFetcher(t, &countingFetcher{bodies: map[string]string{
		demoReleases + "latest":        release("1.3.0", "", ""),
		demoReleases + "tags/v1.3.0":   release("1.3.0", "", ""),
		demoFiles + "1.3.0/demo-amd64": hexA,
		demoFiles + "1.3.0/demo-arm64": hexB,
	}})
	out, err = runLockCmd(t, "--upgrade", "demo", "--download")
	require.NoError(t, err)
	require.Contains(t, out, "Locked demo 1.3.0 (SHA-256 computed from the download, not published by the upstream) (was 1.2.3)\n")
}
