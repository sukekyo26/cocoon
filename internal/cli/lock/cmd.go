// Package lockcli implements `cocoon lock`: it resolves every enabled
// version_capable plugin's constraint to a concrete version (and per-arch
// SHA256 checksums) over the network and writes cocoon.lock. It downloads an
// artifact, to compute a checksum the upstream does not publish, only with
// --download. `cocoon gen`
// then consumes the lock offline for reproducible builds.
package lockcli

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	generatecli "github.com/sukekyo26/cocoon/internal/cli/generate"
	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/i18n"
	"github.com/sukekyo26/cocoon/internal/lockfile"
	"github.com/sukekyo26/cocoon/internal/logx"
	"github.com/sukekyo26/cocoon/internal/plugin/resolve"
)

// defaultFetcher is the network Fetcher `cocoon lock` resolves through. Tests
// in this package swap it for an offline fake.
var defaultFetcher resolve.Fetcher = resolve.HTTPFetcher{Client: nil, StallTimeout: 0}

// NewCommand returns the `cocoon lock` cobra command.
func NewCommand(stdout, stderr io.Writer) *cobra.Command {
	cat := i18n.New(i18n.Detect())
	var (
		workspaceFlag string
		check         bool
		upgrade       bool
		download      bool
	)
	cmd := &cobra.Command{
		Use:           "lock",
		Short:         cat.Msg("cmd_lock_short"),
		Long:          cat.Msg("cmd_lock_long"),
		Args:          clihelpers.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(c *cobra.Command, _ []string) error {
			return runLock(c.Context(), stdout, stderr, lockOptions{
				workspaceFlag: workspaceFlag, check: check, upgrade: upgrade, download: download,
				minReleaseAge: 0, // set from the config file
			})
		},
	}
	cmd.Flags().StringVar(&workspaceFlag, "workspace", "", cat.Msg("flag_lock_workspace_usage"))
	cmd.Flags().BoolVar(&check, "check", false, cat.Msg("flag_lock_check_usage"))
	cmd.Flags().BoolVar(&upgrade, "upgrade", false, cat.Msg("flag_lock_upgrade_usage"))
	cmd.Flags().BoolVar(&download, "download", false, cat.Msg("flag_lock_download_usage"))
	return cmd
}

type lockOptions struct {
	workspaceFlag string
	check         bool
	upgrade       bool
	download      bool
	minReleaseAge time.Duration // [lockfile].min_release_age_days, 0 for no limit
}

func runLock(ctx context.Context, stdout, stderr io.Writer, opts lockOptions) error {
	if opts.check && opts.download {
		return clihelpers.UsageErr("err_lockcmd_check_download")
	}
	wsPath, err := resolveWorkspace(opts.workspaceFlag)
	if err != nil {
		return err
	}
	wctx, err := generatecli.LoadWorkspaceContext(wsPath)
	if err != nil {
		return err //nolint:wrapcheck // ErrFailure already attached by generatecli
	}
	requested, skipped := wctx.LockSpecs()
	lockPath := lockfile.PathFor(wsPath, wctx.WS)
	log := logx.New(stdout, stderr)
	cat := i18n.New(i18n.Detect())
	clihelpers.DrainWarnings(log, cat, wctx.Warnings)
	for _, id := range skipped {
		// A skip is a non-reproducible degradation, not a success — use neutral
		// Info (stdout, no green check). The reproducibility warning is left to
		// gen's UnlockedLatestPlugins so it is not duplicated here.
		log.Info(cat.Msg("lock_skipped_sourceless_latest", id, id))
		// lock --check names the override in its drift error instead.
		if dir := wctx.UserOverrideDir(id); dir != "" && !opts.check {
			log.Info(cat.Msg(generatecli.UserOverrideHintKey, generatecli.UserOverrideHintArgs(wctx, id, dir)...))
		}
	}
	if opts.check {
		return checkLock(wctx, log, cat, lockPath, len(requested))
	}
	opts.minReleaseAge = wctx.WS.Lockfile.MinReleaseAge()
	existing, err := loadExistingLock(lockPath, log, cat)
	if err != nil {
		return err
	}
	lock, without, unasked, err := buildLock(ctx, requested, existing, opts, log, cat)
	if err != nil {
		return err
	}
	if saveErr := lockfile.Save(lockPath, lock); saveErr != nil {
		return clihelpers.FailureWrap(saveErr, "")
	}
	log.Success(cat.Msg("lock_wrote", lockPath, len(lock.Plugins)))
	warnUnverified(log, cat, without)
	warnUnconfirmed(log, cat, unasked)
	return nil
}

// loadExistingLock returns the current lock for reuse, with "no lock yet" as a
// nil, non-error state. `cocoon lock` owns and fully rewrites the file, so a
// malformed existing lock warns and regenerates from scratch (nil) rather than
// refusing to run over a corrupt file. One that cannot be read or that a newer
// cocoon wrote is not known to be corrupt, so it stops the command instead.
func loadExistingLock(path string, log *logx.Logger, cat *i18n.Catalog) (*lockfile.Lock, error) {
	l, malformed, err := generatecli.ReadLock(path)
	if err != nil {
		return nil, err //nolint:wrapcheck // ReadLock attaches the error class
	}
	if malformed != nil {
		log.Warn(cat.Msg("lock_ignoring_malformed", path, malformed))
	}
	return l, nil
}

func resolveWorkspace(flag string) (string, error) {
	if flag != "" {
		abs, err := filepath.Abs(flag)
		if err != nil {
			return "", clihelpers.UsageWrap(err, "err_lockcmd_resolve_workspace")
		}
		if _, statErr := os.Stat(abs); statErr != nil {
			return "", clihelpers.UsageWrap(statErr, "err_lockcmd_workspace_stat", abs)
		}
		return abs, nil
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", clihelpers.FailureWrap(err, "")
	}
	found, err := config.Discover(cwd)
	if err != nil {
		return "", clihelpers.FailureWrap(err, "err_lockcmd_discover")
	}
	if found == "" {
		return "", clihelpers.UsageErr("err_lockcmd_workspace_not_found", cwd)
	}
	return found, nil
}
