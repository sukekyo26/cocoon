//nolint:testpackage // internal test swaps the unexported defaultFetcher seam.
package lockcli

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/i18n"
	"github.com/sukekyo26/cocoon/internal/lockfile"
	"github.com/sukekyo26/cocoon/internal/plugin/resolve"
)

var errNoRoute = &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("no route to host")}

// upstream answers the production fetcher offline: a status for "<METHOD> <URL>",
// 0 being a connection that fails, and 404 for anything else.
type upstream map[string]int

func (u upstream) RoundTrip(req *http.Request) (*http.Response, error) {
	code, ok := u[req.Method+" "+req.URL.String()]
	if !ok {
		code = http.StatusNotFound
	}
	if code == 0 {
		return nil, errNoRoute
	}
	body := ""
	if code == http.StatusOK {
		body = release("1.2.3", "", "")
	}
	return &http.Response{
		StatusCode: code, Status: fmt.Sprintf("%d %s", code, http.StatusText(code)),
		Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body)), Request: req,
	}, nil
}

func upstreamFetcher(u upstream) resolve.Fetcher {
	return resolve.HTTPFetcher{Client: &http.Client{Transport: u}, StallTimeout: 0}
}

// onlyFailure returns what err, of one plugin that failed out of one, says about it
// in lang: the lines below the first, without their indent.
func onlyFailure(t *testing.T, err error, lang i18n.Lang) string {
	t.Helper()
	require.ErrorIs(t, err, clihelpers.ErrFailure)
	var loc i18n.Localizer
	require.ErrorAs(t, err, &loc)
	head, failure, _ := strings.Cut(loc.Localize(i18n.New(lang)), "\n  ")
	require.Equal(t, i18n.New(lang).Msg("err_lockcmd_incomplete", 1, 1), head)
	return strings.ReplaceAll(failure, "\n  ", "\n")
}

// requireFailure checks err in both languages: the start of its failure, that it
// names url once, and that it exits 1.
func requireFailure(t *testing.T, err error, url string, want map[i18n.Lang]string) {
	t.Helper()
	require.Len(t, want, 2)
	for lang, start := range want {
		got := onlyFailure(t, err, lang)
		require.Truef(t, strings.HasPrefix(got, start), "got  %s\nwant %s", got, start)
		require.Equal(t, 1, strings.Count(got, url), got)
	}
}

