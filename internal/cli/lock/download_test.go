//nolint:testpackage // internal test swaps the unexported defaultFetcher seam.
package lockcli

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	gencli "github.com/sukekyo26/cocoon/internal/cli/gen"
	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/lockfile"
	"github.com/sukekyo26/cocoon/internal/plugin/resolve"
)

const (
	demoReleases = "https://api.github.com/repos/acme/demo/releases/"
	demoFiles    = "https://github.com/acme/demo/releases/download/v"
)

// githubAssetPluginTOML is demoPluginTOML reading its checksums from GitHub.
func githubAssetPluginTOML(t *testing.T) string {
	t.Helper()
	out := strings.Replace(demoPluginTOML, "repo = \"acme/demo\"\n", "repo = \"acme/demo\"\nstrip_prefix = \"v\"\n", 1)
	out = strings.Replace(out, "type = \"sidecar\"\nasset_url = \"https://dl.acme.test/demo-${version}-${arch}.bin\"\nsuffix = \".sha256\"\n",
		"type = \"github-asset\"\nasset_name = \"demo-${arch}\"\n", 1)
	require.Contains(t, out, "github-asset")
	require.Contains(t, out, "strip_prefix")
	return out
}

// release is a GitHub release of demo; an empty digest is an asset GitHub has
// no SHA-256 for.
func release(version, amd64, arm64 string) string {
	digest := func(sum string) string {
		if sum == "" {
			return "null"
		}
		return `"sha256:` + sum + `"`
	}
	return fmt.Sprintf(`{"tag_name":"v%s","assets":[{"name":"demo-amd64","size":86000000,"digest":%s},`+
		`{"name":"demo-arm64","size":83000000,"digest":%s}]}`, version, digest(amd64), digest(arm64))
}

// undigestedFetcher serves release 1.2.3, which GitHub has no SHA-256 for, as
// the latest and by tag, and its two files.
func undigestedFetcher() *countingFetcher {
	return &countingFetcher{bodies: map[string]string{
		demoReleases + "latest":        release("1.2.3", "", ""),
		demoReleases + "tags/v1.2.3":   release("1.2.3", "", ""),
		demoFiles + "1.2.3/demo-amd64": hexA,
		demoFiles + "1.2.3/demo-arm64": hexB,
	}}
}

func demoEntry(t *testing.T, lockPath string) lockfile.LockPlugin {
	t.Helper()
	l, err := lockfile.Load(lockPath)
	require.NoError(t, err)
	entry, ok := l.Find("demo")
	require.True(t, ok)
	return entry
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	body, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(body)
}

var bothArches = []string{"amd64", "arm64"}

// TestLock_WithoutUpstreamChecksum pins plain cocoon lock on a release without
// an upstream SHA-256: it succeeds, downloads nothing, says what stays
// unverified and what --download takes; gen and --check accept that lock; and
// running it again needs no network and changes no byte.
func TestLock_WithoutUpstreamChecksum(t *testing.T) {
	t.Setenv("COCOON_LANG", "en")
	lockPath := seedProject(t, `"demo"`, map[string]string{"demo": githubAssetPluginTOML(t)})
	f := undigestedFetcher()
	swapFetcher(t, f)

	out, err := runLockCmd(t)
	require.NoError(t, err)
	require.Contains(t, out, "demo 1.2.3 stays unverified for amd64/arm64")
	require.Contains(t, out, "`cocoon lock --download` downloads 169 MB")
	require.Equal(t, 1, f.calls)
	require.Empty(t, f.downloads)
	entry := demoEntry(t, lockPath)
	require.Equal(t, bothArches, entry.ChecksumUnavailable)
	require.Empty(t, entry.ChecksumAMD64+entry.ChecksumARM64)
	require.Empty(t, entry.ChecksumComputed)

	swapFetcher(t, failingFetcher{t: t})
	_, err = runLockCmd(t, "--check")
	require.NoError(t, err)
	var gen bytes.Buffer
	cmd := gencli.NewCommand(&gen, &gen)
	cmd.SetArgs([]string{"--locked"})
	require.NoError(t, cmd.Execute())
	require.Contains(t, gen.String(), "when building for amd64/arm64 the install step downloads it WITHOUT verification. Run `cocoon lock --download`")
	before := readFile(t, lockPath)
	out, err = runLockCmd(t)
	require.NoError(t, err)
	require.Contains(t, out, "demo 1.2.3 stays unverified for amd64/arm64")
	require.NotContains(t, out, " MB")
	require.Equal(t, before, readFile(t, lockPath))
}

