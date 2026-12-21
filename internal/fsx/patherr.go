package fsx

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"syscall"

	"github.com/sukekyo26/cocoon/internal/i18n"
)

// Kind is why cocoon cannot use a path.
type Kind uint8

// The kinds Classify and Check tell apart; kindCount closes the list.
const (
	KindMissing Kind = iota
	KindIsDir
	KindNotRegular
	KindNotDir
	KindBrokenLink
	KindLinkLoop
	KindLinkThroughFile
	KindUnreadable
	KindUnsearchable
	KindUnwritable
	KindTooLong
	KindReadOnly
	KindOther
	kindCount
)

var kindNames = [kindCount]string{
	"missing", "is_dir", "not_regular", "not_dir", "broken_link", "link_loop", "link_through_file",
	"unreadable", "unsearchable", "unwritable", "too_long", "read_only", "other",
}

// String is the kind's name in the path_kind_* and path_fix_* keys.
func (k Kind) String() string {
	if k >= kindCount {
		return "other"
	}
	return kindNames[k]
}

// Op is what cocoon did on the path when the error came: Classify reads a
// permission error by it.
type Op uint8

// The ops.
const (
	OpRead      Op = iota // open to read, list a directory
	OpCreate              // make a file in its parent (create, rename)
	OpMkdir               // make a directory in its parent
	OpOverwrite           // write the file in place
	OpRemove              // remove an entry from its parent
)

// Want is the type cocoon needs at the path.
type Want uint8

// The types.
const (
	WantFile Want = iota
	WantDir
	WantEither
)

// IfThere is what cocoon does to the path when something is there.
type IfThere uint8

// The things cocoon does to what is there.
const (
	ThereRead      IfThere = iota // cocoon reads it: reachable and of Want
	ThereUse                      // docker uses it: reachable and of Want
	ThereReplace                  // cocoon renames over it: a link at the path itself is replaced, not followed
	ThereOverwrite                // cocoon reads it (through a link), then renames a new file over the path itself
	ThereKeep                     // cocoon leaves it as it is, a link too, which must lead somewhere
	ThereWrite                    // cocoon writes into it in place, through a link
	ThereRemove                   // cocoon removes it: a link at the path itself is removed, not followed
)

// IfMissing is what cocoon does when nothing is there.
type IfMissing uint8

// The things cocoon does when nothing is there.
const (
	MissingSkip   IfMissing = iota // fine
	MissingCreate                  // cocoon makes it
	MissingFail                    // an error
)

// Target is what Check holds a path to.
type Target struct {
	Want    Want
	There   IfThere
	Missing IfMissing
}

// Role is the phrase (path_role_<role>) naming what a path is to cocoon.
type Role string

// The roles.
const (
	RoleConfig        Role = "config"
	RoleLock          Role = "lock"
	RolePluginLayer   Role = "plugin_layer"
	RolePluginDir     Role = "plugin_dir"
	RolePluginFile    Role = "plugin_file"
	RoleGenerated     Role = "generated"
	RoleOutputDir     Role = "output_dir"
	RoleGitignore     Role = "gitignore"
	RoleSudoSecret    Role = "sudo_secret"
	RoleCerts         Role = "certs"
	RoleHomeFile      Role = "home_file"
	RoleSkelSource    Role = "skel_source"
	RoleCodeWorkspace Role = "code_workspace"
	RoleSkelSeed      Role = "skel_seed"
	RoleBinary        Role = "binary"
)

// Roles lists every Role; the tests walk it.
var Roles = []Role{
	RoleConfig, RoleLock, RolePluginLayer, RolePluginDir, RolePluginFile, RoleGenerated, RoleOutputDir,
	RoleGitignore, RoleSudoSecret, RoleCerts, RoleHomeFile, RoleSkelSource, RoleCodeWorkspace, RoleSkelSeed,
	RoleBinary,
}

// PathError is why cocoon cannot use Path: Kind at At, which is Path or a
// directory above it. Link is the link's target for the three link kinds.
// Describe sets what Path is to cocoon (Role) and how to go on.
//
// It does not unwrap to the errno: Is answers fs.ErrNotExist for KindMissing
// alone, so a broken link never reads as "nothing there", and fs.ErrPermission
// for the three permission kinds.
type PathError struct {
	Path, At, Link string
	Kind           Kind
	Op             Op
	Err            error // the errno, shown by KindOther
	Role           Role
	Flag           string // the flag that passed FlagPath, as "--output"
	FlagPath       string // the path the flag passed; "" is Path
	Entry          bool   // Path comes from a config entry
	Command        string // the command to run after the fix; "" is "the command again"
	NoRerun        bool   // a warning: no "then run" sentence
}

