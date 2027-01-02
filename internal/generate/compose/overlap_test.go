package compose_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/generate/compose"
	"github.com/sukekyo26/cocoon/internal/i18n"
	"github.com/sukekyo26/cocoon/internal/plugin"
	"github.com/sukekyo26/cocoon/internal/warn"
)

const dollarUser = "$" + "{USERNAME}"

func home(rel string) string { return "/home/" + dollarUser + "/" + rel }

// caseCode is the error for a [home_files] entry that is ~/.cocoon or inside it
// in other letter case.
const caseCode = "err_mount_home_file_in_cocoon_dir_case"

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
// claude-code (~/.claude) and github-cli (~/.config); codex refreshes a dir
// below its volume.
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
		"bun": {
			Metadata: plugin.Metadata{Name: "Bun"},
			Install:  plugin.Install{Volumes: []string{home(".bun")}, RefreshVolumes: []string{home(".bun")}},
		},
		"codex": {
			Metadata: plugin.Metadata{Name: "Codex"},
			Install:  plugin.Install{Volumes: []string{home(".codex")}, RefreshVolumes: []string{home(".codex/packages")}},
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
	// gen runs CheckMounts (cli/generate LoadContext) before Generate.
	if err := compose.CheckMounts(ctx); err != nil {
		return overlapResult{out: "", err: err, warns: nil}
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

// TestCheckMounts_RejectsOverlappingMounts pins the rule that two runtime
// mounts with one target are an error naming both entries; Docker Compose
// would keep only the later one and silently drop the other.
func TestCheckMounts_RejectsOverlappingMounts(t *testing.T) {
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
			errs := fieldErrors(t, compose.CheckMounts(&generate.WorkspaceContext{WS: ws, Plugins: overlapPlugins(), ConfigPath: "cocoon.toml"}))
			if !hasFieldError(errs, tc.code, tc.loc) {
				t.Fatalf("errors = %+v, want code %s at %s", errs, tc.code, tc.loc)
			}
			if !argsContain(errs, tc.code, tc.other) {
				t.Errorf("errors = %+v, want the args to name %q", errs, tc.other)
			}
		})
	}
}

// TestCheckMounts_RejectsMountUnderHomeFile pins that nothing may be mounted
// below a [home_files] entry, a single file: one error per mount below one,
// naming the outermost entry, on the mount's own key except for the workspace,
// whose error goes on the [home_files] entry.
func TestCheckMounts_RejectsMountUnderHomeFile(t *testing.T) {
	t.Parallel()
	files := func(f ...string) *config.HomeFilesSpec { return &config.HomeFilesSpec{Files: f} }
	cases := []struct {
		name  string
		setup func(ws *config.Workspace)
		code  string
		loc   string
		args  []any
	}{
		{
			name:  "home_files-outer-first",
			setup: func(ws *config.Workspace) { ws.HomeFiles = files(".foo", ".foo/bar") },
			code:  "err_mount_under_home_file", loc: "home_files.files.1",
			args: []any{"/home/u/.foo/bar", "home_files.files.0", "/home/u/.foo"},
		},
		{
			name:  "home_files-inner-first",
			setup: func(ws *config.Workspace) { ws.HomeFiles = files(".foo/bar", ".foo") },
			code:  "err_mount_under_home_file", loc: "home_files.files.0",
			args: []any{"/home/u/.foo/bar", "home_files.files.1", "/home/u/.foo"},
		},
		{
			name: "mounts",
			setup: func(ws *config.Workspace) {
				ws.HomeFiles = files(".foo")
				ws.Mounts = []config.Mount{{Source: "/a", Target: home(".foo/x")}}
			},
			code: "err_mount_under_home_file", loc: "mounts.0.target",
			args: []any{"/home/u/.foo/x", "home_files.files.0", "/home/u/.foo"},
		},
		{
			name: "volumes",
			setup: func(ws *config.Workspace) {
				ws.HomeFiles = files(".foo")
				ws.Volumes = map[string]string{"d": home(".foo/data")}
			},
			code: "err_mount_under_home_file", loc: "volumes.d",
			args: []any{home(".foo/data"), "home_files.files.0", "/home/u/.foo"},
		},
		{
			name:  "workspace-default-dir",
			setup: func(ws *config.Workspace) { ws.HomeFiles = files("workspace") },
			code:  "err_mount_home_file_holds_workspace", loc: "home_files.files.0",
			args: []any{"/home/u/workspace", "/home/u/workspace/dev"},
		},
		{
			name: "workspace-nested-dir",
			setup: func(ws *config.Workspace) {
				ws.Workspace = &config.WorkspaceSpec{Dir: ".foo/ws"}
				ws.HomeFiles = files(".foo")
			},
			code: "err_mount_home_file_holds_workspace", loc: "home_files.files.0",
			args: []any{"/home/u/.foo", "/home/u/.foo/ws/dev"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ws := overlapWS()
			tc.setup(ws)
			errs := fieldErrors(t, compose.CheckMounts(&generate.WorkspaceContext{WS: ws, Plugins: overlapPlugins(), ConfigPath: "cocoon.toml"}))
			want := config.FieldError{Loc: strings.Split(tc.loc, "."), Code: tc.code, Args: tc.args}
			if !reflect.DeepEqual(errs, []config.FieldError{want}) {
				t.Errorf("errors = %+v, want only %+v", errs, want)
			}
		})
	}
}