// TestLock_RequestErrors pins what cocoon lock says about a failed request, and
// that the lock stays as it was.
func TestLock_RequestErrors(t *testing.T) {
	const (
		sums      = "https://dl.acme.test/SUMS"
		latestURL = demoReleases + "latest"
	)
	sidecar := demoPluginTOML
	asset := githubAssetPluginTOML(t)
	checksumSource := "type = \"sidecar\"\nasset_url = \"https://dl.acme.test/demo-${version}-${arch}.bin\"\nsuffix = \".sha256\"\n"
	shasums := func(manifest string) string {
		out := strings.Replace(sidecar, checksumSource,
			"type = \"shasums-file\"\nmanifest_url = \""+manifest+"\"\nasset_name = \"demo-${version}-${arch}\"\n", 1)
		require.Contains(t, out, "shasums-file")
		return out
	}
	// missingFile is for a source whose 404 says that the release or the file does
	// not exist, missing for one whose checksum alone may.
	missingFile := func(subject, pin string) map[i18n.Lang]string {
		return map[i18n.Lang]string{
			i18n.LangEN: subject + ": version " + pin + " was not found upstream. Check the version in [plugins].enable: ",
			i18n.LangJA: subject + ": 版 " + pin + " が上流に見つかりません。[plugins].enable の版を確かめてください: ",
		}
	}
	missing := func(subject, pin string) map[i18n.Lang]string {
		return map[i18n.Lang]string{
			i18n.LangEN: subject + ": version " + pin + " was not found upstream. Check the version in [plugins].enable. " +
				"If it is right, the upstream has no checksum for it: pin a newer version, as an old one may not have the file this plugin installs, " +
				"or, if the file is there, write checksum_amd64 and checksum_arm64 in [plugins.options]: ",
			i18n.LangJA: subject + ": 版 " + pin + " が上流に見つかりません。[plugins].enable の版を確かめてください。" +
				"版が正しければ、上流に checksum がありません。古い版には、このプラグインが入れるファイルが無いことがあるので、新しい版を指定してください。" +
				"ファイルがあるなら、[plugins.options] に checksum_amd64 と checksum_arm64 を書いてください: ",
		}
	}
	failed := func(subject, cause string) map[i18n.Lang]string {
		return map[i18n.Lang]string{
			i18n.LangEN: subject + ": the request to the upstream failed: " + cause,
			i18n.LangJA: subject + ": 上流への問い合わせに失敗しました: " + cause,
		}
	}
	refused := map[i18n.Lang]string{
		i18n.LangEN: "demo: the GitHub API refused the request. You may have reached its limit without a token (60 requests per hour). Set GITHUB_TOKEN",
		i18n.LangJA: "demo: GitHub の API に断られました。トークン無しの回数の上限（1 時間に 60 回）に当たった可能性があります。GITHUB_TOKEN を設定するか",
	}
	refusedToken := map[i18n.Lang]string{
		i18n.LangEN: "demo: the GitHub API refused the request. You may have reached its request limit, or the token in GITHUB_TOKEN may not",
		i18n.LangJA: "demo: GitHub の API に断られました。回数の上限に当たったか、GITHUB_TOKEN のトークンがこのリポジトリに許されていない可能性",
	}
	zip1 := strings.Replace(sdkZip, "14742923", "1", 1)
	sidecarURL := "https://dl.acme.test/demo-1.2.3-amd64.bin.sha256"

	for _, tc := range []struct {
		name, enable, plugin, token string
		args                        []string
		up                          upstream
		url                         string
		want                        map[i18n.Lang]string
	}{
		// "v9" pins that the version is shown as written, without strip_prefix applied.
		{"pin_github_asset", "demo=v9", asset, "", nil, nil, demoReleases + "tags/v9", missingFile("demo/amd64", "v9")},
		{"pin_sidecar", "demo=9", sidecar, "", nil, nil, "https://dl.acme.test/demo-9-amd64.bin.sha256", missing("demo/amd64", "9")},
		{"pin_shasums", "demo=9", shasums(sums + "-${version}"), "", nil, nil, sums + "-9", missing("demo/amd64", "9")},
		{
			"pin_installer", "rtk=9", "", "", nil, nil,
			"https://github.com/rtk-ai/rtk/releases/download/v9/checksums.txt", missingFile("rtk/amd64", "9"),
		},
		{"pin_download", "android-sdk=1", "", "", nil, nil, zip1, missingFile("android-sdk", "1")},
		{"pin_gone", "demo=9", asset, "", nil, upstream{"GET " + demoReleases + "tags/v9": 410}, demoReleases + "tags/v9", missingFile("demo/amd64", "9")},
		{"pin_download_head_refused", "android-sdk=1", "", "", []string{"--download"}, upstream{"HEAD " + zip1: 403}, zip1, missingFile("android-sdk/amd64", "1")},
		{"pin_download_head_not_allowed", "android-sdk=1", "", "", []string{"--download"}, upstream{"HEAD " + zip1: 405}, zip1, missingFile("android-sdk/amd64", "1")},

		{"url_without_version", "demo=9", shasums(sums), "", nil, nil, sums, failed("demo/amd64", "404 Not Found")},
		{"list_gone", "zig=9", "", "", nil, nil, jsonListPlugins[2].list, failed("zig/amd64", "404 Not Found")},
		{"latest_not_found", "demo", asset, "", nil, nil, latestURL, failed("demo", "404 Not Found")},
		{
			"latest_without_checksum", "demo", strings.Replace(sidecar, "repo = \"acme/demo\"\n", "repo = \"acme/demo\"\nstrip_prefix = \"v\"\n", 1), "", nil,
			upstream{"GET " + latestURL: 200},
			sidecarURL, failed("demo/amd64", "404 Not Found"),
		},

		{"limit_403", "demo", asset, "", nil, upstream{"GET " + latestURL: 403}, latestURL, refused},
		{"limit_429", "demo", asset, "", []string{"--upgrade"}, upstream{"GET " + latestURL: 429}, latestURL, refused},
		{"token_403", "demo", asset, "t", nil, upstream{"GET " + latestURL: 403}, latestURL, refusedToken},
		{"token_429", "demo", asset, "t", nil, upstream{"GET " + latestURL: 429}, latestURL, refusedToken},
		{"token_401", "demo", asset, "t", nil, upstream{"GET " + latestURL: 401}, latestURL, map[i18n.Lang]string{
			i18n.LangEN: "demo: the token in GITHUB_TOKEN is invalid or has expired. Fix it, or unset GITHUB_TOKEN: ",
			i18n.LangJA: "demo: GITHUB_TOKEN のトークンが無効か、期限切れです。トークンを直すか、GITHUB_TOKEN を外してください: ",
		}},
		{"401_without_token", "demo", asset, "", nil, upstream{"GET " + latestURL: 401}, latestURL, failed("demo", "401 Unauthorized")},
		{"other_host_403", "demo=1.2.3", sidecar, "t", nil, upstream{"GET " + sidecarURL: 403}, sidecarURL, failed("demo/amd64", "403 Forbidden")},
		{"other_host_401", "demo=1.2.3", sidecar, "t", nil, upstream{"GET " + sidecarURL: 401}, sidecarURL, failed("demo/amd64", "401 Unauthorized")},
		{"server_error", "demo", asset, "t", nil, upstream{"GET " + latestURL: 500}, latestURL, failed("demo", "500 Internal Server Error")},
		{"no_connection", "demo", asset, "", nil, upstream{"GET " + latestURL: 0}, latestURL, failed("demo", "Get ")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GITHUB_TOKEN", tc.token)
			var plugins map[string]string
			if tc.plugin != "" {
				plugins = map[string]string{"demo": tc.plugin}
			}
			lockPath := seedProject(t, `"`+tc.enable+`"`, plugins)
			require.NoError(t, lockfile.Save(lockPath, &lockfile.Lock{LockVersion: lockfile.Version, InputsHash: hexB}))
			before := readFile(t, lockPath)
			swapFetcher(t, upstreamFetcher(tc.up))
			_, err := runLockCmd(t, tc.args...)
			requireFailure(t, err, tc.url, tc.want)
			require.Equal(t, before, readFile(t, lockPath))
		})
	}
}

