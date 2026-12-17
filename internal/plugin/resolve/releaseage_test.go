package resolve_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/plugin"
	"github.com/sukekyo26/cocoon/internal/plugin/resolve"
)

const (
	week    = 7 * 24 * time.Hour
	ghAPI   = "https://api.github.com/repos/acme/demo/releases"
	demoTab = "https://demo.test/index.tab"
	demoTxt = "https://demo.test/VERSION"
)

var pickNow = time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

// countGets counts the requests of a mapFetcher by URL.
type countGets struct {
	mapFetcher
	gets map[string]int
}

func (c countGets) Get(ctx context.Context, url string) ([]byte, error) {
	c.gets[url]++
	return c.mapFetcher.Get(ctx, url)
}

func ghRelease(tag, published string, extra ...string) string {
	return fmt.Sprintf(`{"tag_name":%q,"published_at":%q%s}`, tag, published, strings.Join(append([]string{""}, extra...), ","))
}

func ghPage(page int) string { return fmt.Sprintf("%s?per_page=20&page=%d", ghAPI, page) }

func list(releases ...string) string { return "[" + strings.Join(releases, ",") + "]" }

func pick(t *testing.T, src *plugin.VersionSource, f countGets) (resolve.Pick, error) {
	t.Helper()
	req := resolve.Request{ID: "demo", Source: src, IsLatest: true}
	return resolve.New(f).PickLatest(t.Context(), req, week, pickNow)
}

func ghSource() *plugin.VersionSource {
	return &plugin.VersionSource{Latest: plugin.LatestSpec{Type: plugin.LatestGitHubRelease, Repo: "acme/demo", StripPrefix: "v"}}
}

// full is a page of 20 prereleases, so that the next page is read.
func full() string {
	return list(slices.Repeat([]string{ghRelease("v9.0.0-rc1", "2026-12-16T00:00:00Z", `"prerelease":true`)}, 20)...)
}

func TestPickLatest_GitHub(t *testing.T) {
	t.Parallel()
	const fresh = "2026-12-16T00:00:00Z"
	const old = "2026-12-01T00:00:00Z"
	cases := []struct {
		name   string
		latest string
		pages  []string
		want   string
	}{
		{"exactly the age is old enough", ghRelease("v2.0.0", "2026-12-10T12:00:00Z"), nil, "2.0.0"},
		{"a second less is not", ghRelease("v2.0.0", "2026-12-10T12:00:01Z"), []string{list()}, ""},
		{
			"highest number, not first listed", ghRelease("v4.3.3", fresh),
			[]string{list(ghRelease("v4.3.3", fresh), ghRelease("v3.22.1", old), ghRelease("v4.3.2", old), ghRelease("v4.3.1", old))},
			"4.3.2",
		},
		{
			"numbers are compared as numbers", ghRelease("v1.11.0", fresh),
			[]string{list(ghRelease("v1.9.0", old), ghRelease("v1.10.0", old))},
			"1.10.0",
		},
		{
			"prerelease, draft, other prefix and shape, and above the latest are left out", ghRelease("v2.0.0", fresh),
			[]string{list(
				ghRelease("v1.9.0", old, `"prerelease":true`), ghRelease("v1.8.0", old, `"draft":true`),
				ghRelease("python-v1.7.0", old), ghRelease("1.6.0", old), ghRelease("v1.5.0-rc1", old), ghRelease("vstable", old),
				ghRelease("v3.0.0", old), ghRelease("v1.0.0", old))},
			"1.0.0",
		},
		{"second page", ghRelease("v2.0.0", fresh), []string{full(), list(ghRelease("v1.0.0", old))}, "1.0.0"},
		{"none in a list that ends", ghRelease("v2.0.0", fresh), []string{list(ghRelease("v1.0.0", fresh))}, ""},
		{
			"an asset replaced since counts", ghRelease("v2.0.0", old, `"assets":[{"name":"SHA256SUMS","updated_at":"2026-12-16T00:00:00Z"}]`),
			[]string{list(
				ghRelease("v1.9.0", old, `"assets":[{"name":"a","updated_at":"2026-12-01T00:00:00Z"},{"name":"b","updated_at":"2026-12-16T00:00:00Z"}]`),
				ghRelease("v1.8.0", old, `"assets":[{"name":"a","updated_at":"2026-12-01T00:00:00Z"}]`))},
			"1.8.0",
		},
		{"no date", `{"tag_name":"v2.0.0"}`, nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := countGets{mapFetcher{bodies: map[string]string{ghAPI + "/latest": tc.latest}}, map[string]int{}}
			for i, page := range tc.pages {
				f.bodies[ghPage(i+1)] = page
			}
			got, err := pick(t, ghSource(), f)
			require.NoError(t, err)
			require.Equal(t, tc.want, got.Version)
			require.NotEmpty(t, got.Latest.Version)
			require.Len(t, f.gets, 1+len(tc.pages), "an old enough latest reads no list")
		})
	}
}

