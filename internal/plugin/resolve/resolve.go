// Package resolve turns a plugin's [version.source] declaration into a
// concrete version and per-arch SHA256 checksums for `cocoon lock`. It is the
// only place cocoon performs network I/O at lock time; `cocoon gen` stays
// offline and consumes the lock the resolver produces. All network access
// goes through an injected Fetcher so the package is unit-testable offline.
package resolve

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/sukekyo26/cocoon/internal/plugin"
	"github.com/sukekyo26/cocoon/internal/release"
)

// Resolution sentinels (exported, errors.Is-matchable).
var (
	// ErrLatestUnsupported is returned when "latest" is requested for a plugin
	// with no [version.source.latest] to resolve it.
	ErrLatestUnsupported = errors.New(
		"resolve: cannot resolve 'latest' without a [version.source.latest] (pin an exact version)")
	// ErrChecksumNotFound is returned when the artifact is absent from the
	// fetched checksum manifest.
	ErrChecksumNotFound = errors.New("resolve: artifact not found in checksum manifest")
	// ErrUnknownLatestType / ErrUnknownChecksumType guard the closed kind sets.
	ErrUnknownLatestType   = errors.New("resolve: unknown [version.source.latest] type")
	ErrUnknownChecksumType = errors.New("resolve: unknown [version.source.checksum] type")
	// ErrBadChecksum is returned when a fetched checksum is not 64 hex chars
	// (e.g. a CDN served HTML on a 200) — fail loud, never lock garbage.
	ErrBadChecksum = errors.New("resolve: fetched value is not a 64-char hex sha256")
	// ErrNotListed is returned when a json-list has no entry for the version and
	// arch, which does not mean "no checksum": the version may not exist.
	ErrNotListed = errors.New("resolve: version not listed upstream")
	// ErrListFormat is returned when a json-list cannot be read as declared.
	ErrListFormat = errors.New("resolve: upstream list has an unexpected format")
	// ErrEmptyVersion is returned when the upstream yields no version string.
	ErrEmptyVersion = errors.New("resolve: upstream returned an empty version")
)

// Error is why one plugin could not be resolved.
type Error struct {
	ID   string
	Arch string // "" when the failure is not of one architecture
	// VersionMissing reports that the upstream has no such version, or not the
	// file asked for it: the list has no entry, or the URL of a file that depends
	// on the version does not exist. It is never set for the search of the latest.
	VersionMissing bool
	Err            error
}

// Error renders "<subject>: <reason>".
func (e *Error) Error() string { return e.Subject() + ": " + e.Err.Error() }

// Unwrap returns the reason.
func (e *Error) Unwrap() error { return e.Err }

// Subject names what failed: the plugin id, with "/<arch>" when there is one.
func (e *Error) Subject() string {
	if e.Arch == "" {
		return e.ID
	}
	return e.ID + "/" + e.Arch
}

// checksumError is the Error of a failure to learn a checksum of req's version.
func checksumError(req Request, arch string, err error) error {
	missing := errors.Is(err, ErrNotListed) || (errors.Is(err, ErrNotFound) && checksumURLHasVersion(req.Source))
	return &Error{ID: req.ID, Arch: arch, VersionMissing: missing, Err: err}
}

// checksumURLHasVersion reports whether the URL asked for a checksum depends on
// the version, so that its absence says something about the version.
func checksumURLHasVersion(src *plugin.VersionSource) bool {
	switch src.Checksum.Type {
	case plugin.ChecksumGitHubAsset: // asks for the release of the version's tag
		return true
	case plugin.ChecksumSidecar, plugin.ChecksumDownload:
		return hasVersionPlaceholder(src.Checksum.AssetURL)
	case plugin.ChecksumShasumsFile:
		return hasVersionPlaceholder(src.Checksum.ManifestURL)
	default:
		return false
	}
}

// hasVersionPlaceholder matches every version placeholder of expand.
func hasVersionPlaceholder(tmpl string) bool { return strings.Contains(tmpl, "${version") }

var rxSha256 = regexp.MustCompile(`^[a-f0-9]{64}$`)

