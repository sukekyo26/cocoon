//nolint:testpackage // internal test swaps the unexported defaultFetcher and clock.
package lockcli

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/lockfile"
	"github.com/sukekyo26/cocoon/internal/plugin/resolve"
)

const (
	minAgeTOML  = "\n[lockfile]\nmin_release_age_days = 7\n"
	demoTextURL = "https://dl.acme.test/VERSION"
	demoList    = "https://api.github.com/repos/acme/demo/releases?per_page=20&page=1"
)

var demoTextTOML = strings.Replace(demoPluginTOML, `type = "github-release"
repo = "acme/demo"`, `type = "text"
url = "`+demoTextURL+`"`, 1)

// swapClock makes it noon, 17 December 2026.
func swapClock(t *testing.T) {
	t.Helper()
	prev := clock
	clock = func() time.Time { return time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { clock = prev })
}

// agedFetcher serves demo 2.0.0, a day old, over the older versions given, all
// of 1 December, with a checksum for every version.
func agedFetcher(older ...string) *countingFetcher {
	f := demoFetcher()
	f.bodies[demoReleases+"latest"] = `{"tag_name":"2.0.0","published_at":"2026-12-16T09:00:00Z"}`
	items := make([]string, 0, len(older))
	for _, v := range older {
		items = append(items, `{"tag_name":"`+v+`","published_at":"2026-12-01T00:00:00Z"}`)
	}
	f.bodies[demoList] = "[" + strings.Join(items, ",") + "]"
	for _, v := range append(older, "2.0.0") {
		f.bodies["https://dl.acme.test/demo-"+v+"-amd64.bin.sha256"] = hexA
		f.bodies["https://dl.acme.test/demo-"+v+"-arm64.bin.sha256"] = hexB
	}
	return f
}

