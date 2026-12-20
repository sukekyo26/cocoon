package compose

import (
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/plugin"
)

// mountKind records where a runtime mount comes from, or which file of the
// image a place is; the place rules depend on it.
type mountKind int

const (
	kindWorkspace mountKind = iota
	kindReserved            // the local / cocoon volumes and the ~/.image-sync path
	kindDockerSocket
	kindPluginVolume
	kindVolume      // [volumes]
	kindMount       // [[mounts]]
	kindHomeFile    // [home_files]
	kindRC          // the shell's rc file in the image
	kindSkelDefault // a file /etc/skel gives every home
	kindSkelTarget  // a [[container.skel]] target
	numKinds        = iota
)

// String names the kind for PlaceKinds. The switch lists every kind, so the
// exhaustive lint stops a kind added without a name.
func (k mountKind) String() string {
	switch k {
	case kindWorkspace:
		return "workspace"
	case kindReserved:
		return "reserved"
	case kindDockerSocket:
		return "docker_socket"
	case kindPluginVolume:
		return "plugin_volume"
	case kindVolume:
		return "volume"
	case kindMount:
		return "mount"
	case kindHomeFile:
		return "home_file"
	case kindRC:
		return "rc"
	case kindSkelDefault:
		return "skel_default"
	case kindSkelTarget:
		return "skel_target"
	}
	return "mount_kind_" + strconv.Itoa(int(k))
}

// homeVar is the home in a container path as the config writes it.
const homeVar = "/home/${USERNAME}"

// skelDefaults are the files /etc/skel gives every home in the supported base
// images (debian, ubuntu, and the node, python, golang and rust images on them).
var skelDefaults = []string{".bash_logout", ".bashrc", ".profile"}

// Place is one place at a fixed path whose kind the mount rules tell apart: a
// reserved dir, the rc file of each shell, a file /etc/skel gives every home,
// or the Docker socket.
// Path is a container path with the home written as /home/${USERNAME}; Shell
// names the shell of an rc file.
type Place struct {
	Kind  string
	Path  string
	Shell string
}

// Places lists the places of Place from the values cocoon writes them with, so
// the tests that pair each with its cells see a place added here. No rule
// reads skelDefaults: only the cells use those places.
func Places() []Place {
	var out []Place
	for _, p := range slices.Sorted(maps.Keys(reservedMountPaths)) {
		out = append(out, Place{Kind: kindReserved.String(), Path: p, Shell: ""})
	}
	for _, sh := range config.SupportedShells {
		out = append(out, Place{Kind: kindRC.String(), Path: homeVar + "/" + generate.RCFileFor(sh), Shell: sh})
	}
	for _, f := range skelDefaults {
		out = append(out, Place{Kind: kindSkelDefault.String(), Path: homeVar + "/" + f, Shell: ""})
	}
	return append(out, Place{Kind: kindDockerSocket.String(), Path: dockerSocketPath, Shell: ""})
}

// PlaceKinds names every kind of mount and image file the rules tell apart,
// for the tests that pair each with its cells.
func PlaceKinds() []string {
	out := make([]string, 0, numKinds)
	for k := range mountKind(numKinds) {
		out = append(out, k.String())
	}
	return out
}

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

// imageFiles lists the files the image has in the home that the place rules
// know: the shell's rc file.
func imageFiles(ctx *generate.WorkspaceContext) []mountEntry {
	rc := path.Clean("/home/" + ctx.Username() + "/" + ctx.RCFilePath())
	return []mountEntry{newEntry(rc, kindRC, nil, "")}
}

// isFile reports the places that hold a single file, so nothing can be
// mounted inside them.
func (e mountEntry) isFile() bool {
	switch e.kind {
	case kindHomeFile, kindDockerSocket, kindRC, kindSkelDefault:
		return true
	case kindWorkspace, kindReserved, kindPluginVolume, kindVolume, kindMount, kindSkelTarget:
	}
	return false
}