// TestLock_Download pins --download: it computes the missing checksums at the
// locked version, not at a newer latest, and what it computed is kept by a
// plain run, by --download and by --upgrade to the same version.
func TestLock_Download(t *testing.T) {
	t.Setenv("COCOON_LANG", "en")
	lockPath := seedProject(t, `"demo"`, map[string]string{"demo": githubAssetPluginTOML(t)})
	f := undigestedFetcher()
	swapFetcher(t, f)
	_, err := runLockCmd(t)
	require.NoError(t, err)

	f.bodies[demoReleases+"latest"] = release("1.3.0", hexA, hexA)
	out, err := runLockCmd(t, "--download")
	require.NoError(t, err)
	require.Contains(t, out, "demo 1.2.3: downloading 169 MB to compute its SHA-256")
	require.Contains(t, out, "Locked demo 1.2.3 (SHA-256 computed from the download, not published by the upstream)")
	require.NotContains(t, out, "unverified")
	require.Len(t, f.downloads, 2)
	entry := demoEntry(t, lockPath)
	require.Equal(t, "1.2.3", entry.Version)
	require.Equal(t, hexA, entry.ChecksumAMD64)
	require.Equal(t, hexB, entry.ChecksumARM64)
	require.Equal(t, bothArches, entry.ChecksumComputed)
	require.Empty(t, entry.ChecksumUnavailable)

	before := readFile(t, lockPath)
	swapFetcher(t, failingFetcher{t: t})
	for _, args := range [][]string{nil, {"--download"}} {
		_, err = runLockCmd(t, args...)
		require.NoError(t, err)
		require.Equal(t, before, readFile(t, lockPath), args)
	}
	f = undigestedFetcher()
	swapFetcher(t, f)
	for _, args := range [][]string{{"--upgrade"}, {"--upgrade", "--download"}} {
		_, err = runLockCmd(t, args...)
		require.NoError(t, err)
		require.Equal(t, before, readFile(t, lockPath), args)
	}
	require.Empty(t, f.downloads)
}

// TestLock_ComputedChecksumIsDropped pins that a computed checksum does not
// outlive its version or its source: the new entry is unverified again.
func TestLock_ComputedChecksumIsDropped(t *testing.T) {
	for name, tc := range map[string]struct {
		change      func(t *testing.T, lockPath string, f *countingFetcher)
		args        []string
		wantVersion string
	}{
		"version": {
			change: func(t *testing.T, _ string, f *countingFetcher) {
				t.Helper()
				f.bodies[demoReleases+"latest"] = release("1.3.0", "", "")
			},
			args: []string{"--upgrade"}, wantVersion: "1.3.0",
		},
		"source": {
			change: func(t *testing.T, lockPath string, f *countingFetcher) {
				t.Helper()
				rewriteDemoPlugin(t, lockPath, "demo-${arch}", "demo2-${arch}")
				f.bodies[demoReleases+"tags/v1.2.3"] = strings.ReplaceAll(release("1.2.3", "", ""), "demo-", "demo2-")
			},
			wantVersion: "1.2.3",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("COCOON_LANG", "en")
			lockPath := seedProject(t, `"demo"`, map[string]string{"demo": githubAssetPluginTOML(t)})
			f := undigestedFetcher()
			swapFetcher(t, f)
			_, err := runLockCmd(t, "--download")
			require.NoError(t, err)

			tc.change(t, lockPath, f)
			out, err := runLockCmd(t, tc.args...)
			require.NoError(t, err)
			require.Contains(t, out, "demo "+tc.wantVersion+" stays unverified for amd64/arm64")
			entry := demoEntry(t, lockPath)
			require.Equal(t, tc.wantVersion, entry.Version)
			require.Empty(t, entry.ChecksumAMD64+entry.ChecksumARM64)
			require.Empty(t, entry.ChecksumComputed)
			require.Equal(t, bothArches, entry.ChecksumUnavailable)
		})
	}
}