// TestPickLatest_GitHubPageLimit pins that the search gives up after 10 pages.
func TestPickLatest_GitHubPageLimit(t *testing.T) {
	t.Parallel()
	f := countGets{mapFetcher{bodies: map[string]string{ghAPI + "/latest": ghRelease("v2.0.0", "2026-12-16T00:00:00Z")}}, map[string]int{}}
	for page := 1; page <= 11; page++ {
		f.bodies[ghPage(page)] = full()
	}
	got, err := pick(t, ghSource(), f)
	require.NoError(t, err)
	require.Empty(t, got.Version)
	require.Equal(t, 1, f.gets[ghPage(10)])
	require.Zero(t, f.gets[ghPage(11)])
}

// TestPickLatest_Tab pins that a day counts from its end, and that the filter of
// the latest holds for the older ones: 26.12.1 is older than 26.13.0, not an LTS.
func TestPickLatest_Tab(t *testing.T) {
	t.Parallel()
	row := func(version, date, lts string) string {
		return strings.Join([]string{version, date, "", "", "", "", "", "", "", lts, "-"}, "\t") + "\n"
	}
	const header = "version\tdate\n"
	cases := []struct{ name, body, want string }{
		{"the day ended a week ago", header + row("v26.13.0", "2026-12-09", "Lithium"), "26.13.0"},
		{"it did not yet", header + row("v26.13.0", "2026-12-10", "Lithium") + row("v24.1.0", "2026-12-09", "Krypton"), "24.1.0"},
		{"not an LTS", header + row("v27.0.0", "2026-12-01", "-") + row("v26.13.0", "2026-12-16", "Lithium") +
			row("v26.12.1", "2026-12-01", "-") + row("v24.1.0", "2026-12-01", "Krypton"), "24.1.0"},
		{"unreadable date", header + row("v26.13.0", "soon", "Lithium") + row("v24.1.0", "2026-12-01", "Krypton"), ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			src := &plugin.VersionSource{Latest: plugin.LatestSpec{Type: plugin.LatestTab, URL: demoTab, LTSOnly: true}}
			got, err := pick(t, src, countGets{mapFetcher{bodies: map[string]string{demoTab: tc.body}}, map[string]int{}})
			require.NoError(t, err)
			require.Equal(t, tc.want, got.Version)
		})
	}
}

// TestPickLatest_Releases pins the sources that give only a version: the date is
// of the release with its tag, unknown without [version.source.releases] or when
// GitHub does not have it yet. Any other failure stops.
func TestPickLatest_Releases(t *testing.T) {
	t.Parallel()
	status := func(url string, code int) map[string]error {
		return map[string]error{url: &resolve.StatusError{Code: code, Status: "x", URL: url, TokenSent: false}}
	}
	tag := ghAPI + "/tags/v2.0.0"
	releases := plugin.ReleasesSpec{Repo: "acme/demo", StripPrefix: "v"}
	cases := []struct {
		name     string
		releases plugin.ReleasesSpec
		bodies   map[string]string
		errs     map[string]error
		want     string
		unknown  bool
		wantErr  error
	}{
		{"old enough", releases, map[string]string{tag: ghRelease("v2.0.0", "2026-12-01T00:00:00Z")}, nil, "2.0.0", false, nil},
		{"too new", releases, map[string]string{
			tag: ghRelease("v2.0.0", "2026-12-16T00:00:00Z"), ghPage(1): list(ghRelease("v1.0.0", "2026-12-01T00:00:00Z")),
		}, nil, "1.0.0", false, nil},
		{"not on GitHub yet", releases, map[string]string{}, status(tag, 404), "", true, nil},
		{"no releases table", plugin.ReleasesSpec{}, map[string]string{}, nil, "", true, nil},
		{"refused", releases, map[string]string{}, status(tag, 403), "", false, resolve.ErrHTTPStatus},
		{"the version itself is missing", releases, map[string]string{}, status(demoTxt, 404), "", false, resolve.ErrNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tc.bodies[demoTxt] = "2.0.0\n"
			src := &plugin.VersionSource{Latest: plugin.LatestSpec{Type: plugin.LatestText, URL: demoTxt}, Releases: tc.releases}
			got, err := pick(t, src, countGets{mapFetcher{bodies: tc.bodies, errs: tc.errs}, map[string]int{}})
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got.Version)
			require.Equal(t, "2.0.0", got.Latest.Version)
			require.Equal(t, tc.unknown, got.Latest.Published.IsZero())
		})
	}
}

