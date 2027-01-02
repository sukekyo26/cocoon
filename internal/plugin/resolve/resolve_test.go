package resolve_test

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/plugin"
	"github.com/sukekyo26/cocoon/internal/plugin/resolve"
)

const (
	shaA = "a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6c7d8e9f0a1b2"
	shaB = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"
)

// errNoStub stands in for a 404 when a test hits a URL it did not stub.
var errNoStub = errors.New("mapFetcher: no stub")

// mapFetcher is an offline Fetcher: each URL maps to a body or an error.
type mapFetcher struct {
	bodies map[string]string
	errs   map[string]error
}

func (m mapFetcher) Get(_ context.Context, url string) ([]byte, error) {
	if err, ok := m.errs[url]; ok {
		return nil, err
	}
	if b, ok := m.bodies[url]; ok {
		return []byte(b), nil
	}
	return nil, fmt.Errorf("%w for %s", errNoStub, url)
}

// SHA256 serves the digest stubbed in bodies, as Get does a body.
func (m mapFetcher) SHA256(ctx context.Context, url string) (string, error) {
	b, err := m.Get(ctx, url)
	return string(b), err
}

// Size serves the number stubbed in bodies under "size:"+url.
func (m mapFetcher) Size(ctx context.Context, url string) (int64, error) {
	b, err := m.Get(ctx, "size:"+url)
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(string(b), 10, 64)
}

// Modified serves the RFC 3339 time stubbed in bodies under "modified:"+url, ""
// being a server that does not tell.
func (m mapFetcher) Modified(ctx context.Context, url string) (time.Time, error) {
	b, err := m.Get(ctx, "modified:"+url)
	if err != nil || len(b) == 0 {
		return time.Time{}, err
	}
	return time.Parse(time.RFC3339, string(b))
}

func TestResolve_GitHubReleasePlusShasums(t *testing.T) {
	t.Parallel()
	src := &plugin.VersionSource{
		Latest:   plugin.LatestSpec{Type: plugin.LatestGitHubRelease, Repo: "casey/just", StripPrefix: ""},
		Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumShasumsFile, ManifestURL: "https://github.com/casey/just/releases/download/${version}/SHA256SUMS", AssetName: "just-${version}-${arch}-unknown-linux-musl.tar.gz"},
		Arch:     map[string]string{"amd64": "x86_64", "arm64": "aarch64"},
	}
	f := mapFetcher{
		bodies: map[string]string{
			"https://api.github.com/repos/casey/just/releases/latest": `{"tag_name":"1.51.0"}`,
			"https://github.com/casey/just/releases/download/1.51.0/SHA256SUMS": shaA + "  just-1.51.0-x86_64-unknown-linux-musl.tar.gz\n" +
				shaB + "  just-1.51.0-aarch64-unknown-linux-musl.tar.gz\n",
		},
		errs: nil,
	}
	got, err := resolve.New(f).Resolve(context.Background(), resolve.Request{
		ID: "just", Source: src, IsLatest: true, Arches: []string{"amd64", "arm64"}, Version: "",
	})
	require.NoError(t, err)
	require.Equal(t, "1.51.0", got.Version)
	require.Equal(t, new(shaA), got.ChecksumAMD64)
	require.Equal(t, new(shaB), got.ChecksumARM64)
}

func TestResolve_TextPlusSidecar(t *testing.T) {
	t.Parallel()
	src := &plugin.VersionSource{
		Latest:   plugin.LatestSpec{Type: plugin.LatestText, URL: "https://go.dev/VERSION?m=text", StripPrefix: "go"},
		Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumSidecar, AssetURL: "https://dl.google.com/go/go${version}.linux-${arch}.tar.gz", Suffix: ".sha256"},
		Arch:     map[string]string{"amd64": "amd64", "arm64": "arm64"},
	}
	f := mapFetcher{
		bodies: map[string]string{
			"https://go.dev/VERSION?m=text":                               "go1.23.4\ntime 2024-01-01\n",
			"https://dl.google.com/go/go1.23.4.linux-amd64.tar.gz.sha256": shaA,
			"https://dl.google.com/go/go1.23.4.linux-arm64.tar.gz.sha256": shaB + "  go1.23.4.linux-arm64.tar.gz\n",
		},
		errs: nil,
	}
	got, err := resolve.New(f).Resolve(context.Background(), resolve.Request{
		ID: "go", Source: src, IsLatest: true, Arches: []string{"amd64", "arm64"}, Version: "",
	})
	require.NoError(t, err)
	require.Equal(t, "1.23.4", got.Version)
	require.Equal(t, new(shaA), got.ChecksumAMD64)
	require.Equal(t, new(shaB), got.ChecksumARM64)
}