// TestCheckMounts_RejectsHomeFileInCocoonDir pins that a [home_files] entry
// inside ~/.cocoon is refused, with or without [certificates], while
// ~/.cocoon itself keeps the reserved-place error and a name that only shares
// the prefix, or an entry inside ~/.local, passes. An entry whose first segment
// is .cocoon in other letter case gets its own error.
func TestCheckMounts_RejectsHomeFileInCocoonDir(t *testing.T) {
	t.Parallel()
	enabled := true
	cases := []struct {
		name  string
		file  string
		certs bool
		code  string
		want  []config.FieldError
	}{
		{name: "certs-on", file: ".cocoon/certs", certs: true},
		{name: "certs-off", file: ".cocoon/certs"},
		{name: "in-certs", file: ".cocoon/certs/corp.crt", certs: true},
		{name: "plugins", file: ".cocoon/plugins/foo"},
		{name: "config", file: ".cocoon/cocoon.toml"},
		{name: "shellrc", file: ".cocoon/.shellrc"},
		{name: "cocoon-itself", file: ".cocoon", want: []config.FieldError{
			{Loc: []string{"home_files", "files", "0"}, Code: "err_mount_reserved", Args: []any{"/home/u/.cocoon"}},
		}},
		{name: "prefix-sharing", file: ".cocoonx/a", want: []config.FieldError{}},
		{name: "local", file: ".local/share/foo/history", want: []config.FieldError{}},
		{name: "config-dir", file: ".config/cocoon", want: []config.FieldError{}},
		{name: "case-certs-on", file: ".Cocoon/certs", certs: true, code: caseCode},
		{name: "case-upper", file: ".COCOON/x", code: caseCode},
		{name: "case-itself", file: ".Cocoon", code: caseCode},
		{name: "case-mixed", file: ".cOcOoN/plugins/foo", code: caseCode},
		{name: "case-prefix-sharing", file: ".Cocoonx/a", want: []config.FieldError{}},
		{name: "case-deeper", file: ".config/.Cocoon", want: []config.FieldError{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ws := overlapWS()
			ws.HomeFiles = &config.HomeFilesSpec{Files: []string{tc.file}}
			if tc.certs {
				ws.Certificates = &config.CertificatesSpec{Enable: &enabled}
			}
			want := tc.want
			if want == nil {
				code := tc.code
				if code == "" {
					code = "err_mount_home_file_in_cocoon_dir"
				}
				want = []config.FieldError{{
					Loc: []string{"home_files", "files", "0"}, Code: code, Args: []any{"~/" + tc.file},
				}}
			}
			err := compose.CheckMounts(&generate.WorkspaceContext{WS: ws, Plugins: overlapPlugins(), ConfigPath: "cocoon.toml"})
			if len(want) == 0 {
				if err != nil {
					t.Fatalf("CheckMounts = %v, want nil", err)
				}
				return
			}
			if errs := fieldErrors(t, err); !reflect.DeepEqual(errs, want) {
				t.Errorf("errors = %+v, want %+v", errs, want)
			}
		})
	}
}