// TestPickLatest_ListURL pins the sources whose dates are those of the files:
// the last file counts, and a version with a missing or undated file is left out.
func TestPickLatest_ListURL(t *testing.T) {
	t.Parallel()
	const listURL = "https://demo.test/list.json"
	const fresh, old = "2026-12-16T00:00:00Z", "2026-12-01T00:00:00Z"
	refused := &resolve.StatusError{Code: 403, Status: "x", URL: "x", TokenSent: false}
	missing := &resolve.StatusError{Code: 404, Status: "x", URL: "x", TokenSent: false}
	file := func(version, arch string) string {
		return "modified:https://demo.test/" + version + "/" + arch + ".tgz"
	}
	const versions = `{"next":7,"prefixes":["rel/1.9.0/","rel/1.10.0/","rel/1.8.0/","rel/2.0.0/","rel/3.0.0/","rel/30036/","rel/latest/","rel/2.0.0-rc1/","1.11.0/","rel/1.12.0"]}`
	cases := []struct {
		name    string
		list    string
		dates   map[string]string // of 2.0.0 and older, "x64" and "arm64"
		errs    map[string]error
		want    string
		unknown bool
		wantErr error
	}{
		{"old enough reads no list", "", map[string]string{file("2.0.0", "x64"): old, file("2.0.0", "arm64"): "2026-12-10T12:00:00Z"}, nil, "2.0.0", false, nil},
		{
			"highest number between the prefix and the suffix, exactly the age", versions,
			map[string]string{file("2.0.0", "x64"): old, file("2.0.0", "arm64"): fresh, file("1.10.0", "x64"): old, file("1.10.0", "arm64"): "2026-12-10T12:00:00Z"},
			nil, "1.10.0", false, nil,
		},
		{
			"replaced, undated and missing files", `[{"v":"rel/1.10.0/"},{"v":"rel/1.9.0/"},{"files":["rel/1.8.0/"]},"rel/1.7.0/"]`,
			map[string]string{
				file("2.0.0", "x64"): fresh, file("2.0.0", "arm64"): fresh,
				file("1.10.0", "x64"): old, file("1.10.0", "arm64"): fresh,
				file("1.9.0", "x64"): old, file("1.9.0", "arm64"): "",
				file("1.8.0", "x64"): old,
				file("1.7.0", "x64"): old, file("1.7.0", "arm64"): old,
			},
			map[string]error{file("1.8.0", "arm64"): missing},
			"1.7.0", false, nil,
		},
		{
			"none old enough", `["rel/1.9.0/"]`,
			map[string]string{file("2.0.0", "x64"): fresh, file("2.0.0", "arm64"): fresh, file("1.9.0", "x64"): fresh, file("1.9.0", "arm64"): fresh},
			nil, "", false, nil,
		},
		{"the server does not tell", "", map[string]string{file("2.0.0", "x64"): old, file("2.0.0", "arm64"): ""}, nil, "", true, nil},
		{"the latest file is missing", "", map[string]string{file("2.0.0", "x64"): old}, map[string]error{file("2.0.0", "arm64"): missing}, "", true, nil},
		{"refused", "", map[string]string{}, map[string]error{file("2.0.0", "x64"): refused}, "", false, resolve.ErrHTTPStatus},
		{
			"refused for an older one", `["rel/1.9.0/"]`,
			map[string]string{file("2.0.0", "x64"): fresh, file("2.0.0", "arm64"): fresh},
			map[string]error{file("1.9.0", "x64"): refused},
			"", false, resolve.ErrHTTPStatus,
		},
		{
			"the list is missing", "",
			map[string]string{file("2.0.0", "x64"): fresh, file("2.0.0", "arm64"): fresh},
			map[string]error{listURL: missing},
			"", false, resolve.ErrNotFound,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tc.dates[demoTxt] = "2.0.0\n"
			if tc.list != "" {
				tc.dates[listURL] = tc.list
			}
			src := listSource(listURL)
			req := resolve.Request{ID: "demo", Source: src, IsLatest: true, Arches: []string{"amd64", "arm64"}}
			got, err := resolve.New(mapFetcher{bodies: tc.dates, errs: tc.errs}).PickLatest(t.Context(), req, week, pickNow)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got.Version)
			require.Equal(t, "2.0.0", got.Latest.Version)
			require.Equal(t, tc.unknown, got.Latest.Published.IsZero())
		})
	}
}

