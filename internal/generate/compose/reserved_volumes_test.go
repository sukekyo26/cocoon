package compose_test

import (
	"testing"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/generate/compose"
	"github.com/sukekyo26/cocoon/internal/plugin"
	"github.com/sukekyo26/cocoon/internal/warn"
)

func TestGenerate_RejectsReservedCustomVolume(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"local", "cocoon"} {
		ws := &config.Workspace{
			Container: config.ContainerSpec{
				ServiceName:  "dev",
				Username:     "u",
				Image:        "ubuntu",
				ImageVersion: "26.04",
			},
			Volumes: map[string]string{
				name: "/home/u/some-path",
			},
		}
		ctx := &generate.WorkspaceContext{WS: ws, ConfigPath: "cocoon.toml"}
		warns := warn.New()
		_, err := compose.Generate(ctx, compose.Options{Warnings: warns})
		if errs := fieldErrors(t, err); !hasFieldError(errs, "err_volume_key_clash", "volumes."+name) {
			t.Errorf("custom volume %q: errors = %+v, want err_volume_key_clash at volumes.%s", name, errs, name)
		}
	}
}

func TestGenerate_RejectsCustomVolumeOnReservedMountPath(t *testing.T) {
	t.Parallel()
	// A volume with an allowed name but pointing at a path cocoon
	// already mounts unconditionally would otherwise emit two compose
	// volume entries for the same target — docker compose v2 fails or
	// silently overrides one of them. Reject at gen time instead.
	for _, path := range []string{
		"/home/${USERNAME}/.local",
		"/home/${USERNAME}/.cocoon",
		"/home/${USERNAME}/.image-sync",
	} {
		ws := &config.Workspace{
			Container: config.ContainerSpec{
				ServiceName:  "dev",
				Username:     "u",
				Image:        "ubuntu",
				ImageVersion: "26.04",
			},
			Volumes: map[string]string{
				"my_state": path,
			},
		}
		ctx := &generate.WorkspaceContext{WS: ws, ConfigPath: "cocoon.toml"}
		warns := warn.New()
		_, err := compose.Generate(ctx, compose.Options{Warnings: warns})
		if errs := fieldErrors(t, err); !hasFieldError(errs, "err_mount_reserved", "volumes.my_state") {
			t.Errorf("custom volume target %q: errors = %+v, want err_mount_reserved at volumes.my_state", path, errs)
		}
	}
}

func TestGenerate_RejectsPluginsWithCollidingDerivedVolumeNames(t *testing.T) {
	t.Parallel()
	// DeriveVolumeName takes the path basename and trims a leading dot,
	// so two enabled plugins whose volume paths happen to share a basename
	// (here both end in /cache) would both produce a volume key `cache`.
	// Without this guard the generated compose has duplicate volumes:
	// keys and `docker compose up` rejects it.
	ws := &config.Workspace{
		Container: config.ContainerSpec{
			ServiceName:  "dev",
			Username:     "u",
			Image:        "ubuntu",
			ImageVersion: "26.04",
		},
		Plugins: config.PluginsSpec{Enable: []string{"alpha", "beta"}},
	}
	plugins := map[string]*plugin.Plugin{
		"alpha": {
			Metadata: plugin.Metadata{Name: "alpha"},
			Install:  plugin.Install{Volumes: []string{"/home/${USERNAME}/.foo/cache"}},
		},
		"beta": {
			Metadata: plugin.Metadata{Name: "beta"},
			Install:  plugin.Install{Volumes: []string{"/home/${USERNAME}/.bar/cache"}},
		},
	}
	ctx := &generate.WorkspaceContext{WS: ws, Plugins: plugins, ConfigPath: "cocoon.toml"}
	warns := warn.New()
	_, err := compose.Generate(ctx, compose.Options{Plugins: plugins, Warnings: warns})
	if errs := fieldErrors(t, err); !hasFieldError(errs, "err_volume_key_clash_plugin", "plugins.enable") {
		t.Errorf("errors = %+v, want err_volume_key_clash_plugin at plugins.enable", errs)
	}
}

func TestGenerate_RejectsPluginVolumeOnReservedMountPath(t *testing.T) {
	t.Parallel()
	// Same collision risk as the custom-volume case but for plugin
	// volumes. The two reserved-path checks live in different loops in
	// mergeVolumes, so cover both.
	for _, path := range []string{
		"/home/${USERNAME}/.local",
		"/home/${USERNAME}/.cocoon",
		"/home/${USERNAME}/.image-sync",
	} {
		ws := &config.Workspace{
			Container: config.ContainerSpec{
				ServiceName:  "dev",
				Username:     "u",
				Image:        "ubuntu",
				ImageVersion: "26.04",
			},
			Plugins: config.PluginsSpec{Enable: []string{"badvol"}},
		}
		plugins := map[string]*plugin.Plugin{
			"badvol": {
				Metadata: plugin.Metadata{Name: "Bad Vol"},
				Install:  plugin.Install{Volumes: []string{path}},
			},
		}
		ctx := &generate.WorkspaceContext{WS: ws, Plugins: plugins, ConfigPath: "cocoon.toml"}
		warns := warn.New()
		_, err := compose.Generate(ctx, compose.Options{Plugins: plugins, Warnings: warns})
		errs := fieldErrors(t, err)
		if !hasFieldError(errs, "err_mount_reserved_plugin", "plugins.enable") {
			t.Fatalf("plugin volume target %q: errors = %+v, want err_mount_reserved_plugin at plugins.enable", path, errs)
		}
		if errs[0].Args[0] != "badvol" {
			t.Errorf("plugin volume target %q: plugin = %v, want the id badvol", path, errs[0].Args[0])
		}
	}
}
