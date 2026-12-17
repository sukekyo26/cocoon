package resolve_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/plugin"
	"github.com/sukekyo26/cocoon/internal/plugin/resolve"
)

const listURL = "https://x.test/list.json"

// digest is a distinct SHA-256 per n.
func digest(n int) string { return fmt.Sprintf("%064x", n) }

// The lists below are cut from the real ones, with digests shortened to n.

// zigList is an object per version holding one per target; 0.14.1 changed the
// file name, and master is a build of the day.
var zigList = strings.NewReplacer("#1", digest(1), "#2", digest(2), "#3", digest(3), "#4", digest(4), "#5", digest(5)).Replace(`{
	"master": {"version": "0.18.0-dev.1+abc", "date": "2026-12-15",
		"x86_64-linux": {"tarball": "https://ziglang.org/builds/zig-x86_64-linux-0.18.0-dev.1+abc.tar.xz", "shasum": "#5", "size": "1"}},
	"0.14.1": {"date": "2025-05-21",
		"x86_64-linux": {"tarball": "https://ziglang.org/download/0.14.1/zig-x86_64-linux-0.14.1.tar.xz", "shasum": "#1", "size": "1"},
		"aarch64-linux": {"tarball": "https://ziglang.org/download/0.14.1/zig-aarch64-linux-0.14.1.tar.xz", "shasum": "#2", "size": "1"}},
	"0.14.0": {"date": "2025-03-05",
		"x86_64-linux": {"tarball": "https://ziglang.org/download/0.14.0/zig-linux-x86_64-0.14.0.tar.xz", "shasum": "#3", "size": "1"},
		"aarch64-linux": {"tarball": "https://ziglang.org/download/0.14.0/zig-linux-aarch64-0.14.0.tar.xz", "shasum": "#4", "size": "1"}}}`)

// flutterList is an array; 2.5.0 is in two channels, and 3.13.3 twice in one.
var flutterList = strings.NewReplacer("#1", digest(1), "#2", digest(2), "#3", digest(3), "#4", digest(4)).Replace(`{
	"base_url": "https://storage.googleapis.com/flutter_infra_release/releases",
	"current_release": {"stable": "b0daa737"},
	"releases": [
		{"channel": "stable", "version": "3.13.3", "archive": "stable/linux/flutter_linux_3.13.3-stable.tar.xz", "sha256": "#1"},
		{"channel": "stable", "version": "3.13.3", "archive": "stable/linux/flutter_linux_3.13.3-stable.tar.xz", "sha256": "#2"},
		{"channel": "beta", "version": "2.5.0", "archive": "beta/linux/flutter_linux_2.5.0-beta.tar.xz", "sha256": "#3"},
		{"channel": "stable", "version": "2.5.0", "archive": "stable/linux/flutter_linux_2.5.0-stable.tar.xz", "sha256": "#4"}]}`)

// studioList nests the files of each release in an array of their own. File names
// had no codename before 2025.3.2; the install script takes no such pin.
var studioList = strings.NewReplacer("#1", digest(1), "#2", digest(2)).Replace(`{"content": {"version": 1, "item": [
	{"version": "2026.1.4.8", "channel": "Patch", "download": [
		{"link": "https://h.test/android/studio/install/2026.1.4.8/android-studio-quail4-patch1-mac.dmg", "checksum": "#1", "size": "1.5 GB"},
		{"link": "https://h.test/android/studio/ide-zips/2026.1.4.8/android-studio-quail4-patch1-linux.tar.gz", "checksum": "#2", "size": "1.5 GB"}]},
	{"version": "2025.3.1.5", "channel": "Release", "download": [
		{"link": "https://h.test/android/studio/ide-zips/2025.3.1.5/android-studio-2025.3.1.5-linux.tar.gz", "checksum": "#1", "size": "1.4 GB"}]}]}}`)