func listSource(listURL string) *plugin.VersionSource {
	return &plugin.VersionSource{
		Latest:   plugin.LatestSpec{Type: plugin.LatestText, URL: demoTxt},
		Releases: plugin.ReleasesSpec{ListURL: listURL, StripPrefix: "rel/", StripSuffix: "/"},
		Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumSidecar, AssetURL: "https://demo.test/${version}/${arch}.tgz"},
		Arch:     map[string]string{"amd64": "x64", "arm64": "arm64"},
	}
}

// TestPickLatest_ListURLLimit pins that a list of any length is given up on
// after 200 versions, and that a broken one is an error.
func TestPickLatest_ListURLLimit(t *testing.T) {
	t.Parallel()
	const listURL = "https://demo.test/list.json"
	const fresh, old = "2026-12-16T00:00:00Z", "2026-12-01T00:00:00Z"
	bodies := map[string]string{demoTxt: "2.0.0", "modified:https://demo.test/2.0.0/x64.tgz": fresh}
	names := make([]string, 0, 201)
	for minor := range 201 {
		version := fmt.Sprintf("1.%d.0", minor)
		names = append(names, fmt.Sprintf("%q", "rel/"+version+"/"))
		bodies["modified:https://demo.test/"+version+"/x64.tgz"] = fresh
	}
	bodies[listURL] = list(names...)
	choose := func() (resolve.Pick, error) {
		req := resolve.Request{ID: "demo", Source: listSource(listURL), IsLatest: true, Arches: []string{"amd64"}}
		return resolve.New(mapFetcher{bodies: bodies}).PickLatest(t.Context(), req, week, pickNow)
	}
	bodies["modified:https://demo.test/1.0.0/x64.tgz"] = old // the 201st
	got, err := choose()
	require.NoError(t, err)
	require.Empty(t, got.Version)
	bodies["modified:https://demo.test/1.1.0/x64.tgz"] = old // the 200th
	got, err = choose()
	require.NoError(t, err)
	require.Equal(t, "1.1.0", got.Version)
	bodies[listURL] = "<html>"
	_, err = choose()
	require.ErrorContains(t, err, "decode the list of versions")
}