// TestResolve_JSONFieldNoChecksum resolves the terraform plugin as it is in the
// catalog against a real answer of its URL.
func TestResolve_JSONFieldNoChecksum(t *testing.T) {
	t.Parallel()
	p, err := plugin.Load(filepath.Join("..", "catalog", "terraform", "plugin.toml"))
	require.NoError(t, err)
	src := p.Version.Source
	require.Equal(t, plugin.LatestJSONField, src.Latest.Type)
	require.Equal(t, plugin.ChecksumNone, src.Checksum.Type)
	body, err := os.ReadFile(filepath.Join("..", "testdata", "terraform-latest.json"))
	require.NoError(t, err)
	f := mapFetcher{
		bodies: map[string]string{
			"https://api.releases.hashicorp.com/v1/releases/terraform/latest": string(body),
		},
		errs: nil,
	}
	got, err := resolve.New(f).Resolve(context.Background(), resolve.Request{
		ID: "terraform", Source: src, IsLatest: true, Arches: []string{"amd64", "arm64"}, Version: "",
	})
	require.NoError(t, err)
	require.Equal(t, "1.17.3", got.Version)
	require.Nil(t, got.ChecksumAMD64)
	require.Nil(t, got.ChecksumARM64)
}

func TestResolve_TabLTS(t *testing.T) {
	t.Parallel()
	src := &plugin.VersionSource{
		Latest:   plugin.LatestSpec{Type: plugin.LatestTab, URL: "https://nodejs.org/dist/index.tab", LTSOnly: true},
		Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumNone},
		Arch:     map[string]string{"amd64": "x64", "arm64": "arm64"},
	}
	// header + a non-LTS newest row + the first LTS row.
	tab := "version\tdate\tfiles\tnpm\tv8\tuv\tzlib\topenssl\tmodules\tlts\tsecurity\n" +
		"v23.5.0\t2024-12-01\t-\t-\t-\t-\t-\t-\t-\t-\tfalse\n" +
		"v22.15.0\t2024-11-01\t-\t-\t-\t-\t-\t-\t-\tJod\tfalse\n"
	f := mapFetcher{bodies: map[string]string{"https://nodejs.org/dist/index.tab": tab}, errs: nil}
	got, err := resolve.New(f).Resolve(context.Background(), resolve.Request{
		ID: "node", Source: src, IsLatest: true, Arches: []string{"amd64"}, Version: "",
	})
	require.NoError(t, err)
	require.Equal(t, "22.15.0", got.Version)
}

func TestResolve_ExactPinFetchesChecksum(t *testing.T) {
	t.Parallel()
	src := &plugin.VersionSource{
		Latest:   plugin.LatestSpec{Type: plugin.LatestText, URL: "https://go.dev/VERSION?m=text", StripPrefix: "go"},
		Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumSidecar, AssetURL: "https://dl.google.com/go/go${version}.linux-${arch}.tar.gz", Suffix: ".sha256"},
		Arch:     map[string]string{"amd64": "amd64"},
	}
	// No latest stub: an exact pin must NOT call the latest endpoint.
	f := mapFetcher{
		bodies: map[string]string{
			"https://dl.google.com/go/go1.22.5.linux-amd64.tar.gz.sha256": shaA,
		},
		errs: nil,
	}
	got, err := resolve.New(f).Resolve(context.Background(), resolve.Request{
		ID: "go", Source: src, IsLatest: false, Version: "1.22.5", Arches: []string{"amd64"},
	})
	require.NoError(t, err)
	require.Equal(t, "1.22.5", got.Version)
	require.Equal(t, new(shaA), got.ChecksumAMD64)
}

// TestResolve_ExactPinStripsPrefix pins the Request.Version contract: an exact
// pin carrying the source's prefix ("v1.30.0") is normalized exactly like a
// discovered "latest", so the checksum URL gets a single prefix ("v1.30.0")
// rather than the double-prefix ("vv1.30.0") a verbatim substitution produces.
func TestResolve_ExactPinStripsPrefix(t *testing.T) {
	t.Parallel()
	src := &plugin.VersionSource{
		Latest:   plugin.LatestSpec{Type: plugin.LatestText, URL: "https://example.test/VERSION", StripPrefix: "v"},
		Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumSidecar, AssetURL: "https://dl.k8s.io/release/v${version}/bin/${arch}/kubectl", Suffix: ".sha256"},
		Arch:     map[string]string{"amd64": "amd64"},
	}
	// Only the single-prefix URL is stubbed: a double-prefix "vv1.30.0" request
	// would miss and fail, so a passing test proves the prefix was stripped.
	f := mapFetcher{
		bodies: map[string]string{
			"https://dl.k8s.io/release/v1.30.0/bin/amd64/kubectl.sha256": shaA,
		},
		errs: nil,
	}
	got, err := resolve.New(f).Resolve(context.Background(), resolve.Request{
		ID: "kubectl", Source: src, IsLatest: false, Version: "v1.30.0", Arches: []string{"amd64"},
	})
	require.NoError(t, err)
	require.Equal(t, "1.30.0", got.Version) // recorded clean, no leading "v"
	require.Equal(t, new(shaA), got.ChecksumAMD64)
}

