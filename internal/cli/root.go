package cli

import (
	"context"
	"io"
	"os"
	"time"

	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	gencli "github.com/sukekyo26/cocoon/internal/cli/gen"
	initcli "github.com/sukekyo26/cocoon/internal/cli/init"
	lockcli "github.com/sukekyo26/cocoon/internal/cli/lock"
	plugincli "github.com/sukekyo26/cocoon/internal/cli/plugin"
	selfupdatecli "github.com/sukekyo26/cocoon/internal/cli/selfupdate"
	sudopasswordcli "github.com/sukekyo26/cocoon/internal/cli/sudopassword"
	"github.com/sukekyo26/cocoon/internal/i18n"
	"github.com/sukekyo26/cocoon/internal/logx"
	"github.com/sukekyo26/cocoon/internal/updatecheck"
)

// updateCheckTimeout caps the network call in PersistentPreRun so an
// unreachable GitHub does not stall every invocation for release.DefaultTimeout (30s).
const updateCheckTimeout = 2 * time.Second

// newRootCommand builds a fresh tree per call so concurrent uses (parallel
// tests) are safe.
func newRootCommand(version string, stdout, stderr io.Writer) *cobra.Command {
	cat := i18n.New(i18n.Detect())
	var showVersion bool
	root := &cobra.Command{
		Use:           "cocoon",
		Short:         cat.Msg("cmd_root_short"),
		Long:          cat.Msg("cmd_root_long"),
		Args:          clihelpers.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRun: func(cmd *cobra.Command, _ []string) {
			maybeNotifyUpdate(cmd, version, stderr)
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			if showVersion {
				return writeVersion(stdout, version)
			}
			return cmd.Help()
		},
	}
	// Our own flag rather than cobra's Version: cobra prints the version
	// before it checks the args, so `cocoon --version nope` would exit 0.
	root.Flags().BoolVarP(&showVersion, "version", "v", false, cat.Msg("flag_global_version_usage", root.Name()))
	root.SetOut(stdout)
	root.SetErr(stderr)
	// Every subcommand inherits this through cobra's parent lookup, so a flag
	// parse error anywhere in the tree exits 2.
	root.SetFlagErrorFunc(clihelpers.FlagError)
	root.AddCommand(
		initcli.NewCommand(stdout, stderr),
		gencli.NewCommand(stdout, stderr),
		lockcli.NewCommand(stdout, stderr),
		selfupdatecli.NewCommand(stdout, stderr),
		plugincli.NewCommand(stdout, stderr),
		sudopasswordcli.NewCommand(stdout, stderr),
		newVersionSubcommand(version, stdout, cat),
	)
	// Eagerly materialize cobra's auto-registered `completion` and `help`
	// subtrees so ApplyI18nHelp can recurse through them. Cobra normally
	// registers both lazily during Execute(); without these calls,
	// localization would race the lazy add and leave them in cobra's
	// English defaults.
	root.InitDefaultCompletionCmd()
	root.InitDefaultHelpCmd()
	// After the completion subtree exists, so its shells get the alias too.
	addLeafHelpAlias(root)
	// Before wrapArgsAsUsage: it replaces the completion subtree's Args.
	clihelpers.LocalizeAutoCompletion(root, cat)
	wrapArgsAsUsage(root)
	clihelpers.ApplyI18nHelp(root, cat)
	clihelpers.LocalizeAutoHelpCmd(root, cat)
	checkArgsBeforeHelp(root)
	return root
}

// wrapArgsAsUsage classifies every positional-argument check failure as
// ErrUsage: cobra returns Args errors as-is, with no hook like
// SetFlagErrorFunc. Call it after the completion and help commands exist so
// they are wrapped too; the hidden __complete command that cobra adds inside
// Execute stays unwrapped.
func wrapArgsAsUsage(c *cobra.Command) {
	if check := c.Args; check != nil {
		c.Args = func(cmd *cobra.Command, args []string) error {
			if err := check(cmd, args); err != nil {
				return clihelpers.UsageWrap(err, "")
			}
			return nil
		}
	}
	for _, child := range c.Commands() {
		wrapArgsAsUsage(child)
	}
}

// addLeafHelpAlias is a catch-all pass that decorates every leaf command
// with a hidden `help` subcommand, in case a future addition forgets to
// call AttachHelpAlias itself.
func addLeafHelpAlias(c *cobra.Command) {
	for _, child := range c.Commands() {
		if child.Name() == "help" || child.Hidden {
			continue
		}
		if child.HasSubCommands() {
			addLeafHelpAlias(child)
			continue
		}
		clihelpers.AttachHelpAlias(child)
	}
}

// maybeNotifyUpdate is silent on failure so the notifier never interferes
// with the user's invocation. currentVersion is the same string passed to
// newRootCommand so the notice matches the running binary in embedded /
// test contexts where a custom version is injected.
func maybeNotifyUpdate(cmd *cobra.Command, currentVersion string, stderr io.Writer) {
	if shouldSkipUpdateCheck(cmd, stderr) {
		return
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), updateCheckTimeout)
	defer cancel()
	notice := updatecheck.Check(ctx, currentVersion, updatecheck.Options{
		Now:        nil,
		CacheDir:   "",
		HTTPClient: nil,
	})
	if notice == nil {
		return
	}
	logx.New(io.Discard, stderr).Notice(notice.Format())
}

func shouldSkipUpdateCheck(cmd *cobra.Command, stderr io.Writer) bool {
	if os.Getenv("COCOON_NO_UPDATE_CHECK") == "1" {
		return true
	}
	switch cmd.Name() {
	case "version", "self-update", "help":
		return true
	}
	// `cocoon --version` runs the root command, so the switch above misses it.
	if vf := cmd.Flags().Lookup("version"); vf != nil && vf.Changed {
		return true
	}
	// Skip when stderr is not a tty (pipe / file / CI log / Buffer) so the
	// notice does not become noise.
	f, ok := stderr.(*os.File)
	if !ok {
		return true
	}
	return !isatty.IsTerminal(f.Fd())
}

// newVersionSubcommand handles the positional `cocoon version` form; the
// root's `--version` / `-v` flag prints the same through writeVersion.
func newVersionSubcommand(version string, stdout io.Writer, cat *i18n.Catalog) *cobra.Command {
	return &cobra.Command{
		Use:           "version",
		Short:         cat.Msg("cmd_version_short"),
		Args:          clihelpers.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(_ *cobra.Command, _ []string) error {
			return writeVersion(stdout, version)
		},
	}
}

func writeVersion(stdout io.Writer, version string) error {
	_, err := io.WriteString(stdout, version+"\n")
	return err //nolint:wrapcheck // top-level write error is already descriptive
}
