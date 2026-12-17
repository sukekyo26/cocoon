package compose_test

import (
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/generate/compose"
	"github.com/sukekyo26/cocoon/internal/plugin"
	"github.com/sukekyo26/cocoon/internal/warn"
)

// updateGolden, when set with `go test -update-golden`, rewrites the
// testdata/*.expected files from the current generator output instead of
// asserting against them. Mirrors the dockerfile package convention.
var updateGolden = flag.Bool("update-golden", false, "rewrite testdata/*.expected from current generator output")

// TestGenerate_EnvValueWithDoubleQuote verifies that an [env] value containing
// a double quote is escaped in the emitted YAML (every environment value is
// double-quoted) and round-trips back to the original string when parsed.
func TestGenerate_EnvValueWithDoubleQuote(t *testing.T) {
	t.Parallel()
	ws := &config.Workspace{
		Container: config.ContainerSpec{
			ServiceName: "dev", Username: "dev", Image: "ubuntu", ImageVersion: "24.04",
		},
		Plugins: config.PluginsSpec{Enable: []string{}},
		Env:     map[string]string{"FOO": `a"b`},
	}
	warns := warn.New()
	ctx := &generate.WorkspaceContext{WS: ws, Plugins: map[string]*plugin.Plugin{}, Warnings: warns}
	got, err := compose.Generate(ctx, compose.Options{Plugins: map[string]*plugin.Plugin{}, Warnings: warns})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if !strings.Contains(got, `"FOO=a\"b"`) {
		t.Errorf("expected escaped env value `\"FOO=a\\\"b\"` in:\n%s", got)
	}
	var doc struct {
		Services map[string]struct {
			Environment []string `yaml:"environment"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal([]byte(got), &doc); err != nil {
		t.Fatalf("Unmarshal generated compose: %v", err)
	}
	found := false
	for _, e := range doc.Services["dev"].Environment {
		if e == `FOO=a"b` {
			found = true
		}
	}
	if !found {
		t.Errorf("env did not round-trip to `FOO=a\"b`: %v", doc.Services["dev"].Environment)
	}
}

func TestGenerate_Snapshot(t *testing.T) {
	t.Parallel()

	repoRoot := repoRoot(t)
	pluginsDir := filepath.Join(repoRoot, "internal", "plugin", "catalog")

	// Two fixtures lock both mount_root branches: ".." emits the
	// sibling-repo bind mount (`../..:/home/.../workspace`) and "."
	// emits the project-only mount plus the working_dir override.
	cases := []struct {
		name        string
		fixture     string
		expectation string
	}{
		{
			name:        "parent_mount",
			fixture:     "snapshot.workspace.toml",
			expectation: "snapshot.expected",
		},
		{
			name:        "cwd_mount",
			fixture:     "snapshot-cwd.workspace.toml",
			expectation: "snapshot-cwd.expected",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			wsPath := filepath.Join(repoRoot, "tests", "fixtures", tc.fixture)
			ws, err := config.LoadWorkspace(wsPath)
			if err != nil {
				t.Fatalf("load workspace: %v", err)
			}

			warns := warn.New()
			plugins, err := plugin.LoadEnabledFromFS(os.DirFS(pluginsDir), ws.Plugins.Enable, "", pluginsDir)
			if err != nil {
				t.Fatalf("load plugins: %v", err)
			}
			if cerr := plugin.CheckConflicts(plugins); cerr != nil {
				t.Fatalf("plugin conflicts: %v", cerr)
			}

			ctx := &generate.WorkspaceContext{
				WS: ws, PluginsFS: os.DirFS(pluginsDir), Plugins: plugins, Warnings: warns,
			}
			got, err := compose.Generate(ctx, compose.Options{Plugins: plugins, Warnings: warns})
			if err != nil {
				t.Fatalf("generate: %v", err)
			}

			path := filepath.Join("testdata", tc.expectation)
			if *updateGolden {
				if werr := os.WriteFile(path, []byte(got), 0o600); werr != nil {
					t.Fatalf("update golden: %v", werr)
				}
				return
			}
			wantBytes, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read expected: %v", err)
			}
			if got != string(wantBytes) {
				t.Errorf("output mismatch (run with -update-golden to refresh)\n--- got ---\n%s\n--- want ---\n%s", got, string(wantBytes))
			}
		})
	}
}

// TestGenerate_DeepMountChain verifies that a multi-level mount_root chain
// emits the grandparent bind mount (one extra ".." for the compose-relative
// path) and, like the single ".." parent mount, omits the working_dir override
// that only a cwd-only mount carries.
func TestGenerate_DeepMountChain(t *testing.T) {
	t.Parallel()
	ws := &config.Workspace{
		Workspace: &config.WorkspaceSpec{MountRoot: "../.."},
		Container: config.ContainerSpec{
			ServiceName: "dev", Username: "dev", Image: "ubuntu", ImageVersion: "24.04",
		},
		Plugins: config.PluginsSpec{Enable: []string{}},
	}
	warns := warn.New()
	ctx := &generate.WorkspaceContext{WS: ws, Plugins: map[string]*plugin.Plugin{}, Warnings: warns}
	got, err := compose.Generate(ctx, compose.Options{Plugins: map[string]*plugin.Plugin{}, Warnings: warns})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if !strings.Contains(got, "source: \"../../..\"\n        target: \"/home/dev/workspace\"\n") {
		t.Errorf("expected grandparent bind mount in:\n%s", got)
	}
	if strings.Contains(got, "working_dir") {
		t.Errorf("parent mount must not emit working_dir:\n%s", got)
	}
}

