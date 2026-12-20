package cli_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/cli"
	"github.com/sukekyo26/cocoon/internal/config"
)

const mountEntryBase = "[workspace]\nmount_root = \"..\"\ndevcontainer = true\n\n" +
	"[container]\nservice_name = \"demo\"\nusername = \"alice\"\nimage = \"ubuntu\"\nimage_version = \"24.04\"\n"

const mountEntryPluginTOML = "[metadata]\nname = \"px\"\ndescription = \"cell\"\nurl = \"https://example.com\"\ndefault = false\n\n" +
	"[install]\nrequires_root = false\ndefault_method = \"installer\"\nvolumes = ['/home/${USERNAME}/.local/sub']\n\n" +
	"[install.methods.installer]\ndescription = \"cell\"\n\n[version]\nversion_capable = false\n"

// TestMountPlaces_EntryPoints pins which commands stop on a mount place, one
// cell of each stage (the mount place cells are internal/cli/generate's
// TestMountPlaceCells): the config file's checks, the plugins' and
// CheckMounts (a bind that hides a skel file among them) stop all five, the
// skel checks of Generate, which read the skel sources in the build context,
// only gen and gen --check, and the host checks only gen. "" is a pass (gen --check
// passes when it reaches the comparison with .devcontainer/).
func TestMountPlaces_EntryPoints(t *testing.T) {
	entries := [][]string{{"gen"}, {"gen", "--check"}, {"gen", "workspace", "--folder", "."}, {"lock"}, {"lock", "--check"}}
	cases := []struct {
		name, toml string
		plugin     bool   // enable px, a project plugin with a volume inside ~/.local
		homeDir    string // a directory made in the home
		want       []string
	}{
		{
			name: "config", toml: "\n[plugins]\nenable = []\n\n[volumes]\nsubj = '/etc'\n",
			want: []string{"err_field_volume_outside_home", "err_field_volume_outside_home", "err_field_volume_outside_home", "err_field_volume_outside_home", "err_field_volume_outside_home"},
		},
		{
			name: "check_mounts", toml: "\n[plugins]\nenable = []\n\n[volumes]\nsubj = '/home/${USERNAME}/.local/sub'\n",
			want: []string{"err_volume_inside_cocoon_volume", "err_volume_inside_cocoon_volume", "err_volume_inside_cocoon_volume", "err_volume_inside_cocoon_volume", "err_volume_inside_cocoon_volume"},
		},
		{
			name: "plugin", toml: "\n[plugins]\nenable = [\"px\"]\n", plugin: true,
			want: []string{"err_pval_volume_pattern", "err_pval_volume_pattern", "err_pval_volume_pattern", "err_pval_volume_pattern", "err_pval_volume_pattern"},
		},
		{
			name: "skel", toml: "\n[[container.skel]]\nsource = 'skelsrc/f'\ntarget = '.skf1'\n\n[plugins]\nenable = []\n\n[[mounts]]\nsource = './src'\ntarget = '/home/${USERNAME}/.skf1'\n",
			want: []string{"err_mount_skel_hidden", "err_mount_skel_hidden", "err_mount_skel_hidden", "err_mount_skel_hidden", "err_mount_skel_hidden"},
		},
		{
			name: "skel_source", toml: "\n[[container.skel]]\nsource = 'skeldir'\ntarget = '.sdd'\n\n[plugins]\nenable = []\n\n[[mounts]]\nsource = './src'\ntarget = '/home/${USERNAME}/.sdd/inner'\n",
			want: []string{"err_mount_skel_dir_overlap", "err_mount_skel_dir_overlap", "", "", ""},
		},
		{
			name: "host", toml: "\n[plugins]\nenable = []\n\n[home_files]\nfiles = ['.x']\n", homeDir: ".x",
			want: []string{"err_home_file_is_dir", "", "", "", ""},
		},
		{
			name: "image_sync", toml: "\n[plugins]\nenable = []\n\n[[mounts]]\nsource = './src'\ntarget = '/home/${USERNAME}/.image-sync/x'\n",
			want: []string{"err_mount_reserved", "err_mount_reserved", "err_mount_reserved", "err_mount_reserved", "err_mount_reserved"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for i, args := range entries {
				proj := t.TempDir()
				home := filepath.Join(proj, "home")
				t.Setenv("HOME", home)
				pinMountEntryEnglish(t)
				writeDriftFile(t, filepath.Join(proj, "cocoon.toml"), mountEntryBase+tc.toml)
				writeDriftFile(t, filepath.Join(proj, "skelsrc", "f"), "x\n")
				writeDriftFile(t, filepath.Join(proj, "skeldir", "inner"), "x\n")
				if tc.plugin {
					dir := filepath.Join(proj, ".cocoon", "plugins", "px")
					writeDriftFile(t, filepath.Join(dir, "plugin.toml"), mountEntryPluginTOML)
					writeDriftFile(t, filepath.Join(dir, "install.installer.sh"), "#!/usr/bin/env bash\n")
				}
				if tc.homeDir != "" {
					if err := os.MkdirAll(filepath.Join(home, tc.homeDir), 0o755); err != nil {
						t.Fatal(err)
					}
				}
				t.Chdir(proj)
				var stdout, stderr bytes.Buffer
				err := cli.New("dev", &stdout, &stderr).Execute(args)
				if got := mountEntryCode(err); got != tc.want[i] {
					t.Errorf("%s: got %q (err = %v), want %q", strings.Join(args, " "), got, err, tc.want[i])
				}
			}
		})
	}
}

func pinMountEntryEnglish(t *testing.T) {
	t.Helper()
	for _, k := range []string{"WORKSPACE_LANG", "LC_ALL", "LC_MESSAGES", "LANG"} {
		t.Setenv(k, "")
	}
	t.Setenv("WORKSPACE_LANG", "en")
}

// mountEntryCode returns the first field error's code, "" for a pass, or the
// error text for any other error. gen --check stops on .devcontainer/ being
// absent, which is a pass of the checks.
func mountEntryCode(err error) string {
	var ve *config.ValidationError
	switch {
	case err == nil:
		return ""
	case errors.As(err, &ve):
		return ve.Errors[0].Code
	case strings.Contains(err.Error(), "differs from what"):
		return ""
	default:
		return err.Error()
	}
}