// TestCheckMounts_CocoonDirCaseEveryEntry pins one error per entry when entries
// inside ~/.cocoon come in both spellings.
func TestCheckMounts_CocoonDirCaseEveryEntry(t *testing.T) {
	t.Parallel()
	ws := overlapWS()
	ws.HomeFiles = &config.HomeFilesSpec{Files: []string{".Cocoon/a", ".cocoon/b"}}
	errs := fieldErrors(t, compose.CheckMounts(&generate.WorkspaceContext{WS: ws, Plugins: overlapPlugins(), ConfigPath: "cocoon.toml"}))
	want := []config.FieldError{
		{Loc: []string{"home_files", "files", "0"}, Code: caseCode, Args: []any{"~/.Cocoon/a"}},
		{Loc: []string{"home_files", "files", "1"}, Code: "err_mount_home_file_in_cocoon_dir", Args: []any{"~/.cocoon/b"}},
	}
	if !reflect.DeepEqual(errs, want) {
		t.Errorf("errors = %+v, want %+v", errs, want)
	}
}

// TestCheckMounts_HomeFileCase pins the [home_files] entries that meet only
// with the letter case folded: the later of two same paths, and the entry under
// another in either order, get one error each; one under another as written is
// left to the under-file error.
func TestCheckMounts_HomeFileCase(t *testing.T) {
	t.Parallel()
	at := func(i int, code, p string, j int, other string) config.FieldError {
		return config.FieldError{
			Loc: []string{"home_files", "files", strconv.Itoa(i)}, Code: code,
			Args: []any{"/home/u/" + p, "home_files.files." + strconv.Itoa(j), "/home/u/" + other},
		}
	}
	const same, below = "err_mount_home_file_case_same", "err_mount_home_file_case_under"
	cases := []struct {
		name  string
		files []string
		want  []config.FieldError
	}{
		{name: "same", files: []string{".FOO", ".foo"}, want: []config.FieldError{at(1, same, ".foo", 0, ".FOO")}},
		{name: "same-three", files: []string{".foo", ".Foo", ".FOO"}, want: []config.FieldError{
			at(1, same, ".Foo", 0, ".foo"), at(2, same, ".FOO", 0, ".foo"),
		}},
		{name: "under", files: []string{".foo", ".FOO/bar"}, want: []config.FieldError{at(1, below, ".FOO/bar", 0, ".foo")}},
		{name: "under-first", files: []string{".FOO/bar", ".foo"}, want: []config.FieldError{at(0, below, ".FOO/bar", 1, ".foo")}},
		{name: "under-as-written", files: []string{".foo", ".foo/BAR"}, want: []config.FieldError{{
			Loc: []string{"home_files", "files", "1"}, Code: "err_mount_under_home_file",
			Args: []any{"/home/u/.foo/BAR", "home_files.files.0", "/home/u/.foo"},
		}}},
		{name: "prefix-sharing", files: []string{".foo", ".FOOx/bar"}},
		{name: "cocoon-left-out", files: []string{".Cocoon", ".COCOON"}, want: []config.FieldError{
			{Loc: []string{"home_files", "files", "0"}, Code: caseCode, Args: []any{"~/.Cocoon"}},
			{Loc: []string{"home_files", "files", "1"}, Code: caseCode, Args: []any{"~/.COCOON"}},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ws := overlapWS()
			ws.HomeFiles = &config.HomeFilesSpec{Files: tc.files}
			err := compose.CheckMounts(&generate.WorkspaceContext{WS: ws, Plugins: overlapPlugins(), ConfigPath: "cocoon.toml"})
			if len(tc.want) == 0 {
				if err != nil {
					t.Fatalf("CheckMounts = %v, want nil", err)
				}
				return
			}
			if errs := fieldErrors(t, err); !reflect.DeepEqual(errs, tc.want) {
				t.Errorf("errors = %+v, want %+v", errs, tc.want)
			}
		})
	}
}

// TestCheckMounts_ContainerPathsKeepCase pins that container paths are still
// compared as written: in the container, ~/.Cocoon is not cocoon's ~/.cocoon
// volume and ~/.Local is not ~/.local.
func TestCheckMounts_ContainerPathsKeepCase(t *testing.T) {
	t.Parallel()
	ws := overlapWS()
	ws.Mounts = []config.Mount{{Source: "./x", Target: "/home/${USERNAME}/.Cocoon"}}
	ws.Volumes = map[string]string{"x": "/home/${USERNAME}/.Local/x"}
	if err := compose.CheckMounts(&generate.WorkspaceContext{WS: ws, Plugins: overlapPlugins(), ConfigPath: "cocoon.toml"}); err != nil {
		t.Fatalf("CheckMounts = %v, want nil", err)
	}
}

