package clihelpers

import (
	"errors"

	"github.com/sukekyo26/cocoon/internal/fsx"
)

// TargetErr turns a *fsx.TargetError from fsx.CheckFileTarget or
// fsx.CheckDirTarget into a failure that names the path and says to remove it,
// then run command. Any other error is passed through as a failure; nil stays
// nil.
func TargetErr(err error, command string) error {
	var te *fsx.TargetError
	switch {
	case err == nil:
		return nil
	case !errors.As(err, &te):
		return FailureWrap(err, "")
	case te.NotDir:
		return FailureErr("err_target_not_dir", te.Path, command)
	}
	return FailureErr("err_target_is_dir", te.Path, command)
}