// TestLock_MinReleaseAge covers what the command locks, by what is locked before
// (entry: "<requested> <version>", "" for no lock file) and what the upstream
// has. A kept entry keeps its checksums: the upstream's are other ones.
//
//nolint:paralleltest // mutates defaultFetcher and clock globals + cwd/HOME.
func TestLock_MinReleaseAge(t *testing.T) {
	swapClock(t)
	t.Setenv("WORKSPACE_LANG", "en")
	hexOld := strings.Repeat("e", 64)
	cases := []struct {
		name    string
		toml    string
		entry   string
		older   []string
		want    string // "" when the command stops
		kept    bool
		message string
	}{
		{
			"first lock", demoPluginTOML, "",
			[]string{"1.9.0"},
			"1.9.0", false,
			"Locked demo 1.9.0 (the latest, 2.0.0, was published on 2026-12-16, less than 7 day(s) ago)",
		},
		{
			"first lock, none old enough", demoPluginTOML, "", nil, "", false,
			`demo: no version published 7 day(s) ago or earlier was found (the latest, 2.0.0, was published on 2026-12-16). Set a version in [plugins].enable: "demo=<version>"`,
		},
		{
			"first lock, no date", demoTextTOML, "", nil, "", false,
			"demo: cannot tell when its latest version, 2.0.0, was published",
		},
		{"upgrade to a newer one", demoPluginTOML, "latest 1.8.0", []string{"1.9.0"}, "1.9.0", false, "Locked demo 1.9.0"},
		{
			"upgrade, the locked one is newer", demoPluginTOML, "latest 1.9.5",
			[]string{"1.9.0"},
			"1.9.5", true,
			"Kept demo 1.9.5: the latest, 2.0.0, was published on 2026-12-16, less than 7 day(s) ago, and the newest version that is old enough, 1.9.0",
		},
		{"upgrade, the locked one is the latest", demoPluginTOML, "latest 2.0.0", []string{"1.9.0"}, "2.0.0", true, "Kept demo 2.0.0"},
		{
			"upgrade, none old enough", demoPluginTOML, "latest 1.9.5", nil, "1.9.5", true,
			"Kept demo 1.9.5: the latest, 2.0.0, was published on 2026-12-16, and no version published 7 day(s) ago or earlier was found",
		},
		{
			"upgrade, no date", demoTextTOML, "latest 1.9.5", nil, "1.9.5", true,
			"Kept demo 1.9.5: cannot tell when the latest, 2.0.0, was published",
		},
		{"upgrade, the upstream took the locked one back", demoPluginTOML, "latest 2.1.0", []string{"1.9.0"}, "1.9.0", false, "Locked demo 1.9.0"},
		{"upgrade, took it back and none old enough", demoPluginTOML, "latest 2.1.0", nil, "", false, "demo: no version published"},
		{"upgrade, took it back and no date", demoTextTOML, "latest 2.1.0", nil, "", false, "demo: cannot tell when"},
		{"from a pin, the pin is newer", demoPluginTOML, "=1.9.5 1.9.5", []string{"1.9.0"}, "1.9.5", true, "Kept demo 1.9.5"},
		{"from a pin, the pin is older", demoPluginTOML, "=1.8.0 1.8.0", []string{"1.9.0"}, "1.9.0", false, "Locked demo 1.9.0"},
		{"from a pin of a prerelease", demoPluginTOML, "=1.9.0-rc1 1.9.0-rc1", []string{"1.8.0"}, "1.8.0", false, "Locked demo 1.8.0"},
		{"from a pin, none old enough", demoPluginTOML, "=1.9.5 1.9.5", nil, "", false, "demo: no version published"},
		{"from a pin, no date", demoTextTOML, "=1.9.5 1.9.5", nil, "", false, "demo: cannot tell when"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			proj := seedProjectExtra(t, `"demo"`, minAgeTOML, map[string]string{"demo": tc.toml})
			lockPath := proj + "/cocoon.lock"
			f := agedFetcher(tc.older...)
			f.bodies[demoTextURL] = "2.0.0"
			swapFetcher(t, f)
			if requested, version, ok := strings.Cut(tc.entry, " "); ok {
				// Locked by the command itself, for a true checksum_source_hash.
				f.bodies[demoReleases+"latest"] = `{"tag_name":"` + version + `","published_at":"2026-01-01T00:00:00Z"}`
				f.bodies["https://dl.acme.test/demo-"+version+"-amd64.bin.sha256"] = hexOld
				f.bodies["https://dl.acme.test/demo-"+version+"-arm64.bin.sha256"] = hexOld
				lockVersion(t, lockPath, requested, version, tc.toml)
				f.bodies = agedFetcher(append([]string{version}, tc.older...)...).bodies
				f.bodies[demoList] = agedFetcher(tc.older...).bodies[demoList]
				f.bodies[demoTextURL] = "2.0.0"
			}
			before := readLock(t, lockPath)

			args := []string{}
			if strings.HasPrefix(tc.entry, "latest") {
				args = append(args, "--upgrade")
			}
			out, err := runLockCmd(t, args...)
			if tc.want == "" {
				require.ErrorIs(t, err, clihelpers.ErrFailure)
				require.Contains(t, err.Error(), tc.message)
				require.Equal(t, before, readLock(t, lockPath), "the lock file is left alone")
				return
			}
			require.NoError(t, err)
			require.Contains(t, out, tc.message)
			l, err := lockfile.Load(lockPath)
			require.NoError(t, err)
			entry, ok := l.Find("demo")
			require.True(t, ok)
			require.Equal(t, tc.want, entry.Version)
			require.Equal(t, "latest", entry.Requested)
			wantSum := hexA
			if tc.kept {
				wantSum = hexOld
			}
			require.Equal(t, wantSum, entry.ChecksumAMD64)
			_, err = runLockCmd(t, "--check")
			require.NoError(t, err)
		})
	}
}

// readLock returns the lock file, "" when there is none.
func readLock(t *testing.T, lockPath string) string {
	t.Helper()
	data, err := os.ReadFile(lockPath)
	if !errors.Is(err, fs.ErrNotExist) {
		require.NoError(t, err)
	}
	return string(data)
}

// lockVersion writes the lock file an earlier run left: demo at version, asked
// for as requested.
func lockVersion(t *testing.T, lockPath, requested, version, pluginTOML string) {
	t.Helper()
	dir := strings.TrimSuffix(lockPath, "/cocoon.lock")
	path := dir + "/.cocoon/plugins/demo/plugin.toml"
	require.NoError(t, os.WriteFile(path, []byte(demoPluginTOML), 0o600))
	_, err := runLockCmd(t)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, []byte(pluginTOML), 0o600))
	l, err := lockfile.Load(lockPath)
	require.NoError(t, err)
	require.Equal(t, version, l.Plugins[0].Version)
	l.Plugins[0].Requested = requested
	l.InputsHash = lockfile.ComputeInputsHash(map[string]string{"demo": requested})
	require.NoError(t, lockfile.Save(lockPath, l))
}