// TestPickLatest_JSONList pins the dates of a json-list latest: a day counts from
// its end, and an older version comes from the same list, of the same channels,
// with a date and a file of its own. The list is fetched once, also for the
// checksum.
func TestPickLatest_JSONList(t *testing.T) {
	t.Parallel()
	const linux = "-linux.tar.gz"
	dated := func(date, release string) string {
		return strings.Replace(release, "{", `{"date": "`+date+`", `, 1)
	}
	newest := studioRelease("2026.2.3.6", "Release", "android-studio-rabbit3"+linux)
	patch11 := studioRelease("2026.2.2.11", "Patch", "android-studio-rabbit2-patch3"+linux)
	patch9 := studioRelease("2026.2.2.9", "Patch", "android-studio-rabbit2-patch1"+linux)
	const fresh, old = "December 16, 2026", "December 1, 2026"
	cases := []struct {
		name, list, want string
		unknown          bool
	}{
		{"the day ended a week ago", studioReleases(dated("December 9, 2026", newest)), "2026.2.3.6-rabbit3", false},
		{"it did not yet", studioReleases(dated("December 10, 2026", newest), dated("December 9, 2026", patch11)), "2026.2.2.11-rabbit2-patch3", false},
		{"highest number, in any order", studioReleases(dated(old, patch9), dated(old, patch11), dated(fresh, newest)), "2026.2.2.11-rabbit2-patch3", false},
		{"older one too new", studioReleases(dated(fresh, newest), dated(fresh, patch11), dated(old, patch9)), "2026.2.2.9-rabbit2-patch1", false},
		{"older one without a date", studioReleases(dated(fresh, newest), patch11, dated(old, patch9)), "2026.2.2.9-rabbit2-patch1", false},
		{"older one twice", studioReleases(dated(fresh, newest), dated(old, patch11), dated(old, patch11), dated(old, patch9)), "2026.2.2.9-rabbit2-patch1", false},
		{
			"older one is a preview", studioReleases(dated(fresh, newest),
				dated(old, studioRelease("2026.2.3.5", "RC", "android-studio-rabbit3-rc1"+linux)), dated(old, patch9)),
			"2026.2.2.9-rabbit2-patch1", false,
		},
		{
			"older one without a file", studioReleases(dated(fresh, newest),
				dated(old, studioRelease("2026.2.2.11", "Patch", "android-studio-2026.2.2.11"+linux)), dated(old, patch9)),
			"2026.2.2.9-rabbit2-patch1", false,
		},
		{"none left", studioReleases(dated(fresh, newest), dated(old, studioRelease("2025.2.2.7", "Patch", "android-studio-2025.2.2.7"+linux))), "", false},
		{"no date", studioReleases(newest, dated(old, patch9)), "", true},
		{"another form of date", studioReleases(dated("2026-12-01", newest), dated(old, patch9)), "", true},
		{"date not text", studioReleases(strings.Replace(newest, "{", `{"date": 20261201, `, 1)), "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			src := studioLatest()
			src.Latest.DateField = "date"
			f := &countingGets{mapFetcher: mapFetcher{bodies: map[string]string{listURL: tc.list}}}
			r := resolve.New(f)
			req := resolve.Request{ID: "demo", Source: src, IsLatest: true, Arches: []string{"amd64"}}
			got, err := r.PickLatest(t.Context(), req, week, pickNow)
			require.NoError(t, err)
			require.Equal(t, tc.want, got.Version)
			require.Equal(t, "2026.2.3.6-rabbit3", got.Latest.Version)
			require.Equal(t, tc.unknown, got.Latest.Published.IsZero())
			if tc.want != "" {
				req.Version = got.Version
				res, err := r.Resolve(t.Context(), req)
				require.NoError(t, err)
				require.Equal(t, tc.want, res.Version)
				require.NotNil(t, res.ChecksumAMD64)
			}
			require.Equal(t, 1, f.gets)
		})
	}
}

// TestPickLatest_JSONListTime pins that a date with a time counts from that time,
// not from the end of its day, and that a version of another form is never chosen.
func TestPickLatest_JSONListTime(t *testing.T) {
	t.Parallel()
	entry := func(version, date string) string {
		return fmt.Sprintf(`{"channel": "stable", "version": %q, "release_date": %q, "archive": "stable/linux/flutter_linux_%s-stable.tar.xz", "sha256": %q}`,
			version, date, version, digest(1))
	}
	older := entry("3.50.2", "2026-12-05T00:07:12.852735Z")
	for _, tc := range []struct {
		name, date, older, want string
	}{
		{"exactly 7 days", "2026-12-10T12:00:00.000000Z", older, "3.50.3"},
		{"1 µs short", "2026-12-10T12:00:00.000001Z", older, "3.50.2"},
		{"no fraction", "2026-12-10T12:00:00Z", older, "3.50.3"},
		{"another offset, 7 days", "2026-12-10T21:00:00+09:00", older, "3.50.3"},
		{"another offset, short", "2026-12-10T11:00:00-02:00", older, "3.50.2"},
		{"only another form is old enough", "2026-12-16T00:00:00Z", entry("v1.12.13+hotfix.9", "2020-04-17T00:00:00.000000Z"), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			list := "[" + entry("3.50.3", tc.date) + "," + tc.older + "]"
			got, err := pick(t, flutterLatest(), countGets{mapFetcher{bodies: map[string]string{listURL: list}}, map[string]int{}})
			require.NoError(t, err)
			require.Equal(t, "3.50.3", got.Latest.Version)
			require.False(t, got.Latest.Published.IsZero())
			require.Equal(t, tc.want, got.Version)
		})
	}
}