func jsonList(assetField, checksumField string, paths ...string) *plugin.VersionSource {
	return &plugin.VersionSource{
		Checksum: plugin.ChecksumSpec{
			Type: plugin.ChecksumJSONList, ManifestURL: listURL,
			AssetPaths: paths, AssetField: assetField, ChecksumField: checksumField,
		},
		Arch: map[string]string{"amd64": "x86_64", "arm64": "aarch64"},
	}
}

var (
	zigSource = jsonList("tarball", "shasum",
		"download/${version}/zig-${arch}-linux-${version}.tar.xz", "download/${version}/zig-linux-${arch}-${version}.tar.xz")
	flutterSource = jsonList("archive", "sha256", "stable/linux/flutter_linux_${version}-stable.tar.xz")
	studioSource  = jsonList("link", "checksum", "ide-zips/${version_before_dash}/android-studio-${version_after_dash}-linux.tar.gz")
)

// TestResolve_JSONList pins that each version takes the checksum of its own
// file, whatever the shape of the list.
func TestResolve_JSONList(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, list, version string
		src                 *plugin.VersionSource
		arches              []string
		want                []int // digests of arches
	}{
		{"nested_objects", zigList, "0.14.1", zigSource, []string{"amd64", "arm64"}, []int{1, 2}},
		{"second_path", zigList, "0.14.0", zigSource, []string{"amd64", "arm64"}, []int{3, 4}},
		{"first_of_two_entries", flutterList, "3.13.3", flutterSource, []string{"amd64"}, []int{1}},
		{"path_tells_the_channel", flutterList, "2.5.0", flutterSource, []string{"amd64"}, []int{4}},
		{"version_parts", studioList, "2026.1.4.8-quail4-patch1", studioSource, []string{"amd64"}, []int{2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := resolve.New(mapFetcher{bodies: map[string]string{listURL: tc.list}})
			got, err := r.Resolve(t.Context(), resolve.Request{ID: "demo", Source: tc.src, Version: tc.version, Arches: tc.arches})
			require.NoError(t, err)
			require.Equal(t, tc.version, got.Version)
			for i, sum := range []*string{got.ChecksumAMD64, got.ChecksumARM64} {
				if i >= len(tc.want) {
					require.Nil(t, sum)
					continue
				}
				require.Equal(t, ptr(digest(tc.want[i])), sum)
			}
			require.Empty(t, got.Unavailable)
		})
	}
}

// TestResolve_JSONListFails pins that a list without the version, or one that
// cannot be read as declared, is an error and never "the upstream publishes no
// checksum", which --download would then compute.
func TestResolve_JSONListFails(t *testing.T) {
	t.Parallel()
	const entry = `[{"file": %s, "sum": %s}]`
	demo := jsonList("file", "sum", "dir/x-${version}.tgz")
	const file = `"https://x.test/dir/x-1.0.tgz"`
	for _, tc := range []struct {
		name, list, version string
		src                 *plugin.VersionSource
		want                error
		wantText            string
	}{
		{"version_not_listed", flutterList, "9.9.9", flutterSource, resolve.ErrNotListed, listURL + ` has no "9.9.9" for x86_64`},
		{"other_channel_only", strings.ReplaceAll(flutterList, "stable/", "beta/"), "2.5.0", flutterSource, resolve.ErrNotListed, ""},
		{"part_of_a_directory_name", fmt.Sprintf(entry, `"https://x.test/subdir/x-1.0.tgz"`, `"`+digest(1)+`"`), "1.0", demo, resolve.ErrNotListed, ""},
		{"longer_file_name", fmt.Sprintf(entry, `"https://x.test/dir/x-1.0.tgz.sig"`, `"`+digest(1)+`"`), "1.0", demo, resolve.ErrNotListed, ""},
		{"version_without_dash", studioList, "2025.3.1.5", studioSource, resolve.ErrNotListed, ""},
		{"codename_of_another_version", studioList, "2026.1.4.7-quail4-patch1", studioSource, resolve.ErrNotListed, ""},
		{"not_json", "<html>", "1.0", demo, resolve.ErrListFormat, "update cocoon"},
		{"empty_body", "", "1.0", demo, resolve.ErrListFormat, ""},
		{"asset_field_gone", `[{"path": "dir/x-1.0.tgz", "sum": "` + digest(1) + `"}]`, "1.0", demo, resolve.ErrListFormat, `has no "file"`},
		{"asset_field_not_text", fmt.Sprintf(entry, "1", `"`+digest(1)+`"`), "1.0", demo, resolve.ErrListFormat, ""},
		{"empty_list", "[]", "1.0", demo, resolve.ErrListFormat, ""},
		{"checksum_field_gone", `[{"file": ` + file + `}]`, "1.0", demo, resolve.ErrBadChecksum, `"sum" of "1.0"`},
		{"checksum_null", fmt.Sprintf(entry, file, "null"), "1.0", demo, resolve.ErrListFormat, ""},
		{"checksum_is_sha1", fmt.Sprintf(entry, file, `"`+digest(1)[:40]+`"`), "1.0", demo, resolve.ErrListFormat, "update cocoon"},
	} {
		for _, download := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/download_%t", tc.name, download), func(t *testing.T) {
				t.Parallel()
				f := &countingMapFetcher{mapFetcher: mapFetcher{bodies: map[string]string{listURL: tc.list}}}
				_, err := resolve.New(f).Resolve(t.Context(), resolve.Request{
					ID: "demo", Source: tc.src, Version: tc.version, Arches: []string{"amd64"}, Download: download,
				})
				require.ErrorIs(t, err, tc.want)
				require.ErrorContains(t, err, tc.wantText)
				require.ErrorContains(t, err, "demo/amd64")
				require.Zero(t, f.downloads+f.sizes)
			})
		}
	}
}