// Resolved is the outcome for one plugin: a concrete version plus per-arch
// checksums (nil when the source records none — pgp plugins, installer-only
// plugins, or arches the source could not produce).
type Resolved struct {
	Version       string
	ChecksumAMD64 *string
	ChecksumARM64 *string
	// Computed lists the arches whose checksum was computed from the download
	// because the upstream publishes none, now or earlier (Request.Computed).
	Computed []string
	// Unavailable lists the arches the upstream publishes no checksum for and
	// that were not downloaded; UnavailableBytes is what downloading them takes,
	// 0 when unknown.
	Unavailable      []string
	UnavailableBytes int64
}

func (r *Resolved) setChecksum(arch, sum string) {
	switch arch {
	case plugin.ArchAMD64:
		r.ChecksumAMD64 = &sum
	case plugin.ArchARM64:
		r.ChecksumARM64 = &sum
	}
}

// ComputedChecksums are checksums an earlier run computed for Version from the
// same checksum source, by arch.
type ComputedChecksums struct {
	Version string
	ByArch  map[string]string
}

// Request is one plugin's resolution ask. When IsLatest, Version is the one
// PickLatest chose, or "" to take the newest. When IsLatest is false, Version is
// the exact pin: its source strip_prefix is applied (so "v1.2.3" and "1.2.3"
// resolve identically and never double up against a "v${version}" template),
// and the checksum is still fetched for that version when the source declares
// one.
type Request struct {
	ID       string
	Source   *plugin.VersionSource
	Version  string
	IsLatest bool
	Arches   []string
	// Computed is used, when it is of the resolved version, for an arch the
	// upstream publishes no checksum for.
	Computed ComputedChecksums
	// Download computes a checksum that is still missing from the artifact.
	Download bool
	// OnDownload, when set, is called once before the downloads with the
	// version and the bytes they take, 0 when unknown.
	OnDownload func(version string, bytes int64)
}

// Resolver performs lock-time resolution against an injected Fetcher.
type Resolver struct {
	fetch Fetcher
	// releases keeps every GitHub release fetched, by releaseKey, so that
	// finding the latest version and reading its checksums is one request.
	releases map[string]githubRelease
	// lists keeps every json-list fetched, by URL, for the same reason.
	lists map[string]any
	// silent holds the hosts not to ask again (noteSilent), each with the error
	// that get returns for a URL of it instead.
	silent map[string]func(rawURL string) error
}

// New returns a Resolver backed by fetch.
func New(fetch Fetcher) *Resolver {
	return &Resolver{
		fetch: fetch, releases: map[string]githubRelease{}, lists: map[string]any{},
		silent: map[string]func(string) error{},
	}
}

// get asks the injected Fetcher, whose error already names the URL. A host that
// did not answer, or a GitHub API that refuses every request, is not asked again,
// so that many plugins of one host do not each wait for it.
func (r *Resolver) get(ctx context.Context, rawURL string) ([]byte, error) {
	if failure, ok := r.silent[hostOf(rawURL)]; ok {
		return nil, failure(rawURL)
	}
	body, err := r.fetch.Get(ctx, rawURL)
	if err != nil {
		r.noteSilent(err)
		return nil, err //nolint:wrapcheck // see above
	}
	return body, nil
}

// noteSilent remembers the host of err, a failed Get, when asking it again is of
// no use. After a redirect that is the host that failed, not the one asked.
func (r *Resolver) noteSilent(err error) {
	var status *StatusError
	var transport *url.Error
	switch {
	case errors.As(err, &status):
		if status.refusesAll() {
			r.silent[hostOf(status.URL)] = func(rawURL string) error {
				again := *status
				again.URL = rawURL
				return &again
			}
		}
	case errors.As(err, &transport):
		r.silent[hostOf(transport.URL)] = func(rawURL string) error {
			return &url.Error{Op: transport.Op, URL: rawURL, Err: transport.Err}
		}
	}
}

// hostOf returns the host of rawURL, "" when it is no URL.
func hostOf(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	return u.Host
}

