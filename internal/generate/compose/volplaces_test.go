package compose_test

import (
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/generate/compose"
)

// TestCheckMounts pins which [volumes] values CheckMounts refuses:
// inside a volume of cocoon's or of an enabled plugin, at or inside
// ~/.image-sync, at a reserved place, the workspace or the shell's rc file
// (the workspace one comes from the overlap check, with the value resolved).
// A value at a plugin volume, above or inside the workspace, or clear of them
// all passes, and so does a value whose deepest outer mount is a bind.
func TestCheckMounts(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, value, code, arg string
		shown                  string // the value the error shows, when not the value as written
		plugins, mounts        []string
		shell, mountRoot, dir  string
	}{
		{name: "local", value: home(".local"), code: "err_mount_reserved"},
		{name: "cocoon", value: home(".cocoon"), code: "err_mount_reserved"},
		{name: "image-sync", value: home(".image-sync"), code: "err_mount_reserved"},
		{name: "image-sync-files", value: home(".image-sync/files"), code: "err_mount_reserved"},
		{name: "inside-local", value: home(".local/share"), code: "err_volume_inside_cocoon_volume", arg: "~/.local"},
		{name: "inside-cocoon", value: home(".cocoon/x"), code: "err_volume_inside_cocoon_volume", arg: "~/.cocoon"},
		{name: "inside-local-literal-user-slash", value: "/home/u/.local/share/", code: "err_volume_inside_cocoon_volume", arg: "~/.local"},
		{name: "localx", value: home(".localx")},
		{name: "local2-below", value: home(".local2/x")},
		{name: "inside-refresh-plugin", value: home(".bun/install/cache"), plugins: []string{"bun"}, code: "err_volume_inside_plugin_volume", arg: "~/.bun"},
		{name: "inside-plugin", value: home(".config/foo"), plugins: []string{"gh"}, code: "err_volume_inside_plugin_volume", arg: "~/.config"},
		{name: "inside-disabled-plugin", value: home(".config/foo")},
		{name: "at-refresh-plugin", value: home(".bun"), plugins: []string{"bun"}},
		{name: "at-plugin", value: home(".config"), plugins: []string{"gh"}},
		{name: "rc-bash", value: home(".bashrc"), code: "err_volume_on_image_file", arg: "~/.bashrc"},
		{name: "rc-zsh", value: home(".zshrc"), shell: "zsh", code: "err_volume_on_image_file", arg: "~/.zshrc"},
		{name: "rc-fish", value: home(".cocoonrc.fish"), shell: "fish", code: "err_volume_on_image_file", arg: "~/.cocoonrc.fish"},
		{name: "other-shell-rc-bash", value: home(".zshrc")},
		{name: "skel-default-bashrc-fish", value: home(".bashrc"), shell: "fish", code: "err_volume_on_image_file", arg: "~/.bashrc"},
		{name: "workspace-nested", value: home("workspace/dev"), shown: "/home/u/workspace/dev", code: "err_mount_same_target", arg: "workspace.dir"},
		{name: "workspace-parent-mount", value: home("workspace"), shown: "/home/u/workspace", mountRoot: "..", code: "err_mount_same_target", arg: "workspace.dir"},
		{name: "above-workspace-nested", value: home("workspace")},
		{name: "above-workspace-dir", value: home("src"), dir: "src/app"},
		{name: "inside-workspace", value: home("workspace/dev/node_modules")},
		{name: "own-dir", value: home(".my-tool")},
		{name: "workspace-in-plugin-volume", value: home(".config/src/w/node_modules"), plugins: []string{"gh"}, mountRoot: "..", dir: ".config/src/w"},
		{name: "mount-replaces-plugin-volume", value: home(".config/foo"), plugins: []string{"gh"}, mounts: []string{home(".config")}},
		{name: "mount-in-local", value: home(".local/share/foo/cache"), mounts: []string{home(".local/share/foo")}},
		{name: "local-in-home-mount", value: home(".local/share"), mounts: []string{"/home/" + dollarUser}, code: "err_volume_inside_cocoon_volume", arg: "~/.local"},
		{name: "plugin-volume-in-home-mount", value: home(".bun/cache"), plugins: []string{"bun"}, mounts: []string{"/home/" + dollarUser}, code: "err_volume_inside_plugin_volume", arg: "~/.bun"},
		{name: "image-sync-in-mount", value: home(".image-sync/x/y"), mounts: []string{"/home/" + dollarUser}, code: "err_mount_reserved"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ws := overlapWS()
			ws.Plugins.Enable = tc.plugins
			ws.Volumes = map[string]string{"data": tc.value}
			for _, m := range tc.mounts {
				ws.Mounts = append(ws.Mounts, config.Mount{Source: "./src", Target: m, Readonly: false})
			}
			if tc.shell != "" {
				ws.Container.Shell = &config.ContainerShellSpec{Default: &tc.shell}
			}
			if tc.mountRoot != "" || tc.dir != "" {
				ws.Workspace = &config.WorkspaceSpec{MountRoot: tc.mountRoot, Dir: tc.dir}
			}
			ctx := &generate.WorkspaceContext{WS: ws, Plugins: overlapPlugins(), ConfigPath: "cocoon.toml"}
			err := compose.CheckMounts(ctx)
			if tc.code == "" {
				if err != nil {
					t.Fatalf("CheckMounts() = %v, want nil", err)
				}
				return
			}
			errs := fieldErrors(t, err)
			if len(errs) != 1 || errs[0].Code != tc.code || strings.Join(errs[0].Loc, ".") != "volumes.data" {
				t.Fatalf("errors = %+v, want one %s at volumes.data", errs, tc.code)
			}
			shown := tc.value
			if tc.shown != "" {
				shown = tc.shown
			}
			if errs[0].Args[0] != shown {
				t.Errorf("first arg = %v, want %q", errs[0].Args[0], shown)
			}
			if tc.arg != "" && errs[0].Args[1] != tc.arg {
				t.Errorf("second arg = %v, want %q", errs[0].Args[1], tc.arg)
			}
			if tc.code == "err_volume_inside_plugin_volume" && errs[0].Args[2] != tc.plugins[0] {
				t.Errorf("plugin arg = %v, want the id %q", errs[0].Args[2], tc.plugins[0])
			}
		})
	}
}

// TestCheckMounts_ReportsEachValue pins one error per refused value, in
// name order, so the CLI summary counts them like other config errors.
func TestCheckMounts_ReportsEachValue(t *testing.T) {
	t.Parallel()
	ws := overlapWS()
	ws.Volumes = map[string]string{"b": home(".local/x"), "a": home(".bashrc"), "ok": home(".my-tool")}
	errs := fieldErrors(t, compose.CheckMounts(&generate.WorkspaceContext{WS: ws, ConfigPath: "cocoon.toml"}))
	if len(errs) != 2 || strings.Join(errs[0].Loc, ".") != "volumes.a" || strings.Join(errs[1].Loc, ".") != "volumes.b" {
		t.Fatalf("errors = %+v, want volumes.a then volumes.b", errs)
	}
}