// TestResolve_JSONListFetchError pins that a list that cannot be fetched is the
// fetch error, not a missing version.
func TestResolve_JSONListFetchError(t *testing.T) {
	t.Parallel()
	r := resolve.New(mapFetcher{errs: map[string]error{listURL: resolve.ErrNotFound}})
	_, err := r.Resolve(t.Context(), resolve.Request{ID: "demo", Source: flutterSource, Version: "2.5.0", Arches: []string{"amd64"}})
	require.ErrorIs(t, err, resolve.ErrNotFound)
	require.NotErrorIs(t, err, resolve.ErrNotListed)
}

// studioLatest is studioSource with a latest.
func studioLatest() *plugin.VersionSource {
	src := *studioSource
	src.Latest = plugin.LatestSpec{
		Type: plugin.LatestJSONList, VersionField: "version", ChannelField: "channel", Channels: []string{"Release", "Patch"},
	}
	return &src
}

func flutterLatest() *plugin.VersionSource {
	src := *flutterSource
	src.Latest = plugin.LatestSpec{
		Type: plugin.LatestJSONList, VersionField: "version", ChannelField: "channel", Channels: []string{"stable"},
		DateField: "release_date",
	}
	return &src
}

// studioRelease is one release of a studioList, its Linux file being name.
func studioRelease(version, channel, name string) string {
	return fmt.Sprintf(`{"version": %q, "channel": %q, "download": [{"link": "https://h.test/ide-zips/%s/%s", "checksum": %q}]}`,
		version, channel, version, name, digest(len(version)))
}

func studioReleases(releases ...string) string {
	return `{"content": {"version": "427", "item": [` + strings.Join(releases, ",") + `]}}`
}

