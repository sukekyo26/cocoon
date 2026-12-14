package compose_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/generate/compose"
	"github.com/sukekyo26/cocoon/internal/plugin"
	"github.com/sukekyo26/cocoon/internal/warn"
)

const dollarUser = "$" + "{USERNAME}"

func home(rel string) string { return "/home/" + dollarUser + "/" + rel }

// overlapWS returns a minimal workspace for the mount-overlap tests: user "u",
// service "dev", the default nested workspace mount at /home/u/workspace/dev.
func overlapWS() *config.Workspace {
	return &config.Workspace{
		Container: config.ContainerSpec{
			ServiceName:  "dev",
			Username:     "u",
			Image:        "ubuntu",
			ImageVersion: "26.04",
		},
	}
}

// overlapPlugins declares one plugin per home dir, the shape of the catalog's
// claude-code (~/.claude) and github-cli (~/.config).
func overlapPlugins() map[string]*plugin.Plugin {
	return map[string]*plugin.Plugin{
		"claude": {
			Metadata: plugin.Metadata{Name: "Claude"},
			Install:  plugin.Install{Volumes: []string{home(".claude")}},
		},
		"gh": {
			Metadata: plugin.Metadata{Name: "GH"},
			Install:  plugin.Install{Volumes: []string{home(".config")}},
		},
	}
}

type overlapResult struct {
	out   string
	err   error
	warns []warn.Warning
}

func runOverlap(t *testing.T, ws *config.Workspace, buildDir string) overlapResult {
	t.Helper()
	plugins := overlapPlugins()
	ctx := &generate.WorkspaceContext{
		WS:              ws,
		Plugins:         plugins,
		ConfigPath:      "cocoon.toml",
		BuildContextDir: buildDir,
	}
	sink := warn.New()
	out, err := compose.Generate(ctx, compose.Options{Plugins: plugins, Warnings: sink})
	return overlapResult{out: out, err: err, warns: sink.All()}
}

// fieldErrors returns the config.FieldError list of a mount-overlap error,
// failing the test when err is not a *config.ValidationError.
func fieldErrors(t *testing.T, err error) []config.FieldError {
	t.Helper()
	var ve *config.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("err = %v, want *config.ValidationError", err)
	}
	if ve.Path != "cocoon.toml" {
		t.Errorf("ValidationError.Path = %q, want the config file", ve.Path)
	}
	return ve.Errors
}

func hasFieldError(errs []config.FieldError, code, loc string) bool {
	for _, e := range errs {
		if e.Code == code && strings.Join(e.Loc, ".") == loc {
			return true
		}
	}
	return false
}

func argsContain(errs []config.FieldError, code, want string) bool {
	for _, e := range errs {
		if e.Code != code {
			continue
		}
		for _, a := range e.Args {
			if s, ok := a.(string); ok && strings.Contains(s, want) {
				return true
			}
		}
	}
	return false
}