// TestLock_MinReleaseAgeLeavesTheRest pins what the setting does not touch: a
// plain re-run and a pin ask for no date, and without it nothing is asked but
// the latest release.
//
//nolint:paralleltest // mutates defaultFetcher and clock globals + cwd/HOME.
func TestLock_MinReleaseAgeLeavesTheRest(t *testing.T) {
	swapClock(t)
	lock := func(t *testing.T, enable, extra string) (*countingFetcher, string) {
		t.Helper()
		proj := seedProjectExtra(t, enable, extra, map[string]string{"demo": demoPluginTOML})
		f := agedFetcher("1.9.0")
		delete(f.bodies, demoList)
		swapFetcher(t, f)
		out, err := runLockCmd(t)
		require.NoError(t, err, "out=%s", out)
		l, err := lockfile.Load(proj + "/cocoon.lock")
		require.NoError(t, err)
		return f, l.Plugins[0].Version
	}
	t.Run("no setting", func(t *testing.T) {
		f, version := lock(t, `"demo"`, "")
		require.Equal(t, "2.0.0", version)
		require.Equal(t, 3, f.calls) // the latest release and two checksums
	})
	t.Run("pin", func(t *testing.T) {
		f, version := lock(t, `"demo=2.0.0"`, minAgeTOML)
		require.Equal(t, "2.0.0", version)
		require.Equal(t, 2, f.calls)
	})
	t.Run("setting added to a lock", func(t *testing.T) {
		f, _ := lock(t, `"demo"`, "")
		toml, err := os.ReadFile("workspace.toml")
		require.NoError(t, err)
		//nolint:gosec // test path under t.TempDir
		require.NoError(t, os.WriteFile("workspace.toml", append(toml, minAgeTOML...), 0o600))
		calls := f.calls
		_, err = runLockCmd(t, "--check")
		require.NoError(t, err)
		_, err = runLockCmd(t)
		require.NoError(t, err)
		require.Equal(t, calls, f.calls)
	})
}

// TestLock_MinReleaseAgeAndroidStudio pins, for the embedded plugin, that
// --upgrade compares versions with a codename by their numbers: it keeps one
// newer than the version that is old enough, and not one the upstream took back.
//
//nolint:paralleltest // mutates defaultFetcher and clock globals + cwd/HOME.
func TestLock_MinReleaseAgeAndroidStudio(t *testing.T) {
	swapClock(t)
	t.Setenv("WORKSPACE_LANG", "en")
	studio := func(version, codename, date string) string {
		return `{"version":"` + version + `","channel":"Patch","date":"` + date + `","download":[{"link":"https://h.test/ide-zips/` +
			version + "/android-studio-" + codename + `-linux.tar.gz","checksum":"` + hexA + `"}]}`
	}
	list := func(releases ...string) *countingFetcher {
		return &countingFetcher{bodies: map[string]string{
			jsonListPlugins[1].list: `{"content":{"item":[` + strings.Join(releases, ",") + "]}}",
		}}
	}
	newest := studio("2026.2.3.6", "rabbit3", "December 15, 2026")
	patch11 := studio("2026.2.2.11", "rabbit2-patch3", "December 14, 2026")
	patch9 := studio("2026.2.2.9", "rabbit2-patch1", "November 5, 2026")
	for _, tc := range []struct {
		name          string
		before, after *countingFetcher
		want, message string
	}{
		{"the locked one is newer", list(patch11), list(newest, patch11, patch9), "2026.2.2.11-rabbit2-patch3", "Kept android-studio 2026.2.2.11-rabbit2-patch3"},
		{"taken back", list(newest), list(patch11, patch9), "2026.2.2.9-rabbit2-patch1", "Locked android-studio 2026.2.2.9-rabbit2-patch1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lockPath := seedProject(t, `"android-studio"`, nil)
			swapFetcher(t, tc.before)
			_, err := runLockCmd(t)
			require.NoError(t, err)
			toml, err := os.ReadFile("workspace.toml")
			require.NoError(t, err)
			//nolint:gosec // test path under t.TempDir
			require.NoError(t, os.WriteFile("workspace.toml", append(toml, minAgeTOML...), 0o600))
			swapFetcher(t, tc.after)
			out, err := runLockCmd(t, "--upgrade")
			require.NoError(t, err)
			require.Contains(t, out, tc.message)
			l, err := lockfile.Load(lockPath)
			require.NoError(t, err)
			require.Equal(t, tc.want, l.Plugins[0].Version)
			require.Equal(t, 1, tc.after.calls)
		})
	}
}