// TestResolve_JSONListLatest pins which release is the latest, and that the list
// is fetched once for it and its checksum.
func TestResolve_JSONListLatest(t *testing.T) {
	t.Parallel()
	const linux = "-linux.tar.gz"
	rc := studioRelease("2026.3.1.7", "RC", "android-studio-stingray1-rc1"+linux)
	patch11 := studioRelease("2026.2.2.11", "Patch", "android-studio-rabbit2-patch3"+linux)
	patch9 := studioRelease("2026.2.2.9", "Patch", "android-studio-rabbit2-patch1"+linux)
	stable := studioRelease("2026.2.2.8", "Release", "android-studio-rabbit2"+linux)
	for _, tc := range []struct {
		name, list, want string
	}{
		{"preview_first", studioReleases(rc, patch11, patch9, stable), "2026.2.2.11-rabbit2-patch3"},
		{"any_order", studioReleases(stable, patch9, patch11, rc), "2026.2.2.11-rabbit2-patch3"},
		{"release_newer_than_patch", studioReleases(patch11, studioRelease("2026.2.3.6", "Release", "android-studio-rabbit3"+linux)), "2026.2.3.6-rabbit3"},
		{"old_release_twice", studioReleases(stable, stable, patch9), "2026.2.2.9-rabbit2-patch1"},
		{"odd_version_of_a_preview", studioReleases(studioRelease("2027.x", "Canary", "x"), stable), "2026.2.2.8-rabbit2"},
		{"names_without_codename_before", studioList, "2026.1.4.8-quail4-patch1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := &countingGets{mapFetcher: mapFetcher{bodies: map[string]string{listURL: tc.list}}}
			got, err := resolve.New(f).Resolve(t.Context(), resolve.Request{
				ID: "demo", Source: studioLatest(), IsLatest: true, Arches: []string{"amd64"},
			})
			require.NoError(t, err)
			require.Equal(t, tc.want, got.Version)
			require.NotNil(t, got.ChecksumAMD64)
			require.Equal(t, 1, f.gets)
		})
	}
}

// TestResolve_JSONListLatestWithoutCodename pins a version that is the pin as it is.
func TestResolve_JSONListLatestWithoutCodename(t *testing.T) {
	t.Parallel()
	r := resolve.New(mapFetcher{bodies: map[string]string{listURL: `{"releases": [
		{"channel": "beta", "version": "3.14.0-0.1.pre", "archive": "beta/linux/flutter_linux_3.14.0-0.1.pre-beta.tar.xz", "sha256": "` + digest(1) + `"},
		{"channel": "stable", "version": "3.13.9", "archive": "stable/linux/flutter_linux_3.13.9-stable.tar.xz", "sha256": "` + digest(2) + `"}]}`}})
	got, err := r.Resolve(t.Context(), resolve.Request{ID: "demo", Source: flutterLatest(), IsLatest: true, Arches: []string{"amd64"}})
	require.NoError(t, err)
	require.Equal(t, "3.13.9", got.Version)
	require.Equal(t, ptr(digest(2)), got.ChecksumAMD64)
}

// TestResolve_JSONListOtherForms pins that a version that is not dotted numbers is
// ignored when its number is below the newest, wherever it is in the list, and
// stops the resolution when it may be the newest.
func TestResolve_JSONListOtherForms(t *testing.T) {
	t.Parallel()
	resolveLatest := func(t *testing.T, entries ...string) (resolve.Resolved, error) {
		t.Helper()
		r := resolve.New(mapFetcher{bodies: map[string]string{listURL: "[" + strings.Join(entries, ",") + "]"}})
		return r.Resolve(t.Context(), resolve.Request{ID: "demo", Source: flutterLatest(), IsLatest: true, Arches: []string{"amd64"}})
	}
	entry := func(version string) string {
		return fmt.Sprintf(`{"channel": "stable", "version": %s, "archive": "stable/linux/flutter_linux_%s-stable.tar.xz", "sha256": %q}`,
			version, strings.Trim(version, `"`), digest(1))
	}
	newest, older := entry(`"3.50.3"`), entry(`"3.50.2"`)
	for _, tc := range []struct {
		version string
		ignored bool
	}{
		{`"v1.12.13+hotfix.9"`, true},
		{`"v1.5.4-hotfix.2"`, true},
		{`"v1.2.1"`, true},
		{`"3.50.2+hotfix.1"`, true},
		{`"v3.9.0"`, true},
		{`"v3.50.3"`, false},
		{`"3.50.3+hotfix.1"`, false},
		{`"v3.50.4"`, false},
		{`"v3.51.0"`, false},
		{`"3.51.0+hotfix.1"`, false},
		{`"next"`, false},
		{`"3.49.x"`, false},
		{`""`, false},
		{`1`, false},
		{`null`, false},
	} {
		for name, entries := range map[string][]string{
			"first": {entry(tc.version), newest, older},
			"last":  {older, newest, entry(tc.version)},
		} {
			t.Run(tc.version+"/"+name, func(t *testing.T) {
				t.Parallel()
				got, err := resolveLatest(t, entries...)
				if !tc.ignored {
					require.ErrorIs(t, err, resolve.ErrListFormat)
					require.ErrorContains(t, err, "which is not dotted numbers")
					return
				}
				require.NoError(t, err)
				require.Equal(t, "3.50.3", got.Version)
			})
		}
	}
	_, err := resolveLatest(t, entry(`"v1.2.1"`))
	require.ErrorIs(t, err, resolve.ErrListFormat)
}