// Resolve produces the concrete version and checksums for req. When
// req.IsLatest without a req.Version it discovers the newest version via the
// source's latest kind; otherwise req.Version is used. Checksums are fetched per arch unless the
// source's checksum kind is "none" (or the plugin has no source). An arch the
// upstream lists without a checksum takes the one in req.Computed, else is
// downloaded when req.Download, else is in Unavailable. Failing to ask the
// upstream is an error, never "no checksum". Every error is an *Error.
func (r *Resolver) Resolve(ctx context.Context, req Request) (Resolved, error) {
	version := req.Version
	if req.IsLatest && version == "" {
		if !req.Source.ResolvesLatest() {
			return Resolved{}, &Error{ID: req.ID, Arch: "", VersionMissing: false, Err: ErrLatestUnsupported}
		}
		v, err := r.resolveLatest(ctx, req.Source)
		if err != nil {
			return Resolved{}, &Error{ID: req.ID, Arch: "", VersionMissing: false, Err: err}
		}
		version = v
	} else if !req.IsLatest && req.Source != nil {
		version = pinnedVersion(req)
	}
	res := Resolved{Version: version} //nolint:exhaustruct_v5 // checksums filled below
	if !req.Source.ResolvesChecksum() {
		return res, nil
	}
	missing := map[string]artifact{}
	for _, arch := range req.Arches {
		art, err := r.resolveChecksum(ctx, req.Source, version, arch)
		if err != nil {
			return Resolved{}, checksumError(req, arch, err)
		}
		if art.sum != "" {
			res.setChecksum(arch, art.sum)
			continue
		}
		if sum := req.Computed.ByArch[arch]; sum != "" && req.Computed.Version == version {
			res.setChecksum(arch, sum)
			res.Computed = append(res.Computed, arch)
			continue
		}
		missing[arch] = art
	}
	if err := r.fillMissing(ctx, req, missing, &res); err != nil {
		return Resolved{}, err
	}
	slices.Sort(res.Computed)
	return res, nil
}

// pinnedVersion normalizes the exact pin of req the same way a discovered
// "latest" is, so a user-supplied prefix (e.g. "v1.2.3") does not double up
// against a template that already encodes it ("v${version}").
func pinnedVersion(req Request) string {
	return stripPrefix(req.Version, req.Source.Latest.StripPrefix)
}

// CheckPin asks GitHub whether the release of req, an exact pin of a source that
// ChecksPin, exists. The *Error is VersionMissing when GitHub says it does not;
// any other tells nothing about the version.
func (r *Resolver) CheckPin(ctx context.Context, req Request) error {
	latest := req.Source.Latest
	tag := latest.StripPrefix + pinnedVersion(req)
	if _, err := r.githubRelease(ctx, latest.Repo, "tags/"+url.PathEscape(tag)); err != nil {
		return &Error{ID: req.ID, Arch: "", VersionMissing: errors.Is(err, ErrNotFound), Err: err}
	}
	return nil
}

// fillMissing computes the checksums of missing, by arch, from the downloads
// when req.Download, else lists them as unavailable in res. A file the arches
// share is counted and downloaded once.
func (r *Resolver) fillMissing(ctx context.Context, req Request, missing map[string]artifact, res *Resolved) error {
	if len(missing) == 0 {
		return nil
	}
	arches := slices.Sorted(maps.Keys(missing))
	bytes, err := r.downloadSize(ctx, missing)
	if err != nil {
		return checksumError(req, "", err)
	}
	if !req.Download {
		res.Unavailable, res.UnavailableBytes = arches, bytes
		return nil
	}
	if req.OnDownload != nil {
		req.OnDownload(res.Version, bytes)
	}
	sums := map[string]string{} // by URL
	for _, arch := range arches {
		fileURL := missing[arch].url
		if sums[fileURL] == "" {
			sum, err := r.fetch.SHA256(ctx, fileURL)
			if err != nil {
				return checksumError(req, arch, err)
			}
			sums[fileURL] = sum
		}
		res.setChecksum(arch, sums[fileURL])
		res.Computed = append(res.Computed, arch)
	}
	return nil
}

