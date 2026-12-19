package clihelpers

import (
	"strconv"
	"strings"

	"github.com/spf13/cobra"
)

// NoArgs is cobra.NoArgs with a localized usage error. Under a command with
// visible subcommands the first argument is reported as an unknown
// subcommand; elsewhere every argument is reported as extra.
func NoArgs(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return nil
	}
	if cmd.HasAvailableSubCommands() {
		return UsageErr("err_cli_unknown_subcommand", cmd.CommandPath(), args[0])
	}
	return argsNoneErr(cmd.CommandPath(), args)
}

func argsNoneErr(path string, extra []string) error {
	quoted := make([]string, len(extra))
	for i, a := range extra {
		quoted[i] = strconv.Quote(a)
	}
	return UsageErr("err_cli_args_none", path, strings.Join(quoted, ", "))
}

// helpTopicArgs is the Args of cobra's help command: every argument must name
// a command under the root, so a misspelt topic is a usage error instead of
// the help of whatever command the known prefix reaches. Words after a
// command with no subcommands are reported as extra arguments of
// `<root> help <that command>`, as NoArgs reports them.
func helpTopicArgs(cmd *cobra.Command, args []string) error {
	found, rest, err := cmd.Root().Find(args)
	if err != nil {
		return UsageWrap(err, "")
	}
	if len(rest) == 0 {
		return nil
	}
	if found.HasAvailableSubCommands() {
		return UsageErr("err_cli_unknown_subcommand", found.CommandPath(), rest[0])
	}
	topic := strings.TrimPrefix(found.CommandPath(), cmd.Root().CommandPath())
	return argsNoneErr(cmd.CommandPath()+topic, rest)
}

// ExactArgs is cobra.ExactArgs with a localized usage error that names the
// expected count and the command's usage line.
func ExactArgs(n int) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) == n {
			return nil
		}
		return UsageErr("err_cli_args_count", cmd.CommandPath(), n, len(args), cmd.UseLine())
	}
}
