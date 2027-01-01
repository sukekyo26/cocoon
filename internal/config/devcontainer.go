package config

import (
	"maps"
	"slices"

	"github.com/sukekyo26/cocoon/internal/suggest"
	"github.com/sukekyo26/cocoon/internal/warn"
)

// devcontainerKeys are the top-level keys of a devcontainer.json that uses
// Docker Compose, from devContainer.base.schema.json of the Dev Container spec.
// Its "additionalProperties" property is left out: a slip in the schema.
//
// LIMIT: copied by hand. A key the spec adds gets a warning until it is here.
var devcontainerKeys = []string{
	"$schema", "capAdd", "containerEnv", "containerUser", "customizations",
	"dockerComposeFile", "features", "forwardPorts", "hostRequirements", "init",
	"initializeCommand", "mounts", "name", "onCreateCommand",
	"otherPortsAttributes", "overrideCommand", "overrideFeatureInstallOrder",
	"portsAttributes", "postAttachCommand", "postCreateCommand",
	"postStartCommand", "privileged", "remoteEnv", "remoteUser", "runServices",
	"secrets", "securityOpt", "service", "shutdownAction",
	"updateContentCommand", "updateRemoteUserUID", "userEnvProbe", "waitFor",
	"workspaceFolder",
}

// devcontainerRefused are the keys Dev Containers looks at before
// dockerComposeFile, and so opens another container for.
var devcontainerRefused = []string{"build", "dockerFile", "image"}

// devcontainerIgnored maps the keys without effect under Docker Compose to the
// config file setting to use instead.
var devcontainerIgnored = map[string]string{
	"appPort":        "[ports].forward",
	"runArgs":        "[container]",
	"workspaceMount": "[workspace].mount_root",
}

// devcontainerMoved maps the deprecated keys, which still work, to their
// place now.
var devcontainerMoved = map[string]string{
	"codespaces": "devcontainer.customizations.codespaces",
	"devPort":    "devcontainer.customizations.vscode.devPort",
	"extensions": "devcontainer.customizations.vscode.extensions",
	"settings":   "devcontainer.customizations.vscode.settings",
}

// vscodeKeys are the keys of customizations.vscode. Any other key right under
// customizations may be the name of a tool.
var vscodeKeys = []string{"devPort", "extensions", "mcp", "settings"}

// validate refuses the keys that open a container other than cocoon's, and the
// VS Code keys written right under customizations, where nothing reads them.
func (d Devcontainer) validate(a *Accumulator) {
	for _, k := range devcontainerRefused {
		if _, ok := d[k]; !ok {
			continue
		}
		if k == "image" {
			a.AddCode("err_field_devcontainer_image", nil, k)
		} else {
			a.AddCode("err_field_devcontainer_build", []any{k}, k)
		}
	}
	customizations, ok := d["customizations"].(map[string]any)
	if !ok {
		return
	}
	for _, k := range vscodeKeys {
		if _, ok := customizations[k]; ok {
			a.AddCode("err_field_devcontainer_not_in_vscode", []any{k}, "customizations", k)
		}
	}
}

// WarnKeys warns in sink, in the order of their names, about the top-level keys
// that have no effect with Docker Compose, have moved, or are not known.
func (d Devcontainer) WarnKeys(sink *warn.Sink) {
	for _, k := range slices.Sorted(maps.Keys(d)) {
		if slices.Contains(devcontainerKeys, k) {
			continue
		}
		if instead, ok := devcontainerIgnored[k]; ok {
			sink.Warn(warn.DevcontainerIgnored, k, instead)
		} else if to, ok := devcontainerMoved[k]; ok {
			sink.Warn(warn.DevcontainerMoved, k, to)
		} else {
			sink.Warn(warn.DevcontainerUnknown, k, nearDevcontainerKey(k))
		}
	}
}

// nearDevcontainerKey offers only keys that bring no error or warning, and none
// when one that does is closer to written.
func nearDevcontainerKey(written string) suggest.Hint {
	names := slices.Concat(devcontainerKeys, devcontainerRefused,
		slices.Collect(maps.Keys(devcontainerIgnored)),
		slices.Collect(maps.Keys(devcontainerMoved)))
	return slices.DeleteFunc(suggest.Near(written, names), func(name string) bool {
		return !slices.Contains(devcontainerKeys, name)
	})
}