// downloadSize returns the bytes the files of missing take, one shared by the
// arches counted once, asking the server for a size the upstream did not list.
// It is 0 when a size cannot be found out, which is no reason to stop cocoon
// lock. A file that does not exist is one (ErrNotFound), as is ctx ending.
func (r *Resolver) downloadSize(ctx context.Context, missing map[string]artifact) (int64, error) {
	sizes := map[string]int64{} // by URL
	for _, art := range missing {
		sizes[art.url] = art.size
	}
	var total int64
	unknown := false
	for _, fileURL := range slices.Sorted(maps.Keys(sizes)) {
		size := sizes[fileURL]
		if size == 0 {
			var err error
			size, err = r.fetch.Size(ctx, fileURL)
			if ctx.Err() != nil {
				return 0, fmt.Errorf("size of %s: %w", fileURL, ctx.Err())
			}
			if errors.Is(err, ErrNotFound) {
				return 0, err //nolint:wrapcheck // the Fetcher's error names the URL
			}
			unknown = unknown || err != nil
		}
		total += size
	}
	if unknown {
		return 0, nil
	}
	return total, nil
}

// artifact is one arch's file: its published checksum, or, when the upstream
// publishes none (sum ""), where to download it and how big it is (0 when the
// upstream does not list that).
type artifact struct {
	sum  string
	url  string
	size int64
}

func (r *Resolver) resolveLatest(ctx context.Context, src *plugin.VersionSource) (string, error) {
	l := src.Latest
	switch l.Type {
	case plugin.LatestGitHubRelease:
		return r.latestGitHub(ctx, l)
	case plugin.LatestText:
		return r.latestText(ctx, l)
	case plugin.LatestJSONField:
		return r.latestJSON(ctx, l)
	case plugin.LatestTab:
		return r.latestTab(ctx, l)
	case plugin.LatestJSONList:
		rel, _, err := r.latestJSONList(ctx, src)
		return rel.Version, err
	case plugin.LatestSDKRepository:
		latest, _, err := r.sdkVersions(ctx, src)
		return latest, err
	default:
		return "", fmt.Errorf("%q: %w", l.Type, ErrUnknownLatestType)
	}
}

func (r *Resolver) latestGitHub(ctx context.Context, l plugin.LatestSpec) (string, error) {
	rel, err := r.latestRelease(ctx, l)
	if err != nil {
		return "", err
	}
	return nonEmpty(stripPrefix(rel.TagName, l.StripPrefix))
}

func (r *Resolver) latestRelease(ctx context.Context, l plugin.LatestSpec) (githubRelease, error) {
	rel, err := r.githubRelease(ctx, l.Repo, "latest")
	if err == nil {
		r.releases[releaseKey(l.Repo, rel.TagName)] = rel
	}
	return rel, err
}

// githubRelease is the part of a GitHub Releases API response read here.
type githubRelease struct {
	TagName     string    `json:"tag_name"`
	Draft       bool      `json:"draft"`
	Prerelease  bool      `json:"prerelease"`
	PublishedAt time.Time `json:"published_at"`
	Assets      []struct {
		Name      string    `json:"name"`
		Size      int64     `json:"size"`
		UpdatedAt time.Time `json:"updated_at"`
		// Digest is "sha256:<hex>", or "" (null) for an asset uploaded before
		// GitHub began computing it (June 2025).
		Digest string `json:"digest"`
	} `json:"assets"`
}

func releaseKey(repo, tag string) string { return repo + "@" + tag }

// githubRelease GETs repos/<repo>/releases/<path>.
func (r *Resolver) githubRelease(ctx context.Context, repo, path string) (githubRelease, error) {
	var rel githubRelease
	body, err := r.get(ctx, fmt.Sprintf("https://api.github.com/repos/%s/releases/%s", repo, path))
	if err != nil {
		return rel, err
	}
	if err := json.Unmarshal(body, &rel); err != nil {
		return rel, fmt.Errorf("decode github release: %w", err)
	}
	return rel, nil
}

func (r *Resolver) latestText(ctx context.Context, l plugin.LatestSpec) (string, error) {
	body, err := r.get(ctx, l.URL)
	if err != nil {
		return "", err
	}
	return nonEmpty(stripPrefix(firstLine(body), l.StripPrefix))
}

func (r *Resolver) latestJSON(ctx context.Context, l plugin.LatestSpec) (string, error) {
	body, err := r.get(ctx, l.URL)
	if err != nil {
		return "", err
	}
	var doc map[string]any
	if err := json.Unmarshal(body, &doc); err != nil {
		return "", fmt.Errorf("decode json: %w", err)
	}
	v, ok := jsonField(doc, l.Field)
	if !ok {
		return "", fmt.Errorf("field %q: %w", l.Field, ErrEmptyVersion)
	}
	return nonEmpty(stripPrefix(v, l.StripPrefix))
}