// TestGenerate_RejectsOverlappingMounts pins the rule that two runtime mounts
// with one target are an error naming both entries; Docker Compose would keep
// only the later one and silently drop the other.
func TestGenerate_RejectsOverlappingMounts(t *testing.T) {
	t.Parallel()
	on := true
	cases := []struct {
		name  string
		setup func(ws *config.Workspace)
		code  string
		loc   string
		other string // a substring the message args must carry (the other entry)
	}{
		{
			name: "mounts-mounts-spelling",
			setup: func(ws *config.Workspace) {
				ws.Mounts = []config.Mount{{Source: "/a", Target: home(".x")}, {Source: "/b", Target: "/home/u/.x/"}}
			},
			code: "err_mount_same_target", loc: "mounts.1.target", other: "mounts.0.target",
		},
		{
			name: "home_files-mounts",
			setup: func(ws *config.Workspace) {
				ws.Mounts = []config.Mount{{Source: "/a", Target: home(".x")}}
				ws.HomeFiles = &config.HomeFilesSpec{Files: []string{".x"}}
			},
			code: "err_mount_same_target", loc: "home_files.files.0", other: "mounts.0.target",
		},
		{
			name: "mounts-volumes",
			setup: func(ws *config.Workspace) {
				ws.Volumes = map[string]string{"vx": home(".x")}
				ws.Mounts = []config.Mount{{Source: "/a", Target: home(".x")}}
			},
			code: "err_mount_same_target", loc: "mounts.0.target", other: "volumes.vx",
		},
		{
			name: "volumes-plugin-mounts-triple",
			setup: func(ws *config.Workspace) {
				ws.Plugins.Enable = []string{"claude"}
				ws.Volumes = map[string]string{"vc": home(".claude")}
				ws.Mounts = []config.Mount{{Source: "/a", Target: home(".claude")}}
			},
			code: "err_mount_same_target", loc: "mounts.0.target", other: "volumes.vc",
		},
		{
			name: "home_files-reserved-local",
			setup: func(ws *config.Workspace) {
				ws.HomeFiles = &config.HomeFilesSpec{Files: []string{".local"}}
			},
			code: "err_mount_reserved", loc: "home_files.files.0", other: "/home/u/.local",
		},
		{
			name: "mounts-reserved-image-sync",
			setup: func(ws *config.Workspace) {
				ws.Mounts = []config.Mount{{Source: "/a", Target: home(".image-sync")}}
			},
			code: "err_mount_reserved", loc: "mounts.0.target", other: "/home/u/.image-sync",
		},
		{
			name: "docker-socket-mounts",
			setup: func(ws *config.Workspace) {
				ws.Container.DockerSocket = &on
				ws.Mounts = []config.Mount{{Source: "/var/run/docker.sock", Target: "/var/run/docker.sock"}}
			},
			code: "err_mount_same_target", loc: "mounts.0.target", other: "container.docker_socket",
		},
		{
			name: "docker-socket-volumes",
			setup: func(ws *config.Workspace) {
				ws.Container.DockerSocket = &on
				ws.Volumes = map[string]string{"sk": "/var/run/docker.sock"}
			},
			code: "err_mount_same_target", loc: "volumes.sk", other: "container.docker_socket",
		},
		{
			name: "workspace-plugin-volume",
			setup: func(ws *config.Workspace) {
				ws.Workspace = &config.WorkspaceSpec{MountRoot: "..", Dir: ".claude"}
				ws.Plugins.Enable = []string{"claude"}
			},
			code: "err_mount_workspace_plugin_volume", loc: "workspace.dir", other: "Claude",
		},
		{
			name: "workspace-reserved",
			setup: func(ws *config.Workspace) {
				ws.Workspace = &config.WorkspaceSpec{MountRoot: "..", Dir: ".local"}
			},
			code: "err_mount_reserved", loc: "workspace.dir", other: "/home/u/.local",
		},
		{
			name: "workspace-volumes",
			setup: func(ws *config.Workspace) {
				ws.Workspace = &config.WorkspaceSpec{Dir: "data"}
				ws.Volumes = map[string]string{"d": home("data/dev")}
			},
			code: "err_mount_same_target", loc: "volumes.d", other: "workspace.dir",
		},
		{
			name: "home_files-plugin-volume",
			setup: func(ws *config.Workspace) {
				ws.Plugins.Enable = []string{"claude"}
				ws.HomeFiles = &config.HomeFilesSpec{Files: []string{".claude"}}
			},
			code: "err_mount_home_file_plugin_volume", loc: "home_files.files.0", other: "Claude",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ws := overlapWS()
			tc.setup(ws)
			r := runOverlap(t, ws, "")
			errs := fieldErrors(t, r.err)
			if !hasFieldError(errs, tc.code, tc.loc) {
				t.Fatalf("errors = %+v, want code %s at %s", errs, tc.code, tc.loc)
			}
			if !argsContain(errs, tc.code, tc.other) {
				t.Errorf("errors = %+v, want the args to name %q", errs, tc.other)
			}
		})
	}
}

