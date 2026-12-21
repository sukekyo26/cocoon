package clihelpers

import (
	"errors"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// FlagError is the root's FlagErrorFunc. It turns pflag's parse errors into
// usage errors told in cocoon's words, built from the fields of pflag's error
// types rather than from pflag's English text. An error of any other type is
// passed through as a usage error, as before.
func FlagError(cmd *cobra.Command, err error) error {
	path := cmd.CommandPath()
	var (
		notExist   *pflag.NotExistError
		needsValue *pflag.ValueRequiredError
		invalid    *pflag.InvalidValueError
		syntax     *pflag.InvalidSyntaxError
	)
	switch {
	case errors.As(err, &notExist):
		return unknownFlagErr(path, notExist)
	case errors.As(err, &needsValue):
		return UsageErr("err_cli_flag_needs_value", path, "--"+needsValue.GetFlag().Name)
	case errors.As(err, &invalid):
		name := "--" + invalid.GetFlag().Name
		if invalid.GetFlag().Value.Type() == "bool" {
			return UsageErr("err_cli_flag_bool_value", path, name, invalid.GetValue())
		}
		return UsageWrap(invalid.Unwrap(), "err_cli_flag_invalid_value", path, name, invalid.GetValue())
	case errors.As(err, &syntax):
		return UsageErr("err_cli_flag_bad_syntax", path, syntax.GetSpecifiedFlag())
	default:
		return UsageWrap(err, "")
	}
}

// unknownFlagErr names an unknown flag as typed. pflag keeps only the
// shorthands from the unknown letter on (-help stops at e and keeps "elp"), so
// a longer rest is shown with a hint that one dash takes one-letter flags,
// unless it is the letter's own value (-c=true).
func unknownFlagErr(path string, err *pflag.NotExistError) error {
	rest := err.GetSpecifiedShortnames()
	switch {
	case rest == "":
		return UsageErr("err_cli_flag_unknown", path, "--"+err.GetSpecifiedName())
	case len(rest) > 1 && rest[1] != '=':
		return UsageErr("err_cli_flag_unknown_in_group", path, "-"+err.GetSpecifiedName(), "-"+rest)
	default:
		return UsageErr("err_cli_flag_unknown", path, "-"+err.GetSpecifiedName())
	}
}