func (e *PathError) Error() string { return e.Localize(i18n.English()) }

// Is lets errors.Is(err, fs.ErrNotExist) hold for KindMissing only, as fs.FS
// asks, and errors.Is(err, fs.ErrPermission) for the three permission kinds.
func (e *PathError) Is(target error) bool {
	switch {
	case errors.Is(target, fs.ErrNotExist):
		return e.Kind == KindMissing
	case errors.Is(target, fs.ErrPermission):
		return e.Kind == KindUnreadable || e.Kind == KindUnsearchable || e.Kind == KindUnwritable
	}
	return false
}

// Description is what Describe sets on a *PathError.
type Description struct {
	Role    Role
	Entry   bool
	Command string
	NoRerun bool
}

// Describe returns err with d set on the *PathError in it; any other error,
// and nil, pass as they are.
func Describe(err error, d Description) error {
	var pe *PathError
	if !errors.As(err, &pe) {
		return err
	}
	c := *pe
	c.Role, c.Entry, c.Command, c.NoRerun = d.Role, d.Entry, d.Command, d.NoRerun
	return &c
}

// WithFlag sets, in place, the flag that passed flagPath on the *PathError in err.
func WithFlag(err error, flag, flagPath string) error {
	var pe *PathError
	if flag != "" && errors.As(err, &pe) {
		pe.Flag, pe.FlagPath = flag, flagPath
	}
	return err
}

// Is reports whether err is of one of kinds. A *PathError answers by its Kind.
// Any other error (an fs.FS's, or an os call's not yet classified) answers by
// its errno or sentinel alone: with no path to walk, a broken link reads as
// KindMissing and a link through a file as KindNotDir, and a permission error
// matches any of the three permission kinds.
func Is(err error, kinds ...Kind) bool {
	if err == nil {
		return false
	}
	var pe *PathError
	if errors.As(err, &pe) {
		return slices.Contains(kinds, pe.Kind)
	}
	return slices.ContainsFunc(rawKinds(err), func(k Kind) bool { return slices.Contains(kinds, k) })
}

func rawKinds(err error) []Kind {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return []Kind{KindMissing}
	case errors.Is(err, syscall.ENOTDIR):
		return []Kind{KindNotDir}
	case errors.Is(err, syscall.ELOOP):
		return []Kind{KindLinkLoop}
	case errors.Is(err, syscall.EISDIR):
		return []Kind{KindIsDir}
	case errors.Is(err, syscall.ENAMETOOLONG):
		return []Kind{KindTooLong}
	case errors.Is(err, syscall.EROFS):
		return []Kind{KindReadOnly}
	case errors.Is(err, fs.ErrPermission):
		return []Kind{KindUnreadable, KindUnsearchable, KindUnwritable}
	}
	return []Kind{KindOther}
}

// NotExist is the error an fs.FS returns for name it does not hold (fs.FS asks
// for fs.ErrNotExist); it is built here so no package outside fsx names
// fs.ErrNotExist.
func NotExist(op, name string) error {
	return &fs.PathError{Op: op, Path: name, Err: fs.ErrNotExist}
}

// Classify turns err, from op on path, into a *PathError: it reads the errno
// and walks path from the top to find what is wrong where (At), so a broken
// link, a loop or a file on the way is named instead of path. A *PathError
// passes as it is, and nil stays nil.
func Classify(path string, op Op, err error) error {
	if err == nil {
		return nil
	}
	var pe *PathError
	if errors.As(err, &pe) {
		return err
	}
	e := &PathError{
		Path: path, At: path, Link: "", Kind: KindOther, Op: op, Err: errnoOf(err),
		Role: "", Flag: "", FlagPath: "", Entry: false, Command: "", NoRerun: false,
	}
	switch {
	case errors.Is(err, fs.ErrNotExist):
		e.Kind, e.At, e.Link = walkMissing(path)
	case errors.Is(err, syscall.ENOTDIR):
		e.Kind, e.At, e.Link = walkNotDir(path)
	case errors.Is(err, syscall.ELOOP):
		e.Kind = KindLinkLoop
		e.At, e.Link = walkLoop(path)
	case errors.Is(err, syscall.EISDIR):
		e.Kind = KindIsDir
	case errors.Is(err, syscall.ENAMETOOLONG):
		e.Kind = KindTooLong
	case errors.Is(err, syscall.EROFS):
		e.Kind, e.At = KindReadOnly, nearestDir(path)
	case errors.Is(err, fs.ErrPermission):
		e.Kind, e.At = walkPermission(path, op)
	}
	return e
}