func TestResolve_NoSourceLatestUnsupported(t *testing.T) {
	t.Parallel()
	_, err := resolve.New(mapFetcher{bodies: nil, errs: nil}).Resolve(context.Background(), resolve.Request{
		ID: "aws-cli", Source: nil, IsLatest: true, Arches: []string{"amd64"}, Version: "",
	})
	require.ErrorIs(t, err, resolve.ErrLatestUnsupported)
}

func TestResolve_Errors(t *testing.T) {
	t.Parallel()
	goSrc := func(latest plugin.LatestSpec, checksum plugin.ChecksumSpec) *plugin.VersionSource {
		return &plugin.VersionSource{Latest: latest, Checksum: checksum, Arch: map[string]string{"amd64": "amd64"}}
	}
	sidecar := plugin.ChecksumSpec{Type: plugin.ChecksumSidecar, AssetURL: "https://x.test/${version}-${arch}.tar.gz", Suffix: ".sha256"}
	textLatest := plugin.LatestSpec{Type: plugin.LatestText, URL: "https://x.test/VERSION"}

	t.Run("unknown_latest_type", func(t *testing.T) {
		t.Parallel()
		src := goSrc(plugin.LatestSpec{Type: "wat"}, plugin.ChecksumSpec{Type: plugin.ChecksumNone})
		_, err := resolve.New(mapFetcher{bodies: nil, errs: nil}).Resolve(context.Background(), resolve.Request{
			ID: "p", Source: src, IsLatest: true, Arches: []string{"amd64"}, Version: "",
		})
		require.ErrorIs(t, err, resolve.ErrUnknownLatestType)
	})
	t.Run("unknown_checksum_type", func(t *testing.T) {
		t.Parallel()
		src := goSrc(textLatest, plugin.ChecksumSpec{Type: "wat"})
		f := mapFetcher{bodies: map[string]string{"https://x.test/VERSION": "1.0.0"}, errs: nil}
		_, err := resolve.New(f).Resolve(context.Background(), resolve.Request{
			ID: "p", Source: src, IsLatest: true, Arches: []string{"amd64"}, Version: "",
		})
		require.ErrorIs(t, err, resolve.ErrUnknownChecksumType)
	})
	t.Run("checksum_not_found", func(t *testing.T) {
		t.Parallel()
		src := goSrc(textLatest, plugin.ChecksumSpec{Type: plugin.ChecksumShasumsFile, ManifestURL: "https://x.test/SHA", AssetName: "p-${version}.tgz"})
		f := mapFetcher{bodies: map[string]string{
			"https://x.test/VERSION": "1.0.0",
			"https://x.test/SHA":     shaA + "  some-other-file.tgz\n",
		}, errs: nil}
		_, err := resolve.New(f).Resolve(context.Background(), resolve.Request{
			ID: "p", Source: src, IsLatest: true, Arches: []string{"amd64"}, Version: "",
		})
		require.ErrorIs(t, err, resolve.ErrChecksumNotFound)
	})
	t.Run("bad_checksum_html_on_200", func(t *testing.T) {
		t.Parallel()
		src := goSrc(textLatest, sidecar)
		f := mapFetcher{bodies: map[string]string{
			"https://x.test/VERSION":                   "1.0.0",
			"https://x.test/1.0.0-amd64.tar.gz.sha256": "<!DOCTYPE html><html>404</html>",
		}, errs: nil}
		_, err := resolve.New(f).Resolve(context.Background(), resolve.Request{
			ID: "p", Source: src, IsLatest: true, Arches: []string{"amd64"}, Version: "",
		})
		require.ErrorIs(t, err, resolve.ErrBadChecksum)
	})
	t.Run("transport_error", func(t *testing.T) {
		t.Parallel()
		boom := errors.New("connection refused")
		src := goSrc(textLatest, plugin.ChecksumSpec{Type: plugin.ChecksumNone})
		f := mapFetcher{bodies: nil, errs: map[string]error{"https://x.test/VERSION": boom}}
		_, err := resolve.New(f).Resolve(context.Background(), resolve.Request{
			ID: "p", Source: src, IsLatest: true, Arches: []string{"amd64"}, Version: "",
		})
		require.ErrorIs(t, err, boom)
	})
	t.Run("empty_version", func(t *testing.T) {
		t.Parallel()
		src := goSrc(textLatest, plugin.ChecksumSpec{Type: plugin.ChecksumNone})
		f := mapFetcher{bodies: map[string]string{"https://x.test/VERSION": "\n"}, errs: nil}
		_, err := resolve.New(f).Resolve(context.Background(), resolve.Request{
			ID: "p", Source: src, IsLatest: true, Arches: []string{"amd64"}, Version: "",
		})
		require.ErrorIs(t, err, resolve.ErrEmptyVersion)
	})
}

