package fsx

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

// Check fails, before cocoon touches path, where t says it would fail: path
// or a directory above it cannot be reached (a broken link, a loop, a file on
// the way, a directory your user cannot enter), what is there is not of
// t.Want, or nothing is there and t.Missing is MissingFail. The error is a
// *PathError.
//
// A file cocoon reads (ThereRead, ThereOverwrite) must also be a regular file
// your user can read. Check does not ask whether your user may write:
// CheckWrite does, for a caller about to write.
func Check(path string, t Target) error {
	stat := os.Stat
	if t.There == ThereReplace || t.There == ThereKeep || t.There == ThereRemove {
		stat = os.Lstat
	}
	info, err := stat(path)
	if err == nil {
		if typeErr := checkType(path, info, t); typeErr != nil {
			return typeErr
		}
		return checkRead(path, info, t)
	}
	var e *PathError
	if !errors.As(Classify(path, t.thereOp(), err), &e) {
		return err // unreachable: Classify returns a *PathError for an error.
	}
	switch {
	case e.Kind == KindMissing && t.Missing != MissingFail:
		return nil
	case e.Kind == KindBrokenLink && e.At == path && t.replacesBrokenLink():
		return nil
	case t.Missing == MissingCreate && unresolved(e.Kind):
		e.Op = t.makeOp()
	}
	return e
}

func checkRead(path string, info fs.FileInfo, t Target) error {
	switch {
	case t.Want != WantFile || (t.There != ThereRead && t.There != ThereOverwrite):
		return nil
	case !info.Mode().IsRegular():
		return &PathError{
			Path: path, At: path, Link: "", Kind: KindNotRegular, Op: OpRead, Err: nil,
			Role: "", Flag: "", FlagPath: "", Entry: false, Command: "", NoRerun: false,
		}
	}
	return Classify(path, OpRead, syscall.Access(path, accessR))
}

// CheckWrite is Check, then where cocoon makes, replaces or removes path: the
// directory that takes or loses the entry must let your user write to it.
// Call it only where cocoon writes path.
//
// LIMIT: access(2) answers for the real uid, so a process with only
// CAP_DAC_OVERRIDE, or SELinux, can be refused too much. If that matters,
// try creating a temporary file instead.
func CheckWrite(path string, t Target) error {
	if err := Check(path, t); err != nil {
		return err
	}
	var dir string
	op := t.makeOp()
	_, err := os.Lstat(path)
	switch {
	case err == nil && t.There == ThereRemove:
		dir, op = filepath.Dir(path), OpRemove
	case err == nil && (t.There == ThereReplace || t.There == ThereOverwrite):
		dir = filepath.Dir(path)
	case err != nil && t.Missing == MissingCreate:
		dir = nearestDir(path)
	default:
		return nil
	}
	return Classify(path, op, syscall.Access(dir, accessW|accessX))
}

// replacesBrokenLink reports a file target whose broken link at the path
// itself counts as nothing there: the rename replaces the link.
func (t Target) replacesBrokenLink() bool {
	return t.Want != WantDir && t.There != ThereReplace && t.Missing == MissingCreate
}

func (t Target) thereOp() Op {
	switch t.There {
	case ThereReplace, ThereKeep:
		return t.makeOp()
	case ThereOverwrite:
		return OpOverwrite
	case ThereRemove:
		return OpRemove
	case ThereRead, ThereUse:
	}
	return OpRead
}

func (t Target) makeOp() Op {
	if t.Want == WantDir {
		return OpMkdir
	}
	return OpCreate
}

// unresolved reports the kinds that say path leads nowhere: cocoon, which
// would make it, cannot.
func unresolved(k Kind) bool {
	switch k {
	case KindMissing, KindNotDir, KindBrokenLink, KindLinkLoop, KindLinkThroughFile:
		return true
	case KindIsDir, KindNotRegular, KindUnreadable, KindUnsearchable, KindUnwritable, KindTooLong,
		KindReadOnly, KindOther, kindCount:
	}
	return false
}

func checkType(path string, info fs.FileInfo, t Target) error {
	kind := kindCount
	switch {
	case t.Want == WantFile && info.IsDir():
		kind = KindIsDir
	case t.Want == WantDir && !info.IsDir():
		kind = KindNotDir
	}
	if kind == kindCount {
		return nil
	}
	e := &PathError{
		Path: path, At: path, Link: "", Kind: kind, Op: t.thereOp(), Err: nil,
		Role: "", Flag: "", FlagPath: "", Entry: false, Command: "", NoRerun: false,
	}
	if l, err := os.Lstat(path); err == nil && isLink(l) && kind == KindNotDir {
		e.Kind, e.Link = KindLinkThroughFile, readlink(path)
	}
	return e
}