// TestGenerate_RejectsSkelHiddenByBind pins that a skel file under a bind
// mount (same place or a parent dir) is an error: the bind always hides it.
func TestGenerate_RejectsSkelHiddenByBind(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		skel   config.SkelEntry
		setup  func(ws *config.Workspace)
		code   string
		bindAt string
	}{
		{
			name:   "home_files-npmrc",
			skel:   config.SkelEntry{Source: ".cocoon/skel/npmrc", Target: ".npmrc"},
			setup:  func(ws *config.Workspace) { ws.HomeFiles = &config.HomeFilesSpec{Files: []string{".npmrc"}} },
			code:   "err_mount_skel_hidden_npmrc",
			bindAt: "home_files.files.0",
		},
		{
			name:   "dot-slash-target-npmrc",
			skel:   config.SkelEntry{Source: "s/npmrc", Target: "./.npmrc"},
			setup:  func(ws *config.Workspace) { ws.HomeFiles = &config.HomeFilesSpec{Files: []string{".npmrc"}} },
			code:   "err_mount_skel_hidden_npmrc",
			bindAt: "home_files.files.0",
		},
		{
			name:   "mounts-same-file",
			skel:   config.SkelEntry{Source: "s/gitconfig", Target: ".gitconfig"},
			setup:  func(ws *config.Workspace) { ws.Mounts = []config.Mount{{Source: "/a", Target: home(".gitconfig")}} },
			code:   "err_mount_skel_hidden",
			bindAt: "mounts.0.target",
		},
		{
			name:   "mounts-parent-dir",
			skel:   config.SkelEntry{Source: "s/x", Target: ".config/x"},
			setup:  func(ws *config.Workspace) { ws.Mounts = []config.Mount{{Source: "/a", Target: home(".config")}} },
			code:   "err_mount_skel_hidden",
			bindAt: "mounts.0.target",
		},
		{
			name:   "whole-home-mount",
			skel:   config.SkelEntry{Source: ".cocoon/skel/npmrc", Target: ".npmrc"},
			setup:  func(ws *config.Workspace) { ws.Mounts = []config.Mount{{Source: "/a", Target: "/home/" + dollarUser}} },
			code:   "err_mount_skel_hidden_npmrc",
			bindAt: "mounts.0.target",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ws := overlapWS()
			ws.Container.Skel = []config.SkelEntry{tc.skel}
			tc.setup(ws)
			r := runOverlap(t, ws, "")
			errs := fieldErrors(t, r.err)
			if !hasFieldError(errs, tc.code, "container.skel.0.target") {
				t.Fatalf("errors = %+v, want %s at container.skel.0.target", errs, tc.code)
			}
			if !argsContain(errs, tc.code, tc.bindAt) {
				t.Errorf("errors = %+v, want the args to name %q", errs, tc.bindAt)
			}
		})
	}
}

// TestGenerate_SkelDirSourceOverlap pins that a bind below a skel entry whose
// source is a directory is an error only when the build context holds that
// relative path under the source; the build context, not ProjectDir, is read
// (gen --output moves it).
func TestGenerate_SkelDirSourceOverlap(t *testing.T) {
	t.Parallel()
	buildDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(buildDir, "s", "gh"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(buildDir, "s", "gh", "hosts.yml"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name     string
		bind     string
		buildDir string
		wantErr  bool
	}{
		{name: "file-in-source", bind: ".config/gh/hosts.yml", buildDir: buildDir, wantErr: true},
		{name: "file-not-in-source", bind: ".config/gh/other.yml", buildDir: buildDir, wantErr: false},
		{name: "other-build-context", bind: ".config/gh/hosts.yml", buildDir: t.TempDir(), wantErr: false},
		{name: "no-build-context", bind: ".config/gh/hosts.yml", buildDir: "", wantErr: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ws := overlapWS()
			ws.Container.Skel = []config.SkelEntry{{Source: "s/gh", Target: ".config/gh"}}
			ws.HomeFiles = &config.HomeFilesSpec{Files: []string{tc.bind}}
			r := runOverlap(t, ws, tc.buildDir)
			if !tc.wantErr {
				if r.err != nil {
					t.Fatalf("Generate() error = %v, want nil", r.err)
				}
				return
			}
			errs := fieldErrors(t, r.err)
			if !hasFieldError(errs, "err_mount_skel_dir_overlap", "home_files.files.0") {
				t.Fatalf("errors = %+v, want err_mount_skel_dir_overlap at home_files.files.0", errs)
			}
		})
	}
}