// TestCheckMounts_CocoonDirCaseMessage pins the whole error for an entry that is
// ~/.cocoon in other letter case, in English and Japanese.
func TestCheckMounts_CocoonDirCaseMessage(t *testing.T) {
	t.Parallel()
	ws := overlapWS()
	ws.HomeFiles = &config.HomeFilesSpec{Files: []string{".Cocoon/certs"}}
	err := compose.CheckMounts(&generate.WorkspaceContext{WS: ws, Plugins: overlapPlugins(), ConfigPath: "cocoon.toml"})
	var loc i18n.Localizer
	if !errors.As(err, &loc) {
		t.Fatalf("error %v is not an i18n.Localizer", err)
	}
	msgs := map[i18n.Lang]string{
		i18n.LangEN: "~/.Cocoon/certs differs from ~/.cocoon or a path inside it only in letter case: on a host whose file system ignores case (the macOS default) it is that path, where cocoon keeps its own files (your plugins in ~/.cocoon/plugins, the certificates of [certificates] in ~/.cocoon/certs), and `cocoon gen` would put a file there. Choose a file outside ~/.cocoon (another letter case does not take it outside), or use [[mounts]] to put a host file at that place in the container",
		i18n.LangJA: "~/.Cocoon/certs は、~/.cocoon かその中のパスと大文字・小文字だけが違います。大文字と小文字を区別しないファイルシステム（macOS の既定）のホストでは同じ場所になり、そこは cocoon が自分のファイル（~/.cocoon/plugins の自作プラグイン、[certificates] の ~/.cocoon/certs の証明書）を置く場所なので、`cocoon gen` がそこにファイルを作ってしまいます。~/.cocoon の外のファイルにするか（大文字・小文字を変えても ~/.cocoon の外にはなりません）、コンテナのその場所にホストのファイルを置くなら [[mounts]] を使ってください",
	}
	for lang, msg := range msgs {
		if got, want := loc.Localize(i18n.New(lang)), "cocoon.toml: home_files.files.0: "+msg; got != want {
			t.Errorf("%s: error = %q, want %q", lang, got, want)
		}
	}
}

// TestCheckMounts_UnderHomeFileNamesOutermostOnce pins one error per entry
// below a chain of [home_files] entries, each naming the outermost.
func TestCheckMounts_UnderHomeFileNamesOutermostOnce(t *testing.T) {
	t.Parallel()
	ws := overlapWS()
	ws.HomeFiles = &config.HomeFilesSpec{Files: []string{".a", ".a/b", ".a/b/c"}}
	errs := fieldErrors(t, compose.CheckMounts(&generate.WorkspaceContext{WS: ws, Plugins: overlapPlugins(), ConfigPath: "cocoon.toml"}))
	want := []config.FieldError{
		{Loc: []string{"home_files", "files", "1"}, Code: "err_mount_under_home_file", Args: []any{"/home/u/.a/b", "home_files.files.0", "/home/u/.a"}},
		{Loc: []string{"home_files", "files", "2"}, Code: "err_mount_under_home_file", Args: []any{"/home/u/.a/b/c", "home_files.files.0", "/home/u/.a"}},
	}
	if !reflect.DeepEqual(errs, want) {
		t.Errorf("errors = %+v, want %+v", errs, want)
	}
}

