package fsx

import (
	"errors"
	"io/fs"
	"os"
)

// Check fails, before cocoon touches path, where t says it would fail: path
// or a directory above it cannot be reached (a broken link, a loop, a file on
// the way, a directory your user cannot enter), what is there is not of
// t.Want, or nothing is there and t.Missing is MissingFail. The error is a
// *PathError.
//
// It looks at shapes only: it does not ask whether your user may read or
// write what is there.
func Check(path string, t Target) error {
	stat := os.Stat
	if t.There == ThereReplace {
		stat = os.Lstat
	}
	info, err := stat(path)
	if err == nil {
		return checkType(path, info, t)
	}
	var e *PathError
	if !errors.As(Classify(path, t.thereOp(), err), &e) {
		return err // unreachable: Classify returns a *PathError for an error.
	}
	switch {
	case e.Kind == KindMissing && t.Missing != MissingFail:
		return nil
	// LIMIT: a link at the path through a file passes as a broken one does, and
	// the write fails later. Refuse it here once callers check before writing.
	case (e.Kind == KindBrokenLink || e.Kind == KindLinkThroughFile) && e.At == path && t.writesThroughLink():
		return nil
	case t.Missing == MissingCreate && unresolved(e.Kind):
		e.Op = t.makeOp()
	}
	return e
}

// writesThroughLink reports a file target whose broken link at the path
// itself counts as nothing there: cocoon follows the link and makes the file
// at its far end.
func (t Target) writesThroughLink() bool {
	return t.Want != WantDir && t.There != ThereReplace && t.Missing == MissingCreate
}

func (t Target) thereOp() Op {
	switch t.There {
	case ThereReplace:
		return t.makeOp()
	case ThereOverwrite:
		return OpOverwrite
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
		Role: "", Flag: "", Entry: false, Command: "", NoRerun: false,
	}
	if l, err := os.Lstat(path); err == nil && isLink(l) && kind == KindNotDir {
		e.Kind, e.Link = KindLinkThroughFile, readlink(path)
	}
	return e
}