// TestGenerate_MountsReplacePluginVolume pins the one bind exception: a
// [[mounts]] entry at a plugin volume's place is used instead of the volume,
// silently, and the volume leaves both the service mounts and the top-level
// volume definitions.
func TestGenerate_MountsReplacePluginVolume(t *testing.T) {
	t.Parallel()
	ws := overlapWS()
	ws.Plugins.Enable = []string{"claude", "gh"}
	ws.Mounts = []config.Mount{{Source: "~/.claude", Target: home(".claude")}}
	r := runOverlap(t, ws, "")
	if r.err != nil {
		t.Fatalf("Generate() error = %v, want nil", r.err)
	}
	if len(r.warns) != 0 {
		t.Errorf("diagnostics = %+v, want none", r.warns)
	}
	if strings.Contains(r.out, "\"claude:/home/u/.claude\"") || strings.Contains(r.out, "\n  claude:\n") {
		t.Errorf("the replaced plugin volume is still in the compose file:\n%s", r.out)
	}
	if !strings.Contains(r.out, "\"~/.claude:/home/u/.claude\"") {
		t.Errorf("the [[mounts]] bind is missing:\n%s", r.out)
	}
	if !strings.Contains(r.out, "\"config:/home/u/.config\"") || !strings.Contains(r.out, "\n  config:\n") {
		t.Errorf("the other plugin volume must stay:\n%s", r.out)
	}
}

// TestGenerate_AcceptsNestedAndDistinctMounts pins what stays silent: nested
// mounts, a path that only shares a prefix, skel or RC under a volume, and a
// whole-home mount over cocoon's own mounts and a plugin volume.
func TestGenerate_AcceptsNestedAndDistinctMounts(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		setup func(ws *config.Workspace)
	}{
		{name: "prefix-not-path", setup: func(ws *config.Workspace) {
			ws.Plugins.Enable = []string{"claude"}
			ws.HomeFiles = &config.HomeFilesSpec{Files: []string{".claude.json"}}
		}},
		{name: "home_files-under-plugin-volume", setup: func(ws *config.Workspace) {
			ws.Plugins.Enable = []string{"gh"}
			ws.HomeFiles = &config.HomeFilesSpec{Files: []string{".config/gh/hosts.yml"}}
		}},
		{name: "mounts-under-plugin-volume", setup: func(ws *config.Workspace) {
			ws.Plugins.Enable = []string{"claude"}
			ws.Mounts = []config.Mount{{Source: "/a", Target: home(".claude/projects")}}
		}},
		{name: "mounts-under-volumes", setup: func(ws *config.Workspace) {
			ws.Volumes = map[string]string{"cfg": home(".cfg")}
			ws.Mounts = []config.Mount{{Source: "/a", Target: home(".cfg/gh")}}
		}},
		{name: "skel-under-volumes", setup: func(ws *config.Workspace) {
			ws.Volumes = map[string]string{"vv": home(".v")}
			ws.Container.Skel = []config.SkelEntry{{Source: "s/f", Target: ".v/f"}}
		}},
		{name: "skel-prefix-not-under-bind", setup: func(ws *config.Workspace) {
			ws.Mounts = []config.Mount{{Source: "/a", Target: home(".x")}}
			ws.Container.Skel = []config.SkelEntry{{Source: "s/xy", Target: ".xy"}}
		}},
		{name: "skel-rc-not-a-mount", setup: func(ws *config.Workspace) {
			ws.Container.Skel = []config.SkelEntry{{Source: "s/bashrc", Target: ".bashrc"}}
		}},
		{name: "home_files-in-cocoon-volume", setup: func(ws *config.Workspace) {
			ws.HomeFiles = &config.HomeFilesSpec{Files: []string{".cocoon/.shellrc"}}
		}},
		{name: "fish-rc-under-plugin-volume", setup: func(ws *config.Workspace) {
			fish := "fish"
			ws.Container.Shell = &config.ContainerShellSpec{Default: &fish}
			ws.Plugins.Enable = []string{"gh"}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ws := overlapWS()
			tc.setup(ws)
			r := runOverlap(t, ws, "")
			if r.err != nil {
				t.Fatalf("Generate() error = %v, want nil", r.err)
			}
			if len(r.warns) != 0 {
				t.Errorf("diagnostics = %+v, want none", r.warns)
			}
		})
	}
}

