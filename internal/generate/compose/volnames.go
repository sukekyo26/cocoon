package compose

import (
	"maps"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/generate/yamlx"
	"github.com/sukekyo26/cocoon/internal/plugin"
)

// projectPrefix starts every Docker volume name, so volumes of two projects
// do not meet.
const projectPrefix = "${COMPOSE_PROJECT_NAME}_"

// topVolume is one entry of the generated compose's top-level volumes.
type topVolume struct {
	key    string   // the key under volumes:, also the mount source
	name   string   // the Docker volume name after projectPrefix
	loc    []string // the config key that made it; nil for cocoon's own and plugin volumes
	plugin string   // the plugin of a plugin volume
}

// owner names where v comes from in an error message.
func (v topVolume) owner() string {
	switch {
	case v.loc != nil:
		return strings.Join(v.loc, ".")
	case v.plugin != "":
		return "[plugins] " + v.plugin
	default:
		return "cocoon (~/." + v.key + ")"
	}
}

func sidecarVolumeKey(sidecar, key string) string { return sidecar + "_" + key }

// collectTopVolumes lists every top-level volume in the order the compose
// file emits them: cocoon's own, plugin, [volumes], then each sidecar's.
func collectTopVolumes(ctx *generate.WorkspaceContext, pluginVols []plugin.Volume, customVols []volPair) []topVolume {
	service := ctx.ServiceName()
	out := []topVolume{
		{key: "local", name: service + "_local", loc: nil, plugin: ""},
		{key: "cocoon", name: service + "_cocoon", loc: nil, plugin: ""},
	}
	for _, pv := range pluginVols {
		out = append(out, topVolume{key: pv.VolumeName, name: service + "_" + pv.VolumeName, loc: nil, plugin: pv.PluginID})
	}
	for _, cv := range customVols {
		loc := []string{"volumes", cv.Name}
		out = append(out, topVolume{key: cv.Name, name: service + "_" + cv.Name, loc: loc, plugin: ""})
	}
	for _, sc := range ctx.SidecarNames() {
		for _, k := range slices.Sorted(maps.Keys(ctx.Sidecars()[sc].Volumes)) {
			key := sidecarVolumeKey(sc, k)
			out = append(out, topVolume{key: key, name: key, loc: []string{"services", sc, "volumes", k}, plugin: ""})
		}
	}
	return out
}

// checkTopVolumes refuses two volumes with one key (docker compose cannot
// read the file) or one Docker name (two mounts would share one volume). The
// error goes on the later entry that the config file wrote.
func checkTopVolumes(vols []topVolume) []config.FieldError {
	var errs []config.FieldError
	byKey := map[string]topVolume{}
	byName := map[string]topVolume{}
	for _, v := range vols {
		if first, dup := byKey[v.key]; dup {
			errs = append(errs, clashError(first, v, "err_volume_key_clash", v.key))
			continue
		}
		if first, dup := byName[v.name]; dup {
			errs = append(errs, clashError(first, v, "err_volume_name_clash", projectPrefix+v.name))
			continue
		}
		byKey[v.key] = v
		byName[v.name] = v
	}
	return errs
}

func clashError(first, later topVolume, code, what string) config.FieldError {
	if later.loc != nil {
		return *fieldError(later.loc, code, what, first.owner())
	}
	// Config entries come after cocoon's own and the plugin volumes, so a later
	// entry without a config key is a plugin volume clashing with one of those.
	if first.plugin == "" {
		return *fieldError([]string{"plugins", "enable"}, "err_volume_key_reserved_plugin", later.plugin, what, first.owner())
	}
	return *fieldError([]string{"plugins", "enable"}, "err_volume_key_clash_plugin", later.plugin, what, first.owner())
}

func volumeDefs(vols []topVolume) *yaml.Node {
	pairs := make([]yamlx.Pair, 0, len(vols))
	for _, v := range vols {
		pairs = append(pairs, yamlx.Pair{Key: v.key, Value: namedVolume(projectPrefix + v.name)})
	}
	return yamlx.Map(pairs...)
}
