package lockcli //nolint:testpackage // swaps the unexported defaultFetcher

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/lockfile"
	"github.com/sukekyo26/cocoon/internal/plugin/resolve"
)

// jsonListPlugins are the embedded plugins whose checksum comes from a JSON list
// of the upstream, with a pin and a list that has it.
var jsonListPlugins = []struct {
	id, pin, list, body  string
	wantAMD64, wantARM64 string
}{
	{
		id: "flutter", pin: "3.44.0",
		list: "https://storage.googleapis.com/flutter_infra_release/releases/releases_linux.json",
		body: `{"releases":[{"channel":"stable","version":"3.44.0","release_date":"2026-05-18T17:04:36.610351Z","archive":"stable/linux/flutter_linux_3.44.0-stable.tar.xz","sha256":"` + hexA + `"},` +
			`{"channel":"stable","version":"v1.12.13+hotfix.9","release_date":"2020-04-17T18:04:21.000000Z","archive":"stable/linux/flutter_linux_v1.12.13+hotfix.9-stable.tar.xz","sha256":"` + hexB + `"}]}`,
		wantAMD64: hexA,
	},
	{
		id: "android-studio", pin: "2026.1.4.8-quail4-patch1",
		list: "https://jb.gg/android-studio-releases-list.json",
		body: `{"content":{"version":"427","item":[{"version":"2026.1.4.8","channel":"Patch","date":"December 1, 2026","download":[{"link":"https://edgedl.me.gvt1.com/android/studio/ide-zips/` +
			`2026.1.4.8/android-studio-quail4-patch1-linux.tar.gz","checksum":"` + hexA + `"}]}]}}`,
		wantAMD64: hexA,
	},
	{
		id: "zig", pin: "0.14.0",
		list: "https://ziglang.org/download/index.json",
		body: `{"master":{"x86_64-linux":{"tarball":"https://ziglang.org/builds/zig-x86_64-linux-0.18.0-dev.1+abc.tar.xz","shasum":"` + hexB + `"}},` +
			`"0.14.0":{"x86_64-linux":{"tarball":"https://ziglang.org/download/0.14.0/zig-linux-x86_64-0.14.0.tar.xz","shasum":"` + hexA + `"},` +
			`"aarch64-linux":{"tarball":"https://ziglang.org/download/0.14.0/zig-linux-aarch64-0.14.0.tar.xz","shasum":"` + hexB + `"}},` +
			`"0.5.0":{"x86_64-linux":{"tarball":"https://ziglang.org/download/0.5.0/zig-linux-x86_64-0.5.0.tar.xz","shasum":"` + hexA + `"}}}`,
		wantAMD64: hexA, wantARM64: hexB,
	},
}

// TestLock_JSONList pins, for the embedded plugins, that plain cocoon lock
// records the upstream's checksums of a pinned version without a download, that a lock from before stops cocoon gen until then, and that it is
// not asked for again.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_JSONList(t *testing.T) {
	for _, tc := range jsonListPlugins {
		t.Run(tc.id, func(t *testing.T) {
			lockPath := seedProject(t, `"`+tc.id+"="+tc.pin+`"`, nil)
			require.NoError(t, lockfile.Save(lockPath, &lockfile.Lock{
				LockVersion: lockfile.Version,
				InputsHash:  lockfile.ComputeInputsHash(map[string]string{tc.id: "=" + tc.pin}),
				Plugins:     []lockfile.LockPlugin{{ID: tc.id, Requested: "=" + tc.pin, Version: tc.pin}},
			}))
			require.ErrorIs(t, runGenCmd(), clihelpers.ErrOutOfDate)

			f := &countingFetcher{bodies: map[string]string{tc.list: tc.body}}
			swapFetcher(t, f)
			_, err := runLockCmd(t)
			require.NoError(t, err)
			require.Empty(t, f.downloads)
			l, err := lockfile.Load(lockPath)
			require.NoError(t, err)
			entry, ok := l.Find(tc.id)
			require.True(t, ok)
			require.Equal(t, tc.pin, entry.Version)
			require.Equal(t, tc.wantAMD64, entry.ChecksumAMD64)
			require.Equal(t, tc.wantARM64, entry.ChecksumARM64)
			require.Empty(t, entry.ChecksumComputed)
			require.Empty(t, entry.ChecksumUnavailable)

			before := readFile(t, lockPath)
			swapFetcher(t, failingFetcher{t: t})
			for _, args := range [][]string{nil, {"--download"}, {"--upgrade"}, {"--check"}} {
				_, err = runLockCmd(t, args...)
				require.NoError(t, err)
				require.Equal(t, before, readFile(t, lockPath), args)
			}
			require.NoError(t, runGenCmd("--locked"))
			require.Contains(t, readFile(t, ".devcontainer/Dockerfile"), `CHECKSUM_AMD64="`+tc.wantAMD64+`"`)
		})
	}
}