// TestLock_DownloadOnlyWhatIsMissing pins that --download leaves alone an
// architecture with an upstream checksum or one in [plugins.options], and that
// the latter is looked up once its key is gone, not taken for unavailable.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_DownloadOnlyWhatIsMissing(t *testing.T) {
	t.Setenv("COCOON_LANG", "en")
	t.Run("upstream", func(t *testing.T) {
		lockPath := seedProject(t, `"demo"`, map[string]string{"demo": githubAssetPluginTOML(t)})
		f := undigestedFetcher()
		f.bodies[demoReleases+"latest"] = release("1.2.3", hexB, "")
		swapFetcher(t, f)
		_, err := runLockCmd(t, "--download")
		require.NoError(t, err)
		require.Equal(t, []string{demoFiles + "1.2.3/demo-arm64"}, f.downloads)
		entry := demoEntry(t, lockPath)
		require.Equal(t, hexB, entry.ChecksumAMD64)
		require.Equal(t, []string{"arm64"}, entry.ChecksumComputed)
	})
	t.Run("options", func(t *testing.T) {
		options := "\n[plugins.options]\ndemo = { checksum_amd64 = \"" + strings.Repeat("c", 64) + "\" }\n"
		proj := seedProjectExtra(t, `"demo"`, options, map[string]string{"demo": githubAssetPluginTOML(t)})
		lockPath := filepath.Join(proj, config.DefaultLockFileName)
		f := undigestedFetcher()
		swapFetcher(t, f)
		out, err := runLockCmd(t)
		require.NoError(t, err)
		require.Contains(t, out, "demo 1.2.3 stays unverified for arm64")
		_, err = runLockCmd(t, "--download")
		require.NoError(t, err)
		require.Equal(t, []string{demoFiles + "1.2.3/demo-arm64"}, f.downloads)

		wsPath := filepath.Join(proj, "cocoon.toml")
		require.NoError(t, os.WriteFile(wsPath, []byte(strings.Replace(readFile(t, wsPath), options, "", 1)), 0o600))
		_, err = runLockCmd(t, "--check")
		require.ErrorIs(t, err, clihelpers.ErrOutOfDate)
		_, err = runLockCmd(t)
		require.NoError(t, err)
		entry := demoEntry(t, lockPath)
		require.Equal(t, []string{"amd64"}, entry.ChecksumUnavailable)
		require.Equal(t, hexB, entry.ChecksumARM64, "the computed arm64 checksum stays")
	})
}

// TestLock_FailuresKeepTheLock pins that a failed request (GitHub's rate limit)
// and a failed download stop cocoon lock and leave the lock as it was.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_FailuresKeepTheLock(t *testing.T) {
	for name, gone := range map[string]string{
		"release": demoReleases + "tags/v1.2.3", "file": demoFiles + "1.2.3/demo-arm64",
	} {
		t.Run(name, func(t *testing.T) {
			lockPath := seedProject(t, `"demo=1.2.3"`, map[string]string{"demo": githubAssetPluginTOML(t)})
			f := undigestedFetcher()
			swapFetcher(t, f)
			_, err := runLockCmd(t)
			require.NoError(t, err)
			before := readFile(t, lockPath)
			delete(f.bodies, gone)
			_, err = runLockCmd(t, "--download")
			require.ErrorIs(t, err, clihelpers.ErrFailure)
			require.Equal(t, before, readFile(t, lockPath))
		})
	}
}

