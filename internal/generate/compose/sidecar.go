package compose

import (
	"fmt"
	"maps"
	"slices"

	"gopkg.in/yaml.v3"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/generate/yamlx"
)

// buildSidecar mirrors ComposeGenerator._build_sidecar_services for one
// service. It returns (sidecar service node, top-level volume entries).
func buildSidecar(ctx *generate.WorkspaceContext, name string, spec config.SidecarService) (*yaml.Node, []yamlx.Pair) {
	pairs := []yamlx.Pair{
		{Key: "image", Value: yamlx.Quoted(spec.Image)},
		{Key: "init", Value: yamlx.Bool(true)},
	}
	if ports := config.ComposePortEntries(spec.Ports); len(ports) > 0 {
		items := make([]*yaml.Node, 0, len(ports))
		for _, p := range ports {
			items = append(items, portNode(p))
		}
		pairs = append(pairs, yamlx.Pair{Key: "ports", Value: yamlx.Seq(items...)})
	}
	if len(spec.Env) > 0 {
		keys := slices.Sorted(maps.Keys(spec.Env))
		items := make([]*yaml.Node, 0, len(keys))
		for _, k := range keys {
			items = append(items, yamlx.Quoted(k+"="+spec.Env[k]))
		}
		pairs = append(pairs, yamlx.Pair{Key: "environment", Value: yamlx.Seq(items...)})
	}

	mounts, vols := buildSidecarVolumes(ctx, name, spec)
	if len(mounts) > 0 {
		pairs = append(pairs, yamlx.Pair{Key: "volumes", Value: yamlx.Seq(mounts...)})
	}
	if cmd := commandNode(spec.Command); cmd != nil {
		pairs = append(pairs, yamlx.Pair{Key: "command", Value: cmd})
	}
	if len(spec.DependsOn) > 0 {
		items := make([]*yaml.Node, 0, len(spec.DependsOn))
		for _, d := range spec.DependsOn {
			items = append(items, yamlx.Quoted(d))
		}
		pairs = append(pairs, yamlx.Pair{Key: "depends_on", Value: yamlx.Seq(items...)})
	}
	if len(spec.Healthcheck) > 0 {
		pairs = append(pairs, yamlx.Pair{Key: "healthcheck", Value: anyMap(spec.Healthcheck)})
	}
	pairs = append(pairs, sidecarRuntimePairs(spec)...)
	if spec.Restart != nil {
		pairs = append(pairs, yamlx.Pair{Key: "restart", Value: yamlx.Quoted(string(*spec.Restart))})
	}
	return yamlx.Map(pairs...), vols
}

// sidecarRuntimePairs emits the optional privileged / capability / security /
// device fields in a fixed order so generated YAML is deterministic. This is
// the set that applies to a sidecar; it is NOT a 1:1 mirror of the main
// container's runtimeOptionPairs — that set has no privileged and additionally
// covers group_add / ipc / gpus. Each entry is omitted when its source is
// unset.
func sidecarRuntimePairs(spec config.SidecarService) []yamlx.Pair {
	pairs := make([]yamlx.Pair, 0, 5)
	if spec.Privileged {
		pairs = append(pairs, yamlx.Pair{Key: "privileged", Value: yamlx.Bool(true)})
	}
	if spec.Capabilities != nil && len(spec.Capabilities.Add) > 0 {
		pairs = append(pairs, yamlx.Pair{Key: "cap_add", Value: stringSeq(spec.Capabilities.Add)})
	}
	if spec.Capabilities != nil && len(spec.Capabilities.Drop) > 0 {
		pairs = append(pairs, yamlx.Pair{Key: "cap_drop", Value: stringSeq(spec.Capabilities.Drop)})
	}
	if sec := spec.SecurityOpt.ComposeArgs(); len(sec) > 0 {
		pairs = append(pairs, yamlx.Pair{Key: "security_opt", Value: stringSeq(sec)})
	}
	if len(spec.Devices) > 0 {
		pairs = append(pairs, yamlx.Pair{Key: "devices", Value: stringSeq(spec.Devices)})
	}
	return pairs
}

func buildSidecarVolumes(
	ctx *generate.WorkspaceContext, name string, spec config.SidecarService,
) ([]*yaml.Node, []yamlx.Pair) {
	keys := slices.Sorted(maps.Keys(spec.Volumes))
	mounts := make([]*yaml.Node, 0, len(keys)+len(spec.Mounts))
	vols := make([]yamlx.Pair, 0, len(keys))
	for _, k := range keys {
		path := ctx.ExpandUsername(spec.Volumes[k])
		ns := name + "_" + k
		mounts = append(mounts, yamlx.Quoted(ns+":"+path))
		vols = append(vols, yamlx.Pair{
			Key:   ns,
			Value: namedVolume(fmt.Sprintf("${COMPOSE_PROJECT_NAME}_%s_%s", name, k)),
		})
	}
	for _, m := range spec.Mounts {
		mount := m.Source + ":" + ctx.ExpandUsername(m.Target)
		if m.Readonly {
			mount += ":ro"
		}
		mounts = append(mounts, yamlx.Quoted(mount))
	}
	return mounts, vols
}

// commandNode renders a validated command: a string stays a string, an array
// of strings becomes a YAML sequence. nil (unset) renders nothing.
func commandNode(v any) *yaml.Node {
	switch x := v.(type) {
	case string:
		return yamlx.Quoted(x)
	case []any:
		items := make([]*yaml.Node, 0, len(x))
		for _, e := range x {
			if s, ok := e.(string); ok {
				items = append(items, yamlx.Quoted(s))
			}
		}
		return yamlx.Seq(items...)
	default:
		return nil
	}
}

// anyMap converts a map[string]any into an ordered yaml node by sorting keys.
// Used for healthcheck entries which the schema declares as extra-allow.
func anyMap(m map[string]any) *yaml.Node {
	keys := slices.Sorted(maps.Keys(m))
	pairs := make([]yamlx.Pair, 0, len(keys))
	for _, k := range keys {
		pairs = append(pairs, yamlx.Pair{Key: k, Value: anyNode(m[k])})
	}
	return yamlx.Map(pairs...)
}

func anyNode(v any) *yaml.Node {
	switch x := v.(type) {
	case string:
		return yamlx.Quoted(x)
	case bool:
		return yamlx.Bool(x)
	case int:
		return yamlx.Int(x)
	case int64:
		return yamlx.Int(int(x))
	case float64:
		return floatNode(x)
	case []any:
		items := make([]*yaml.Node, 0, len(x))
		for _, item := range x {
			items = append(items, anyNode(item))
		}
		return yamlx.Seq(items...)
	case map[string]any:
		return anyMap(x)
	default:
		return yamlx.Quoted(fmt.Sprintf("%v", v))
	}
}
