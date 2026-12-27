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

const (
	releasesPerPage = 20
	maxReleasePages = 10
	// maxDatedVersions bounds the versions of a list whose files are asked for
	// their date, as a list of the upstream can have any length.
	maxDatedVersions = 200
)

// Release is a version and when it was published, the zero time when the
// upstream does not tell.
type Release struct {
	Version   string
	Published time.Time
}

// Pick is the outcome of PickLatest. Version is "" when no version is known to
// be old enough; Latest is the newest version, whatever its age.
type Pick struct {
	Version string
	Latest  Release
}

// PickLatest finds the newest version of req.Source that was published at least
// minAge before now. That is the latest version when it is old enough, else the
// highest-numbered one below it that passes the same filter (no prerelease, LTS
// only). Without a date for the latest version it picks none. With
// releases.list_url or an sdk-repository, a version is as old as its newest file
// for req.Arches, which is then every arch the plugin installs on. Every error is
// an *Error.
func (r *Resolver) PickLatest(ctx context.Context, req Request, minAge time.Duration, now time.Time) (Pick, error) {
	fail := func(err error) (Pick, error) {
		return Pick{}, &Error{ID: req.ID, Arch: "", VersionMissing: false, Err: err}
	}
	if !req.Source.ResolvesLatest() {
		return fail(ErrLatestUnsupported)
	}
	latest, older, err := r.datedLatest(ctx, req)
	if err != nil {
		return fail(err)
	}
	pick := Pick{Version: "", Latest: latest}
	cutoff := now.Add(-minAge)
	switch {
	case latest.Published.IsZero():
	case !latest.Published.After(cutoff):
		pick.Version = latest.Version
	default:
		if pick.Version, err = older(ctx, latest.Version, cutoff); err != nil {
			return fail(err)
		}
	}
	return pick, nil
}

// olderFunc finds the highest version below latest published by cutoff, or "".
type olderFunc func(ctx context.Context, latest string, cutoff time.Time) (string, error)

// datedLatest returns the latest version of req.Source with its date, and how to
// find an older one.
func (r *Resolver) datedLatest(ctx context.Context, req Request) (Release, olderFunc, error) {
	l := req.Source.Latest
	switch l.Type {
	case plugin.LatestGitHubRelease:
		rel, err := r.latestRelease(ctx, l)
		if err != nil {
			return Release{}, nil, err
		}
		version, err := nonEmpty(stripPrefix(rel.TagName, l.StripPrefix))
		return Release{Version: version, Published: rel.published()}, r.olderGitHub(l.Repo, l.StripPrefix), err
	case plugin.LatestTab:
		rows, err := r.tabReleases(ctx, l)
		if err != nil {
			return Release{}, nil, err
		}
		older := func(_ context.Context, latest string, cutoff time.Time) (string, error) {
			return highestBelow(rows, latest, cutoff), nil
		}
		return rows[0], older, nil
	case plugin.LatestJSONList:
		return r.latestJSONList(ctx, req.Source)
	case plugin.LatestSDKRepository:
		version, versions, err := r.sdkVersions(ctx, req.Source)
		if err != nil {
			return Release{}, nil, err
		}
		published, err := r.filesPublished(ctx, req, version)
		older := func(ctx context.Context, latest string, cutoff time.Time) (string, error) {
			return r.highestPublished(ctx, req, versions, latest, cutoff)
		}
		return Release{Version: version, Published: published}, older, err
	default:
		version, err := r.resolveLatest(ctx, req.Source)
		if err != nil {
			return Release{}, nil, err
		}
		latest := Release{Version: version, Published: time.Time{}}
		src := req.Source.Releases
		if src.ListURL != "" {
			latest.Published, err = r.filesPublished(ctx, req, version)
			return latest, r.olderListed(req), err
		}
		if src.Repo == "" {
			return latest, nil, nil
		}
		rel, err := r.githubRelease(ctx, src.Repo, "tags/"+url.PathEscape(src.StripPrefix+version))
		// The place the version is read from can be ahead of GitHub.
		if err != nil && !errors.Is(err, ErrNotFound) {
			return Release{}, nil, err
		}
		latest.Published = rel.published()
		return latest, r.olderGitHub(src.Repo, src.StripPrefix), nil
	}
}

// olderGitHub reads the releases of repo, newest first, until a page has a
// version that qualifies.
// LIMIT: the list is not in version order, so a page with only a fix of an older
// line that qualifies hides a higher version on the next page. If that happens,
// read on until the line of the latest version is found.
func (r *Resolver) olderGitHub(repo, prefix string) olderFunc {
	return func(ctx context.Context, latest string, cutoff time.Time) (string, error) {
		for page := 1; page <= maxReleasePages; page++ {
			body, err := r.get(ctx, fmt.Sprintf(
				"https://api.github.com/repos/%s/releases?per_page=%d&page=%d", repo, releasesPerPage, page))
			if err != nil {
				return "", err
			}
			var list []githubRelease
			if err := json.Unmarshal(body, &list); err != nil {
				return "", fmt.Errorf("decode github releases: %w", err)
			}
			candidates := make([]Release, 0, len(list))
			for _, rel := range list {
				version, ok := strings.CutPrefix(rel.TagName, prefix)
				if !ok || rel.Draft || rel.Prerelease {
					continue
				}
				r.releases[releaseKey(repo, rel.TagName)] = rel
				candidates = append(candidates, Release{Version: version, Published: rel.published()})
			}
			if version := highestBelow(candidates, latest, cutoff); version != "" || len(list) < releasesPerPage {
				return version, nil
			}
		}
		return "", nil
	}
}

