//nolint:testpackage // internal test swaps the unexported defaultFetcher seam.
package lockcli

import (
	"errors"
	"io/fs"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/i18n"
	"github.com/sukekyo26/cocoon/internal/plugin"
	"github.com/sukekyo26/cocoon/internal/plugin/resolve"
)

// offline fails every connection.
type offline struct{}

func (offline) RoundTrip(*http.Request) (*http.Response, error) { return nil, errNoRoute }

var offlineFetcher = resolve.HTTPFetcher{Client: &http.Client{Transport: offline{}}, StallTimeout: 0}

var (
	rxManualVersion  = regexp.MustCompile(`(?m)^  \[plugins\]\.enable: (".+")$`)
	rxManualChecksum = regexp.MustCompile(`(?m)^  \[plugins\.options\]\.(\S+): (.+)$`)
)

// manualPart returns what err adds below the failure, "" for nothing.
func manualPart(t *testing.T, err error, lang i18n.Lang) string {
	t.Helper()
	require.ErrorIs(t, err, clihelpers.ErrFailure)
	var loc i18n.Localizer
	require.ErrorAs(t, err, &loc)
	_, part, _ := strings.Cut(loc.Localize(i18n.New(lang)), "\n")
	return part
}

// TestLock_ManualLinesLockOffline follows, for every plugin of the catalog that
// asks an upstream, what the error says to write, and locks with it offline.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_ManualLinesLockOffline(t *testing.T) {
	catalog, err := plugin.CatalogFS()
	require.NoError(t, err)
	dirs, err := fs.ReadDir(catalog, ".")
	require.NoError(t, err)
	ids := make([]string, 0, len(dirs))
	for _, d := range dirs {
		ids = append(ids, d.Name())
	}
	plugins, err := plugin.LoadEnabledFromFS(catalog, ids, "cocoon.toml", "")
	require.NoError(t, err)

	var without []string
	for _, id := range ids {
		version := plugins[id].Version
		if !version.VersionCapable || version.Source == nil {
			continue
		}
		enable := `"` + id + `"`
		if !version.Source.ResolvesLatest() {
			enable = `"` + id + `=1.2.3"`
		}
		for name, extra := range map[string]string{"plain": "", "min_release_age": minAgeTOML} {
			t.Run(id+"/"+name, func(t *testing.T) {
				seedProjectExtra(t, enable, extra, nil)
				swapFetcher(t, offlineFetcher)
				_, err := runLockCmd(t)
				part := manualPart(t, err, i18n.LangEN)
				if part == "" {
					if name == "plain" {
						without = append(without, id)
					}
					return
				}
				manual, options := enable, ""
				if m := rxManualVersion.FindStringSubmatch(part); m != nil {
					manual = strings.NewReplacer("<version>", "1.2.3", "<codename>", "foo", "<build number>", "123").Replace(m[1])
				}
				if m := rxManualChecksum.FindStringSubmatch(part); m != nil {
					require.Equal(t, id, m[1])
					sum := ` = "` + hexA + `"`
					options = "\n[plugins.options]\n" + id + " = { " + strings.ReplaceAll(m[2], ",", sum+",") + sum + " }\n"
				}
				seedProjectExtra(t, manual, options+extra, nil)
				if !version.Source.ChecksPin() { // else it asks, and locks without an answer
					swapFetcher(t, failingFetcher{t: t})
				}
				_, err = runLockCmd(t)
				require.NoError(t, err, part)
				require.NoError(t, runGenCmd("--locked"))
			})
		}
	}
	require.Equal(t, []string{"copilot-cli", "rtk"}, without)
}

