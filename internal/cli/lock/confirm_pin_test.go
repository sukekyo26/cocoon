//nolint:testpackage // internal test swaps the unexported defaultFetcher seam.
package lockcli

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/i18n"
	"github.com/sukekyo26/cocoon/internal/lockfile"
	"github.com/sukekyo26/cocoon/internal/plugin/resolve"
)

// noChecksumTOML is a plugin released on GitHub, with the tag prefix "v", whose
// checksum cocoon lock does not fetch.
func noChecksumTOML(t *testing.T) string {
	t.Helper()
	head, _, ok := strings.Cut(githubAssetPluginTOML(t), "[version.source.checksum]")
	require.True(t, ok)
	require.Contains(t, head, "strip_prefix = \"v\"")
	return head + "[version.source.checksum]\ntype = \"none\"\n"
}

// recorder keeps the URLs asked for.
type recorder struct {
	upstream
	asked []string
}

func (r *recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	r.asked = append(r.asked, req.URL.String())
	return r.upstream.RoundTrip(req)
}

func swapRecorder(t *testing.T, up upstream) *recorder {
	t.Helper()
	r := &recorder{upstream: up, asked: nil}
	swapFetcher(t, resolve.HTTPFetcher{Client: &http.Client{Transport: r}, StallTimeout: 0})
	return r
}

// TestLock_PinWithoutChecksumMissing pins that a version without a release stops
// the command, with the advice about the version alone, and leaves the lock.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_PinWithoutChecksumMissing(t *testing.T) {
	tagURL := demoReleases + "tags/v99.0.0"
	for status, up := range map[string]upstream{"404": nil, "410": {"GET " + tagURL: 410}} {
		t.Run(status, func(t *testing.T) {
			lockPath := seedProject(t, `"demo=99.0.0"`, map[string]string{"demo": noChecksumTOML(t)})
			require.NoError(t, lockfile.Save(lockPath, &lockfile.Lock{LockVersion: lockfile.Version, InputsHash: hexB}))
			before := readFile(t, lockPath)
			swapRecorder(t, up)
			_, err := runLockCmd(t)
			requireFailure(t, err, tagURL, map[i18n.Lang]string{
				i18n.LangEN: "demo: version 99.0.0 was not found upstream. Check the version in [plugins].enable: " + status,
				i18n.LangJA: "demo: 版 99.0.0 が上流に見つかりません。[plugins].enable の版を確かめてください: " + status,
			})
			require.Equal(t, before, readFile(t, lockPath))
		})
	}
}

// TestLock_PinWithoutChecksumAsksOnce pins that a new pin is asked about once, at
// the tag of the version also when it is written with the prefix, and that a
// locked one is not.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_PinWithoutChecksumAsksOnce(t *testing.T) {
	for _, pin := range []string{"1.2.3", "v1.2.3"} {
		t.Run(pin, func(t *testing.T) {
			lockPath := seedProject(t, `"demo=`+pin+`"`, map[string]string{"demo": noChecksumTOML(t)})
			tagURL := demoReleases + "tags/v1.2.3"
			up := swapRecorder(t, upstream{"GET " + tagURL: 200})
			out, err := runLockCmd(t)
			require.NoError(t, err, out)
			require.NotContains(t, out, "confirm")
			require.Equal(t, lockfile.LockPlugin{ID: "demo", Requested: "=" + pin, Version: "1.2.3"}, demoEntry(t, lockPath))
			for _, args := range [][]string{nil, {"--upgrade"}, {"--download"}, {"--check"}} {
				_, err = runLockCmd(t, args...)
				require.NoError(t, err)
			}
			require.Equal(t, []string{tagURL}, up.asked)
		})
	}
}

