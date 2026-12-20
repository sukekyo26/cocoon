package clihelpers

import (
	"os"

	"github.com/sukekyo26/cocoon/internal/fsx"
)

// TargetErr is a failure that says why the path in err (a *fsx.PathError)
// cannot be used as role, then to run command again. Any other error is passed
// through as a failure; nil stays nil.
func TargetErr(err error, role fsx.Role, command string) error {
	if err == nil {
		return nil
	}
	d := fsx.Description{Role: role, Flag: "", Entry: false, Command: command, NoRerun: false}
	return FailureWrap(fsx.Describe(err, d), "")
}

// Getwd is os.Getwd with a failure that says what to do: cd back when the
// current directory is gone, or why it cannot be read.
func Getwd() (string, error) {
	cwd, err := os.Getwd()
	switch {
	case err == nil:
		return cwd, nil
	case fsx.Is(err, fsx.KindMissing):
		return "", FailureErr("err_cwd_gone")
	}
	return "", FailureWrap(fsx.Classify(".", fsx.OpRead, err), "")
}
