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
	"github.com/sukekyo26/cocoon/internal/generate/dockerfile"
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
// below its target from the first start. A named volume takes the image's
// files while it is empty, so it hides only later changes (checkSkelVolume).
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

// imageSystemDirs are where the image build writes outside the home: apt
// packages, the user account and cocoon's setup (the entrypoint, PATH and login
// files, sudoers, certificates). /bin, /sbin, /lib and /lib64 lead into /usr on
// merged-usr base images. TestImageSystemDirsCoverDockerfileWrites keeps the
// generated Dockerfile's paths inside them.
// LIMIT: a plugin install that writes elsewhere (android-studio's /opt) is not
// named in its manifest, so a volume there is not checked. Add the dir here if
// one turns up.
var imageSystemDirs = []string{"/etc", "/usr", "/bin", "/sbin", "/lib", "/lib64"}

// dpkgDir is apt's record of the installed packages. A volume at, above or in
// it keeps the first image's record, so the packages a rebuilt image adds are
// on disk but unknown to apt and dpkg. /var around it also holds data dirs
// (/var/lib/docker), so only this dir and the ones above it are refused.
const dpkgDir = "/var/lib/dpkg"

// checkVolumesCoverImage refuses a [volumes] entry over what the image build
// writes: a named volume takes the image's files only while it is empty, so
// after the first start a rebuilt image no longer reaches what is below it.
// At or above the home that is the rc, the skel files and the ~/.image-sync
// snapshots (and so ~/.local); at or in a system dir, the packages and cocoon's
// setup; at, above or in /var/lib/dpkg, apt's record of the packages. Plugin
// volumes are always below the home (plugin validation), and binds are left as
// they are: they hide the image from the first start.
func checkVolumesCoverImage(ctx *generate.WorkspaceContext, entries []mountEntry) []config.FieldError {
	home := "/home/" + ctx.Username()
	var errs []config.FieldError
	for _, e := range entries {
		if e.kind != kindVolume {
			continue
		}
		if under(home, e.target) {
			errs = append(errs, *fieldError(e.loc, "err_mount_volume_covers_home", e.target))
			continue
		}
		if under(dpkgDir, e.target) || under(e.target, dpkgDir) {
			errs = append(errs, *fieldError(e.loc, "err_mount_volume_covers_dpkg", e.target))
			continue
		}
		for _, d := range imageSystemDirs {
			if under(e.target, d) {
				errs = append(errs, *fieldError(e.loc, "err_mount_volume_covers_system", e.target, d))
				break
			}
		}
	}
	return errs
}

// checkImageFiles finds image files a mount hides: a [[container.skel]] file
// at or below a bind is an error, a bind below a skel directory is one when
// the build context holds that file in the skel source, and the shell's rc
// file at or below a bind is a warning. A skel file in a named volume that is
// not refreshed from the image is a warning (checkSkelVolume).
func checkImageFiles(
	ctx *generate.WorkspaceContext, entries []mountEntry, synced map[string]struct{}, warnings *warn.Sink,
) ([]config.FieldError, error) {
	home := "/home/" + ctx.Username()
	var binds, vols []mountEntry
	for _, e := range entries {
		switch {
		case e.hidesImageFiles():
			binds = append(binds, e)
		case e.kind == kindVolume, e.kind == kindPluginVolume,
			e.kind == kindReserved && e.target != home+"/.image-sync":
			vols = append(vols, e)
		case e.kind == kindDockerSocket, e.kind == kindReserved:
		}
	}
	var errs []config.FieldError
	for i, s := range ctx.SkelEntries() {
		found, err := checkSkelEntry(ctx, home, i, s, binds)
		if err != nil {
			return nil, err
		}
		errs = append(errs, found...)
		if len(found) == 0 {
			if err := checkSkelVolume(ctx, home, i, s, vols, synced, warnings); err != nil {
				return nil, err
			}
		}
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

// checkSkelVolume warns when skel entry i seeds a file into a named volume the
// entrypoint does not refresh from the image: the volume takes it only while
// empty, so a changed file stops reaching the container after the first start.
// The deepest volume over the target decides, as the refresh of a volume skips
// the mounts below it. A volume below a skel directory, refreshed one or not
// above it, warns when the build context holds that path in the skel source.
func checkSkelVolume(
	ctx *generate.WorkspaceContext, home string, i int, s config.SkelEntry,
	vols []mountEntry, synced map[string]struct{}, warnings *warn.Sink,
) error {
	target := path.Clean(home + "/" + s.Target)
	var deepest *mountEntry
	for j, v := range vols {
		if under(target, v.target) && (deepest == nil || len(v.target) > len(deepest.target)) {
			deepest = &vols[j]
		}
	}
	if deepest != nil {
		if _, ok := synced[deepest.target]; !ok {
			warnSkelVolume(warnings, *deepest, i, "~"+strings.TrimPrefix(target, home))
			return nil
		}
	}
	if ctx.BuildContextDir == "" {
		return nil
	}
	for _, v := range vols {
		if _, ok := synced[v.target]; ok || !under(v.target, target) {
			continue
		}
		inSource, err := existsIn(ctx.BuildContextDir, s.Source, strings.TrimPrefix(v.target, target+"/"))
		if err != nil {
			return err
		}
		if inSource {
			warnSkelVolume(warnings, v, i, "~"+strings.TrimPrefix(v.target, home))
			return nil
		}
	}
	return nil
}

func warnSkelVolume(warnings *warn.Sink, v mountEntry, i int, seeded string) {
	var label warn.Ref
	switch v.kind {
	case kindPluginVolume:
		label = warn.Reason(warn.VolLabelPlugin, v.plugin)
	case kindVolume:
		label = warn.Reason(warn.VolLabelWorkspace, v.loc[1])
	default:
		label = warn.Reason(warn.VolLabelCocoon, strings.TrimPrefix(path.Base(v.target), "."))
	}
	warnings.Warn(warn.SkelInVolume, label, v.target, i, seeded)
}

// imageSyncTargets returns the container paths of the dirs the entrypoint
// refreshes from the image after each build (~/.local and the plugins'
// refresh_volumes).
func imageSyncTargets(home string, plugins map[string]*plugin.Plugin, enabled []string) map[string]struct{} {
	out := map[string]struct{}{}
	for _, d := range dockerfile.ImageSyncDirs(plugins, enabled) {
		out[home+"/"+d] = struct{}{}
	}
	return out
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