// TestLock_ManualLines pins which settings the error names.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_ManualLines(t *testing.T) {
	const (
		en      = "To lock without the upstream, write this in the config file:\n"
		ja      = "上流なしで lock するには、設定ファイルに次を書いてください:\n"
		amd64   = `checksum_amd64 = "` + hexA + `"`
		both    = "\n[plugins.options]\njust = { " + amd64 + `, checksum_arm64 = "` + hexB + "\" }\n"
		binary  = "\n[plugins.methods]\nrtk = \"binary\"\n"
		justSum = "  [plugins.options].just: checksum_amd64, checksum_arm64"
	)
	for _, tc := range []struct{ name, enable, extra, want string }{
		{"latest", `"just"`, "", "  [plugins].enable: \"just=<version>\"\n" + justSum},
		{"pin", `"just=1.40.0"`, "", justSum},
		{
			"one_checksum_written", `"just=1.40.0"`, "\n[plugins.options]\njust = { " + amd64 + " }\n",
			"  [plugins.options].just: checksum_arm64",
		},
		{"checksums_written", `"just"`, both, "  [plugins].enable: \"just=<version>\""},
		{"checksums_written_min_release_age", `"just"`, both + minAgeTOML, "  [plugins].enable: \"just=<version>\""},
		{
			"codename", `"android-studio"`, "",
			"  [plugins].enable: \"android-studio=<version>-<codename>\"\n  [plugins.options].android-studio: checksum_amd64",
		},
		{
			"shared_checksum", `"nerd-fonts"`, "",
			"  [plugins].enable: \"nerd-fonts=<version>\"\n  [plugins.options].nerd-fonts: checksum_amd64",
		},
		{
			"build_number", `"android-sdk"`, "",
			"  [plugins].enable: \"android-sdk=<build number>\"\n  [plugins.options].android-sdk: checksum_amd64",
		},
		{"no_checksum", `"uv"`, "", "  [plugins].enable: \"uv=<version>\""},
		{"installer", `"rtk=1.2.3"`, "", ""},
		{"installer_to_binary", `"rtk=1.2.3"`, binary, "  [plugins.options].rtk: checksum_amd64, checksum_arm64"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			seedProjectExtra(t, tc.enable, tc.extra, nil)
			swapFetcher(t, offlineFetcher)
			_, err := runLockCmd(t)
			require.ErrorIs(t, err, errNoRoute)
			if tc.want == "" {
				require.Empty(t, manualPart(t, err, i18n.LangEN))
				return
			}
			require.Equal(t, en+tc.want, manualPart(t, err, i18n.LangEN))
			require.Equal(t, ja+tc.want, manualPart(t, err, i18n.LangJA))
		})
	}
}

// TestLock_ManualLinesByCause pins which failures name the settings: not one
// with another way out, nor one where the build would fail after the lock.
func TestLock_ManualLinesByCause(t *testing.T) {
	const (
		latest = "https://api.github.com/repos/casey/just/releases/latest"
		sums   = "https://github.com/casey/just/releases/download/1.40.0/SHA256SUMS"
		file   = "just-1.40.0-x86_64-unknown-linux-musl.tar.gz"
	)
	body := func(url, text string) resolve.Fetcher {
		return &countingFetcher{bodies: map[string]string{url: text}}
	}
	studio := jsonListPlugins[1].list
	for _, tc := range []struct {
		name, enable, token string
		fetcher             resolve.Fetcher
		want                bool
	}{
		{"not_found", "just", "", upstreamFetcher(nil), true},
		{"server_error", "just", "", upstreamFetcher(upstream{"GET " + latest: 500}), true},
		{"latest_not_json", "just", "", body(latest, "<html>"), true},
		{"list_not_json", "android-studio", "", body(studio, "<html>"), true},
		{"list_format", "android-studio", "", body(studio, "{}"), true},
		{"bad_checksum", "just=1.40.0", "", body(sums, "<html> "+file), true},
		{"file_not_listed", "just=1.40.0", "", body(sums, hexA+" other"), false},
		{"version_missing", "just=1.40.0", "", upstreamFetcher(nil), false},
		{"limit", "just", "", upstreamFetcher(upstream{"GET " + latest: 403}), false},
		{"limit_with_token", "just", "t", upstreamFetcher(upstream{"GET " + latest: 429}), false},
		{"bad_token", "just", "t", upstreamFetcher(upstream{"GET " + latest: 401}), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GITHUB_TOKEN", tc.token)
			seedProject(t, `"`+tc.enable+`"`, nil)
			swapFetcher(t, tc.fetcher)
			_, err := runLockCmd(t)
			require.Equal(t, tc.want, manualPart(t, err, i18n.LangEN) != "", err)
		})
	}
}

