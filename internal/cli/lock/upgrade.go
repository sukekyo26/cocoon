package lockcli

import (
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/i18n"
	"github.com/sukekyo26/cocoon/internal/lockfile"
	"github.com/sukekyo26/cocoon/internal/logx"
)

// lockArgs is the Args of `cocoon lock`: plugin ids are taken with --upgrade only.
func lockArgs(check, upgrade *bool) cobra.PositionalArgs {
	return func(_ *cobra.Command, args []string) error {
		switch {
		case len(args) == 0:
			return nil
		case *check:
			return clihelpers.UsageErr("err_lockcmd_check_ids")
		case !*upgrade:
			return clihelpers.UsageErr("err_lockcmd_ids_need_upgrade")
		}
		return nil
	}
}

// upgrades reports whether --upgrade is to re-resolve id: every plugin without
// ids, only the named ones with them.
func (o lockOptions) upgrades(id string) bool {
	return o.upgrade && (len(o.ids) == 0 || slices.Contains(o.ids, id))
}

// checkUpgradeIDs fails when an id is not an enabled plugin, naming every such id.
func checkUpgradeIDs(ids, enabled []string) error {
	var unknown []string
	withVersion := false
	for _, id := range ids {
		quoted := strconv.Quote(id)
		if slices.Contains(enabled, id) || slices.Contains(unknown, quoted) {
			continue
		}
		unknown = append(unknown, quoted)
		withVersion = withVersion || strings.Contains(id, "=")
	}
	switch {
	case len(unknown) == 0:
		return nil
	case withVersion:
		return clihelpers.UsageErr("err_lockcmd_ids_with_version", strings.Join(unknown, ", "))
	default:
		return clihelpers.UsageErr("err_lockcmd_ids_not_enabled", strings.Join(unknown, ", "))
	}
}

// warnNotUpgraded names each plugin of ids that --upgrade left as it is, in
// enable order. One LockSpecs skips is left out, as its own message says it, and
// so is a pin the existing lock did not have: this run has just locked it.
func warnNotUpgraded(
	log *logx.Logger, cat *i18n.Catalog, wctx *generate.WorkspaceContext,
	existing *lockfile.Lock, ids []string, lockName string,
) {
	specs, skipped := wctx.LockSpecs()
	for _, id := range wctx.EnabledPlugins() {
		if !slices.Contains(ids, id) || slices.Contains(skipped, id) {
			continue
		}
		i := slices.IndexFunc(specs, func(s generate.LockSpec) bool { return s.ID == id })
		if i < 0 {
			log.Warn(cat.Msg("lock_not_upgraded_unrecorded", id, lockName))
			continue
		}
		requested := specs[i].Requested
		locked, ok := existing.Find(id)
		if requested != config.VersionSpecLatest && ok && locked.Requested == requested {
			log.Warn(cat.Msg("lock_not_upgraded_pinned", id, id+requested))
		}
	}
}

// comparedToLocked says, for a plugin --upgrade names, how version relates to
// the one locked before; "" for any other plugin and for one not locked yet.
func (b *builder) comparedToLocked(id, version string) string {
	if !slices.Contains(b.opts.ids, id) {
		return ""
	}
	locked, ok := b.existing.Find(id)
	switch {
	case !ok:
		return ""
	case locked.Version == version:
		return b.cat.Msg("lock_same_version")
	default:
		return b.cat.Msg("lock_was_version", locked.Version)
	}
}