func (r *Resolver) latestTab(ctx context.Context, l plugin.LatestSpec) (string, error) {
	rows, err := r.tabReleases(ctx, l)
	if err != nil {
		return "", err
	}
	return rows[0].Version, nil
}

// tabReleases returns the releases l lists, at least one, newest first.
func (r *Resolver) tabReleases(ctx context.Context, l plugin.LatestSpec) ([]Release, error) {
	body, err := r.get(ctx, l.URL)
	if err != nil {
		return nil, err
	}
	rows := parseTab(body, l.LTSOnly)
	if len(rows) == 0 {
		return nil, ErrEmptyVersion
	}
	for i := range rows {
		rows[i].Version = stripPrefix(rows[i].Version, l.StripPrefix)
	}
	if _, err := nonEmpty(rows[0].Version); err != nil {
		return nil, err
	}
	return rows, nil
}

// listFix is what to do when a json-list cannot be read as declared.
const listFix = "update cocoon"

var (
	rxDottedNumbers = regexp.MustCompile(`^[0-9]+(\.[0-9]+)*$`)
	// rxOtherForm finds the number in a version such as "v1.12.13+hotfix.9".
	rxOtherForm = regexp.MustCompile(`^v?([0-9]+(?:\.[0-9]+)*)(?:[-+].*)?$`)
)

// latestJSONList returns the newest release of the list with its date, and how
// to find an older one there. It never falls back to an older version by itself:
// the newest one must be readable, or a change of the list would go unnoticed. A
// version that is not dotted numbers is ignored only when it is surely older.
func (r *Resolver) latestJSONList(ctx context.Context, src *plugin.VersionSource) (Release, olderFunc, error) {
	l, listURL := src.Latest, src.Checksum.ManifestURL
	none := Release{Version: "", Published: time.Time{}}
	doc, err := r.jsonList(ctx, listURL)
	if err != nil {
		return none, nil, err
	}
	unexpected := func(format string, args ...any) error {
		return fmt.Errorf("%w: %s %s: %s", ErrListFormat, listURL, fmt.Sprintf(format, args...), listFix)
	}
	var newest map[string]any
	var number string
	tied := false
	entries := listedReleases(doc, l)
	for _, entry := range entries {
		v, _ := entry[l.VersionField].(string) //nolint:errcheck // "" fails the match
		if !rxDottedNumbers.MatchString(v) {
			continue
		}
		order := 1
		if newest != nil {
			order = release.Compare(v, number)
		}
		if order > 0 {
			newest, number = entry, v
		}
		tied = order == 0 || (tied && order < 0)
	}
	for _, entry := range entries {
		v, _ := entry[l.VersionField].(string) //nolint:errcheck // "" is not older
		if !rxDottedNumbers.MatchString(v) && !olderForm(v, number) {
			return none, nil, unexpected("has the version %v, which is not dotted numbers", entry[l.VersionField])
		}
	}
	if newest == nil {
		return none, nil, unexpected("has no release with %q in %q", l.ChannelField, l.Channels)
	}
	if tied {
		return none, nil, unexpected("has version %s more than once", number)
	}
	version, ok := listedVersion(src, newest, number)
	if !ok {
		return none, nil, unexpected("has no file %q for version %s", src.Checksum.AssetPaths[0], number)
	}
	older := func(_ context.Context, _ string, cutoff time.Time) (string, error) {
		return olderListedEntry(src, entries, number, cutoff), nil
	}
	return Release{Version: version, Published: listedDate(newest, l)}, older, nil
}

// olderForm reports whether v, a version that is not dotted numbers, has a number
// below newest. It is false when v has none, or newest is "".
func olderForm(v, newest string) bool {
	m := rxOtherForm.FindStringSubmatch(v)
	return m != nil && newest != "" && release.Compare(m[1], newest) < 0
}