// TestResolve_JSONListLatestFails pins that a newest release that cannot be read
// stops the resolution instead of giving an older one.
func TestResolve_JSONListLatestFails(t *testing.T) {
	t.Parallel()
	older := studioRelease("2026.2.2.8", "Release", "android-studio-rabbit2-linux.tar.gz")
	newest := studioRelease("2026.2.3.6", "Release", "android-studio-rabbit3-linux.tar.gz")
	for _, tc := range []struct {
		name, list, wantText string
	}{
		{"not_json", "<html>", "invalid character"},
		{"empty_body", "", "unexpected end"},
		{"no_release", "[]", "has no release"},
		{"previews_only", studioReleases(studioRelease("2026.3.1.7", "RC", "x")), "has no release"},
		{"channel_renamed", strings.ReplaceAll(studioReleases(newest, older), `"channel"`, `"track"`), "has no release"},
		{"version_renamed", strings.ReplaceAll(studioReleases(newest, older), `"version"`, `"number"`), "has no release"},
		{"version_not_numbers", studioReleases(studioRelease("2026.2.3-x", "Release", "y"), older), "2026.2.3-x"},
		{"version_not_text", studioReleases(`{"version": 2026, "channel": "Release"}`, older), "2026"},
		{"newest_twice", studioReleases(newest, older, newest), "more than once"},
		{"newest_without_a_linux_file", studioReleases(studioRelease("2026.2.3.6", "Release", "android-studio-rabbit3-mac.dmg"), older), "has no file"},
		{"newest_named_by_version", studioReleases(studioRelease("2026.2.3.6", "Release", "android-studio-2026.2.3.6-linux.tar.gz"), older), "has no file"},
		{"codename_in_capitals", studioReleases(studioRelease("2026.2.3.6", "Release", "android-studio-Rabbit3-linux.tar.gz"), older), "has no file"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := resolve.New(mapFetcher{bodies: map[string]string{listURL: tc.list}})
			_, err := r.Resolve(t.Context(), resolve.Request{
				ID: "demo", Source: studioLatest(), IsLatest: true, Arches: []string{"amd64"},
			})
			require.ErrorIs(t, err, resolve.ErrListFormat)
			require.ErrorContains(t, err, tc.wantText)
			require.ErrorContains(t, err, listURL)
			require.ErrorContains(t, err, "update cocoon")
			var failed *resolve.Error
			require.ErrorAs(t, err, &failed)
			require.False(t, failed.VersionMissing)
		})
	}
}

// TestResolve_JSONListLatestFetchError pins that a list that cannot be fetched
// is the fetch error.
func TestResolve_JSONListLatestFetchError(t *testing.T) {
	t.Parallel()
	r := resolve.New(mapFetcher{errs: map[string]error{listURL: resolve.ErrNotFound}})
	_, err := r.Resolve(t.Context(), resolve.Request{ID: "demo", Source: studioLatest(), IsLatest: true, Arches: []string{"amd64"}})
	require.ErrorIs(t, err, resolve.ErrNotFound)
	require.NotErrorIs(t, err, resolve.ErrListFormat)
}

type countingGets struct {
	mapFetcher
	gets int
}

func (f *countingGets) Get(ctx context.Context, url string) ([]byte, error) {
	f.gets++
	return f.mapFetcher.Get(ctx, url)
}
