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
	target   string // WorkspaceContext.ContainerPath of the mount target
	kind     mountKind
	loc      []string // config key; nil for reserved places and plugin volumes
	plugin   string   // plugin name of a kindPluginVolume
	pluginID string   // plugin id of a kindPluginVolume, as [plugins].enable names it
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
	return mountEntry{target: target, kind: kind, loc: loc, plugin: pluginName, pluginID: ""}
}

// collectMounts lists every runtime mount of the main service in the order
// buildVolumeMounts emits them, before any volume merge: the plugin volumes
// are still in enable order (mergeVolumes sorts them).
func collectMounts(ctx *generate.WorkspaceContext, pluginVols []plugin.Volume) []mountEntry {
	out := []mountEntry{newEntry(ctx.ContainerPath(workspaceTarget(ctx)), kindWorkspace, []string{"workspace", "dir"}, "")}
	for _, p := range slices.Sorted(maps.Keys(reservedMountPaths)) {
		out = append(out, newEntry(ctx.ContainerPath(p), kindReserved, nil, ""))
	}
	if ctx.WS.Container.DockerSocketEnabled() {
		out = append(out, newEntry(dockerSocketPath, kindDockerSocket, []string{"container", "docker_socket"}, ""))
	}
	for _, pv := range pluginVols {
		e := newEntry(ctx.ContainerPath(pv.MountPath), kindPluginVolume, nil, pv.PluginName)
		e.pluginID = pv.PluginID
		out = append(out, e)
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

// CheckMounts refuses the mount places the config alone decides: a [volumes]
// value inside a volume of cocoon's (~/.local, ~/.cocoon) or of an enabled
// plugin, at or inside ~/.image-sync, at a reserved place, or at the shell's
// rc file (a volume cannot sit on a file), and two mounts with one target
// (checkMountOverlaps). A [volumes] value at a plugin volume is left to the
// volume merge, whose errors (a plugin volume at a reserved place, two volumes
// with one key or Docker name; planVolumes) it returns too, and a mount below a
// [home_files] file (checkUnderHomeFiles), and a [home_files] entry inside
// ~/.cocoon, in any letter case (checkHomeFilesInCocoonDir). Every command that
// loads a workspace calls it (cli/generate LoadContext), so they stop on the
// same values.
func CheckMounts(ctx *generate.WorkspaceContext) error {
	home := "/home/" + ctx.Username()
	rc := path.Clean(home + "/" + ctx.RCFilePath())
	pluginVols := plugin.GetVolumes(ctx.EnabledPlugins(), ctx.Plugins)
	entries := collectMounts(ctx, pluginVols)
	var errs []config.FieldError
	for _, v := range entries {
		if v.kind != kindVolume {
			continue
		}
		written := ctx.CustomVolumes()[v.loc[1]]
		if e := volumePlaceError(v, written, home, rc, entries); e != nil {
			errs = append(errs, *e)
		}
	}
	errs = append(errs, checkMountOverlaps(entries)...)
	errs = append(errs, checkUnderHomeFiles(entries)...)
	errs = append(errs, checkHomeFilesInCocoonDir(entries, home)...)
	// Generate warns about merged volumes; a nil sink keeps gen from warning twice.
	_, volErrs := planVolumes(ctx, pluginVols, entries, nil)
	errs = append(errs, volErrs...)
	if len(errs) > 0 {
		return &config.ValidationError{Path: ctx.ConfigPath, Errors: errs}
	}
	return nil
}

// volumePlaceError returns the first rule [volumes] entry v breaks, or nil.
func volumePlaceError(v mountEntry, written, home, rc string, entries []mountEntry) *config.FieldError {
	if v.target == rc {
		return fieldError(v.loc, "err_volume_rc_file", written, "~"+strings.TrimPrefix(rc, home))
	}
	imageSync := home + "/.image-sync"
	for _, e := range entries {
		if e.kind == kindReserved && (v.target == e.target || e.target == imageSync && under(v.target, imageSync)) {
			return fieldError(v.loc, "err_mount_reserved", written)
		}
	}
	holder := innermostHolder(v, entries)
	if holder == nil {
		return nil
	}
	place := "~" + strings.TrimPrefix(holder.target, home)
	switch holder.kind {
	case kindReserved:
		return fieldError(v.loc, "err_volume_inside_cocoon_volume", written, place)
	case kindPluginVolume:
		return fieldError(v.loc, "err_volume_inside_plugin_volume", written, place, holder.pluginID)
	case kindWorkspace, kindDockerSocket, kindVolume, kindMount, kindHomeFile:
	}
	return nil
}

// innermostHolder returns the deepest mount v is strictly inside, other
// [volumes] entries left out, or nil. It decides whether v is inside a volume:
// a bind there (the workspace, [[mounts]], [home_files]) carries v. A
// [[mounts]] entry at a plugin volume's path replaces that volume, so at one
// depth the bind wins.
func innermostHolder(v mountEntry, entries []mountEntry) *mountEntry {
	var holder *mountEntry
	for i, e := range entries {
		if e.kind == kindVolume || e.kind == kindDockerSocket || v.target == e.target || !under(v.target, e.target) {
			continue
		}
		if holder == nil || len(e.target) > len(holder.target) ||
			len(e.target) == len(holder.target) && e.hidesImageFiles() {
			holder = &entries[i]
		}
	}
	return holder
}

// checkMountOverlaps applies the one-source-per-place rule to mounts with the
// same target: an error naming both entries, except that volume-only overlaps
// are left to the volume merge and a [[mounts]] entry replaces a plugin volume
// (replacedPluginVolumes).
func checkMountOverlaps(entries []mountEntry) []config.FieldError {
	var errs []config.FieldError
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
			if e := overlapError(a, b); e != nil {
				add(*e)
			}
		}
	}
	return errs
}