// olderListedEntry finds the highest version of entries below the number latest
// published by cutoff, or "". One listed twice, or without a file, is left out.
func olderListedEntry(src *plugin.VersionSource, entries []map[string]any, latest string, cutoff time.Time) string {
	versions := map[string]string{} // by number, "" for one to leave out
	candidates := make([]Release, 0, len(entries))
	for _, entry := range entries {
		number, _ := entry[src.Latest.VersionField].(string) //nolint:errcheck // latestJSONList checked it
		_, twice := versions[number]
		version, ok := listedVersion(src, entry, number)
		if twice || !ok {
			versions[number] = ""
			continue
		}
		versions[number] = version
		candidates = append(candidates, Release{Version: number, Published: listedDate(entry, src.Latest)})
	}
	candidates = slices.DeleteFunc(candidates, func(c Release) bool { return versions[c.Version] == "" })
	return versions[highestBelow(candidates, latest, cutoff)]
}

// listedVersion returns the version that names the file of entry: its number,
// with the codename of the file when asset_paths has one. It is not ok when entry
// has no such file.
func listedVersion(src *plugin.VersionSource, entry map[string]any, number string) (version string, ok bool) {
	codename, ok := findCodename(entry, src.Checksum.AssetField, assetPattern(src.Checksum.AssetPaths[0], number))
	if codename == "" {
		return number, ok
	}
	return number + "-" + codename, ok
}

// listedDate returns when entry was published, the zero time when the list does
// not tell. A day without a time counts from its end.
func listedDate(entry map[string]any, l plugin.LatestSpec) time.Time {
	date, _ := entry[l.DateField].(string) //nolint:errcheck // "" is no date
	if at, err := time.Parse(time.RFC3339, date); err == nil {
		return at
	}
	return endOfDay("January 2, 2006", date)
}

// endOfDay is the last moment, in UTC, of the day text, as a day has no time and
// must not count too early, or the zero time when text is not of layout.
func endOfDay(layout, text string) time.Time {
	day, err := time.Parse(layout, strings.TrimSpace(text))
	if err != nil {
		return time.Time{}
	}
	return day.AddDate(0, 0, 1).Add(-time.Nanosecond)
}

// listedReleases returns the objects under node that have both fields of l, with
// a channel of l.Channels. An object with one of them only, such as the version
// of the list itself, is not a release.
func listedReleases(node any, l plugin.LatestSpec) []map[string]any {
	var found []map[string]any
	switch n := node.(type) {
	case map[string]any:
		_, hasVersion := n[l.VersionField]
		channel, hasChannel := n[l.ChannelField]
		if hasVersion && hasChannel {
			if c, ok := channel.(string); ok && slices.Contains(l.Channels, c) {
				found = append(found, n)
			}
		}
		for _, child := range n {
			found = append(found, listedReleases(child, l)...)
		}
	case []any:
		for _, child := range n {
			found = append(found, listedReleases(child, l)...)
		}
	}
	return found
}

// assetPattern matches the files of version that tmpl, an asset_paths entry
// without ${arch}, names. Its group is the codename, in the characters the
// install scripts take in a pin.
func assetPattern(tmpl, version string) *regexp.Regexp {
	path := regexp.QuoteMeta(strings.NewReplacer(
		"${version}", version, "${version_before_dash}", version,
	).Replace(tmpl))
	path = strings.ReplaceAll(path, regexp.QuoteMeta("${version_after_dash}"), "([a-z0-9-]+)")
	return regexp.MustCompile("^(?:.*/)?" + path + "$")
}

// findCodename looks under node for a string field that matches pattern, and
// returns its group, "" when the pattern has none.
func findCodename(node any, field string, pattern *regexp.Regexp) (codename string, ok bool) {
	var children []any
	switch n := node.(type) {
	case map[string]any:
		if v, isText := n[field].(string); isText {
			if m := pattern.FindStringSubmatch(v); m != nil {
				return strings.Join(m[1:], ""), true
			}
		}
		for _, k := range slices.Sorted(maps.Keys(n)) {
			children = append(children, n[k])
		}
	case []any:
		children = n
	}
	for _, child := range children {
		if codename, ok = findCodename(child, field, pattern); ok {
			return codename, true
		}
	}
	return "", false
}