// TestLock_VersionNotListed pins that a version a list lacks gets the same
// advice as one whose checksum file does not exist.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_VersionNotListed(t *testing.T) {
	for _, tc := range jsonListPlugins {
		t.Run(tc.id, func(t *testing.T) {
			seedProject(t, `"`+tc.id+`=9.9.9-none"`, nil)
			swapFetcher(t, &countingFetcher{bodies: map[string]string{tc.list: tc.body}})
			_, err := runLockCmd(t)
			requireFailure(t, err, tc.list, map[i18n.Lang]string{
				i18n.LangEN: tc.id + "/amd64: version 9.9.9-none was not found upstream. Check the version in [plugins].enable. If it is right, ",
				i18n.LangJA: tc.id + "/amd64: 版 9.9.9-none が上流に見つかりません。[plugins].enable の版を確かめてください。版が正しければ、",
			})
		})
	}
}

// TestLock_LockedLatestGone pins that the version a lock holds for "latest" is
// not blamed on the config file, which names none.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_LockedLatestGone(t *testing.T) {
	lockPath := seedProject(t, `"demo"`, map[string]string{"demo": githubAssetPluginTOML(t)})
	swapFetcher(t, undigestedFetcher())
	_, err := runLockCmd(t)
	require.NoError(t, err)
	before := readFile(t, lockPath)
	swapFetcher(t, upstreamFetcher(nil))
	_, err = runLockCmd(t, "--download")
	requireFailure(t, err, demoReleases+"tags/v1.2.3", map[i18n.Lang]string{
		i18n.LangEN: "demo/amd64: the checksum of version 1.2.3, the one in the lock file, was not found upstream. Run `cocoon lock --upgrade`",
		i18n.LangJA: "demo/amd64: lock ファイルにある版 1.2.3 の checksum が上流に見つかりません。`cocoon lock --upgrade` で",
	})
	require.Equal(t, before, readFile(t, lockPath))
}

// TestLock_LockedPinGone pins that a pin asked for again is shown as written,
// not as the lock has it, without its prefix.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_LockedPinGone(t *testing.T) {
	lockPath := seedProject(t, `"demo=v1.2.3"`, map[string]string{"demo": githubAssetPluginTOML(t)})
	swapFetcher(t, undigestedFetcher())
	_, err := runLockCmd(t)
	require.NoError(t, err)
	require.Equal(t, "1.2.3", demoEntry(t, lockPath).Version)
	before := readFile(t, lockPath)
	swapFetcher(t, upstreamFetcher(nil))
	_, err = runLockCmd(t, "--download")
	requireFailure(t, err, demoReleases+"tags/v1.2.3", map[i18n.Lang]string{
		i18n.LangEN: "demo/amd64: version v1.2.3 was not found upstream.",
		i18n.LangJA: "demo/amd64: 版 v1.2.3 が上流に見つかりません。",
	})
	require.Equal(t, before, readFile(t, lockPath))
}
