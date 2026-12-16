package clihelpers

import (
	"path/filepath"
	"strings"

	"github.com/sukekyo26/cocoon/internal/generate/shellx"
)

// DisplayPath returns a cwd-relative form when the result stays inside cwd,
// and p unchanged otherwise (or when cwd is "", i.e. unknown).
func DisplayPath(cwd, p string) string {
	if cwd == "" {
		return p
	}
	rel, err := filepath.Rel(cwd, p)
	if err != nil || strings.HasPrefix(rel, "..") {
		return p
	}
	return rel
}

// CommandPath returns the absolute path p as a word the user can paste into a
// POSIX shell at cwd: DisplayPath's form, with "./" before a relative one (the
// shell looks a bare "manage.sh" up in PATH), quoted when the shell needs it.
func CommandPath(cwd, p string) string {
	shown := DisplayPath(cwd, p)
	if !filepath.IsAbs(shown) {
		shown = "./" + shown
	}
	return shellx.ShellQuote(shown)
}