// TestCheckMounts_AllowsBesideOrInsideDirMount pins what stays allowed: names
// that only share a prefix with an entry, and an entry below a directory
// mount (a file inside a directory).
func TestCheckMounts_AllowsBesideOrInsideDirMount(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		setup func(ws *config.Workspace)
	}{
		{
			name: "prefix-sharing-names",
			setup: func(ws *config.Workspace) {
				ws.HomeFiles = &config.HomeFilesSpec{Files: []string{".foo", ".foobar", ".foo-bar"}}
				ws.Mounts = []config.Mount{{Source: "/a", Target: home(".foo.d/x")}}
			},
		},
		{
			name: "home_file-in-mount",
			setup: func(ws *config.Workspace) {
				ws.Mounts = []config.Mount{{Source: "/a", Target: home(".foo")}}
				ws.HomeFiles = &config.HomeFilesSpec{Files: []string{".foo/bar"}}
			},
		},
		{
			name: "home_file-in-volume",
			setup: func(ws *config.Workspace) {
				ws.Volumes = map[string]string{"d": home(".data")}
				ws.HomeFiles = &config.HomeFilesSpec{Files: []string{".data/bar"}}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ws := overlapWS()
			tc.setup(ws)
			if err := compose.CheckMounts(&generate.WorkspaceContext{WS: ws, Plugins: overlapPlugins(), ConfigPath: "cocoon.toml"}); err != nil {
				t.Errorf("CheckMounts = %v, want nil", err)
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
	// The other build context holds the source, without the file in it.
	otherBuildDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(otherBuildDir, "s", "gh"), 0o755); err != nil {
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
		{name: "other-build-context", bind: ".config/gh/hosts.yml", buildDir: otherBuildDir, wantErr: false},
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

// TestGenerate_SkelUnreadableStops pins that the skel target checks, which
// read below a source, judge a target inside a file of another entry's source
// and a file source at ~/.cocoon while the source can be read, and that a
// source with a directory your user cannot enter stops each entry on its
// source (the image build could not copy it) instead of a raw stat error.
func TestGenerate_SkelUnreadableStops(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("running as root bypasses directory permission bits")
	}
	t.Parallel()
	buildDir := t.TempDir()
	locked := filepath.Join(buildDir, "s", "d", "locked")
	if err := os.MkdirAll(locked, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(locked, "x"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, code string
		skel       []config.SkelEntry
	}{
		{
			name: "inside-a-file", code: "err_skel_inside_image_file",
			skel: []config.SkelEntry{{Source: "s/d", Target: ".sdd"}, {Source: "s/d", Target: ".sdd/locked/x/y"}},
		},
		{name: "file-at-a-dir", code: "err_skel_file_on_dir", skel: []config.SkelEntry{{Source: "s/d/locked/x", Target: ".cocoon"}}},
	}
	run := func(skel []config.SkelEntry) error {
		ws := overlapWS()
		ws.Container.Skel = skel
		return runOverlap(t, ws, buildDir).err
	}
	for _, tc := range cases {
		if errs := fieldErrors(t, run(tc.skel)); len(errs) != 1 || errs[0].Code != tc.code {
			t.Errorf("%s, readable: errors = %+v, want one %s", tc.name, errs, tc.code)
		}
	}
	if err := os.Chmod(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) }) //nolint:errcheck // best-effort cleanup
	for _, tc := range cases {
		errs := fieldErrors(t, run(tc.skel))
		if len(errs) != len(tc.skel) {
			t.Fatalf("%s, unreadable: errors = %+v, want one per entry", tc.name, errs)
		}
		for i, e := range errs {
			if e.Code != "err_host_path" || strings.Join(e.Loc, ".") != "container.skel."+strconv.Itoa(i)+".source" {
				t.Errorf("%s, unreadable: error %d = %+v, want err_host_path at container.skel.%d.source", tc.name, i, e, i)
			}
		}
	}
}

// TestVolumeInsideFileNamesWrittenTarget pins that a [volumes] value inside a
// file of the image is named as written, at load and at gen.
func TestVolumeInsideFileNamesWrittenTarget(t *testing.T) {
	t.Parallel()
	ws := overlapWS()
	ws.Volumes = map[string]string{"v": home(".bashrc/x")}
	errs := fieldErrors(t, compose.CheckMounts(&generate.WorkspaceContext{WS: ws, Plugins: overlapPlugins(), ConfigPath: "cocoon.toml"}))
	if len(errs) != 1 || errs[0].Code != "err_mount_inside_image_file" || errs[0].Args[0] != home(".bashrc/x") {
		t.Errorf("load: errors = %+v, want one err_mount_inside_image_file naming %s", errs, home(".bashrc/x"))
	}
	buildDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(buildDir, "s"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(buildDir, "s", "f"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	ws = overlapWS()
	ws.Container.Skel = []config.SkelEntry{{Source: "s/f", Target: ".a"}}
	ws.Volumes = map[string]string{"v": home(".a/x")}
	errs = fieldErrors(t, runOverlap(t, ws, buildDir).err)
	if len(errs) != 1 || errs[0].Code != "err_mount_inside_image_file" || errs[0].Args[0] != home(".a/x") {
		t.Errorf("gen: errors = %+v, want one err_mount_inside_image_file naming %s", errs, home(".a/x"))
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
// mounts, a path that only shares a prefix, RC under a volume, and a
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
		{name: "skel-prefix-not-under-bind", setup: func(ws *config.Workspace) {
			ws.Mounts = []config.Mount{{Source: "/a", Target: home(".x")}}
			ws.Container.Skel = []config.SkelEntry{{Source: "s/xy", Target: ".xy"}}
		}},
		{name: "skel-rc-not-a-mount", setup: func(ws *config.Workspace) {
			ws.Container.Skel = []config.SkelEntry{{Source: "s/bashrc", Target: ".bashrc"}}
		}},
		{name: "home_files-in-local-volume", setup: func(ws *config.Workspace) {
			ws.HomeFiles = &config.HomeFilesSpec{Files: []string{".local/share/foo/history"}}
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
}

// TestGenerate_WarnsSkelInVolume pins the warning for a skel file that a
// named volume not refreshed from the image holds: the deepest volume over the
// target decides, the refresh set is read by path, and a volume below a skel
// directory warns only for a path the skel source holds.
func TestGenerate_WarnsSkelInVolume(t *testing.T) {
	t.Parallel()
	buildDir := t.TempDir()
	for _, d := range []string{"cfg/foo"} {
		if err := os.MkdirAll(filepath.Join(buildDir, "s", d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// The sources skel names, as gen stops on one that is not there: s/0 a
	// file, s/1 a directory (second-entry puts it at a volume).
	if err := os.WriteFile(filepath.Join(buildDir, "s", "0"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(buildDir, "s", "1"), 0o755); err != nil {
		t.Fatal(err)
	}
	type want struct {
		label, labelArg, path, seeded string
		index                         int
	}
	skel := func(entries ...string) []config.SkelEntry {
		out := make([]config.SkelEntry, 0, len(entries))
		for i, tgt := range entries {
			out = append(out, config.SkelEntry{Source: "s/" + strconv.Itoa(i), Target: tgt})
		}
		return out
	}
	cases := []struct {
		name  string
		setup func(ws *config.Workspace)
		want  *want
	}{
		{name: "volumes", want: &want{warn.VolLabelWorkspace, "tool", "/home/u/.my-tool", "~/.my-tool/a", 0}, setup: func(ws *config.Workspace) {
			ws.Volumes = map[string]string{"tool": home(".my-tool")}
			ws.Container.Skel = skel(".my-tool/a")
		}},
		{name: "volumes-literal-user", want: &want{warn.VolLabelWorkspace, "tool", "/home/u/.my-tool", "~/.my-tool/a", 0}, setup: func(ws *config.Workspace) {
			ws.Volumes = map[string]string{"tool": "/home/u/.my-tool/"}
			ws.Container.Skel = skel(".my-tool/a")
		}},
		{name: "second-entry", want: &want{warn.VolLabelWorkspace, "tool", "/home/u/.my-tool", "~/.my-tool", 1}, setup: func(ws *config.Workspace) {
			ws.Volumes = map[string]string{"tool": home(".my-tool")}
			ws.Container.Skel = skel(".gitconfig", ".my-tool")
		}},
		{name: "plugin-volume", want: &want{warn.VolLabelPlugin, "GH", "/home/u/.config", "~/.config/starship.toml", 0}, setup: func(ws *config.Workspace) {
			ws.Plugins.Enable = []string{"gh"}
			ws.Container.Skel = skel(".config/starship.toml")
		}},
		{name: "cocoon-volume", want: &want{warn.VolLabelCocoon, "cocoon", "/home/u/.cocoon", "~/.cocoon/x", 0}, setup: func(ws *config.Workspace) {
			ws.Container.Skel = skel(".cocoon/x")
		}},
		{name: "deepest-volume", want: &want{warn.VolLabelWorkspace, "y", "/home/u/.a/y", "~/.a/y/b", 0}, setup: func(ws *config.Workspace) {
			ws.Volumes = map[string]string{"x": home(".a"), "y": home(".a/y")}
			ws.Container.Skel = skel(".a/y/b")
		}},
		{name: "refresh-path-without-plugin", want: &want{warn.VolLabelWorkspace, "b", "/home/u/.bun", "~/.bun/x", 0}, setup: func(ws *config.Workspace) {
			ws.Volumes = map[string]string{"b": home(".bun")}
			ws.Container.Skel = skel(".bun/x")
		}},
		{name: "volume-below-skel-dir", want: &want{warn.VolLabelWorkspace, "f", "/home/u/.config2/foo", "~/.config2/foo", 0}, setup: func(ws *config.Workspace) {
			ws.Volumes = map[string]string{"f": home(".config2/foo")}
			ws.Container.Skel = []config.SkelEntry{{Source: "s/cfg", Target: ".config2"}}
		}},
		{name: "volume-below-skel-dir-not-in-source", setup: func(ws *config.Workspace) {
			ws.Volumes = map[string]string{"f": home(".config2/bar")}
			ws.Container.Skel = []config.SkelEntry{{Source: "s/cfg", Target: ".config2"}}
		}},
		{name: "local", setup: func(ws *config.Workspace) {
			ws.Container.Skel = skel(".local/share/b")
		}},
		{name: "refresh-plugin", setup: func(ws *config.Workspace) {
			ws.Plugins.Enable = []string{"bun"}
			ws.Container.Skel = skel(".bun/x")
		}},
		{name: "beside-refresh-dir-in-volume", want: &want{warn.VolLabelPlugin, "Codex", "/home/u/.codex", "~/.codex/config.toml", 0}, setup: func(ws *config.Workspace) {
			ws.Plugins.Enable = []string{"codex"}
			ws.Container.Skel = skel(".codex/config.toml")
		}},
		{name: "in-refresh-dir-in-volume", setup: func(ws *config.Workspace) {
			ws.Plugins.Enable = []string{"codex"}
			ws.Container.Skel = skel(".codex/packages/x")
		}},
		{name: "volumes-merged-with-refresh-plugin", setup: func(ws *config.Workspace) {
			ws.Plugins.Enable = []string{"bun"}
			ws.Volumes = map[string]string{"b": home(".bun")}
			ws.Container.Skel = skel(".bun/x")
		}},
		{name: "prefix-not-parent", setup: func(ws *config.Workspace) {
			ws.Volumes = map[string]string{"tool": home(".my-tool")}
			ws.Container.Skel = skel(".my-toolx/a")
		}},
		{name: "outside-every-volume", setup: func(ws *config.Workspace) {
			ws.Plugins.Enable = []string{"gh"}
			ws.Container.Skel = skel(".gitconfig")
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ws := overlapWS()
			tc.setup(ws)
			r := runOverlap(t, ws, buildDir)
			if r.err != nil {
				t.Fatalf("Generate() error = %v, want nil", r.err)
			}
			var got []warn.Warning
			for _, w := range r.warns {
				if w.Code == warn.SkelInVolume {
					got = append(got, w)
				}
			}
			if tc.want == nil {
				if len(got) != 0 {
					t.Fatalf("warnings = %+v, want no %s", got, warn.SkelInVolume)
				}
				return
			}
			if len(got) != 1 {
				t.Fatalf("warnings = %+v, want one %s", r.warns, warn.SkelInVolume)
			}
			wantArgs := []any{warn.Reason(tc.want.label, tc.want.labelArg), tc.want.path, tc.want.index, tc.want.seeded}
			if !reflect.DeepEqual(got[0].Args, wantArgs) {
				t.Errorf("args = %#v, want %#v", got[0].Args, wantArgs)
			}
		})
	}
}

// TestGenerate_SkelUnderBindDoesNotAlsoWarn pins that a skel file under a bind
// keeps the bind error alone, without the volume warning.
func TestGenerate_SkelUnderBindDoesNotAlsoWarn(t *testing.T) {
	t.Parallel()
	ws := overlapWS()
	ws.Container.Skel = []config.SkelEntry{{Source: "s/a", Target: ".cocoon/x"}}
	ws.Mounts = []config.Mount{{Source: "/a", Target: home(".cocoon/x")}}
	r := runOverlap(t, ws, "")
	errs := fieldErrors(t, r.err)
	if !hasFieldError(errs, "err_mount_skel_hidden", "container.skel.0.target") {
		t.Fatalf("errors = %+v, want err_mount_skel_hidden", errs)
	}
	for _, w := range r.warns {
		if w.Code == warn.SkelInVolume {
			t.Errorf("warnings = %+v, want no %s next to the bind error", r.warns, warn.SkelInVolume)
		}
	}
}
