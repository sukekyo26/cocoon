package generatecli

import (
	"errors"
	"io/fs"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/lockfile"
)

// LoadLock reads cocoon.lock at lockPath into ctx.Lock, leaving it nil when the
// file is absent. A lock that cannot be parsed or validated is a usage error
// (re-running cocoon lock regenerates it), except one written by a newer cocoon,
// which asks for an upgrade instead; a file that cannot be read is a failure.
// cocoon gen, gen --locked and lock --check all load through here so
// they report a broken lock alike.
func LoadLock(ctx *generate.WorkspaceContext, lockPath string) error {
	l, err := lockfile.Load(lockPath)
	var pathErr *fs.PathError
	switch {
	case err == nil:
		ctx.Lock = l
		return nil
	case lockfile.IsNotExist(err):
		ctx.Lock = nil
		return nil
	case errors.As(err, &pathErr):
		return clihelpers.FailureWrap(err, "")
	case errors.Is(err, lockfile.ErrUnsupportedVersion):
		return clihelpers.UsageErr("err_lock_newer_version", lockPath, err)
	default:
		return clihelpers.UsageErr("err_lockcmd_malformed_check", lockPath, err)
	}
}

// CheckLock returns a usage error for the first way ctx.Lock does not match the
// config file (generate.WorkspaceContext.LockDrift), or nil when it matches.
func CheckLock(ctx *generate.WorkspaceContext, lockPath string) error {
	if d := ctx.LockDrift(lockPath); d != nil {
		return clihelpers.UsageErr(d.Code, d.Args...)
	}
	return nil
}