// TestResolve_ShasumsBinaryMarker pins that a "*"-prefixed binary-mode entry
// in a SHASUMS manifest matches the asset name with the marker stripped.
func TestResolve_ShasumsBinaryMarker(t *testing.T) {
	t.Parallel()
	src := &plugin.VersionSource{
		Latest:   plugin.LatestSpec{Type: plugin.LatestText, URL: "https://x.test/VERSION"},
		Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumShasumsFile, ManifestURL: "https://x.test/SHASUMS", AssetName: "node-${version}-${arch}"},
		Arch:     map[string]string{"amd64": "x64"},
	}
	f := mapFetcher{bodies: map[string]string{
		"https://x.test/VERSION": "1.0.0",
		"https://x.test/SHASUMS": shaA + " *node-1.0.0-x64\n",
	}, errs: nil}
	got, err := resolve.New(f).Resolve(context.Background(), resolve.Request{
		ID: "node", Source: src, IsLatest: true, Arches: []string{"amd64"}, Version: "",
	})
	require.NoError(t, err)
	require.Equal(t, new(shaA), got.ChecksumAMD64)
}

// TestHTTPFetcher exercises the production Fetcher against a local server so
// the 2xx-body and non-2xx-status paths are covered without real network.
func TestHTTPFetcher(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ok" {
			_, _ = w.Write([]byte("body-here")) //nolint:errcheck // test mock server response
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	f := resolve.HTTPFetcher{Client: srv.Client()}

	body, err := f.Get(context.Background(), srv.URL+"/ok")
	require.NoError(t, err)
	require.Equal(t, "body-here", string(body))

	_, err = f.Get(context.Background(), srv.URL+"/missing")
	require.ErrorIs(t, err, resolve.ErrHTTPStatus)
}

// TestResolve_TabNewestNonLTS pins the non-LTS path: with LTSOnly = false the
// first data row (newest) is returned regardless of the LTS column.
func TestResolve_TabNewestNonLTS(t *testing.T) {
	t.Parallel()
	src := &plugin.VersionSource{
		Latest:   plugin.LatestSpec{Type: plugin.LatestTab, URL: "https://x.test/index.tab"},
		Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumNone},
		Arch:     nil,
	}
	tab := "version\tlts\nv23.5.0\t-\nv22.15.0\tJod\n"
	f := mapFetcher{bodies: map[string]string{"https://x.test/index.tab": tab}, errs: nil}
	got, err := resolve.New(f).Resolve(context.Background(), resolve.Request{
		ID: "node", Source: src, IsLatest: true, Arches: []string{"amd64"}, Version: "",
	})
	require.NoError(t, err)
	require.Equal(t, "23.5.0", got.Version)
}

// TestResolve_DecodeAndFieldErrors covers malformed-upstream paths: invalid
// GitHub JSON and a json-field whose dotted path is absent.
func TestResolve_DecodeAndFieldErrors(t *testing.T) {
	t.Parallel()
	t.Run("github_bad_json", func(t *testing.T) {
		t.Parallel()
		src := &plugin.VersionSource{
			Latest:   plugin.LatestSpec{Type: plugin.LatestGitHubRelease, Repo: "a/b"},
			Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumNone},
			Arch:     nil,
		}
		f := mapFetcher{bodies: map[string]string{"https://api.github.com/repos/a/b/releases/latest": "not-json"}, errs: nil}
		_, err := resolve.New(f).Resolve(context.Background(), resolve.Request{
			ID: "x", Source: src, IsLatest: true, Arches: []string{"amd64"}, Version: "",
		})
		require.Error(t, err)
	})
	t.Run("jsonfield_absent", func(t *testing.T) {
		t.Parallel()
		src := &plugin.VersionSource{
			Latest:   plugin.LatestSpec{Type: plugin.LatestJSONField, URL: "https://x.test/v", Field: "nested.version"},
			Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumNone},
			Arch:     nil,
		}
		f := mapFetcher{bodies: map[string]string{"https://x.test/v": `{"other":"1.0"}`}, errs: nil}
		_, err := resolve.New(f).Resolve(context.Background(), resolve.Request{
			ID: "x", Source: src, IsLatest: true, Arches: []string{"amd64"}, Version: "",
		})
		require.ErrorIs(t, err, resolve.ErrEmptyVersion)
	})
}