func (r *Resolver) resolveChecksum(
	ctx context.Context, src *plugin.VersionSource, version, arch string,
) (artifact, error) {
	archToken := upstreamArch(src, arch)
	var sum string
	var err error
	switch src.Checksum.Type {
	case plugin.ChecksumSidecar:
		sum, err = r.checksumSidecar(ctx, src.Checksum, version, archToken)
	case plugin.ChecksumShasumsFile:
		sum, err = r.checksumShasums(ctx, src.Checksum, version, archToken)
	case plugin.ChecksumJSONList:
		sum, err = r.checksumJSONList(ctx, src.Checksum, version, archToken)
	case plugin.ChecksumGitHubAsset:
		return r.githubAsset(ctx, src, version, archToken)
	case plugin.ChecksumDownload:
		return artifact{sum: "", url: expand(src.Checksum.AssetURL, version, archToken), size: 0}, nil
	default:
		err = fmt.Errorf("%q: %w", src.Checksum.Type, ErrUnknownChecksumType)
	}
	return artifact{sum: sum, url: "", size: 0}, err
}

// upstreamArch is what the upstream calls arch.
func upstreamArch(src *plugin.VersionSource, arch string) string {
	if token, ok := src.Arch[arch]; ok {
		return token
	}
	return arch
}

func (r *Resolver) githubAsset(
	ctx context.Context, src *plugin.VersionSource, version, arch string,
) (artifact, error) {
	none := artifact{sum: "", url: "", size: 0}
	tag := src.Latest.StripPrefix + version
	key := releaseKey(src.Latest.Repo, tag)
	rel, ok := r.releases[key]
	if !ok {
		var err error
		if rel, err = r.githubRelease(ctx, src.Latest.Repo, "tags/"+url.PathEscape(tag)); err != nil {
			return none, err
		}
		r.releases[key] = rel
	}
	want := expand(src.Checksum.AssetName, version, arch)
	for _, asset := range rel.Assets {
		if asset.Name != want {
			continue
		}
		art := artifact{
			sum: "",
			url: fmt.Sprintf("https://github.com/%s/releases/download/%s/%s",
				src.Latest.Repo, url.PathEscape(tag), url.PathEscape(want)),
			size: asset.Size,
		}
		if asset.Digest == "" {
			return art, nil
		}
		var err error
		art.sum, err = validateHash(strings.TrimPrefix(asset.Digest, "sha256:"))
		return art, err
	}
	return none, fmt.Errorf("%q in release %s: %w", want, tag, ErrChecksumNotFound)
}

func (r *Resolver) checksumSidecar(
	ctx context.Context, c plugin.ChecksumSpec, version, arch string,
) (string, error) {
	body, err := r.get(ctx, expand(c.AssetURL, version, arch)+c.Suffix)
	if err != nil {
		return "", err
	}
	// The sidecar body is a bare hash, optionally followed by a filename.
	fields := strings.Fields(string(body))
	if len(fields) == 0 {
		return "", ErrChecksumNotFound
	}
	return validateHash(fields[0])
}

func (r *Resolver) checksumShasums(
	ctx context.Context, c plugin.ChecksumSpec, version, arch string,
) (string, error) {
	body, err := r.get(ctx, expand(c.ManifestURL, version, arch))
	if err != nil {
		return "", err
	}
	want := expand(c.AssetName, version, arch)
	for ln := range strings.SplitSeq(string(body), "\n") {
		fields := strings.Fields(ln)
		if len(fields) < 2 {
			continue
		}
		// Strip the binary-mode "*" marker some manifests prepend to the name.
		if strings.TrimPrefix(fields[1], "*") == want {
			return validateHash(fields[0])
		}
	}
	return "", fmt.Errorf("%q: %w", want, ErrChecksumNotFound)
}

// jsonList returns the decoded list at listURL, fetched once per Resolver.
func (r *Resolver) jsonList(ctx context.Context, listURL string) (any, error) {
	if doc, ok := r.lists[listURL]; ok {
		return doc, nil
	}
	body, err := r.get(ctx, listURL)
	if err != nil {
		return nil, err
	}
	var doc any
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("%w: %s: %w: %s", ErrListFormat, listURL, err, listFix)
	}
	r.lists[listURL] = doc
	return doc, nil
}