// TestLock_ManualLinesKnownVersion pins that the version is named when only its
// checksum could not be asked: the locked one, or the one chosen by its age.
//
//nolint:paralleltest // mutates defaultFetcher and clock globals + cwd/HOME.
func TestLock_ManualLinesKnownVersion(t *testing.T) {
	swapClock(t)
	const want = "  [plugins].enable: \"demo=1.9.0\"\n  [plugins.options].demo: checksum_amd64, checksum_arm64"

	t.Run("locked", func(t *testing.T) {
		lockPath := seedProject(t, `"demo"`, map[string]string{"demo": demoPluginTOML})
		f := demoFetcher()
		f.bodies[demoReleases+"latest"] = `{"tag_name":"1.9.0"}`
		f.bodies["https://dl.acme.test/demo-1.9.0-amd64.bin.sha256"] = hexA
		f.bodies["https://dl.acme.test/demo-1.9.0-arm64.bin.sha256"] = hexB
		swapFetcher(t, f)
		_, err := runLockCmd(t)
		require.NoError(t, err)
		rewriteDemoPlugin(t, lockPath, "dl.acme.test", "dl2.acme.test")
		swapFetcher(t, offlineFetcher)
		_, err = runLockCmd(t)
		require.Contains(t, manualPart(t, err, i18n.LangEN), want)
	})
	t.Run("chosen_by_age", func(t *testing.T) {
		seedProjectExtra(t, `"demo"`, minAgeTOML, map[string]string{"demo": demoPluginTOML})
		f := agedFetcher("1.9.0")
		delete(f.bodies, "https://dl.acme.test/demo-1.9.0-amd64.bin.sha256")
		swapFetcher(t, f)
		_, err := runLockCmd(t)
		require.Contains(t, manualPart(t, err, i18n.LangEN), want)
	})
}

// TestLock_ManualLinesChosenFileMissing pins that a version chosen by its age is
// not named when its file does not exist: the build would fail after the lock.
//
//nolint:paralleltest // mutates defaultFetcher and clock globals + cwd/HOME.
func TestLock_ManualLinesChosenFileMissing(t *testing.T) {
	swapClock(t)
	toml := strings.NewReplacer(`type = "sidecar"`, `type = "download"`, "suffix = \".sha256\"\n", "").Replace(demoPluginTOML)
	for _, args := range [][]string{nil, {"--download"}} {
		seedProjectExtra(t, `"demo"`, minAgeTOML, map[string]string{"demo": toml})
		f := agedFetcher("1.9.0")
		f.sizes = map[string]int64{
			"https://dl.acme.test/demo-1.9.0-amd64.bin": 0, "https://dl.acme.test/demo-1.9.0-arm64.bin": 0,
		}
		swapFetcher(t, f)
		_, err := runLockCmd(t, args...)
		require.ErrorIs(t, err, resolve.ErrNotFound)
		require.Empty(t, manualPart(t, err, i18n.LangEN), args)
	}
}

// TestResolveFailure_NoManualLines pins that a failure of a plugin whose config
// lacks nothing stays on one line, as a pin without a checksum.
func TestResolveFailure_NoManualLines(t *testing.T) {
	t.Parallel()
	uv := &plugin.Plugin{}
	uv.Version.Source = &plugin.VersionSource{Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumNone}}
	spec := generate.LockSpec{ID: "uv", Requested: "=0.5.7", Plugin: uv}
	err := resolveFailure(&resolve.Error{ID: "uv", Err: errors.New("no route")}, spec, resolve.Request{Version: "0.5.7"})
	require.Empty(t, manualPart(t, err, i18n.LangEN))
}

// TestManualLines_CodenameNeedsTheList pins that <codename> is named only where
// cocoon itself finds it: a latest of the same list.
func TestManualLines_CodenameNeedsTheList(t *testing.T) {
	t.Parallel()
	p := &plugin.Plugin{}
	p.Version.Source = &plugin.VersionSource{
		Latest: plugin.LatestSpec{Type: plugin.LatestGitHubRelease, Repo: "acme/demo"},
		Checksum: plugin.ChecksumSpec{
			Type: plugin.ChecksumJSONList, AssetPaths: []string{"a-${version_after_dash}.tgz", "b-${version}.tgz"},
		},
	}
	spec := generate.LockSpec{ID: "demo", Requested: "latest", Plugin: p, ManualChecksum: true}
	require.Contains(t, manualLines(spec, resolve.Request{}), `"demo=<version>"`)
}