const (
	ghLatest  = "https://api.github.com/repos/acme/demo/releases/latest"
	ghTag     = "https://api.github.com/repos/acme/demo/releases/tags/v1.2.3"
	ghAssets  = "https://github.com/acme/demo/releases/download/v1.2.3/"
	ghDigests = `{"tag_name":"v1.2.3","assets":[
		{"name":"demo-x86_64.tgz","size":100,"digest":"sha256:` + shaA + `"},
		{"name":"demo-aarch64.tgz","size":200,"digest":"sha256:` + shaB + `"}]}`
	ghNoDigests = `{"tag_name":"v1.2.3","assets":[
		{"name":"demo-x86_64.tgz","size":100,"digest":null},
		{"name":"demo-aarch64.tgz","size":200}]}`
)

func githubAssetRequest(latest bool) resolve.Request {
	req := resolve.Request{
		ID: "demo", IsLatest: latest, Arches: []string{"amd64", "arm64"},
		Source: &plugin.VersionSource{
			Latest:   plugin.LatestSpec{Type: plugin.LatestGitHubRelease, Repo: "acme/demo", StripPrefix: "v"},
			Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumGitHubAsset, AssetName: "demo-${arch}.tgz"},
			Arch:     map[string]string{"amd64": "x86_64", "arm64": "aarch64"},
		},
	}
	if !latest {
		req.Version = "1.2.3"
	}
	return req
}

// countingMapFetcher counts the requests a mapFetcher serves.
type countingMapFetcher struct {
	mapFetcher
	gets, downloads, sizes int
}

func (c *countingMapFetcher) Get(ctx context.Context, url string) ([]byte, error) {
	c.gets++
	return c.mapFetcher.Get(ctx, url)
}

func (c *countingMapFetcher) SHA256(ctx context.Context, url string) (string, error) {
	c.downloads++
	return c.mapFetcher.SHA256(ctx, url)
}

func (c *countingMapFetcher) Size(ctx context.Context, url string) (int64, error) {
	c.sizes++
	return c.mapFetcher.Size(ctx, url)
}

// TestResolve_Download pins the download kind, which needs no latest: nothing is
// asked of the upstream but the size, once per file; that size may stay unknown;
// and a checksum computed earlier needs no request at all.
func TestResolve_Download(t *testing.T) {
	t.Parallel()
	const perArch, shared = "https://dl.test/x-${version}-${arch}.zip", "https://dl.test/x-${version}.zip"
	both := []string{"amd64", "arm64"}
	files := map[string]string{
		"https://dl.test/x-1.zip": shaA, "size:https://dl.test/x-1.zip": "500",
		"https://dl.test/x-1-amd64.zip": shaA, "size:https://dl.test/x-1-amd64.zip": "100",
		"https://dl.test/x-1-aarch64.zip": shaB, "size:https://dl.test/x-1-aarch64.zip": "200",
	}
	without := func(key string) map[string]string {
		out := maps.Clone(files)
		delete(out, key)
		return out
	}
	computed := resolve.ComputedChecksums{Version: "1", ByArch: map[string]string{"amd64": shaB, "arm64": shaB}}
	cases := []struct {
		name, url        string
		bodies           map[string]string
		download         bool
		computed         resolve.ComputedChecksums
		want             resolve.Resolved
		sizes, downloads int
		announced        []int64
	}{
		{
			name: "shared_unavailable", url: shared, bodies: files, sizes: 1,
			want: resolve.Resolved{Version: "1", Unavailable: both, UnavailableBytes: 500},
		},
		{
			name: "shared_download", url: shared, bodies: files, download: true, sizes: 1, downloads: 1, announced: []int64{500},
			want: resolve.Resolved{Version: "1", ChecksumAMD64: new(shaA), ChecksumARM64: new(shaA), Computed: both},
		},
		{
			name: "per_arch_download", url: perArch, bodies: files, download: true, sizes: 2, downloads: 2, announced: []int64{300},
			want: resolve.Resolved{Version: "1", ChecksumAMD64: new(shaA), ChecksumARM64: new(shaB), Computed: both},
		},
		{
			name: "size_unknown", url: shared, bodies: without("size:https://dl.test/x-1.zip"), sizes: 1,
			want: resolve.Resolved{Version: "1", Unavailable: both},
		},
		{
			name: "size_unknown_download", url: shared, bodies: without("size:https://dl.test/x-1.zip"), download: true,
			sizes: 1, downloads: 1, announced: []int64{0},
			want: resolve.Resolved{Version: "1", ChecksumAMD64: new(shaA), ChecksumARM64: new(shaA), Computed: both},
		},
		{
			name: "computed_earlier", url: shared, bodies: files, download: true, computed: computed,
			want: resolve.Resolved{Version: "1", ChecksumAMD64: new(shaB), ChecksumARM64: new(shaB), Computed: both},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := &countingMapFetcher{bodies: tc.bodies}
			var announced []int64
			got, err := resolve.New(f).Resolve(t.Context(), resolve.Request{
				ID: "x", Version: "1", Arches: both, Download: tc.download, Computed: tc.computed,
				Source: &plugin.VersionSource{
					Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumDownload, AssetURL: tc.url},
					Arch:     map[string]string{"amd64": "amd64", "arm64": "aarch64"},
				},
				OnDownload: func(_ string, bytes int64) { announced = append(announced, bytes) },
			})
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
			require.Equal(t, tc.sizes, f.sizes)
			require.Equal(t, tc.downloads, f.downloads)
			require.Equal(t, tc.announced, announced)
			require.Zero(t, f.gets)
		})
	}
}