// TestLock_CheckAndDownloadExclude pins that --check --download is a usage
// error before any network access.
func TestLock_CheckAndDownloadExclude(t *testing.T) {
	t.Setenv("COCOON_LANG", "en")
	seedProject(t, `"demo"`, map[string]string{"demo": githubAssetPluginTOML(t)})
	swapFetcher(t, failingFetcher{t: t})
	_, err := runLockCmd(t, "--check", "--download")
	require.ErrorIs(t, err, clihelpers.ErrUsage)
	require.Contains(t, err.Error(), "--check and --download cannot be used together")
}

// TestLock_NarrowedArchesDropMarks pins that an architecture the plugin no
// longer declares leaves checksum_computed and checksum_unavailable too.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_NarrowedArchesDropMarks(t *testing.T) {
	for _, args := range [][]string{nil, {"--download"}} {
		lockPath := seedProject(t, `"demo"`, map[string]string{"demo": githubAssetPluginTOML(t)})
		swapFetcher(t, undigestedFetcher())
		_, err := runLockCmd(t, args...)
		require.NoError(t, err)
		rewriteDemoPlugin(t, lockPath, "url = \"https://example.test\"\n", "url = \"https://example.test\"\narches = [\"amd64\"]\n")
		swapFetcher(t, failingFetcher{t: t})
		_, err = runLockCmd(t)
		require.NoError(t, err)
		entry := demoEntry(t, lockPath)
		require.Equal(t, []string{"amd64"}, append(entry.ChecksumComputed, entry.ChecksumUnavailable...))
		require.Empty(t, entry.ChecksumARM64)
	}
}

// TestLock_ReadsVersion1 pins that a lock_version 1 lock still passes gen and
// --check, and that cocoon lock turns it into version 2 and changes nothing else.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_ReadsVersion1(t *testing.T) {
	lockPath := seedProject(t, `"demo"`, map[string]string{"demo": demoPluginTOML})
	swapFetcher(t, demoFetcher())
	_, err := runLockCmd(t)
	require.NoError(t, err)
	v2 := readFile(t, lockPath)
	v1 := strings.Replace(v2, "lock_version = 2\n", "lock_version = 1\n", 1)
	require.NotEqual(t, v2, v1)
	require.NoError(t, os.WriteFile(lockPath, []byte(v1), 0o600))

	swapFetcher(t, failingFetcher{t: t})
	_, err = runLockCmd(t, "--check")
	require.NoError(t, err)
	require.NoError(t, runGenCmd("--locked"))
	require.Equal(t, v1, readFile(t, lockPath))
	_, err = runLockCmd(t)
	require.NoError(t, err)
	require.Equal(t, v2, readFile(t, lockPath))
}

// TestLock_SharedChecksumByHandCoversEveryArch pins that one hand-written
// checksum of a shared_checksum plugin stands for every architecture: cocoon
// lock looks none up, and --check accepts the lock.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_SharedChecksumByHandCoversEveryArch(t *testing.T) {
	shared := strings.Replace(githubAssetPluginTOML(t), "version_capable = true\n", "version_capable = true\nshared_checksum = true\n", 1)
	shared = strings.Replace(shared, "demo-${arch}", "demo", 1)
	require.Contains(t, shared, "shared_checksum")
	options := "\n[plugins.options]\ndemo = { checksum_amd64 = \"" + hexA + "\" }\n"
	proj := seedProjectExtra(t, `"demo=1.2.3"`, options, map[string]string{"demo": shared})
	swapFetcher(t, failingFetcher{t: t})

	_, err := runLockCmd(t)
	require.NoError(t, err)
	entry := demoEntry(t, filepath.Join(proj, config.DefaultLockFileName))
	require.Empty(t, entry.ChecksumAMD64+entry.ChecksumARM64)
	require.Empty(t, entry.ChecksumUnavailable)
	_, err = runLockCmd(t, "--check")
	require.NoError(t, err)
}

const sdkZip = "https://dl.google.com/android/repository/commandlinetools-linux-14742923_latest.zip"

