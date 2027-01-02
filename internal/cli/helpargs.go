package cli

import (
	"slices"

	"github.com/spf13/cobra"
)

// helpArgsErr is the error --help would hide: with --help given, cmd's Args
// rejecting words that dropping trailing words makes valid (a misspelt
// subcommand, an extra argument). Too few words is no error: the help is what
// was asked for.
func helpArgsErr(cmd *cobra.Command) error {
	if f := cmd.Flags().Lookup("help"); f == nil || !f.Changed {
		return nil
	}
	args := cmd.Flags().Args()
	err := cmd.ValidateArgs(args)
	if err == nil {
		return nil
	}
	for n := range slices.Backward(args) {
		if cmd.ValidateArgs(args[:n]) == nil {
			return err //nolint:wrapcheck // wrapArgsAsUsage made it a usage error already.
		}
	}
	return nil
}

// checkArgsBeforeHelp makes --help print nothing when helpArgsErr fails. Run
// root through execute, which returns that error: cobra's help function
// cannot, and ExecuteC alone would end with no output and no error.
func checkArgsBeforeHelp(root *cobra.Command) {
	base := root.HelpFunc()
	root.SetHelpFunc(func(c *cobra.Command, args []string) {
		if helpArgsErr(c) != nil {
			return
		}
		base(c, args)
	})
}

// execute runs root and returns the error --help hid (checkArgsBeforeHelp).
func execute(root *cobra.Command) error {
	cmd, err := root.ExecuteC()
	if err != nil {
		return err //nolint:wrapcheck // sentinel errors from subcommands propagate verbatim for exit-code mapping.
	}
	return helpArgsErr(cmd)
}