// TestGenerate_WholeHomeMountKeepsNestedMounts pins that a [[mounts]] over the
// whole home only warns about the rc file: cocoon's own mounts, the workspace
// and plugin volumes sit below it and stay.
func TestGenerate_WholeHomeMountKeepsNestedMounts(t *testing.T) {
	t.Parallel()
	ws := overlapWS()
	ws.Plugins.Enable = []string{"claude"}
	ws.Mounts = []config.Mount{{Source: "/a", Target: "/home/" + dollarUser}}
	r := runOverlap(t, ws, "")
	if r.err != nil {
		t.Fatalf("Generate() error = %v, want nil", r.err)
	}
	if len(r.warns) != 1 || r.warns[0].Code != "warn_rc_hidden" {
		t.Errorf("diagnostics = %+v, want only warn_rc_hidden", r.warns)
	}
	for _, want := range []string{"\"local:/home/u/.local\"", "\"cocoon:/home/u/.cocoon\"", "\"claude:/home/u/.claude\"", "/home/u/workspace/dev"} {
		if !strings.Contains(r.out, want) {
			t.Errorf("mount %s is missing:\n%s", want, r.out)
		}
	}
}

// TestGenerate_WarnsRCHiddenByBind pins the warning for the shell's rc file
// under a bind, picked from the login shell like the Dockerfile does.
func TestGenerate_WarnsRCHiddenByBind(t *testing.T) {
	t.Parallel()
	shell := func(s string) *config.ContainerShellSpec { return &config.ContainerShellSpec{Default: &s} }
	cases := []struct {
		name  string
		setup func(ws *config.Workspace)
		want  bool
	}{
		{name: "bash-home_files", want: true, setup: func(ws *config.Workspace) {
			ws.HomeFiles = &config.HomeFilesSpec{Files: []string{".bashrc"}}
		}},
		{name: "zsh-mounts", want: true, setup: func(ws *config.Workspace) {
			ws.Container.Shell = shell("zsh")
			ws.Mounts = []config.Mount{{Source: "/a", Target: home(".zshrc")}}
		}},
		{name: "fish-home_files", want: true, setup: func(ws *config.Workspace) {
			ws.Container.Shell = shell("fish")
			ws.HomeFiles = &config.HomeFilesSpec{Files: []string{".cocoonrc.fish"}}
		}},
		{name: "fish-config-bind", want: false, setup: func(ws *config.Workspace) {
			ws.Container.Shell = shell("fish")
			ws.Mounts = []config.Mount{{Source: "/a", Target: home(".config")}}
		}},
		{name: "prefix-not-parent", want: false, setup: func(ws *config.Workspace) {
			ws.Mounts = []config.Mount{{Source: "/a", Target: home(".bash")}}
		}},
		{name: "other-shell-rc", want: false, setup: func(ws *config.Workspace) {
			ws.HomeFiles = &config.HomeFilesSpec{Files: []string{".zshrc"}}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ws := overlapWS()
			tc.setup(ws)
			r := runOverlap(t, ws, "")
			if r.err != nil {
				t.Fatalf("Generate() error = %v, want nil", r.err)
			}
			got := false
			for _, w := range r.warns {
				if w.Code == "warn_rc_hidden" {
					got = true
				}
			}
			if got != tc.want {
				t.Errorf("warn_rc_hidden = %v, want %v (diagnostics %+v)", got, tc.want, r.warns)
			}
		})
	}
}

