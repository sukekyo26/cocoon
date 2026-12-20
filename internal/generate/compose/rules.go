package compose

import (
	"slices"
	"strings"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/generate"
)

// rule is one place rule CheckMounts applies to each mount.
type rule int

const (
	ruleOnFile       rule = iota // a mount at a file of the image: a volume or the workspace is a directory
	ruleReservedSame             // a mount at a reserved place
	ruleInImageSync              // a mount inside ~/.image-sync, where the image keeps its snapshots
	ruleInVolume                 // a mount inside a volume, which persists it already
	ruleUnderFile                // a mount inside a file, which cannot hold one
)

// exception frees the mounts of the kinds subj from a rule at the places of
// the kinds at; nil is every kind.
type exception struct {
	rule rule
	subj []mountKind
	at   []mountKind
}

// exceptions lists where a rule does not apply, each row with its reason.
var exceptions = []exception{
	// The host file takes the place of the image's; a bind that hides the rc
	// file warns (checkImageFiles).
	{rule: ruleOnFile, subj: []mountKind{kindMount, kindHomeFile}, at: []mountKind{kindRC, kindSkelDefault}},
	// checkMountOverlaps names the place with them, in its order.
	{rule: ruleReservedSame, subj: []mountKind{kindWorkspace, kindMount, kindHomeFile}, at: nil},
	// planVolumes refuses it (err_mount_reserved_plugin).
	{rule: ruleReservedSame, subj: []mountKind{kindPluginVolume}, at: nil},
	// A bind may sit inside a volume.
	{rule: ruleInVolume, subj: []mountKind{kindWorkspace, kindMount, kindHomeFile}, at: nil},
}

// excepted reports whether an exception frees a mount of kind subj from rule
// r at a place of kind at.
func excepted(r rule, subj, at mountKind) bool {
	return slices.ContainsFunc(exceptions, func(e exception) bool {
		return e.rule == r && (e.subj == nil || slices.Contains(e.subj, subj)) && (e.at == nil || slices.Contains(e.at, at))
	})
}

// checkPlaces applies the place rules to each mount the config writes, in
// order, the first rule it breaks giving its one error: a mount at a file of
// the image (ruleOnFile), at a reserved place or inside ~/.image-sync, and a
// volume inside a volume of cocoon's or of a plugin (ruleInVolume).
func checkPlaces(ctx *generate.WorkspaceContext, entries, files []mountEntry, home string) []config.FieldError {
	var errs []config.FieldError
	for _, v := range entries {
		if v.kind == kindReserved || v.kind == kindDockerSocket {
			continue // places of cocoon's, at fixed paths
		}
		if e := placeError(ctx, v, entries, files, home); e != nil {
			errs = append(errs, *e)
		}
	}
	return errs
}

// placeError returns the first place rule v breaks, or nil.
func placeError(
	ctx *generate.WorkspaceContext, v mountEntry, entries, files []mountEntry, home string,
) *config.FieldError {
	written := writtenTarget(ctx, v)
	for _, f := range files {
		if v.target == f.target && !excepted(ruleOnFile, v.kind, f.kind) {
			return onFileError(v, written, f, home)
		}
	}
	if reservedBroken(v, entries, home) {
		return fieldError(v.loc, "err_mount_reserved", written)
	}
	holder := innermostHolder(v, entries)
	if holder == nil || excepted(ruleInVolume, v.kind, holder.kind) {
		return nil
	}
	place := "~" + strings.TrimPrefix(holder.target, home)
	switch holder.kind {
	case kindReserved:
		return fieldError(v.loc, "err_volume_inside_cocoon_volume", written, place)
	case kindPluginVolume:
		return fieldError(v.loc, "err_volume_inside_plugin_volume", written, place, holder.pluginID)
	case kindWorkspace, kindDockerSocket, kindVolume, kindMount, kindHomeFile,
		kindRC, kindSkelDefault, kindSkelTarget, kindSkelFile:
	}
	return nil
}

// writtenTarget is v's target as the config writes it: a [volumes] value
// keeps its /home/${USERNAME}.
func writtenTarget(ctx *generate.WorkspaceContext, v mountEntry) string {
	if v.kind == kindVolume {
		return ctx.CustomVolumes()[v.loc[1]]
	}
	return v.target
}

