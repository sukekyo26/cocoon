package clihelpers

import (
	"github.com/spf13/cobra"

	"github.com/sukekyo26/cocoon/internal/i18n"
)

// ApplyI18nHelp installs localized help / usage templates on cmd and every
// descendant, and rewrites the cobra-managed `--help` flag usage string. Idempotent; safe to call on the root
// only since the templates inherit through cobra's parent chain — the
// recursion is defensive so future code that calls SetHelpTemplate on a
// subcommand cannot accidentally bypass localization.
func ApplyI18nHelp(cmd *cobra.Command, cat *i18n.Catalog) {
	cmd.SetHelpTemplate(cat.Msg("help_template_full"))
	cmd.SetUsageTemplate(cat.Msg("usage_template_full"))
	localizeHelpFlag(cmd, cat)
	for _, child := range cmd.Commands() {
		ApplyI18nHelp(child, cat)
	}
}

// localizeHelpFlag rewrites the cobra-managed `--help` flag usage on cmd.
// cobra adds the flag lazily during Execute; InitDefaultHelpFlag makes it
// exist at help-template time so Lookup does not return nil on a freshly
// built command.
func localizeHelpFlag(cmd *cobra.Command, cat *i18n.Catalog) {
	cmd.InitDefaultHelpFlag()
	if f := cmd.Flags().Lookup("help"); f != nil {
		f.Usage = cat.Msg("flag_global_help_usage", cmd.Name())
	}
}

// LocalizeAutoCompletion overrides the Short / Long doc on the
// cobra-managed `completion` subtree (auto-registered when
// DisableDefaultCmd is false) and swaps its cobra.NoArgs for NoArgs so a
// stray argument gets a localized error. cobra leaves `completion` without a
// Run, which prints its help before Args runs, so it gets a RunE that prints
// the help, and the hidden `help` alias the rest of the tree has. Flags are
// left as cobra made them.
func LocalizeAutoCompletion(root *cobra.Command, cat *i18n.Catalog) {
	completion, _, err := root.Find([]string{"completion"})
	if err != nil || completion == nil || completion.Name() != "completion" {
		return
	}
	completion.Short = cat.Msg("cmd_completion_short")
	completion.Long = cat.Msg("cmd_completion_long")
	completion.Args = NoArgs
	for _, shell := range completion.Commands() {
		shell.Args = NoArgs
		key := "cmd_completion_" + shell.Name()
		// Catalog.Msg falls back to the key itself when neither language
		// table has the entry; we treat that sentinel as "no translation
		// available" and leave cobra's English string in place.
		if short := cat.Msg(key + "_short"); short != key+"_short" {
			shell.Short = short
		}
		if long := cat.Msg(key + "_long"); long != key+"_long" {
			shell.Long = long
		}
	}
	completion.RunE = func(cmd *cobra.Command, _ []string) error {
		return cmd.Help()
	}
	AttachHelpAlias(completion)
}

// LocalizeAutoHelpCmd overrides the Short / Long doc on the cobra-managed
// `help` subcommand (auto-registered by InitDefaultHelpCmd) and gives it Args
// that reject a topic naming no command; cobra's own Run then never reaches
// its English "Unknown help topic" branch.
func LocalizeAutoHelpCmd(root *cobra.Command, cat *i18n.Catalog) {
	help, _, err := root.Find([]string{"help"})
	if err != nil || help == nil || help.Name() != "help" {
		return
	}
	help.Args = helpTopicArgs
	help.Short = cat.Msg("cmd_help_subcommand_short")
	help.Long = cat.Msg("cmd_help_subcommand_long", root.Name())
}