// TestResolve_DownloadErrors pins that a failed download and a canceled size
// request stop the resolution, and that "latest" needs [version.source.latest].
func TestResolve_DownloadErrors(t *testing.T) {
	t.Parallel()
	req := resolve.Request{
		ID: "x", Version: "1", Arches: []string{"amd64"}, Download: true,
		Source: &plugin.VersionSource{Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumDownload, AssetURL: "https://dl.test/x"}},
	}
	_, err := resolve.New(mapFetcher{}).Resolve(t.Context(), req)
	require.ErrorIs(t, err, errNoStub)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	req.Download = false
	_, err = resolve.New(mapFetcher{}).Resolve(ctx, req)
	require.ErrorIs(t, err, context.Canceled)
	require.ErrorContains(t, err, "https://dl.test/x")

	req.IsLatest, req.Version = true, ""
	_, err = resolve.New(mapFetcher{}).Resolve(t.Context(), req)
	require.ErrorIs(t, err, resolve.ErrLatestUnsupported)
}

// TestResolve_DownloadOfAMissingFile pins that a file the server says does not
// exist stops the resolution, also when the size of another arch's file is
// unknown, while any other failure to learn the size does not.
func TestResolve_DownloadOfAMissingFile(t *testing.T) {
	t.Parallel()
	const amd64, arm64 = "size:https://dl.test/amd64", "size:https://dl.test/arm64"
	missing := fmt.Errorf("%w: 404", resolve.ErrNotFound)
	refused := fmt.Errorf("%w: 403", resolve.ErrHTTPStatus)
	for name, tc := range map[string]struct {
		errs map[string]error
		want error
	}{
		"missing":             {map[string]error{amd64: missing, arm64: missing}, resolve.ErrNotFound},
		"refused_and_missing": {map[string]error{amd64: refused, arm64: missing}, resolve.ErrNotFound},
		"refused":             {map[string]error{amd64: refused, arm64: refused}, nil},
		"one_refused":         {map[string]error{arm64: refused}, nil},
		"no_size":             {map[string]error{amd64: resolve.ErrNoSize, arm64: resolve.ErrNoSize}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := resolve.New(mapFetcher{bodies: map[string]string{amd64: "5"}, errs: tc.errs}).Resolve(t.Context(), resolve.Request{
				ID: "x", Version: "1", Arches: []string{"amd64", "arm64"},
				Source: &plugin.VersionSource{
					Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumDownload, AssetURL: "https://dl.test/${arch}"},
				},
			})
			if tc.want != nil {
				require.ErrorIs(t, err, tc.want)
				return
			}
			require.NoError(t, err)
			require.Equal(t, resolve.Resolved{Version: "1", Unavailable: []string{"amd64", "arm64"}}, got)
		})
	}
}

// TestHTTPFetcher_NotFound pins which statuses say that the file does not exist.
func TestHTTPFetcher_NotFound(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status, err := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/"))
		if err != nil {
			status = http.StatusTeapot
		}
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)
	f := resolve.HTTPFetcher{Client: srv.Client()}
	for status, notFound := range map[int]bool{404: true, 410: true, 403: false, 405: false, 503: false} {
		_, err := f.Size(t.Context(), srv.URL+"/"+strconv.Itoa(status))
		require.ErrorIs(t, err, resolve.ErrHTTPStatus)
		require.Equal(t, notFound, errors.Is(err, resolve.ErrNotFound), status)
	}
}

