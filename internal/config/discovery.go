package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/sukekyo26/cocoon/internal/fsx"
	"github.com/sukekyo26/cocoon/internal/i18n"
)

const dotCocoonDir = ".cocoon"

// ErrTwoConfigs marks a directory holding a config file both directly and
// under .cocoon/: cocoon cannot tell which one the user means.
var ErrTwoConfigs = errors.New("config file both in the directory and in .cocoon/")

// twoConfigsError is ErrTwoConfigs with both paths, rendered in the active
// language at the CLI boundary (i18n.Localizer).
type twoConfigsError struct{ root, dot string }

func (e *twoConfigsError) Error() string { return e.Localize(i18n.English()) }
func (e *twoConfigsError) Localize(c *i18n.Catalog) string {
	return c.Msg("err_config_root_and_dot_cocoon", e.root, e.dot)
}
func (*twoConfigsError) Unwrap() error { return ErrTwoConfigs }

// CheckSingleConfig returns an ErrTwoConfigs error when dir holds a config
// file both directly (cocoon.toml / workspace.toml) and under .cocoon/, and
// otherwise the one found first in Discover's order ("" when none).
func CheckSingleConfig(dir string) (string, error) {
	root, err := firstCandidate(dir, DefaultConfigFileName, LegacyConfigFileName)
	if err != nil {
		return "", err
	}
	dot, err := firstCandidate(dir,
		filepath.Join(dotCocoonDir, DefaultConfigFileName),
		filepath.Join(dotCocoonDir, LegacyConfigFileName))
	if err != nil {
		return "", err
	}
	if root != "" && dot != "" {
		return "", &twoConfigsError{root: root, dot: dot}
	}
	if root != "" {
		return root, nil
	}
	return dot, nil
}

// firstCandidate returns the first of rels under dir that holds a config
// file. Every place is checked, so a wrong one stops discovery even when an
// earlier place holds a good config file.
func firstCandidate(dir string, rels ...string) (string, error) {
	found := ""
	for _, rel := range rels {
		p, err := candidateAt(dir, rel)
		if err != nil {
			return "", err
		}
		if found == "" {
			found = p
		}
	}
	return found, nil
}

