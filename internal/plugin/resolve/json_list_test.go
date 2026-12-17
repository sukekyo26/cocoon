package resolve_test

import (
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
// cannot be read as declared, is an error with a way out and never "the upstream
// publishes no checksum", which --download would then compute.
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
		{"other_channel_only", strings.ReplaceAll(flutterList, "stable/", "beta/"), "2.5.0", flutterSource, resolve.ErrNotListed, "check the version"},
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
		{"checksum_is_sha1", fmt.Sprintf(entry, file, `"`+digest(1)[:40]+`"`), "1.0", demo, resolve.ErrListFormat, "write the checksum in [plugins.options]"},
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