// TestHTTPFetcher_AsksForTheFileItself pins that Size and SHA256 do not accept a
// gzip of the file, from a server that sends one to a client that does: the size
// is the file's, and a download cut short is an error.
func TestHTTPFetcher_AsksForTheFileItself(t *testing.T) {
	t.Parallel()
	body := []byte(strings.Repeat("x", 1000))
	var methods []string
	mux := http.NewServeMux()
	serve := func(send []byte) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			methods = append(methods, r.Method)
			if r.Header.Get("Accept-Encoding") != "identity" {
				w.Header().Set("Content-Encoding", "gzip")
				gz := gzip.NewWriter(w)
				_, _ = gz.Write(send) //nolint:errcheck // test mock server response
				_ = gz.Close()
				return
			}
			w.Header().Set("Content-Length", strconv.Itoa(len(body)))
			_, _ = w.Write(send) //nolint:errcheck // test mock server response
		}
	}
	mux.HandleFunc("/file", serve(body))
	mux.HandleFunc("/cut", serve(body[:10]))
	mux.HandleFunc("/unsized", func(w http.ResponseWriter, _ *http.Request) {
		_ = http.NewResponseController(w).Flush() //nolint:errcheck // test mock server response
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	f := resolve.HTTPFetcher{Client: srv.Client()}

	size, err := f.Size(t.Context(), srv.URL+"/file")
	require.NoError(t, err)
	require.Equal(t, int64(len(body)), size)
	require.Equal(t, []string{http.MethodHead}, methods)
	sum := sha256.Sum256(body)
	got, err := f.SHA256(t.Context(), srv.URL+"/file")
	require.NoError(t, err)
	require.Equal(t, hex.EncodeToString(sum[:]), got)
	_, err = f.SHA256(t.Context(), srv.URL+"/cut")
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	_, err = f.Size(t.Context(), srv.URL+"/unsized")
	require.ErrorIs(t, err, resolve.ErrNoSize)
	_, err = f.Size(t.Context(), srv.URL+"/missing")
	require.ErrorIs(t, err, resolve.ErrHTTPStatus)
}

// TestResolve_GitHubAssetDigests pins that the checksums of every arch come
// from one release response and no download, also when that response is the one
// that named the latest version.
func TestResolve_GitHubAssetDigests(t *testing.T) {
	t.Parallel()
	for url, latest := range map[string]bool{ghLatest: true, ghTag: false} {
		f := &countingMapFetcher{bodies: map[string]string{url: ghDigests}}
		req := githubAssetRequest(latest)
		req.Download = true // nothing is missing, so nothing is downloaded
		got, err := resolve.New(f).Resolve(context.Background(), req)
		require.NoError(t, err)
		require.Equal(t, resolve.Resolved{Version: "1.2.3", ChecksumAMD64: new(shaA), ChecksumARM64: new(shaB)}, got)
		require.Equal(t, 1, f.gets)
		require.Zero(t, f.downloads)
	}
}

// TestResolve_GitHubAssetWithoutDigest pins what becomes of an asset GitHub
// lists without a digest: unavailable with its size, downloaded on request, or
// the checksum computed earlier for the same version only.
func TestResolve_GitHubAssetWithoutDigest(t *testing.T) {
	t.Parallel()
	bodies := map[string]string{
		ghTag: ghNoDigests, ghAssets + "demo-x86_64.tgz": shaA, ghAssets + "demo-aarch64.tgz": shaB,
	}
	both := []string{"amd64", "arm64"}
	cases := []struct {
		name      string
		edit      func(r *resolve.Request)
		want      resolve.Resolved
		downloads int
		announced int64
	}{
		{
			name: "unavailable", edit: func(*resolve.Request) {},
			want: resolve.Resolved{Version: "1.2.3", Unavailable: both, UnavailableBytes: 300},
		},
		{
			name: "download", edit: func(r *resolve.Request) { r.Download = true },
			want:      resolve.Resolved{Version: "1.2.3", ChecksumAMD64: new(shaA), ChecksumARM64: new(shaB), Computed: both},
			downloads: 2, announced: 300,
		},
		{
			name: "download_only_the_missing", edit: func(r *resolve.Request) {
				r.Download = true
				r.Computed = resolve.ComputedChecksums{Version: "1.2.3", ByArch: map[string]string{"amd64": shaB}}
			},
			want:      resolve.Resolved{Version: "1.2.3", ChecksumAMD64: new(shaB), ChecksumARM64: new(shaB), Computed: both},
			downloads: 1, announced: 200,
		},
		{
			name: "computed_for_another_version", edit: func(r *resolve.Request) {
				r.Computed = resolve.ComputedChecksums{Version: "1.2.2", ByArch: map[string]string{"amd64": shaB, "arm64": shaB}}
			},
			want: resolve.Resolved{Version: "1.2.3", Unavailable: both, UnavailableBytes: 300},
		},
		{
			name: "shared_file_once", edit: func(r *resolve.Request) {
				r.Download = true
				r.Source.Checksum.AssetName = "demo-x86_64.tgz"
			},
			want:      resolve.Resolved{Version: "1.2.3", ChecksumAMD64: new(shaA), ChecksumARM64: new(shaA), Computed: both},
			downloads: 1, announced: 100,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := &countingMapFetcher{bodies: bodies}
			req := githubAssetRequest(false)
			var announced int64
			req.OnDownload = func(version string, bytes int64) {
				require.Equal(t, "1.2.3", version)
				announced = bytes
			}
			tc.edit(&req)
			got, err := resolve.New(f).Resolve(context.Background(), req)
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
			require.Equal(t, tc.downloads, f.downloads)
			require.Equal(t, tc.announced, announced)
			require.Zero(t, f.sizes, "the release lists the sizes")
		})
	}
}

