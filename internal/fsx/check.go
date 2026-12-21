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
// What cocoon reads (ThereRead, ThereOverwrite) must also be readable: a
// regular file your user can read, or a directory your user can enter and
// read. A link ThereKeep leaves must lead somewhere (checkKeptLink). Check does
// not ask whether your user may write: CheckWrite does, for a caller about to
// write.
func Check(path string, t Target) error {
	stat := os.Stat
	if t.There == ThereReplace || t.There == ThereKeep || t.There == ThereRemove {
		stat = os.Lstat
	}
	info, err := stat(path)
	if err == nil {
		return checkThere(path, info, t)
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

// checkThere is Check for a path that is there, with info from stat.
func checkThere(path string, info fs.FileInfo, t Target) error {
	if err := checkType(path, info, t); err != nil {
		return err
	}
	if t.There == ThereKeep && isLink(info) {
		return checkKeptLink(path)
	}
	return checkRead(path, info, t)
}

func checkRead(path string, info fs.FileInfo, t Target) error {
	switch {
	case t.There != ThereRead && t.There != ThereOverwrite:
		return nil
	case info.IsDir():
		if syscall.Access(path, accessX) != nil {
			return &PathError{
				Path: path, At: path, Link: "", Kind: KindUnsearchable, Op: OpRead, Err: nil,
				Role: "", Flag: "", FlagPath: "", Entry: false, Command: "", NoRerun: false,
			}
		}
	case !info.Mode().IsRegular():
		return notRegular(path)
	}
	return Classify(path, OpRead, syscall.Access(path, accessR))
}

// checkKeptLink fails where the link at path, which cocoon keeps and docker
// follows, leads nowhere: a broken link, a loop or a link through a file. A
// target your user cannot reach passes, as docker reaches it as root.
func checkKeptLink(path string) error {
	_, err := os.Stat(path)
	if err == nil {
		return nil
	}
	e := Classify(path, OpRead, err)
	if Is(e, KindBrokenLink, KindLinkLoop, KindLinkThroughFile) {
		return e
	}
	return nil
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
	case err == nil && t.There == ThereWrite:
		return Classify(path, OpOverwrite, syscall.Access(path, accessW))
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
	return t.Want != WantDir && t.There != ThereReplace && t.There != ThereWrite && t.Missing == MissingCreate
}

func (t Target) thereOp() Op {
	switch t.There {
	case ThereReplace, ThereKeep:
		return t.makeOp()
	case ThereOverwrite, ThereWrite:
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