// Discover returns the absolute path to the closest config file reachable
// from cwd, walking parent directories until a stop boundary. cocoon.toml is
// preferred; workspace.toml is accepted as a fallback so existing projects
// keep working without a rename.
//
// Search order at each directory (closer directories still win over the
// preferred name in a parent — proximity is the primary key):
//
//  1. <dir>/cocoon.toml
//  2. <dir>/workspace.toml
//  3. <dir>/.cocoon/cocoon.toml
//  4. <dir>/.cocoon/workspace.toml
//
// A directory holding one of 1-2 and one of 3-4 is an ErrTwoConfigs error
// (CheckSingleConfig). A directory that is its parent's .cocoon (isDotCocoonDir)
// is skipped whole (no candidates, no .git marker), so from inside
// <root>/.cocoon the walk reaches <root> and sees the same files. ProjectRoot
// maps a config file found under .cocoon/ to that same <root>.
//
// Walking stops at the first of:
//
//   - a directory containing a .git directory or file (worktrees);
//   - $HOME, also written with a trailing "/" ("/home/dev/") or reached in
//     other letter case (sameDirOtherCase), so cocoon never wanders into
//     shared parents above the user;
//   - the filesystem root.
//
// When nothing is found, Discover returns "" with a nil error so callers
// can decide how to respond (typically: ask the user to run `cocoon init`).
// A non-nil error is returned for a place of 1-4 in a walked directory that
// holds something other than a regular file your user can read (candidateAt),
// even when another place holds a good config file, and for a .git marker
// that cannot be probed.
func Discover(cwd string) (string, error) {
	abs, err := filepath.Abs(cwd)
	if err != nil {
		return "", fmt.Errorf("resolve cwd: %w", err)
	}
	home, _ := os.UserHomeDir() //nolint:errcheck // empty home just disables the boundary; not fatal
	if home != "" {
		// probeDir compares it with the walk's Abs form: "/home/dev/" must match "/home/dev".
		home = filepath.Clean(home)
	}

	for dir := abs; ; {
		if !isDotCocoonDir(dir) {
			path, stop, err := probeDir(dir, home)
			if err != nil || path != "" || stop {
				return path, err
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", nil
		}
		dir = parent
	}
}

// probeDir returns dir's config file (CheckSingleConfig) and reports whether
// the walk stops at dir (a .git marker or $HOME) when none is found.
func probeDir(dir, home string) (path string, stop bool, err error) {
	p, err := CheckSingleConfig(dir)
	if err != nil || p != "" {
		return p, false, err
	}
	marker, err := hasGitMarker(dir)
	if err != nil {
		return "", false, err
	}
	return "", marker || (home != "" && (dir == home || sameDirOtherCase(dir, home))), nil
}

// ProjectRoot returns the project root for the config file at cfgPath: the
// parent of its directory when that directory is its parent's .cocoon
// (isDotCocoonDir), else its directory. gen, gen workspace, lock and the
// plugin commands all derive the root from here; cocoon.lock alone stays
// beside the config file.
func ProjectRoot(cfgPath string) string {
	dir := filepath.Dir(cfgPath)
	if isDotCocoonDir(dir) {
		return filepath.Dir(dir)
	}
	return dir
}

// isDotCocoonDir reports whether dir is its parent's .cocoon: named so, or
// the same directory spelled in other letter case.
func isDotCocoonDir(dir string) bool {
	return filepath.Base(dir) == dotCocoonDir ||
		sameDirOtherCase(dir, filepath.Join(filepath.Dir(dir), dotCocoonDir))
}

// sameDirOtherCase reports whether a and b differ only in letter case and name
// one directory, as on a file system that ignores case (the macOS default),
// where the shell keeps the spelling typed in $PWD and os.Getwd returns it. A
// failed stat answers false, the comparison as written: where os.Getwd
// returned such a spelling, both stats succeed.
func sameDirOtherCase(a, b string) bool {
	if a == b || !strings.EqualFold(a, b) {
		return false
	}
	ai, err := os.Stat(a)
	if err != nil {
		return false
	}
	bi, err := os.Stat(b)
	return err == nil && os.SameFile(ai, bi)
}

// candidateAt returns the absolute path joining dir and rel when a regular
// file your user can read is there, and "" when nothing is. Anything else (a
// directory, a broken link, a loop, a named pipe, a file your user cannot
// read) is a *fsx.PathError naming it, so discovery stops there instead of
// passing it over.
func candidateAt(dir, rel string) (string, error) {
	p := filepath.Join(dir, rel)
	err := fsx.Check(p, fsx.Target{Want: fsx.WantFile, There: fsx.ThereRead, Missing: fsx.MissingSkip})
	if err != nil {
		return "", fsx.Describe(err, fsx.Description{Role: fsx.RoleConfig, Entry: false, Command: "", NoRerun: false})
	}
	if _, err := os.Stat(p); err != nil {
		return "", nil //nolint:nilerr // Check passed: nothing is there.
	}
	return p, nil
}

// hasGitMarker reports whether dir contains a .git entry (directory or file —
// git worktrees use a regular file as the marker). Nothing there and a broken
// link are no marker; any other stat error is returned rather than masked as
// "no marker".
func hasGitMarker(dir string) (bool, error) {
	p := filepath.Join(dir, ".git")
	_, err := os.Stat(p)
	switch {
	case err == nil:
		return true, nil
	case fsx.Is(err, fsx.KindMissing, fsx.KindBrokenLink):
		return false, nil
	}
	return false, fsx.Classify(p, fsx.OpRead, err)
}