// TestResolve_GitHubAssetErrors pins that a failure to learn the digest is an
// error, never "the upstream publishes none".
func TestResolve_GitHubAssetErrors(t *testing.T) {
	t.Parallel()
	limited := fmt.Errorf("%w: 403", resolve.ErrHTTPStatus)
	cases := []struct {
		name string
		f    mapFetcher
		want error
	}{
		{"rate_limited", mapFetcher{errs: map[string]error{ghTag: limited}}, resolve.ErrHTTPStatus},
		{"asset_not_listed", mapFetcher{bodies: map[string]string{ghTag: `{"assets":[{"name":"other"}]}`}}, resolve.ErrChecksumNotFound},
		{"other_algorithm", mapFetcher{bodies: map[string]string{
			ghTag: `{"assets":[{"name":"demo-x86_64.tgz","digest":"sha512:` + shaA + `"}]}`,
		}}, resolve.ErrBadChecksum},
		{"download_fails", mapFetcher{bodies: map[string]string{ghTag: ghNoDigests}}, errNoStub},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			req := githubAssetRequest(false)
			req.Download = true
			_, err := resolve.New(tc.f).Resolve(context.Background(), req)
			require.ErrorIs(t, err, tc.want)
		})
	}
}

// TestHTTPFetcher_SHA256 pins the digest of a body over the Get limit, and that
// a bad status, a body cut short and a stalled one are errors, while a slow one
// that keeps arriving past StallTimeout is not.
func TestHTTPFetcher_SHA256(t *testing.T) {
	t.Parallel()
	big := make([]byte, 9<<20)
	sum := sha256.Sum256(big)
	mux := http.NewServeMux()
	mux.HandleFunc("/big", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(big) //nolint:errcheck // test mock server response
	})
	mux.HandleFunc("/cut", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		_, _ = w.Write([]byte("short")) //nolint:errcheck // test mock server response
	})
	mux.HandleFunc("/stall", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("x"))               //nolint:errcheck // test mock server response
		_ = http.NewResponseController(w).Flush() //nolint:errcheck // test mock server response
		<-r.Context().Done()
	})
	slow := strings.Repeat("x", 10)
	mux.HandleFunc("/slow", func(w http.ResponseWriter, _ *http.Request) {
		for _, b := range []byte(slow) {
			_, _ = w.Write([]byte{b})                 //nolint:errcheck // test mock server response
			_ = http.NewResponseController(w).Flush() //nolint:errcheck // test mock server response
			time.Sleep(50 * time.Millisecond)
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	f := resolve.HTTPFetcher{Client: srv.Client()}

	got, err := f.SHA256(t.Context(), srv.URL+"/big")
	require.NoError(t, err)
	require.Equal(t, hex.EncodeToString(sum[:]), got)
	_, err = f.SHA256(t.Context(), srv.URL+"/missing")
	require.ErrorIs(t, err, resolve.ErrHTTPStatus)
	_, err = f.SHA256(t.Context(), srv.URL+"/cut")
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	f.StallTimeout = 50 * time.Millisecond
	_, err = f.SHA256(t.Context(), srv.URL+"/stall")
	require.ErrorIs(t, err, resolve.ErrStalled)
	require.ErrorContains(t, err, srv.URL+"/stall")
	f.StallTimeout = 300 * time.Millisecond
	got, err = f.SHA256(t.Context(), srv.URL+"/slow")
	require.NoError(t, err)
	sum = sha256.Sum256([]byte(slow))
	require.Equal(t, hex.EncodeToString(sum[:]), got)
}
