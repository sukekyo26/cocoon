package resolve_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/plugin"
	"github.com/sukekyo26/cocoon/internal/plugin/resolve"
)

const (
	sdkList = "https://demo.test/repository.xml"
	sdkFile = "https://demo.test/tools-linux-${version}_latest.zip"
)

func sdkSource() *plugin.VersionSource {
	return &plugin.VersionSource{
		Latest:   plugin.LatestSpec{Type: plugin.LatestSDKRepository, URL: sdkList, Field: "tools;latest"},
		Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumDownload, AssetURL: sdkFile},
	}
}

// sdkPackage renders a remotePackage: attrs are its attributes, extra goes before
// its files.
func sdkPackage(attrs, channel, extra string, files ...string) string {
	return fmt.Sprintf("<remotePackage %s>%s<channelRef ref=%q/><archives><archive><complete><url>%s</url></complete></archive></archives></remotePackage>",
		attrs, extra, channel, strings.Join(files, "</url></complete></archive><archive><complete><url>"))
}

func sdkXML(packages ...string) string {
	return "<?xml version='1.0' encoding='utf-8'?>\n<sdk:sdk-repository xmlns:sdk=\"http://demo.test/sdk\">" +
		strings.Join(packages, "\n") + "</sdk:sdk-repository>"
}

// TestResolve_SDKRepositoryFails pins that a list that cannot be read as declared
// stops the search, and is never answered with an older version.
func TestResolve_SDKRepositoryFails(t *testing.T) {
	t.Parallel()
	older := sdkPackage(`path="tools;1.0"`, "channel-0", "", "tools-linux-100_latest.zip")
	cases := map[string]string{
		"html":              "<html><body>moved</p></html>",
		"empty":             "",
		"cut-short":         strings.TrimSuffix(sdkXML(older, sdkPackage(`path="tools;latest"`, "channel-0", "", "tools-linux-300_latest.zip")), "</sdk:sdk-repository>"),
		"no-latest":         sdkXML(older),
		"other-file-name":   sdkXML(older, sdkPackage(`path="tools;latest"`, "channel-0", "", "tools-linux-300.zip")),
		"version-no-number": sdkXML(older, sdkPackage(`path="tools;latest"`, "channel-0", "", "tools-linux-24.0_latest.zip")),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := mapFetcher{bodies: map[string]string{sdkList: body}}
			_, err := resolve.New(f).Resolve(t.Context(), resolve.Request{ID: "demo", Source: sdkSource(), IsLatest: true})
			require.ErrorIs(t, err, resolve.ErrListFormat)
			require.ErrorContains(t, err, sdkList)
			require.ErrorContains(t, err, "update cocoon")
		})
	}
	_, err := resolve.New(mapFetcher{}).Resolve(t.Context(), resolve.Request{ID: "demo", Source: sdkSource(), IsLatest: true})
	require.ErrorIs(t, err, errNoStub)
	require.NotErrorIs(t, err, resolve.ErrListFormat)
}

// TestPickLatest_SDKRepository pins which package min_release_age_days falls back
// to: the highest stable one of the same kind whose file is old enough.
func TestPickLatest_SDKRepository(t *testing.T) {
	t.Parallel()
	const fresh, old = "2026-12-16T00:00:00Z", "2026-12-01T00:00:00Z"
	file := func(n string) string { return "tools-linux-" + n + "_latest.zip" }
	stable := func(path, n string) string { return sdkPackage(`path="`+path+`"`, "channel-0", "", file(n)) }
	body := sdkXML(
		sdkPackage(`path="tools;9.0-alpha01"`, "channel-0", "<revision><major>9</major><preview>1</preview></revision>", file("290")),
		sdkPackage(`path="tools;9.0-beta01"`, "channel-1", "", file("280")),
		sdkPackage(`obsolete="true" path="tools;2.1"`, "channel-0", "", file("270")),
		stable("toolset;1.0", "260"),
		stable("tools;1.0", "90"), stable("tools;2.0", "200"), stable("tools;latest", "300"), stable("tools;3.0", "300"),
	)
	cases := []struct {
		name  string
		dates map[string]string // by version; the others are old
		want  string
	}{
		{"the latest is old enough", nil, "300"},
		{"the next stable one of its kind", map[string]string{"300": fresh}, "200"},
		{"numbers, not text, are compared", map[string]string{"300": fresh, "200": fresh}, "90"},
		{"none", map[string]string{"300": fresh, "200": fresh, "90": fresh}, ""},
		{"a file without a date is passed over", map[string]string{"300": fresh, "200": ""}, "90"},
		{"the latest has no date", map[string]string{"300": ""}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := mapFetcher{bodies: map[string]string{sdkList: body}}
			for _, n := range []string{"300", "290", "280", "270", "260", "200", "90"} {
				date, ok := tc.dates[n]
				if !ok {
					date = old
				}
				f.bodies["modified:"+strings.ReplaceAll(sdkFile, "${version}", n)] = date
			}
			req := resolve.Request{ID: "demo", Source: sdkSource(), IsLatest: true, Arches: plugin.AllArches()}
			got, err := resolve.New(f).PickLatest(t.Context(), req, week, pickNow)
			require.NoError(t, err)
			require.Equal(t, tc.want, got.Version)
			require.Equal(t, "300", got.Latest.Version)
		})
	}
	_, err := resolve.New(mapFetcher{}).PickLatest(t.Context(), resolve.Request{ID: "demo", Source: sdkSource(), IsLatest: true}, week, pickNow)
	require.ErrorIs(t, err, errNoStub)
}