// checkUnderHomeFiles refuses a mount below a [home_files] entry: the entry is
// a single file, so Docker cannot mount anything inside it. Each mount below
// one gets a single error naming the outermost. The workspace's goes on the
// [home_files] entry, as [workspace].dir may be left to its default.
func checkUnderHomeFiles(entries []mountEntry) []config.FieldError {
	var errs []config.FieldError
	for _, e := range entries {
		var outer *mountEntry
		for i, h := range entries {
			if h.kind != kindHomeFile || e.target == h.target || !under(e.target, h.target) {
				continue
			}
			if outer == nil || len(h.target) < len(outer.target) {
				outer = &entries[i]
			}
		}
		switch {
		case outer == nil:
		case e.kind == kindWorkspace:
			errs = append(errs, *fieldError(outer.loc, "err_mount_home_file_holds_workspace", outer.target, e.target))
		default:
			errs = append(errs, *fieldError(e.loc, "err_mount_under_home_file", e.target, outer.key(), outer.target))
		}
	}
	return errs
}

// checkHomeFilesInCocoonDir refuses a [home_files] entry inside ~/.cocoon: gen
// touches the entry on the host, where ~/.cocoon holds cocoon's own files (the
// user plugins, the [certificates] dir, a config file the discovery reads).
// ~/.cocoon itself is a reserved place (checkMountOverlaps). An entry whose
// first segment is .cocoon in other letter case is refused too, on every host:
// where the file system ignores case (the macOS default) it is ~/.cocoon. The
// paths are compared as written, so an entry reaching ~/.cocoon through a host
// symlink is left to gen's host checks.
func checkHomeFilesInCocoonDir(entries []mountEntry, home string) []config.FieldError {
	dir := home + "/.cocoon"
	var errs []config.FieldError
	for _, e := range entries {
		if e.kind != kindHomeFile || e.target == dir {
			continue
		}
		place := "~" + strings.TrimPrefix(e.target, home)
		first, _, _ := strings.Cut(strings.TrimPrefix(e.target, home+"/"), "/")
		switch {
		case under(e.target, dir):
			errs = append(errs, *fieldError(e.loc, "err_mount_home_file_in_cocoon_dir", place))
		case strings.EqualFold(first, ".cocoon"):
			errs = append(errs, *fieldError(e.loc, "err_mount_home_file_in_cocoon_dir_case", place))
		}
	}
	return errs
}

// replacedPluginVolumes returns the targets of the plugin volumes a [[mounts]]
// entry at the same path replaces.
func replacedPluginVolumes(entries []mountEntry) map[string]struct{} {
	out := map[string]struct{}{}
	for _, pv := range entries {
		if pv.kind != kindPluginVolume {
			continue
		}
		for _, m := range entries {
			if m.kind == kindMount && m.target == pv.target {
				out[pv.target] = struct{}{}
			}
		}
	}
	return out
}

// overlapError judges one pair of mounts with the same target; a is the one
// emitted first. It returns nil when the pair is allowed (a [[mounts]] entry
// replacing a plugin volume).
func overlapError(a, b mountEntry) *config.FieldError {
	pv, other := a, b
	if b.kind == kindPluginVolume {
		pv, other = b, a
	}
	if pv.kind == kindPluginVolume {
		switch other.kind {
		case kindMount:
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
	return &config.FieldError{Loc: loc, Code: code, Args: args}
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
func imageSyncTargets(
	ctx *generate.WorkspaceContext, plugins map[string]*plugin.Plugin, enabled []string,
) map[string]struct{} {
	home := "/home/" + ctx.Username()
	out := map[string]struct{}{}
	for _, d := range dockerfile.ImageSyncDirs(ctx, plugins, enabled) {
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