// onFileError refuses v, a volume or the workspace, at f, a file of the image
// (ruleOnFile): a directory cannot sit on a file, so the image would not build.
func onFileError(v mountEntry, written string, f mountEntry, home string) *config.FieldError {
	switch v.kind {
	case kindVolume:
		return fieldError(v.loc, "err_volume_on_image_file", written, tilde(f.target, home), fileNote(f))
	case kindPluginVolume:
		return fieldError(pluginLoc, "err_mount_plugin_on_image_file", v.pluginID, tilde(f.target, home), fileNote(f))
	case kindWorkspace:
		return fieldError(v.loc, "err_mount_workspace_on_image_file", v.target, tilde(f.target, home), fileNote(f))
	case kindReserved, kindDockerSocket, kindMount, kindHomeFile,
		kindRC, kindSkelDefault, kindSkelTarget, kindSkelFile:
	}
	return nil
}

// pluginLoc is where the errors of a plugin's volume point: the plugin is
// enabled there.
var pluginLoc = []string{"plugins", "enable"}

// tilde writes p below the home as ~/….
func tilde(p, home string) string {
	if rest, ok := strings.CutPrefix(p, home+"/"); ok {
		return "~/" + rest
	}
	return p
}

// fileNote says what file of the image f is, as a phrase the catalog renders
// in the error's language.
func fileNote(f mountEntry) config.FieldError {
	switch f.kind {
	case kindRC:
		return *fieldError(nil, "image_file_rc")
	case kindSkelDefault:
		return *fieldError(nil, "image_file_skel_default")
	case kindDockerSocket:
		return *fieldError(nil, "image_file_docker_socket")
	case kindSkelTarget:
		return *fieldError(nil, "image_file_skel", f.skel)
	case kindSkelFile:
		return *fieldError(nil, "image_file_skel_file", f.skel)
	case kindWorkspace, kindReserved, kindPluginVolume, kindVolume, kindMount, kindHomeFile:
	}
	return *fieldError(nil, "image_file_rc")
}

// reservedBroken reports v at a reserved place (ruleReservedSame) or inside
// ~/.image-sync (ruleInImageSync).
func reservedBroken(v mountEntry, entries []mountEntry, home string) bool {
	imageSync := home + "/.image-sync"
	return slices.ContainsFunc(entries, func(e mountEntry) bool {
		if e.kind != kindReserved {
			return false
		}
		if v.target == e.target {
			return !excepted(ruleReservedSame, v.kind, e.kind)
		}
		return e.target == imageSync && under(v.target, imageSync) && !excepted(ruleInImageSync, v.kind, e.kind)
	})
}

// checkUnderFiles refuses a mount inside a file (ruleUnderFile): Docker cannot
// mount anything inside one. Each mount inside one gets a single error naming
// the outermost; at one depth the [home_files] entry, listed first, wins. The
// workspace's goes on the [home_files] entry, as [workspace].dir may be left
// to its default.
func checkUnderFiles(entries, files []mountEntry, home string) []config.FieldError {
	holders := append(slices.Clone(entries), files...)
	var errs []config.FieldError
	for _, e := range entries {
		var outer *mountEntry
		for i, h := range holders {
			if !h.isFile() || e.target == h.target || !under(e.target, h.target) || excepted(ruleUnderFile, e.kind, h.kind) {
				continue
			}
			if outer == nil || len(h.target) < len(outer.target) {
				outer = &holders[i]
			}
		}
		switch {
		case outer == nil:
		case outer.kind != kindHomeFile:
			place := tilde(outer.target, home)
			errs = append(errs, *fieldError(e.loc, "err_mount_inside_image_file", e.target, place, fileNote(*outer)))
		case e.kind == kindWorkspace:
			errs = append(errs, *fieldError(outer.loc, "err_mount_home_file_holds_workspace", outer.target, e.target))
		default:
			errs = append(errs, *fieldError(e.loc, "err_mount_under_home_file", e.target, outer.key(), outer.target))
		}
	}
	return errs
}