// TestLock_LatestWithoutChecksumNotAskedAbout pins that the version "latest"
// finds, which is a release already, is not asked about.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_LatestWithoutChecksumNotAskedAbout(t *testing.T) {
	lockPath := seedProject(t, `"demo"`, map[string]string{"demo": noChecksumTOML(t)})
	latestURL := demoReleases + "latest"
	up := swapRecorder(t, upstream{"GET " + latestURL: 200})
	out, err := runLockCmd(t)
	require.NoError(t, err, out)
	require.Equal(t, "1.2.3", demoEntry(t, lockPath).Version)
	require.Equal(t, []string{latestURL}, up.asked)
}

// TestLock_PinWithoutChecksumUnconfirmed pins that failing to ask does not stop
// the command, that the next plugin is asked about too unless its host cannot be
// reached, and that one warning names both and the reason of the first.
func TestLock_PinWithoutChecksumUnconfirmed(t *testing.T) {
	tagURL := demoReleases + "tags/v1.2.3"
	const otherURL = "https://api.github.com/repos/acme/other/releases/tags/v4"
	for _, tc := range []struct {
		name, token string
		code        int
		reason      map[i18n.Lang]string
	}{
		{"no_connection", "", 0, map[i18n.Lang]string{i18n.LangEN: "demo: the request to the upstream failed: ", i18n.LangJA: "demo: 上流への問い合わせに失敗しました: "}},
		{"500", "", 500, map[i18n.Lang]string{i18n.LangEN: "demo: the request to the upstream failed: ", i18n.LangJA: "demo: 上流への問い合わせに失敗しました: "}},
		{"403", "", 403, map[i18n.Lang]string{i18n.LangEN: "Set GITHUB_TOKEN", i18n.LangJA: "GITHUB_TOKEN を設定するか"}},
		{"429", "", 429, map[i18n.Lang]string{i18n.LangEN: "Set GITHUB_TOKEN", i18n.LangJA: "GITHUB_TOKEN を設定するか"}},
		{"401", "t", 401, map[i18n.Lang]string{i18n.LangEN: "unset GITHUB_TOKEN", i18n.LangJA: "GITHUB_TOKEN を外して"}},
	} {
		for lang, reason := range tc.reason {
			t.Run(tc.name+"/"+string(lang), func(t *testing.T) {
				t.Setenv("GITHUB_TOKEN", tc.token)
				t.Setenv("COCOON_LANG", string(lang))
				other := strings.NewReplacer(`"demo"`, `"other"`, "acme/demo", "acme/other").Replace(noChecksumTOML(t))
				// nosrc is never asked about, so it is not in the warning.
				lockPath := seedProject(t, `"demo=1.2.3", "nosrc=1", "other=4"`, map[string]string{
					"demo": noChecksumTOML(t), "nosrc": noSourcePluginTOML, "other": other,
				})
				up := swapRecorder(t, upstream{"GET " + tagURL: tc.code, "GET " + otherURL: tc.code})
				out, err := runLockCmd(t)
				require.NoError(t, err, out)
				require.Equal(t, 1, strings.Count(out, ": demo 1.2.3, other 4"), out)
				require.Contains(t, out, reason)
				asked := []string{tagURL, otherURL}
				if tc.code == 0 {
					asked = asked[:1]
				}
				require.Equal(t, asked, slices.Compact(up.asked), "but for the attempts at the same URL")
				require.Equal(t, "1.2.3", demoEntry(t, lockPath).Version)
			})
		}
	}
}

// TestLock_PinNotAskedAbout pins the sources whose GitHub releases, if any, are
// not where the versions come from.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_PinNotAskedAbout(t *testing.T) {
	for _, enable := range []string{"terraform=99.0.0", "session-manager-plugin=99.0.0", "nosrc=99.0.0"} {
		t.Run(enable, func(t *testing.T) {
			seedProject(t, `"`+enable+`"`, map[string]string{"nosrc": noSourcePluginTOML})
			up := swapRecorder(t, nil)
			out, err := runLockCmd(t)
			require.NoError(t, err, out)
			require.Empty(t, up.asked)
		})
	}
}
