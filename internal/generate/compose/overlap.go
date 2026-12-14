package compose

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/plugin"
	"github.com/sukekyo26/cocoon/internal/warn"
)

// mountKind records where a runtime mount comes from; the overlap rules
// depend on it.
type mountKind int

const (
	kindWorkspace mountKind = iota
	kindReserved            // the local / cocoon volumes and the ~/.image-sync path
	kindDockerSocket
	kindPluginVolume
	kindVolume   // [volumes]
	kindMount    // [[mounts]]
	kindHomeFile // [home_files]
)

// mountEntry is one runtime mount (or reserved place) of the main service.
type mountEntry struct {
	target string // WorkspaceContext.ContainerPath of the mount target
	kind   mountKind
	loc    []string // config key; nil for reserved places and plugin volumes
	plugin string   // plugin name of a kindPluginVolume
}

func (e mountEntry) key() string { return strings.Join(e.loc, ".") }

// isVolumeLike covers the entries whose overlaps the volume merge already
// handles (merged with a warning, or refused on a reserved path).
func (e mountEntry) isVolumeLike() bool {
	return e.kind == kindReserved || e.kind == kindPluginVolume || e.kind == kindVolume
}

// hidesImageFiles reports a bind mount that covers what the image has at and
// below its target. Volumes are not: an empty one is seeded from the image.
func (e mountEntry) hidesImageFiles() bool {
	return e.kind == kindWorkspace || e.kind == kindMount || e.kind == kindHomeFile
}

// under reports whether p is base or below it, comparing whole path segments.
func under(p, base string) bool {
	return p == base || strings.HasPrefix(p, strings.TrimSuffix(base, "/")+"/")
}

func newEntry(target string, kind mountKind, loc []string, pluginName string) mountEntry {
	return mountEntry{target: target, kind: kind, loc: loc, plugin: pluginName}
}

// collectMounts lists every runtime mount of the main service in the order
// buildVolumeMounts emits them, before any volume merge.
func collectMounts(ctx *generate.WorkspaceContext, pluginVols []plugin.Volume) []mountEntry {
	out := []mountEntry{newEntry(ctx.ContainerPath(workspaceTarget(ctx)), kindWorkspace, []string{"workspace", "dir"}, "")}
	for _, p := range slices.Sorted(maps.Keys(reservedMountPaths)) {
		out = append(out, newEntry(ctx.ContainerPath(p), kindReserved, nil, ""))
	}
	if ctx.WS.Container.DockerSocketEnabled() {
		out = append(out, newEntry(dockerSocketPath, kindDockerSocket, []string{"container", "docker_socket"}, ""))
	}
	for _, pv := range pluginVols {
		out = append(out, newEntry(ctx.ContainerPath(pv.MountPath), kindPluginVolume, nil, pv.PluginName))
	}
	vols := ctx.CustomVolumes()
	for _, name := range slices.Sorted(maps.Keys(vols)) {
		out = append(out, newEntry(ctx.ContainerPath(vols[name]), kindVolume, []string{"volumes", name}, ""))
	}
	for i, m := range ctx.Mounts() {
		out = append(out, newEntry(ctx.ContainerPath(m.Target), kindMount, []string{"mounts", strconv.Itoa(i), "target"}, ""))
	}
	for i, m := range ctx.HomeFileMounts() {
		loc := []string{"home_files", "files", strconv.Itoa(i)}
		out = append(out, newEntry(ctx.ContainerPath(m.Target), kindHomeFile, loc, ""))
	}
	return out
}

// checkMountOverlaps applies the one-source-per-place rule to mounts with the
// same target: an error naming both entries, except that volume-only overlaps
// are left to the volume merge and a [[mounts]] entry replaces a plugin volume
// (whose target is returned in replaced).
func checkMountOverlaps(entries []mountEntry) (replaced map[string]struct{}, errs []config.FieldError) {
	replaced = map[string]struct{}{}
	seen := map[string]struct{}{}
	add := func(e config.FieldError) {
		k := e.Code + "\x00" + strings.Join(e.Loc, ".")
		if _, dup := seen[k]; !dup {
			seen[k] = struct{}{}
			errs = append(errs, e)
		}
	}
	for j, b := range entries {
		for _, a := range entries[:j] {
			if a.target != b.target || (a.isVolumeLike() && b.isVolumeLike()) {
				continue
			}
			if e := overlapError(a, b, replaced); e != nil {
				add(*e)
			}
		}
	}
	return replaced, errs
}