// TestLock_AndroidSDK pins the embedded android-sdk, whose one file has a
// SHA-256 only once downloaded: plain cocoon lock asks its size once and locks
// it unverified, --download hashes it once for both architectures, and a lock
// with the outcome recorded needs no network.
func TestLock_AndroidSDK(t *testing.T) {
	t.Setenv("COCOON_LANG", "en")
	lockPath := seedProject(t, `"android-sdk=14742923"`, nil)
	f := &countingFetcher{bodies: map[string]string{sdkZip: hexA}, sizes: map[string]int64{sdkZip: 172789259}}
	swapFetcher(t, f)
	entry := func() lockfile.LockPlugin {
		l, err := lockfile.Load(lockPath)
		require.NoError(t, err)
		e, ok := l.Find("android-sdk")
		require.True(t, ok)
		return e
	}

	out, err := runLockCmd(t)
	require.NoError(t, err)
	require.Contains(t, out, "android-sdk 14742923 stays unverified for amd64/arm64")
	require.Contains(t, out, "`cocoon lock --download` downloads 173 MB")
	require.Equal(t, 1, f.calls)
	require.Empty(t, f.downloads)
	require.Equal(t, bothArches, entry().ChecksumUnavailable)
	require.NoError(t, runGenCmd("--locked"))

	out, err = runLockCmd(t, "--download")
	require.NoError(t, err)
	require.Contains(t, out, "android-sdk 14742923: downloading 173 MB to compute its SHA-256")
	require.Equal(t, []string{sdkZip}, f.downloads)
	require.Equal(t, hexA, entry().ChecksumAMD64)
	require.Equal(t, hexA, entry().ChecksumARM64)
	require.Equal(t, bothArches, entry().ChecksumComputed)
	require.Empty(t, entry().ChecksumUnavailable)

	before := readFile(t, lockPath)
	swapFetcher(t, failingFetcher{t: t})
	for _, args := range [][]string{nil, {"--download"}, {"--check"}} {
		_, err = runLockCmd(t, args...)
		require.NoError(t, err)
		require.Equal(t, before, readFile(t, lockPath), args)
	}
	require.NoError(t, runGenCmd("--locked"))
}

// TestLock_DownloadSizeUnknown pins that a size that cannot be found out stops
// neither form of cocoon lock: the messages leave it out.
func TestLock_DownloadSizeUnknown(t *testing.T) {
	t.Setenv("COCOON_LANG", "en")
	seedProject(t, `"android-sdk=14742923"`, nil)
	swapFetcher(t, &countingFetcher{bodies: map[string]string{sdkZip: hexA}})
	out, err := runLockCmd(t)
	require.NoError(t, err)
	require.Contains(t, out, "`cocoon lock --download` downloads it, computes one")
	require.NotContains(t, out, " MB")
	out, err = runLockCmd(t, "--download")
	require.NoError(t, err)
	require.Contains(t, out, "android-sdk 14742923: downloading it to compute its SHA-256")
	require.NotContains(t, out, " MB")
}

const sdkListURL = "https://dl.google.com/android/repository/repository2-3.xml"

func sdkZipOf(build string) string { return strings.Replace(sdkZip, "14742923", build, 1) }

// sdkList is the SDK repository XML with build as the latest command-line tools.
func sdkList(build string) string {
	return `<repo><remotePackage path="cmdline-tools;latest"><channelRef ref="channel-0"/><archives><archive><complete><url>` +
		filepath.Base(sdkZipOf(build)) + `</url></complete></archive></archives></remotePackage></repo>`
}