// errnoOf drops the *fs.PathError (or *os.LinkError, *os.SyscallError) around
// the errno: the message names the path itself.
func errnoOf(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	var le *os.LinkError
	if errors.As(err, &le) {
		return le.Err
	}
	var se *os.SyscallError
	if errors.As(err, &se) {
		return se.Err
	}
	return err
}

// prefixes returns path and every directory above it, from the top down.
func prefixes(path string) []string {
	var out []string
	for p := filepath.Clean(path); ; {
		out = append(out, p)
		parent := filepath.Dir(p)
		if parent == p || parent == "." {
			break
		}
		p = parent
	}
	slices.Reverse(out)
	return out
}

func isLink(info fs.FileInfo) bool { return info.Mode()&fs.ModeSymlink != 0 }

func readlink(p string) string {
	l, err := os.Readlink(p)
	if err != nil {
		return ""
	}
	return l
}

// walkMissing reads ENOENT: the first link from the top whose target is not
// there is a broken link; else path itself is missing.
func walkMissing(path string) (kind Kind, at, link string) {
	for _, p := range prefixes(path) {
		info, err := os.Lstat(p)
		if err != nil {
			break
		}
		if isLink(info) {
			if _, err := os.Stat(p); errors.Is(err, fs.ErrNotExist) {
				return KindBrokenLink, p, readlink(p)
			}
		}
	}
	return KindMissing, path, ""
}

// walkNotDir reads ENOTDIR: the first entry from the top that is a file where a
// directory is needed, or a link to one or through one.
func walkNotDir(path string) (kind Kind, at, link string) {
	all := prefixes(path)
	for i, p := range all {
		info, err := os.Lstat(p)
		if err != nil {
			break
		}
		last := i == len(all)-1
		if isLink(info) {
			if t, err := os.Stat(p); (err == nil && !t.IsDir()) || errors.Is(err, syscall.ENOTDIR) {
				return KindLinkThroughFile, p, readlink(p)
			}
			continue
		}
		if !info.IsDir() && !last {
			return KindNotDir, p, ""
		}
	}
	return KindNotDir, path, ""
}

// walkLoop reads ELOOP: the first entry from the top that stat cannot resolve.
func walkLoop(path string) (at, link string) {
	for _, p := range prefixes(path) {
		if _, err := os.Stat(p); errors.Is(err, syscall.ELOOP) {
			return p, readlink(p)
		}
	}
	return path, readlink(path)
}

// walkPermission reads EACCES and EPERM: the first directory from the top your
// user cannot enter, also past a link; else, by op, path cannot be read, its
// directory cannot be written to, or path cannot be written.
func walkPermission(path string, op Op) (Kind, string) {
	if dir, ok := firstUnsearchable(path, maxLinks, false); ok {
		return KindUnsearchable, dir
	}
	switch op {
	case OpCreate, OpMkdir, OpRemove:
		return KindUnwritable, nearestDir(path)
	case OpOverwrite:
		return KindUnwritable, path
	case OpRead:
	}
	return KindUnreadable, path
}

// The modes of access(2), which package syscall does not name.
const (
	accessX = 0x1
	accessW = 0x2
	accessR = 0x4
)

// maxLinks bounds the links firstUnsearchable follows, as the kernel bounds a
// lookup (ELOOP); a loop gives up instead of recursing forever.
const maxLinks = 40

// firstUnsearchable returns the first directory from the top that your user
// cannot enter on the way to path: a directory above path, or one on the way
// to the target of a link above path or at path itself. through also asks for
// path itself, as the lookup goes on past it (a link's target on the way).
func firstUnsearchable(path string, links int, through bool) (string, bool) {
	all := prefixes(path)
	for i, p := range all {
		on := through || i < len(all)-1 // the lookup goes on past p
		info, err := os.Lstat(p)
		if err != nil {
			return "", false
		}
		if isLink(info) {
			if links == 0 || syscall.Access(p, accessX) == nil {
				continue
			}
			target := readlink(p)
			if !filepath.IsAbs(target) {
				target = filepath.Join(filepath.Dir(p), target)
			}
			if dir, ok := firstUnsearchable(target, links-1, on); ok {
				return dir, true
			}
			continue
		}
		if on && syscall.Access(p, accessX) != nil {
			return p, true
		}
	}
	return "", false
}

// nearestDir is the nearest directory above path that exists: where cocoon
// makes path.
func nearestDir(path string) string {
	for p := filepath.Dir(filepath.Clean(path)); ; p = filepath.Dir(p) {
		if _, err := os.Lstat(p); err == nil || p == filepath.Dir(p) || p == "." {
			return p
		}
	}
}
