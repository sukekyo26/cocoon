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
			return clihelpers.UsageErr("err_lockcmd_ids_need_upgrade", strings.Join(args, " "))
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

// warnNotUpgraded names each plugin asked for by id that --upgrade cannot move,
// in enable order. One in skipped is left out: its own message says it already.
func warnNotUpgraded(
	log *logx.Logger, cat *i18n.Catalog, ids, enabled []string,
	specs []generate.LockSpec, skipped []string, lockName string,
) {
	for _, id := range enabled {
		if !slices.Contains(ids, id) || slices.Contains(skipped, id) {
			continue
		}
		i := slices.IndexFunc(specs, func(s generate.LockSpec) bool { return s.ID == id })
		switch {
		case i < 0:
			log.Warn(cat.Msg("lock_not_upgraded_unrecorded", id, lockName))
		case specs[i].Requested != config.VersionSpecLatest:
			log.Warn(cat.Msg("lock_not_upgraded_pinned", id, id+specs[i].Requested))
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
