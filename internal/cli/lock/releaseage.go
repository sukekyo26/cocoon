package lockcli

import (
	"context"
	"time"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/lockfile"
	"github.com/sukekyo26/cocoon/internal/plugin/resolve"
)

// clock is the current time. Tests in this package swap it.
var clock = time.Now

// agedChoice is what [lockfile].min_release_age_days makes of a "latest": the
// version to lock, or, when keep, the entry of the lock file to leave as it is.
type agedChoice struct {
	version string
	keep    bool
	kept    lockfile.LockPlugin // zero unless keep
	// note says why it is not the latest version, "" when it is: the end of the
	// "locked" line, or, when keep, a warning of its own.
	note string
}

// chooseAged chooses the version of s, a "latest", that was published at least
// [lockfile].min_release_age_days ago. The locked version stays when it is newer
// than that, or when there is none and "latest" chose it; but not when it is
// above the latest version, which the upstream then took back.
func (b *builder) chooseAged(ctx context.Context, s generate.LockSpec, req resolve.Request) (agedChoice, error) {
	minAge := b.opts.minReleaseAge
	// The build also downloads the files whose checksum is written by hand.
	req.Arches = s.Plugin.ChecksumArches()
	pick, err := b.resolver.PickLatest(ctx, req, minAge, clock())
	if err != nil {
		return agedChoice{}, resolveFailure(err, s, req)
	}
	choose := func(note string) (agedChoice, error) {
		return agedChoice{ //nolint:exhaustruct_v5 // kept is only for keep
			version: pick.Version, keep: false, note: note,
		}, nil
	}
	latest := pick.Latest.Version
	if pick.Version == latest {
		return choose("")
	}
	days := int(minAge / (24 * time.Hour))
	published := pick.Latest.Published.UTC().Format(time.DateOnly)
	locked, ok := b.existing.Find(s.ID)
	ok = ok && !resolve.Newer(locked.Version, latest)
	keep := func(note string) (agedChoice, error) {
		locked.Requested = s.Requested
		return agedChoice{version: "", keep: true, kept: locked, note: note}, nil
	}
	fromLatest := locked.Requested == config.VersionSpecLatest
	switch {
	case pick.Version != "" && ok && resolve.Newer(locked.Version, pick.Version):
		return keep(b.cat.Msg("lock_kept_newer", s.ID, locked.Version, latest, published, days, pick.Version))
	case pick.Version != "":
		return choose(b.cat.Msg("lock_older_than_latest", latest, published, days))
	case pick.Latest.Published.IsZero() && ok && fromLatest:
		return keep(b.cat.Msg("lock_kept_unknown_date", s.ID, locked.Version, latest))
	case pick.Latest.Published.IsZero():
		return agedChoice{}, clihelpers.FailureErr("err_lockcmd_age_unknown", s.ID, latest, days)
	case ok && fromLatest:
		return keep(b.cat.Msg("lock_kept_none_old_enough", s.ID, locked.Version, latest, published, days))
	default:
		return agedChoice{}, clihelpers.FailureErr("err_lockcmd_age_none", s.ID, latest, published, days)
	}
}