// overlapError judges one pair of mounts with the same target; a is the one
// emitted first. It returns nil when the pair is allowed (a [[mounts]] entry
// replacing a plugin volume, recorded in replaced).
func overlapError(a, b mountEntry, replaced map[string]struct{}) *config.FieldError {
	pv, other := a, b
	if b.kind == kindPluginVolume {
		pv, other = b, a
	}
	if pv.kind == kindPluginVolume {
		switch other.kind {
		case kindMount:
			replaced[pv.target] = struct{}{}
			return nil
		case kindHomeFile:
			return fieldError(other.loc, "err_mount_home_file_plugin_volume", other.target, pv.plugin)
		case kindWorkspace:
			return fieldError(other.loc, "err_mount_workspace_plugin_volume", other.target, pv.plugin)
		case kindReserved, kindDockerSocket, kindPluginVolume, kindVolume:
		}
	}
	if a.kind == kindReserved {
		return fieldError(b.loc, "err_mount_reserved", b.target)
	}
	if b.kind == kindReserved {
		return fieldError(a.loc, "err_mount_reserved", a.target)
	}
	return fieldError(b.loc, "err_mount_same_target", b.target, a.key())
}

func fieldError(loc []string, code string, args ...any) *config.FieldError {
	return &config.FieldError{Loc: loc, Code: code, Args: args, Message: ""}
}

// checkVolumesCoverHome refuses a [volumes] entry at or above the home: a named
// volume takes the image's files only while it is empty, so after the first
// start a rebuilt image no longer reaches the rc, the skel files or the
// ~/.image-sync snapshots (and so ~/.local). Plugin volumes are always below the
// home (plugin validation), and binds there are only warned about.
func checkVolumesCoverHome(ctx *generate.WorkspaceContext, entries []mountEntry) []config.FieldError {
	home := "/home/" + ctx.Username()
	var errs []config.FieldError
	for _, e := range entries {
		if e.kind == kindVolume && under(home, e.target) {
			errs = append(errs, *fieldError(e.loc, "err_mount_volume_covers_home", e.target))
		}
	}
	return errs
}

// checkImageFiles finds image files a bind mount hides: a [[container.skel]]
// file at or below a bind is an error, a bind below a skel directory is one
// when the build context holds that file in the skel source, and the shell's
// rc file at or below a bind is a warning.
func checkImageFiles(
	ctx *generate.WorkspaceContext, entries []mountEntry, warnings *warn.Sink,
) ([]config.FieldError, error) {
	var binds []mountEntry
	for _, e := range entries {
		if e.hidesImageFiles() {
			binds = append(binds, e)
		}
	}
	home := "/home/" + ctx.Username()
	var errs []config.FieldError
	for i, s := range ctx.SkelEntries() {
		found, err := checkSkelEntry(ctx, home, i, s, binds)
		if err != nil {
			return nil, err
		}
		errs = append(errs, found...)
	}
	rc := path.Clean(home + "/" + ctx.RCFilePath())
	for _, b := range binds {
		if under(rc, b.target) {
			warnings.Warn(warn.RCHidden, b.key(), "~/"+ctx.RCFilePath())
			break
		}
	}
	return errs, nil
}

// checkSkelEntry returns the errors for skel entry i against the bind mounts.
func checkSkelEntry(
	ctx *generate.WorkspaceContext, home string, i int, s config.SkelEntry, binds []mountEntry,
) ([]config.FieldError, error) {
	target := path.Clean(home + "/" + s.Target)
	var errs []config.FieldError
	for _, b := range binds {
		if under(target, b.target) {
			code := "err_mount_skel_hidden"
			if target == home+"/.npmrc" {
				code = "err_mount_skel_hidden_npmrc"
			}
			loc := []string{"container", "skel", strconv.Itoa(i), "target"}
			return append(errs, *fieldError(loc, code, "~"+strings.TrimPrefix(target, home), b.key(), b.target)), nil
		}
		if !under(b.target, target) || ctx.BuildContextDir == "" {
			continue
		}
		rel := strings.TrimPrefix(b.target, target+"/")
		inSource, err := existsIn(ctx.BuildContextDir, s.Source, rel)
		if err != nil {
			return nil, err
		}
		if inSource {
			errs = append(errs, *fieldError(b.loc, "err_mount_skel_dir_overlap", b.target, i, path.Join(s.Source, rel)))
		}
	}
	return errs, nil
}

// existsIn reports whether the build context holds rel inside the skel source
// (the Dockerfile's COPY reads it from there). A source that is a file has no
// entries below it.
// LIMIT: .dockerignore is not read, so a file it leaves out still counts as
// copied. Read it if that gives a false error.
func existsIn(buildDir, source, rel string) (bool, error) {
	_, err := os.Lstat(filepath.Join(buildDir, filepath.FromSlash(source), filepath.FromSlash(rel)))
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, syscall.ENOTDIR):
		return false, nil
	default:
		return false, fmt.Errorf("compose: read the skel source: %w", err)
	}
}
