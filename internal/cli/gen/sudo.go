package gencli

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/fsx"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/i18n"
	"github.com/sukekyo26/cocoon/internal/logx"
	"github.com/sukekyo26/cocoon/internal/sudopass"
)

// warnUnusableSudoPassword says early what `manage.sh prepare` would stop the
// start for. Inside a container HOME is not the host's, so it says nothing.
func warnUnusableSudoPassword(ctx *generate.WorkspaceContext, log *logx.Logger, cat *i18n.Catalog) {
	if !ctx.PasswordSudoEnabled() || generate.InContainer() {
		return
	}
	path, err := sudopass.Path()
	if err != nil {
		return // no HOME: the start stops on it and names it.
	}
	err = sudopass.Check(path)
	switch {
	case err == nil:
	case fsx.Is(err, fsx.KindMissing):
		log.Warn(cat.Msg("gen_password_sudo_missing", path))
	case errors.Is(err, sudopass.ErrNotHash):
		log.Warn(cat.Msg("gen_password_sudo_not_hash", path))
	default:
		d := fsx.Description{Role: "", Entry: false, Command: "", NoRerun: true}
		log.Warn(cat.Msg("gen_password_sudo_unusable", fsx.Describe(err, d)))
	}
}

// hostBind is a bind mount in the generated compose file and the setting it
// comes from.
type hostBind struct {
	loc    []string
	source string
}

// checkSudoPasswordHidden fails when password sudo is on and a bind mount shows
// a container the password file: code there could put in the hash of a password
// it knows. The entrypoint refuses the password too, from the mounts it really
// has; this names the setting before anything starts. Inside a container the
// host's paths are not to be seen, so only the entrypoint checks.
func checkSudoPasswordHidden(ctx *generate.WorkspaceContext, outDir string) error {
	if !ctx.PasswordSudoEnabled() || generate.InContainer() {
		return nil
	}
	path, err := sudopass.Path()
	if err != nil {
		return clihelpers.FailureWrap(err, "")
	}
	home := strings.TrimSuffix(path, string(filepath.Separator)+filepath.FromSlash(sudopass.RelPath))
	var errs []config.FieldError
	for _, b := range hostBinds(ctx) {
		source := hostSource(b.source, home, filepath.Join(outDir, ".devcontainer"))
		if sudopass.VisibleThrough(source, path) {
			errs = append(errs, config.FieldError{Loc: b.loc, Code: "err_sudo_password_visible", Args: []any{source, path}})
		}
	}
	if len(errs) == 0 {
		return nil
	}
	return clihelpers.FailureWrap(&config.ValidationError{Path: ctx.ConfigPath, Errors: errs}, "")
}

func hostBinds(ctx *generate.WorkspaceContext) []hostBind {
	binds := []hostBind{{loc: []string{"workspace", "mount_root"}, source: ctx.WS.Workspace.HostMountPath()}}
	for i, m := range ctx.Mounts() {
		binds = append(binds, hostBind{loc: []string{"mounts", strconv.Itoa(i), "source"}, source: m.Source})
	}
	for i, rel := range ctx.HomeFilesEntries() {
		binds = append(binds, hostBind{loc: []string{"home_files", "files", strconv.Itoa(i)}, source: "~/" + rel})
	}
	for _, name := range ctx.SidecarNames() {
		for i, m := range ctx.Sidecars()[name].Mounts {
			loc := []string{"services", name, "mounts", strconv.Itoa(i), "source"}
			binds = append(binds, hostBind{loc: loc, source: m.Source})
		}
	}
	return binds
}

// hostSource is the path docker compose binds for source: ~ and variables
// expanded, a relative path taken from composeDir.
// LIMIT: a ${NAME:-default} reads as ${NAME}. The entrypoint still refuses the
// password then; expand defaults here if that comes up.
func hostSource(source, home, composeDir string) string {
	source = os.Expand(source, func(name string) string {
		if name == "$" {
			return "$"
		}
		if i := strings.IndexAny(name, ":-?+"); i >= 0 {
			name = name[:i]
		}
		return os.Getenv(name)
	})
	if source == "~" || strings.HasPrefix(source, "~/") {
		source = home + source[1:]
	}
	if !filepath.IsAbs(source) {
		source = filepath.Join(composeDir, source)
	}
	return filepath.Clean(source)
}