func (r *Resolver) checksumJSONList(
	ctx context.Context, c plugin.ChecksumSpec, version, arch string,
) (string, error) {
	doc, err := r.jsonList(ctx, c.ManifestURL)
	if err != nil {
		return "", err
	}
	paths := make([]string, 0, len(c.AssetPaths))
	for _, p := range c.AssetPaths {
		paths = append(paths, expand(p, version, arch))
	}
	entry, hasField := findEntry(doc, c.AssetField, paths)
	if !hasField {
		return "", fmt.Errorf("%w: %s has no %q: %s", ErrListFormat, c.ManifestURL, c.AssetField, listFix)
	}
	if entry == nil {
		return "", fmt.Errorf(
			"%w: %s has no %q for %s", ErrNotListed, c.ManifestURL, version, arch)
	}
	listed, _ := entry[c.ChecksumField].(string) //nolint:errcheck // "" fails validateHash
	sum, err := validateHash(listed)
	if err != nil {
		return "", fmt.Errorf("%w: %s, %q of %q: %w: %s",
			ErrListFormat, c.ManifestURL, c.ChecksumField, version, err, listFix)
	}
	return sum, nil
}

// findEntry returns the first object under node whose string field is, or ends
// in "/" and, one of paths, or nil. The first wins because Flutter lists a
// release it rebuilt twice, newest first. hasField reports whether any object
// seen has the field, which tells a missing version from a changed format.
func findEntry(node any, field string, paths []string) (entry map[string]any, hasField bool) {
	var children []any
	switch n := node.(type) {
	case map[string]any:
		if v, ok := n[field].(string); ok {
			hasField = true
			if slices.ContainsFunc(paths, func(p string) bool { return v == p || strings.HasSuffix(v, "/"+p) }) {
				return n, true
			}
		}
		for _, k := range slices.Sorted(maps.Keys(n)) {
			children = append(children, n[k])
		}
	case []any:
		children = n
	}
	for _, child := range children {
		found, has := findEntry(child, field, paths)
		if found != nil {
			return found, true
		}
		hasField = hasField || has
	}
	return nil, hasField
}

// expand substitutes the placeholders literally (no shell), so a malformed
// template cannot inject anything beyond a 404. ${version_after_dash} is empty
// for a version without a "-".
func expand(tmpl, version, arch string) string {
	before, after, _ := strings.Cut(version, "-")
	return strings.NewReplacer(
		"${version}", version, "${arch}", arch,
		"${version_before_dash}", before, "${version_after_dash}", after,
	).Replace(tmpl)
}

func stripPrefix(v, prefix string) string {
	if prefix != "" {
		v = strings.TrimPrefix(v, prefix)
	}
	return strings.TrimSpace(v)
}

func nonEmpty(v string) (string, error) {
	if v == "" {
		return "", ErrEmptyVersion
	}
	return v, nil
}

func validateHash(h string) (string, error) {
	h = strings.ToLower(strings.TrimSpace(h))
	if !rxSha256.MatchString(h) {
		return "", fmt.Errorf("%q: %w", h, ErrBadChecksum)
	}
	return h, nil
}

func firstLine(body []byte) string {
	s := string(body)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

// parseTab parses a Node-style dist/index.tab: a header row followed
// by tab-separated rows newest-first. Column 0 is the version, column 1 the
// date, and column 9 the LTS codename ("-" for non-LTS lines). With ltsOnly it
// returns only the LTS rows. The leading "v" is stripped.
func parseTab(body []byte, ltsOnly bool) []Release {
	var rows []Release
	for i, ln := range strings.Split(string(body), "\n") {
		if i == 0 || strings.TrimSpace(ln) == "" {
			continue
		}
		cols := strings.Split(ln, "\t")
		if len(cols) == 0 {
			continue
		}
		if ltsOnly && (len(cols) < 10 || cols[9] == "-") {
			continue
		}
		row := Release{Version: strings.TrimPrefix(strings.TrimSpace(cols[0]), "v"), Published: time.Time{}}
		if len(cols) > 1 {
			row.Published = endOfDay(time.DateOnly, cols[1])
		}
		rows = append(rows, row)
	}
	return rows
}

// jsonField walks a dotted path (e.g. "current_version" or "a.b.c") through a
// decoded JSON object and returns the string leaf, or ok=false if any segment
// is missing or the leaf is not a string.
func jsonField(doc map[string]any, dotted string) (string, bool) {
	var cur any = doc
	for part := range strings.SplitSeq(dotted, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return "", false
		}
		cur, ok = m[part]
		if !ok {
			return "", false
		}
	}
	s, ok := cur.(string)
	return s, ok
}