// TestGenerate_VolumePathsCompareExpanded pins that the existing volume checks
// compare expanded paths: a [volumes] path written with the literal user name
// still merges with the plugin volume (existing warning) or hits a reserved
// path (existing error).
func TestGenerate_VolumePathsCompareExpanded(t *testing.T) {
	t.Parallel()
	t.Run("plugin", func(t *testing.T) {
		t.Parallel()
		ws := overlapWS()
		ws.Plugins.Enable = []string{"claude"}
		ws.Volumes = map[string]string{"mine": "/home/u/.claude"}
		r := runOverlap(t, ws, "")
		if r.err != nil {
			t.Fatalf("Generate() error = %v, want nil", r.err)
		}
		if len(r.warns) != 1 || r.warns[0].Code != warn.VolumeDupWorkspace {
			t.Errorf("diagnostics = %+v, want one %s", r.warns, warn.VolumeDupWorkspace)
		}
		if strings.Contains(r.out, "mine:") {
			t.Errorf("the merged [volumes] entry is still emitted:\n%s", r.out)
		}
	})
	t.Run("plugin-trailing-slash", func(t *testing.T) {
		t.Parallel()
		ws := overlapWS()
		ws.Plugins.Enable = []string{"claude"}
		ws.Volumes = map[string]string{"mine": home(".claude/")}
		r := runOverlap(t, ws, "")
		if r.err != nil {
			t.Fatalf("Generate() error = %v, want nil", r.err)
		}
		if len(r.warns) != 1 || r.warns[0].Code != warn.VolumeDupWorkspace {
			t.Errorf("diagnostics = %+v, want one %s", r.warns, warn.VolumeDupWorkspace)
		}
	})
	t.Run("reserved", func(t *testing.T) {
		t.Parallel()
		ws := overlapWS()
		ws.Volumes = map[string]string{"loc": "/home/u/.local"}
		r := runOverlap(t, ws, "")
		if !errors.Is(r.err, compose.ErrVolumeNameConflict) {
			t.Fatalf("Generate() error = %v, want ErrVolumeNameConflict", r.err)
		}
	})
}

// TestGenerate_RejectsVolumeOverHome pins that a [volumes] value at or above
// the home is an error: a named volume takes the image's files only while it
// is empty, so the rc, skel files and ~/.image-sync would stay old. Values are
// compared expanded and by whole path segments.
func TestGenerate_RejectsVolumeOverHome(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, value string
		refused     bool
	}{
		{name: "home", value: "/home/" + dollarUser, refused: true},
		{name: "home-trailing-slash", value: "/home/" + dollarUser + "/", refused: true},
		{name: "home-literal", value: "/home/u", refused: true},
		{name: "above-home", value: "/home", refused: true},
		{name: "dir-in-home", value: home(".my-tool")},
		{name: "plugin-dir-in-home", value: home(".config")},
		{name: "longer-name", value: "/home/ux"},
		{name: "prefix-not-parent", value: "/hom"},
		{name: "other-home", value: "/home/other"},
		{name: "outside-home", value: "/opt/data"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ws := overlapWS()
			ws.Volumes = map[string]string{"data": tc.value}
			r := runOverlap(t, ws, "")
			if !tc.refused {
				if r.err != nil {
					t.Fatalf("Generate() error = %v, want nil", r.err)
				}
				return
			}
			errs := fieldErrors(t, r.err)
			if !hasFieldError(errs, "err_mount_volume_covers_home", "volumes.data") {
				t.Errorf("errors = %+v, want err_mount_volume_covers_home at volumes.data", errs)
			}
		})
	}
}
