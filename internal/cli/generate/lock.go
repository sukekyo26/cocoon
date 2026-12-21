package generatecli

import (
	"errors"
	"path/filepath"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/fsx"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/lockfile"
	"github.com/sukekyo26/cocoon/internal/plugin"
)

// ReadLock reads cocoon.lock at lockPath for every command that uses it; l is
// nil when the file is absent. err is for a lock no command may go past or
// replace: a failure, for a file that cannot be read and for one written by a
// newer cocoon (the message asks for an upgrade). malformed is why the content of
// any other lock is refused, left to the caller to stop on or regenerate.
func ReadLock(lockPath string) (l *lockfile.Lock, malformed, err error) {
	l, loadErr := lockfile.Load(lockPath)
	var pathErr *fsx.PathError
	switch {
	case loadErr == nil:
		return l, nil, nil
	case fsx.Is(loadErr, fsx.KindMissing, fsx.KindBrokenLink):
		return nil, nil, nil
	case errors.As(loadErr, &pathErr):
		return nil, nil, clihelpers.FailureWrap(loadErr, "")
	case errors.Is(loadErr, lockfile.ErrUnsupportedVersion):
		return nil, nil, clihelpers.FailureErr("err_lock_newer_version", lockPath, loadErr)
	default:
		return nil, loadErr, nil //nolint:wrapcheck // the caller puts it in its own message
	}
}

// LoadLock reads cocoon.lock at lockPath into ctx.Lock (see ReadLock), leaving
// it nil when the file is absent. A malformed lock is a failure (re-running
// cocoon lock regenerates it). cocoon gen, gen --locked and lock --check all load
// through here so they report a broken lock alike.
func LoadLock(ctx *generate.WorkspaceContext, lockPath string) error {
	l, malformed, err := ReadLock(lockPath)
	if err != nil {
		return err
	}
	if malformed != nil {
		return clihelpers.FailureErr("err_lockcmd_malformed_check", lockPath, malformed)
	}
	ctx.Lock = l
	return nil
}

// CheckLock returns an out-of-date error (exit code 3) for the first way ctx.Lock does not match the
// config file (generate.WorkspaceContext.LockDrift), or nil when it matches.
// When the drift is about a user-layer plugin, a second line names it.
func CheckLock(ctx *generate.WorkspaceContext, lockPath string) error {
	d := ctx.LockDrift(lockPath)
	switch {
	case d == nil:
		return nil
	case d.UserOverride != "":
		return clihelpers.OutOfDateErr("err_lock_drift_user_override",
			clihelpers.L(d.Code, d.Args...),
			clihelpers.L(UserOverrideHintKey, UserOverrideHintArgs(ctx, filepath.Base(d.UserOverride), d.UserOverride)...))
	default:
		return clihelpers.OutOfDateErr(d.Code, d.Args...)
	}
}

// UserOverrideHintKey is the message naming a user-layer plugin that can make
// cocoon.lock differ by machine; UserOverrideHintArgs fills it.
const UserOverrideHintKey = "lock_user_override_hint"

// UserOverrideHintArgs returns the plugin id, its user-layer directory and the
// project-layer directory to move it to, for UserOverrideHintKey.
func UserOverrideHintArgs(ctx *generate.WorkspaceContext, id, dir string) []any {
	return []any{id, dir, filepath.Join(plugin.ProjectPluginsDir(ctx.ConfigPath), id)}
}
