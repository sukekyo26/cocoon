package lockcli

import (
	"context"
	"slices"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	generatecli "github.com/sukekyo26/cocoon/internal/cli/generate"
	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/i18n"
	"github.com/sukekyo26/cocoon/internal/lockfile"
	"github.com/sukekyo26/cocoon/internal/logx"
	"github.com/sukekyo26/cocoon/internal/plugin"
	"github.com/sukekyo26/cocoon/internal/plugin/resolve"
)

// checkLock verifies (offline) that the lock matches the config file, the same
// check cocoon gen applies before it uses the lock, so CI can gate on it. A
// workspace with no lockable plugins and no stale lock passes ("nothing to
// lock"), even when the file is absent.
func checkLock(
	wctx *generate.WorkspaceContext, log *logx.Logger, cat *i18n.Catalog, lockPath string, lockable int,
) error {
	if err := generatecli.LoadLock(wctx, lockPath); err != nil {
		return err //nolint:wrapcheck // LoadLock attaches the error class
	}
	if err := generatecli.CheckLock(wctx, lockPath); err != nil {
		return err //nolint:wrapcheck // CheckLock attaches ErrUsage
	}
	if lockable == 0 {
		log.Success(cat.Msg("lock_nothing_to_lock"))
		return nil
	}
	log.Success(cat.Msg("lock_up_to_date", lockPath, lockable))
	return nil
}

// buildLock resolves each plugin (reusing an unchanged existing entry unless
// --upgrade forces a floating re-resolution) and assembles the new lock.
func buildLock(
	ctx context.Context,
	specs []generate.LockSpec,
	existing *lockfile.Lock,
	upgrade bool,
	log *logx.Logger,
	cat *i18n.Catalog,
) (*lockfile.Lock, error) {
	resolver := resolve.New(defaultFetcher)
	entries := make([]lockfile.LockPlugin, 0, len(specs))
	for _, s := range specs {
		req := resolve.Request{
			ID:       s.ID,
			Source:   s.Plugin.Version.Source,
			Version:  s.Override.Pin, // concrete for "=x.y.z", "" for "latest"
			IsLatest: s.Requested == config.VersionSpecLatest,
			Arches:   s.Plugin.ChecksumArches(),
		}
		if reused, ok := reuseEntry(existing, s, upgrade); ok {
			if len(generate.MissingChecksumArches(reused, s.Plugin)) == 0 && !generate.ChecksumSourceChanged(reused, s.Plugin) {
				// The pinned version + checksums are still valid, but the
				// [plugins.options] knobs (Extra) are not network-resolved — refresh
				// them from the current workspace so a changed option is reflected in
				// the output lock without forcing a re-resolution.
				reused.Extra = s.Override.Extra
				dropUndeclaredChecksums(&reused, s.Plugin)
				entries = append(entries, reused)
				log.Success(cat.Msg("lock_reused", s.ID, reused.Version))
				continue
			}
			// The plugin now declares an architecture the entry has no checksum
			// for, or fetches its checksums from another source (or none): fetch
			// them again at the locked version, not a newer one.
			req.Version, req.IsLatest = reused.Version, false
		}
		res, err := resolver.Resolve(ctx, req)
		if err != nil {
			// Sourceless "latest" never reaches here: LockSpecs skips it.
			return nil, clihelpers.FailureWrap(err, "")
		}
		entries = append(entries, toLockPlugin(s, res))
		log.Success(cat.Msg("lock_locked", s.ID, res.Version))
	}
	return &lockfile.Lock{
		LockVersion: lockfile.Version,
		InputsHash:  lockfile.ComputeInputsHash(requestedByID(specs)),
		Plugins:     entries,
	}, nil
}

// reuseEntry returns an existing lock entry when it still matches the request
// and need not be re-resolved: exact pins are fixed by definition, and a
// floating "latest" is reused unless --upgrade asks to refresh it.
func reuseEntry(existing *lockfile.Lock, s generate.LockSpec, upgrade bool) (lockfile.LockPlugin, bool) {
	if existing == nil {
		return lockfile.LockPlugin{}, false //nolint:exhaustruct_v5 // not-found
	}
	entry, ok := existing.Find(s.ID)
	if !ok || entry.Requested != s.Requested {
		return lockfile.LockPlugin{}, false //nolint:exhaustruct_v5 // not-found
	}
	if upgrade && s.Requested == config.VersionSpecLatest {
		return lockfile.LockPlugin{}, false //nolint:exhaustruct_v5 // forced refresh
	}
	return entry, true
}

// dropUndeclaredChecksums clears the checksum of every architecture p does not
// install on, as a fresh resolution would not record it.
func dropUndeclaredChecksums(entry *lockfile.LockPlugin, p *plugin.Plugin) {
	arches := p.ChecksumArches()
	if !slices.Contains(arches, plugin.ArchAMD64) {
		entry.ChecksumAMD64 = ""
	}
	if !slices.Contains(arches, plugin.ArchARM64) {
		entry.ChecksumARM64 = ""
	}
}

func toLockPlugin(s generate.LockSpec, res resolve.Resolved) lockfile.LockPlugin {
	return lockfile.LockPlugin{
		ID:            s.ID,
		Requested:     s.Requested,
		Version:       res.Version,
		ChecksumAMD64: derefOr(res.ChecksumAMD64),
		ChecksumARM64: derefOr(res.ChecksumARM64),
		// The source the checksums were just fetched with.
		ChecksumSourceHash: s.Plugin.Version.Source.ChecksumSourceHash(),
		Extra:              s.Override.Extra,
	}
}

func requestedByID(specs []generate.LockSpec) map[string]string {
	m := make(map[string]string, len(specs))
	for _, s := range specs {
		m[s.ID] = s.Requested
	}
	return m
}

func derefOr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