// TestLock_JSONListVersionNotListed pins that a version the list lacks stops
// cocoon lock and leaves the lock as it was.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_JSONListVersionNotListed(t *testing.T) {
	for _, tc := range jsonListPlugins {
		t.Run(tc.id, func(t *testing.T) {
			lockPath := seedProject(t, `"`+tc.id+`=9.9.9-none"`, nil)
			require.NoError(t, lockfile.Save(lockPath, &lockfile.Lock{LockVersion: lockfile.Version, InputsHash: hexB}))
			before := readFile(t, lockPath)
			swapFetcher(t, &countingFetcher{bodies: map[string]string{tc.list: tc.body}})
			_, err := runLockCmd(t)
			require.ErrorIs(t, err, clihelpers.ErrFailure)
			require.ErrorIs(t, err, resolve.ErrNotListed)
			require.Equal(t, before, readFile(t, lockPath))
		})
	}
}

// TestLock_JSONListHandWrittenChecksum pins that hand-written checksums are used
// without asking the upstream, so a version its list lacks can be locked.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_JSONListHandWrittenChecksum(t *testing.T) {
	for _, tc := range jsonListPlugins {
		t.Run(tc.id, func(t *testing.T) {
			arm64 := ""
			if tc.wantARM64 != "" {
				arm64 = `, checksum_arm64 = "` + hexB + `"`
			}
			seedProjectExtra(t, `"`+tc.id+`=9.9.9-none"`,
				"\n[plugins.options]\n"+tc.id+` = { checksum_amd64 = "`+hexB+`"`+arm64+" }\n", nil)
			swapFetcher(t, failingFetcher{t: t})
			_, err := runLockCmd(t)
			require.NoError(t, err)
			require.NoError(t, runGenCmd("--locked"))
			require.Contains(t, readFile(t, ".devcontainer/Dockerfile"), `CHECKSUM_AMD64="`+hexB+`"`)
		})
	}
}