// TestLock_AndroidSDKLatest pins that the unpinned android-sdk is locked at the
// build number of the SDK repository XML, which cocoon gen --locked then takes, and
// that --upgrade to a newer one drops the SHA-256 --download computed for the old.
func TestLock_AndroidSDKLatest(t *testing.T) {
	t.Setenv("COCOON_LANG", "en")
	lockPath := seedProject(t, `"android-sdk"`, nil)
	entry := func() lockfile.LockPlugin {
		l, err := lockfile.Load(lockPath)
		require.NoError(t, err)
		e, ok := l.Find("android-sdk")
		require.True(t, ok)
		return e
	}
	swapFetcher(t, &countingFetcher{
		bodies: map[string]string{sdkListURL: sdkList("16111833"), sdkZipOf("16111833"): hexA},
		sizes:  map[string]int64{sdkZipOf("16111833"): 181052239},
	})
	out, err := runLockCmd(t)
	require.NoError(t, err)
	require.Contains(t, out, "Locked android-sdk 16111833")
	require.Contains(t, out, "android-sdk 16111833 stays unverified for amd64/arm64")
	require.Equal(t, config.VersionSpecLatest, entry().Requested)
	require.NoError(t, runGenCmd("--locked"))

	_, err = runLockCmd(t, "--download")
	require.NoError(t, err)
	require.Equal(t, "16111833", entry().Version)
	require.Equal(t, hexA, entry().ChecksumAMD64)
	require.Equal(t, hexA, entry().ChecksumARM64)
	require.NoError(t, runGenCmd("--locked"))

	swapFetcher(t, &countingFetcher{
		bodies: map[string]string{sdkListURL: sdkList("17093898")},
		sizes:  map[string]int64{sdkZipOf("17093898"): 172115615},
	})
	out, err = runLockCmd(t, "--upgrade")
	require.NoError(t, err)
	require.Contains(t, out, "android-sdk 17093898 stays unverified for amd64/arm64")
	require.Equal(t, "17093898", entry().Version)
	require.Empty(t, entry().ChecksumAMD64+entry().ChecksumARM64)
	require.Empty(t, entry().ChecksumComputed)
	require.Equal(t, bothArches, entry().ChecksumUnavailable)
}

// TestLock_EntryBeforeDownloadKind pins that an android-sdk entry written before
// its checksum could be recorded stops --check until cocoon lock is run once.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_EntryBeforeDownloadKind(t *testing.T) {
	lockPath := seedProject(t, `"android-sdk=14742923"`, nil)
	old := &lockfile.Lock{
		LockVersion: lockfile.Version,
		InputsHash:  lockfile.ComputeInputsHash(map[string]string{"android-sdk": "=14742923"}),
		Plugins:     []lockfile.LockPlugin{{ID: "android-sdk", Requested: "=14742923", Version: "14742923"}},
	}
	require.NoError(t, lockfile.Save(lockPath, old))
	swapFetcher(t, &countingFetcher{sizes: map[string]int64{sdkZip: 1}})
	_, err := runLockCmd(t, "--check")
	require.ErrorIs(t, err, clihelpers.ErrOutOfDate)
	_, err = runLockCmd(t)
	require.NoError(t, err)
	_, err = runLockCmd(t, "--check")
	require.NoError(t, err)
}

// TestLock_DownloadOfAMissingVersion pins that a version without a file stops
// cocoon lock and keeps the lock, rather than being locked as one the upstream
// publishes no checksum for.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_DownloadOfAMissingVersion(t *testing.T) {
	lockPath := seedProject(t, `"android-sdk=14742923"`, nil)
	swapFetcher(t, &countingFetcher{sizes: map[string]int64{sdkZip: 1}})
	_, err := runLockCmd(t)
	require.NoError(t, err)
	before := readFile(t, lockPath)

	wsPath := filepath.Join(filepath.Dir(lockPath), "cocoon.toml")
	ws := strings.Replace(readFile(t, wsPath), "=14742923", "=1", 1)
	require.NoError(t, os.WriteFile(wsPath, []byte(ws), 0o600))
	swapFetcher(t, &countingFetcher{sizes: map[string]int64{strings.Replace(sdkZip, "14742923", "1", 1): 0}})
	_, err = runLockCmd(t)
	require.ErrorIs(t, err, clihelpers.ErrFailure)
	require.ErrorIs(t, err, resolve.ErrNotFound)
	require.Equal(t, before, readFile(t, lockPath))
}