// TestPickLatest_ListedReleaseHasChecksum pins that the checksum of a version
// taken from the list is read from that list, without another request.
func TestPickLatest_ListedReleaseHasChecksum(t *testing.T) {
	t.Parallel()
	src := ghSource()
	src.Checksum = plugin.ChecksumSpec{Type: plugin.ChecksumGitHubAsset, AssetName: "demo.tgz"}
	f := countGets{mapFetcher{bodies: map[string]string{
		ghAPI + "/latest": ghRelease("v2.0.0", "2026-12-16T00:00:00Z"),
		ghPage(1): list(ghRelease("v1.0.0", "2026-12-01T00:00:00Z",
			`"assets":[{"name":"demo.tgz","digest":"sha256:`+shaA+`","updated_at":"2026-12-01T00:00:00Z"}]`)),
	}}, map[string]int{}}
	r := resolve.New(f)
	req := resolve.Request{ID: "demo", Source: src, IsLatest: true, Arches: []string{"amd64"}}
	got, err := r.PickLatest(t.Context(), req, week, pickNow)
	require.NoError(t, err)
	req.Version = got.Version
	res, err := r.Resolve(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, "1.0.0", res.Version)
	require.Equal(t, ptr(shaA), res.ChecksumAMD64)
	require.Len(t, f.gets, 2)
}

func TestPickLatest_Errors(t *testing.T) {
	t.Parallel()
	_, err := pick(t, nil, countGets{mapFetcher{}, map[string]int{}})
	require.ErrorIs(t, err, resolve.ErrLatestUnsupported)

	f := countGets{mapFetcher{bodies: map[string]string{
		ghAPI + "/latest": ghRelease("v2.0.0", "2026-12-16T00:00:00Z"), ghPage(1): "not-json",
	}}, map[string]int{}}
	_, err = pick(t, ghSource(), f)
	var failed *resolve.Error
	require.ErrorAs(t, err, &failed)
	require.Equal(t, "demo", failed.ID)
}

// TestPickLatest_DayIsShownAsIs pins that counting from the end of a day does
// not move the date shown to the next one.
func TestPickLatest_DayIsShownAsIs(t *testing.T) {
	t.Parallel()
	studio := studioLatest()
	studio.Latest.DateField = "date"
	tab := &plugin.VersionSource{Latest: plugin.LatestSpec{Type: plugin.LatestTab, URL: demoTab}}
	release := studioRelease("2026.2.3.6", "Release", "android-studio-rabbit3-linux.tar.gz")
	f := countGets{mapFetcher{bodies: map[string]string{
		listURL: studioReleases(strings.Replace(release, "{", `{"date": "December 7, 2026", `, 1)),
		demoTab: "version\tdate\nv26.15.0\t2026-12-07\n",
	}}, map[string]int{}}
	for _, src := range []*plugin.VersionSource{studio, tab} {
		got, err := pick(t, src, f)
		require.NoError(t, err)
		require.Equal(t, "2026-12-07", got.Latest.Published.UTC().Format(time.DateOnly))
	}
}

func TestNewer(t *testing.T) {
	t.Parallel()
	cases := []struct {
		a, b string
		want bool
	}{
		{"1.10.0", "1.9.0", true},
		{"1.9.0", "1.10.0", false},
		{"1.0", "1.0.0", false},
		{"1.2.936.0", "1.2.896.0", true},
		{"2.0.0", "1.0.0-rc1", false},
		{"2.0.0-rc1", "1.0.0", false},
		{"2026.2.2.11-rabbit2-patch3", "2026.2.2.9-rabbit2-patch1", true},
		{"2026.2.2.9-rabbit2-patch1", "2026.2.2.11-rabbit2-patch3", false},
		{"2026.2.2.9-b", "2026.2.2.9-a", false},
		{"2024b", "2024a", false},
	}
	for _, tc := range cases {
		require.Equal(t, tc.want, resolve.Newer(tc.a, tc.b), "%s > %s", tc.a, tc.b)
	}
}