// TestGenerate_OnlyOwnBindsRequireHostPath pins which binds Docker must not
// create a missing source for: the workspace and [home_files], which always
// exist on the right host. A [[mounts]] source, also a sidecar's, stays in the
// short form, so Docker still creates a missing directory.
func TestGenerate_OnlyOwnBindsRequireHostPath(t *testing.T) {
	t.Parallel()
	ws := &config.Workspace{
		Container: config.ContainerSpec{
			ServiceName: "dev", Username: "dev", Image: "ubuntu", ImageVersion: "24.04",
		},
		Plugins:   config.PluginsSpec{Enable: []string{}},
		HomeFiles: &config.HomeFilesSpec{Files: []string{".gitconfig"}},
		Mounts:    []config.Mount{{Source: "./my data", Target: "/data"}},
		Services: map[string]config.SidecarService{
			"db": {Image: "busybox", Mounts: []config.SidecarMount{{Source: "${DB_DIR}", Target: "/db"}}},
		},
	}
	warns := warn.New()
	ctx := &generate.WorkspaceContext{WS: ws, Plugins: map[string]*plugin.Plugin{}, Warnings: warns}
	got, err := compose.Generate(ctx, compose.Options{Plugins: map[string]*plugin.Plugin{}, Warnings: warns})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	var doc struct {
		Services map[string]struct {
			Volumes []yaml.Node `yaml:"volumes"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal([]byte(got), &doc); err != nil {
		t.Fatalf("Unmarshal generated compose: %v", err)
	}
	type bind struct {
		Type   string `yaml:"type"`
		Source string `yaml:"source"`
		Target string `yaml:"target"`
		Bind   struct {
			CreateHostPath *bool `yaml:"create_host_path"`
		} `yaml:"bind"`
	}
	var short, long []string
	for _, svc := range []string{"dev", "db"} {
		for _, n := range doc.Services[svc].Volumes {
			if n.Kind == yaml.ScalarNode {
				short = append(short, n.Value)
				continue
			}
			var b bind
			if err := n.Decode(&b); err != nil {
				t.Fatalf("decode volume: %v", err)
			}
			if b.Type != "bind" || b.Bind.CreateHostPath == nil || *b.Bind.CreateHostPath {
				t.Errorf("%s -> %s: want type bind with create_host_path: false, got %+v", b.Source, b.Target, b)
			}
			long = append(long, b.Source+" -> "+b.Target)
		}
	}
	wantLong := []string{
		".. -> /home/dev/workspace/dev",
		"${HOME:?HOME must be set on the host}/.gitconfig -> /home/dev/.gitconfig",
	}
	if !slices.Equal(long, wantLong) {
		t.Errorf("long-form binds = %q, want %q", long, wantLong)
	}
	for _, want := range []string{"./my data:/data", "${DB_DIR}:/db"} {
		if !slices.Contains(short, want) {
			t.Errorf("short-form mounts %q miss %q", short, want)
		}
	}
}

// TestGenerate_CertificatesDisabled_NoAdditionalContexts verifies that
// when [certificates] is absent (or enable=false), the compose generator
// emits no `additional_contexts` mapping at all. Cert-free teams commit
// a compose file that has no cocoon_user_certs build context wiring.
func TestGenerate_CertificatesDisabled_NoAdditionalContexts(t *testing.T) {
	t.Parallel()

	repoRoot := repoRoot(t)
	pluginsDir := filepath.Join(repoRoot, "internal", "plugin", "catalog")
	wsPath := filepath.Join(repoRoot, "tests", "fixtures", "snapshot.workspace.toml")

	ws, err := config.LoadWorkspace(wsPath)
	if err != nil {
		t.Fatalf("load workspace: %v", err)
	}
	ws.Certificates = nil

	warns := warn.New()
	plugins, err := plugin.LoadEnabledFromFS(os.DirFS(pluginsDir), ws.Plugins.Enable, "", pluginsDir)
	if err != nil {
		t.Fatalf("load plugins: %v", err)
	}
	if cerr := plugin.CheckConflicts(plugins); cerr != nil {
		t.Fatalf("plugin conflicts: %v", cerr)
	}

	ctx := &generate.WorkspaceContext{
		WS: ws, PluginsFS: os.DirFS(pluginsDir), Plugins: plugins, Warnings: warns,
	}
	got, err := compose.Generate(ctx, compose.Options{Plugins: plugins, Warnings: warns})
	if err != nil {
		t.Fatalf("generate: %v", err)
	}

	for _, mustNot := range []string{
		"additional_contexts",
		"cocoon_user_certs",
		".cocoon/certs",
	} {
		if strings.Contains(got, mustNot) {
			t.Errorf("compose with [certificates] disabled must not contain %q\n--- got ---\n%s", mustNot, got)
		}
	}
}

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	// internal/generate/compose -> repo root
	return filepath.Clean(filepath.Join(wd, "..", "..", ".."))
}

// TestGenerate_DockerSocketNoUserNoGroupAdd verifies that enabling
// docker_socket adds the socket bind mount but emits neither a `user:`
// override nor `group_add`: UID/GID and the docker group are resolved at
// container start by docker-entrypoint.sh, keeping the compose file
// host-independent.
func TestGenerate_DockerSocketNoUserNoGroupAdd(t *testing.T) {
	t.Parallel()

	socketOn := true
	ws := &config.Workspace{
		Container: config.ContainerSpec{
			ServiceName:  "dev",
			Username:     "dev",
			Image:        "ubuntu",
			ImageVersion: "24.04",
			DockerSocket: &socketOn,
		},
	}
	ctx := &generate.WorkspaceContext{WS: ws}
	got, err := compose.Generate(ctx, compose.Options{})
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if !strings.Contains(got, "/var/run/docker.sock:/var/run/docker.sock") {
		t.Errorf("docker_socket should still add the socket bind mount:\n%s", got)
	}
	for _, bad := range []string{"group_add", "${UID}", "${GID}", "${DOCKER_GID}"} {
		if strings.Contains(got, bad) {
			t.Errorf("host-independent compose must not contain %q:\n%s", bad, got)
		}
	}
}

// TestGenerate_GroupAddDevice pins that a "device:<path>" entry reaches the
// entrypoint as COCOON_GROUP_DEVICES and never Compose's group_add, which would
// take it for a group name.
func TestGenerate_GroupAddDevice(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name             string
		groupAdd         []string
		wantEnv          bool
		wantGroups, deny string
	}{
		{"only devices", []string{"device:/dev/kvm", "device:/dev/dri/card0"}, true, "", "group_add:"},
		{"mixed", []string{"device:/dev/kvm", "audio", "device:/dev/dri/card0", "992"}, true, "    group_add:\n      - \"audio\"\n      - \"992\"\n    devices:", "device:/"},
		{"no device", []string{"audio"}, false, "    group_add:\n      - \"audio\"\n    devices:", "COCOON_GROUP_DEVICES"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ws := &config.Workspace{Container: config.ContainerSpec{
				ServiceName: "dev", Username: "dev", Image: "ubuntu", ImageVersion: "24.04",
				GroupAdd: tc.groupAdd, Devices: []string{"/dev/kvm:/dev/kvm", "/dev/dri:/dev/dri"},
			}}
			got, err := compose.Generate(&generate.WorkspaceContext{WS: ws}, compose.Options{})
			if err != nil {
				t.Fatalf("generate: %v", err)
			}
			if has := strings.Contains(got, `- "COCOON_GROUP_DEVICES=/dev/kvm:/dev/dri/card0"`); has != tc.wantEnv {
				t.Errorf("COCOON_GROUP_DEVICES present = %v, want %v:\n%s", has, tc.wantEnv, got)
			}
			if !strings.Contains(got, tc.wantGroups) {
				t.Errorf("want %q in:\n%s", tc.wantGroups, got)
			}
			if strings.Contains(got, tc.deny) {
				t.Errorf("must not contain %q:\n%s", tc.deny, got)
			}
		})
	}
}

// TestGenerate_PasswordSudo pins the build-secret wiring for password sudo:
// the service build references the secret (short syntax) and a top-level
// secrets: block sources it from the gitignored .env.local. The default
// (no [container.sudo]) emits neither.
func TestGenerate_PasswordSudo(t *testing.T) {
	t.Parallel()

	mode := config.SudoModePassword
	ws := &config.Workspace{
		Container: config.ContainerSpec{
			ServiceName: "dev", Username: "dev", Image: "ubuntu", ImageVersion: "24.04",
			Sudo: &config.SudoSpec{Mode: &mode},
		},
	}
	got, err := compose.Generate(&generate.WorkspaceContext{WS: ws}, compose.Options{})
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if !strings.Contains(got, `- "sudo_password"`) {
		t.Errorf("password compose missing build.secrets reference:\n%s", got)
	}
	if !strings.Contains(got, "\nsecrets:\n  sudo_password:\n    file: \".env.local\"\n") {
		t.Errorf("password compose missing top-level secrets block:\n%s", got)
	}

	wsDefault := &config.Workspace{
		Container: config.ContainerSpec{
			ServiceName: "dev", Username: "dev", Image: "ubuntu", ImageVersion: "24.04",
		},
	}
	gotDefault, err := compose.Generate(&generate.WorkspaceContext{WS: wsDefault}, compose.Options{})
	if err != nil {
		t.Fatalf("generate default: %v", err)
	}
	if strings.Contains(gotDefault, "sudo_password") {
		t.Errorf("default compose must not mention sudo_password:\n%s", gotDefault)
	}
}
