package fsx

import (
	"path/filepath"
	"strings"

	"github.com/sukekyo26/cocoon/internal/i18n"
)

// Localize renders the error in cat's language, in up to four sentences: what
// is wrong where, what cocoon cannot do because of it (when Describe gave a
// Role), how to fix it, and what to run then.
func (e *PathError) Localize(cat *i18n.Catalog) string {
	parts := []string{cat.Msg("path_kind_"+e.Kind.String(), e.At, e.Link, e.Err)}
	if e.Role != "" {
		role := cat.Msg("path_role_" + string(e.Role))
		if e.At == e.Path {
			parts = append(parts, cat.Msg("path_so_"+e.verb(), role))
		} else {
			parts = append(parts, cat.Msg("path_so_"+e.verb()+"_at", role, e.Path))
		}
	}
	parts = append(parts, e.fix(cat)...)
	switch {
	case e.NoRerun:
	case e.Command != "":
		parts = append(parts, cat.Msg("path_then_run", e.Command))
	default:
		parts = append(parts, cat.Msg("path_then_rerun"))
	}
	return strings.Join(parts, cat.Msg("path_sep"))
}

func (e *PathError) verb() string {
	switch e.Op {
	case OpRead:
		return "read"
	case OpMkdir:
		return "make"
	case OpRemove:
		return "remove"
	case OpCreate, OpOverwrite:
	}
	return "write"
}

// fix is how to fix it. For a path passed with a flag that is not of the
// shape needed, the fix is another path; otherwise another path is one more
// way. An entry of the config file can be changed instead.
func (e *PathError) fix(cat *i18n.Catalog) []string {
	flagPath := e.FlagPath
	if flagPath == "" {
		flagPath = e.Path
	}
	flagged := e.Flag != "" && atOrBelow(e.Path, flagPath) && atOrBelow(flagPath, e.At)
	byFlag := flagged && e.wrongShape()
	var out []string
	switch {
	case byFlag:
		out = append(out, cat.Msg("path_fix_flag", e.Flag))
	case e.Kind == KindNotDir:
		out = append(out, cat.Msg("path_fix_not_dir", e.At))
	default:
		out = append(out, cat.Msg("path_fix_"+e.fixName()))
	}
	if flagged && !byFlag {
		out = append(out, cat.Msg("path_fix_or_flag", e.Flag))
	}
	if e.Entry {
		out = append(out, cat.Msg("path_fix_entry"))
	}
	return out
}

func (e *PathError) wrongShape() bool {
	switch e.Kind {
	case KindMissing, KindIsDir, KindNotRegular, KindNotDir:
		return true
	case KindBrokenLink, KindLinkLoop, KindLinkThroughFile, KindUnreadable, KindUnsearchable, KindUnwritable,
		KindTooLong, KindReadOnly, KindOther, kindCount:
	}
	return false
}

// fixName is the path_fix_* name: the three link kinds share one fix.
func (e *PathError) fixName() string {
	switch e.Kind {
	case KindBrokenLink, KindLinkLoop, KindLinkThroughFile:
		return "link"
	case KindMissing, KindIsDir, KindNotRegular, KindNotDir, KindUnreadable, KindUnsearchable, KindUnwritable,
		KindTooLong, KindReadOnly, KindOther, kindCount:
	}
	return e.Kind.String()
}

// atOrBelow reports whether p is dir or a path below it.
func atOrBelow(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