// filesPublished is when the last of the files of version for req.Arches was
// uploaded, or the zero time when one is missing or has no date.
func (r *Resolver) filesPublished(ctx context.Context, req Request, version string) (time.Time, error) {
	var last time.Time
	for _, arch := range req.Arches {
		fileURL := expand(req.Source.Checksum.AssetURL, version, upstreamArch(req.Source, arch))
		modified, err := r.fetch.Modified(ctx, fileURL)
		switch {
		case errors.Is(err, ErrNotFound):
			return time.Time{}, nil
		case err != nil:
			return time.Time{}, err //nolint:wrapcheck // the Fetcher's error names the URL
		case modified.IsZero():
			return time.Time{}, nil
		}
		if modified.After(last) {
			last = modified
		}
	}
	return last, nil
}

// olderListed finds the older version among those of releases.list_url.
// LIMIT: only the first page of the list is read. The one of dart has about 200
// entries of the 1000 a page holds. When it fills up, the higher versions may be
// missing: add nextPageToken to the fields its list_url asks for, and follow it.
func (r *Resolver) olderListed(req Request) olderFunc {
	return func(ctx context.Context, latest string, cutoff time.Time) (string, error) {
		src := req.Source.Releases
		body, err := r.get(ctx, src.ListURL)
		if err != nil {
			return "", err
		}
		var doc any
		if err := json.Unmarshal(body, &doc); err != nil {
			return "", fmt.Errorf("decode the list of versions: %w", err)
		}
		found := map[string]bool{}
		collectVersions(doc, src.StripPrefix, src.StripSuffix, found)
		return r.highestPublished(ctx, req, found, latest, cutoff)
	}
}

// highestPublished asks for the dates of the files of found, highest version
// first, until one below latest was published by cutoff. It returns "" for none.
func (r *Resolver) highestPublished(
	ctx context.Context, req Request, found map[string]bool, latest string, cutoff time.Time,
) (string, error) {
	versions := slices.DeleteFunc(slices.Collect(maps.Keys(found)), func(v string) bool { return !higher(latest, v) })
	slices.SortFunc(versions, func(a, b string) int { return release.Compare(b, a) })
	for _, version := range versions[:min(len(versions), maxDatedVersions)] {
		published, err := r.filesPublished(ctx, req, version)
		if err != nil {
			return "", err
		}
		if !published.IsZero() && !published.After(cutoff) {
			return version, nil
		}
	}
	return "", nil
}

// collectVersions adds to found every string of doc, at any depth, that has
// prefix and suffix, without them.
func collectVersions(doc any, prefix, suffix string, found map[string]bool) {
	switch v := doc.(type) {
	case map[string]any:
		for _, item := range v {
			collectVersions(item, prefix, suffix, found)
		}
	case []any:
		for _, item := range v {
			collectVersions(item, prefix, suffix, found)
		}
	case string:
		if rest, ok := strings.CutPrefix(v, prefix); ok {
			if version, ok := strings.CutSuffix(rest, suffix); ok {
				found[version] = true
			}
		}
	}
}

// published is when the release last changed: an asset can be replaced after the
// release is published, which leaves published_at as it was. Every asset counts,
// as a checksum file is one too.
func (g githubRelease) published() time.Time {
	last := g.PublishedAt
	if last.IsZero() {
		return last
	}
	for _, asset := range g.Assets {
		if asset.UpdatedAt.After(last) {
			last = asset.UpdatedAt
		}
	}
	return last
}

// highestBelow returns the highest version of releases that is below latest and
// was published by cutoff, or "".
func highestBelow(releases []Release, latest string, cutoff time.Time) string {
	best := ""
	for _, rel := range releases {
		if rel.Published.IsZero() || rel.Published.After(cutoff) || !higher(latest, rel.Version) {
			continue
		}
		if best == "" || higher(rel.Version, best) {
			best = rel.Version
		}
	}
	return best
}

var rxNumericVersion = regexp.MustCompile(`^[0-9]+(\.[0-9]+)*$`)

// Newer reports whether a is a higher version than b. Of two versions of the form
// "<number>-<codename>" it compares the numbers. With only one of them, such as a
// prerelease and a release, it is false, as for any other version that is not
// dotted numbers: they have no order known here.
// LIMIT: an android-studio preview has a codename too, so one pinned by hand stays
// in the lock after going back to "latest" while its number is above the version
// chosen. If that bothers anyone, keep only a version of the list's channels.
func Newer(a, b string) bool {
	numberA, _, okA := strings.Cut(a, "-")
	numberB, _, okB := strings.Cut(b, "-")
	if okA && okB {
		return higher(numberA, numberB)
	}
	return higher(a, b)
}

// higher is Newer for dotted numbers only, so that a prerelease is never chosen.
func higher(a, b string) bool {
	return rxNumericVersion.MatchString(a) && rxNumericVersion.MatchString(b) && release.Compare(a, b) > 0
}
