package resolve

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/sukekyo26/cocoon/internal/plugin"
	"github.com/sukekyo26/cocoon/internal/release"
)

const (
	releasesPerPage = 20
	maxReleasePages = 10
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
// only). Without a date for the latest version it picks none. Every error is an
// *Error.
func (r *Resolver) PickLatest(ctx context.Context, req Request, minAge time.Duration, now time.Time) (Pick, error) {
	fail := func(err error) (Pick, error) {
		return Pick{}, &Error{ID: req.ID, Arch: "", VersionMissing: false, Err: err}
	}
	if !req.Source.ResolvesLatest() {
		return fail(ErrLatestUnsupported)
	}
	latest, older, err := r.datedLatest(ctx, req.Source)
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

// datedLatest returns the latest version of src with its date, and how to find
// an older one.
func (r *Resolver) datedLatest(ctx context.Context, src *plugin.VersionSource) (Release, olderFunc, error) {
	l := src.Latest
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
	default:
		version, err := r.resolveLatest(ctx, l)
		if err != nil {
			return Release{}, nil, err
		}
		latest := Release{Version: version, Published: time.Time{}}
		src := src.Releases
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
		if rel.Published.IsZero() || rel.Published.After(cutoff) || !Newer(latest, rel.Version) {
			continue
		}
		if best == "" || Newer(rel.Version, best) {
			best = rel.Version
		}
	}
	return best
}

var rxNumericVersion = regexp.MustCompile(`^[0-9]+(\.[0-9]+)*$`)

// Newer reports whether a is a higher version than b. It is false when either is
// not dotted numbers, which have no order known here.
func Newer(a, b string) bool {
	return rxNumericVersion.MatchString(a) && rxNumericVersion.MatchString(b) && release.Compare(a, b) > 0
}