// TestLock_JSONListLatest pins, for the embedded plugins with a json-list latest,
// that "latest" is locked from the list, that a lock without the entry, as cocoon
// wrote before, stops cocoon gen until then, and that a list that cannot be read
// leaves the lock as it was.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_JSONListLatest(t *testing.T) {
	for i, newer := range []struct {
		id, version string
		replace     []string
	}{
		{"flutter", "3.44.1", []string{"3.44.0", "3.44.1"}},
		{"android-studio", "2026.2.3.6-rabbit3", []string{"2026.1.4.8", "2026.2.3.6", "quail4-patch1", "rabbit3"}},
	} {
		t.Run(newer.id, func(t *testing.T) {
			tc := jsonListPlugins[i]
			require.Equal(t, newer.id, tc.id)
			lockPath := seedProject(t, `"`+tc.id+`"`, nil)
			require.NoError(t, lockfile.Save(lockPath, &lockfile.Lock{
				LockVersion: lockfile.Version, InputsHash: lockfile.ComputeInputsHash(map[string]string{}),
			}))
			require.ErrorIs(t, runGenCmd(), clihelpers.ErrOutOfDate)

			before := readFile(t, lockPath)
			for _, body := range []string{"<html>", `{"content":{"item":[]},"releases":[]}`} {
				swapFetcher(t, &countingFetcher{bodies: map[string]string{tc.list: body}})
				_, err := runLockCmd(t)
				require.ErrorIs(t, err, clihelpers.ErrFailure)
				require.ErrorIs(t, err, resolve.ErrListFormat)
				require.Equal(t, before, readFile(t, lockPath))
			}

			f := &countingFetcher{bodies: map[string]string{tc.list: tc.body}}
			swapFetcher(t, f)
			_, err := runLockCmd(t)
			require.NoError(t, err)
			require.Equal(t, 1, f.calls)
			l, err := lockfile.Load(lockPath)
			require.NoError(t, err)
			entry, ok := l.Find(tc.id)
			require.True(t, ok)
			require.Equal(t, "latest", entry.Requested)
			require.Equal(t, tc.pin, entry.Version)
			require.Equal(t, tc.wantAMD64, entry.ChecksumAMD64)
			require.Empty(t, entry.ChecksumARM64)

			swapFetcher(t, failingFetcher{t: t})
			_, err = runLockCmd(t)
			require.NoError(t, err)
			require.NoError(t, runGenCmd("--locked"))
			dockerfile := readFile(t, ".devcontainer/Dockerfile")
			require.Contains(t, dockerfile, `PIN="`+tc.pin+`"`)
			require.Contains(t, dockerfile, `CHECKSUM_AMD64="`+tc.wantAMD64+`"`)

			body := strings.NewReplacer(append(newer.replace, hexA, hexB)...).Replace(tc.body)
			swapFetcher(t, &countingFetcher{bodies: map[string]string{tc.list: body}})
			_, err = runLockCmd(t, "--upgrade")
			require.NoError(t, err)
			l, err = lockfile.Load(lockPath)
			require.NoError(t, err)
			entry, ok = l.Find(tc.id)
			require.True(t, ok)
			require.Equal(t, newer.version, entry.Version)
			require.Equal(t, hexB, entry.ChecksumAMD64)
		})
	}
}

// TestLock_JSONListLatestDate pins that the embedded plugins name the field with
// the date: without it min_release_age_days stops the first lock.
//
//nolint:paralleltest // mutates defaultFetcher and clock globals + cwd/HOME.
func TestLock_JSONListLatestDate(t *testing.T) {
	swapClock(t)
	for _, tc := range jsonListPlugins[:2] {
		t.Run(tc.id, func(t *testing.T) {
			lockPath := filepath.Join(seedProjectExtra(t, `"`+tc.id+`"`, minAgeTOML, nil), "cocoon.lock")
			swapFetcher(t, &countingFetcher{bodies: map[string]string{tc.list: tc.body}})
			_, err := runLockCmd(t)
			require.NoError(t, err)
			l, err := lockfile.Load(lockPath)
			require.NoError(t, err)
			entry, ok := l.Find(tc.id)
			require.True(t, ok)
			require.Equal(t, tc.pin, entry.Version)
		})
	}
}

// TestLock_JSONListLatestIsSkipped pins that "latest" of a plugin without a
// [version.source.latest] stays unlocked and asks nothing.
func TestLock_JSONListLatestIsSkipped(t *testing.T) {
	t.Setenv("COCOON_LANG", "en")
	lockPath := seedProject(t, `"zig"`, nil)
	swapFetcher(t, failingFetcher{t: t})
	out, err := runLockCmd(t)
	require.NoError(t, err)
	require.Contains(t, out, "Skipped zig")
	l, err := lockfile.Load(lockPath)
	require.NoError(t, err)
	require.Empty(t, l.Plugins)
}

// TestLock_ZigWithoutLockableChecksum pins that "master", a new build every day,
// and a release without an arm64 file stop cocoon lock: the first must not have
// the checksum of the day recorded, the second not be left unverified.
//
//nolint:paralleltest // mutates defaultFetcher global + cwd/HOME.
func TestLock_ZigWithoutLockableChecksum(t *testing.T) {
	zig := jsonListPlugins[2]
	require.Equal(t, "zig", zig.id)
	for pin, arch := range map[string]string{"master": "amd64", "0.5.0": "arm64"} {
		t.Run(pin, func(t *testing.T) {
			seedProject(t, `"zig=`+pin+`"`, nil)
			swapFetcher(t, &countingFetcher{bodies: map[string]string{zig.list: zig.body}})
			_, err := runLockCmd(t, "--download")
			require.ErrorIs(t, err, resolve.ErrNotListed)
			require.ErrorContains(t, err, "zig/"+arch)
		})
	}
}