// TestLock_MinReleaseAgeManualChecksums pins that the dates of all files count
// for a plugin with releases.list_url, also of those whose checksum is written
// in [plugins.options] and so not fetched.
//
//nolint:paralleltest // mutates defaultFetcher and clock globals + cwd/HOME.
func TestLock_MinReleaseAgeManualChecksums(t *testing.T) {
	swapClock(t)
	const listURL = "https://dl.acme.test/list.json"
	toml := strings.Replace(demoTextTOML, "[version.source.checksum]",
		"[version.source.releases]\nlist_url = \""+listURL+"\"\n\n[version.source.checksum]", 1)
	const amd64, arm64 = `checksum_amd64 = "` + hexA + `"`, `checksum_arm64 = "` + hexB + `"`
	fresh := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	old := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name, options    string
		amd64At, arm64At time.Time // of 2.0.0
		want             string
	}{
		{"both written, old enough", amd64 + ", " + arm64, old, old, "2.0.0"},
		{"both written, too new", amd64 + ", " + arm64, fresh, fresh, "1.9.0"},
		{"amd64 written and replaced", amd64, fresh, old, "1.9.0"},
		{"arm64 written and replaced", arm64, old, fresh, "1.9.0"},
		{"amd64 written, old enough", amd64, old, old, "2.0.0"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			proj := seedProjectExtra(t, `"demo"`, "\n[plugins.options]\ndemo = { "+tc.options+" }\n"+minAgeTOML, map[string]string{"demo": toml})
			f := agedFetcher("1.9.0")
			f.bodies[demoTextURL] = "2.0.0\n"
			f.bodies[listURL] = `["1.9.0","2.0.0"]`
			f.modified = map[string]time.Time{
				"https://dl.acme.test/demo-2.0.0-amd64.bin": tc.amd64At, "https://dl.acme.test/demo-2.0.0-arm64.bin": tc.arm64At,
				"https://dl.acme.test/demo-1.9.0-amd64.bin": old, "https://dl.acme.test/demo-1.9.0-arm64.bin": old,
			}
			swapFetcher(t, f)
			out, err := runLockCmd(t)
			require.NoError(t, err, "out=%s", out)
			l, err := lockfile.Load(proj + "/cocoon.lock")
			require.NoError(t, err)
			require.Equal(t, tc.want, l.Plugins[0].Version)
		})
	}
}

// TestLock_MinReleaseAgeRefused pins that a refused request for the date stops
// the command, also with --upgrade, with the message of the request limit.
func TestLock_MinReleaseAgeRefused(t *testing.T) {
	swapClock(t)
	t.Setenv("WORKSPACE_LANG", "en")
	t.Setenv("GITHUB_TOKEN", "")
	seedProjectExtra(t, `"demo"`, minAgeTOML, map[string]string{"demo": demoPluginTOML})
	f := agedFetcher()
	delete(f.bodies, demoList)
	swapFetcher(t, refusing{f})
	for _, args := range [][]string{nil, {"--upgrade"}} {
		_, err := runLockCmd(t, args...)
		require.ErrorIs(t, err, clihelpers.ErrFailure)
		require.ErrorContains(t, err, "You may have reached its limit")
	}
}

// refusing answers 403 to the list of releases.
type refusing struct{ *countingFetcher }

func (r refusing) Get(ctx context.Context, url string) ([]byte, error) {
	if url == demoList {
		return nil, &resolve.StatusError{Code: http.StatusForbidden, Status: "403 Forbidden", URL: url, TokenSent: false}
	}
	return r.countingFetcher.Get(ctx, url)
}
