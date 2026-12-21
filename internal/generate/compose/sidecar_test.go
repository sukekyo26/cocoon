package compose_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/generate/compose"
	"github.com/sukekyo26/cocoon/internal/plugin"
	"github.com/sukekyo26/cocoon/internal/warn"
)

// TestGenerate_WithSidecars exercises buildSidecar / buildSidecarMounts which
// the snapshot fixture does not cover.
func TestGenerate_WithSidecars(t *testing.T) {
	t.Parallel()

	restart := config.RestartUnlessStopped
	seccomp := "unconfined"
	ws := &config.Workspace{
		Container: config.ContainerSpec{
			ServiceName: "dev", Username: "dev", Image: "ubuntu", ImageVersion: "24.04",
		},
		Plugins: config.PluginsSpec{Enable: []string{}},
		Services: map[string]config.SidecarService{
			"db": {
				Image:   "postgres:16",
				Ports:   []any{"5432:5432"},
				Env:     map[string]string{"POSTGRES_DB": "app"},
				Volumes: map[string]string{"pgdata": "/var/lib/postgresql/data"},
				Healthcheck: config.HealthcheckSpec{
					"test":     []any{"CMD-SHELL", "pg_isready"},
					"interval": "5s",
				},
				Restart: &restart,
			},
			"cache": {
				Image:     "redis:7-alpine",
				Ports:     []any{"6379"},
				DependsOn: []string{"db"},
			},
			"emu": {
				Image:        "redroid/redroid:13.0.0-latest",
				Privileged:   true,
				Devices:      []string{"/dev/binder:/dev/binder"},
				Capabilities: &config.CapabilitiesSpec{Add: []string{"SYS_ADMIN"}, Drop: []string{"NET_RAW"}},
				SecurityOpt:  &config.SecurityOptSpec{Seccomp: &seccomp},
			},
		},
	}

	ctx := &generate.WorkspaceContext{
		WS: ws, PluginsFS: nil, Plugins: map[string]*plugin.Plugin{}, Warnings: warn.New(),
	}
	got, err := compose.Generate(ctx, compose.Options{
		Plugins: map[string]*plugin.Plugin{}, Warnings: warn.New(),
	})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	for _, sub := range []string{
		"postgres:16",
		"redis:7-alpine",
		"depends_on:",
		"healthcheck:",
		`restart: "unless-stopped"`,
		"pgdata:", // named volume from sidecar volumes
		"redroid/redroid:13.0.0-latest",
		"privileged: true",
		"/dev/binder:/dev/binder",
		"cap_add:",
		"SYS_ADMIN", // cap_add value, not just the key
		"cap_drop:",
		"NET_RAW", // cap_drop value, not just the key
		"security_opt:",
		"seccomp=unconfined",
	} {
		if !strings.Contains(got, sub) {
			t.Errorf("missing %q in:\n%s", sub, got)
		}
	}
}

// TestGenerate_SidecarCommandAndPortsShapes pins that a sidecar's command and
// ports reach docker-compose.yml in the shape they were written: an array
// command as a sequence, a table port as a long-syntax mapping, strings as
// strings (not Go's %v rendering of a slice or map).
func TestGenerate_SidecarCommandAndPortsShapes(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name        string
		command     any
		ports       []any
		wantCommand any
		wantPorts   []any
	}{
		{
			name:        "array command and table ports",
			command:     []any{"redis-server", "--appendonly", "yes"},
			ports:       []any{map[string]any{"target": int64(6379), "host_ip": "127.0.0.1"}, "6380:6380"},
			wantCommand: []any{"redis-server", "--appendonly", "yes"},
			wantPorts:   []any{map[string]any{"target": 6379, "host_ip": "127.0.0.1"}, "6380:6380"},
		},
		{
			name:        "string command",
			command:     "redis-server --appendonly yes",
			ports:       []any{map[string]any{"target": int64(80), "published": "8000-8010", "protocol": "udp"}},
			wantCommand: "redis-server --appendonly yes",
			wantPorts:   []any{map[string]any{"target": 80, "published": "8000-8010", "protocol": "udp"}},
		},
		{
			name:        "empty array command",
			command:     []any{},
			wantCommand: []any{},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ws := &config.Workspace{
				Container: config.ContainerSpec{
					ServiceName: "dev", Username: "dev", Image: "ubuntu", ImageVersion: "24.04",
				},
				Plugins: config.PluginsSpec{Enable: []string{}},
				Services: map[string]config.SidecarService{
					"db": {Image: "redis:7", Command: tc.command, Ports: tc.ports},
				},
			}
			ctx := &generate.WorkspaceContext{
				WS: ws, PluginsFS: nil, Plugins: map[string]*plugin.Plugin{}, Warnings: warn.New(),
			}
			got, err := compose.Generate(ctx, compose.Options{
				Plugins: map[string]*plugin.Plugin{}, Warnings: warn.New(),
			})
			require.NoError(t, err)
			var doc struct {
				Services map[string]map[string]any `yaml:"services"`
			}
			require.NoError(t, yaml.Unmarshal([]byte(got), &doc))
			db, ok := doc.Services["db"]
			require.True(t, ok, "no db service in:\n%s", got)
			require.Equal(t, tc.wantCommand, db["command"])
			if tc.wantPorts == nil {
				require.NotContains(t, db, "ports")
				return
			}
			require.Equal(t, tc.wantPorts, db["ports"])
		})
	}
}

// TestGenerate_SidecarPathsExpandUsername pins that a sidecar's container
// paths carry the literal user name (a shell USERNAME must not override it)
// while a host-side source is left to compose interpolation.
func TestGenerate_SidecarPathsExpandUsername(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		spec    config.SidecarService
		want    string
		notWant string
	}{
		{
			name:    "volume_path",
			spec:    config.SidecarService{Image: "redis:7", Volumes: map[string]string{"data": "/home/${USERNAME}/data"}},
			want:    `"side_data:/home/u/data"`,
			notWant: ":/home/${USERNAME}/data",
		},
		{
			name: "mount_target",
			spec: config.SidecarService{Image: "redis:7", Mounts: []config.SidecarMount{
				{Source: "${HOME}/${USERNAME}", Target: "/home/${USERNAME}/x"},
			}},
			want:    `"${HOME}/${USERNAME}:/home/u/x"`,
			notWant: ":/home/${USERNAME}/x",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ws := &config.Workspace{
				Container: config.ContainerSpec{
					ServiceName: "dev", Username: "u", Image: "ubuntu", ImageVersion: "24.04",
				},
				Plugins:  config.PluginsSpec{Enable: []string{}},
				Services: map[string]config.SidecarService{"side": tc.spec},
			}
			ctx := &generate.WorkspaceContext{WS: ws, Plugins: map[string]*plugin.Plugin{}, Warnings: warn.New()}
			got, err := compose.Generate(ctx, compose.Options{Plugins: map[string]*plugin.Plugin{}, Warnings: warn.New()})
			if err != nil {
				t.Fatalf("Generate: %v", err)
			}
			if !strings.Contains(got, tc.want) {
				t.Errorf("missing %s in:\n%s", tc.want, got)
			}
			if strings.Contains(got, tc.notWant) {
				t.Errorf("unexpected %s in:\n%s", tc.notWant, got)
			}
		})
	}
}

// TestGenerate_WithResources exercises applyResources which is partially
// covered by the snapshot fixture but not for all field combinations.
func TestGenerate_WithResources(t *testing.T) {
	t.Parallel()
	ptr := func(s string) *string { return &s }
	cpus := 2.5
	pids := 1024
	nofileSoft, nofileHard := 4096, 8192
	ws := &config.Workspace{
		Container: config.ContainerSpec{
			ServiceName: "dev", Username: "dev", Image: "ubuntu", ImageVersion: "24.04",
			Resources: &config.Resources{
				ShmSize:         ptr("2g"),
				PidsLimit:       &pids,
				StopGracePeriod: ptr("30s"),
				CPUs:            &cpus,
				Memory:          ptr("8g"),
				NofileSoft:      &nofileSoft,
				NofileHard:      &nofileHard,
			},
		},
		Plugins: config.PluginsSpec{Enable: []string{}},
	}
	ctx := &generate.WorkspaceContext{WS: ws, Plugins: map[string]*plugin.Plugin{}, Warnings: warn.New()}
	got, err := compose.Generate(ctx, compose.Options{Plugins: map[string]*plugin.Plugin{}, Warnings: warn.New()})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	for _, sub := range []string{"shm_size", "pids_limit", "stop_grace_period", "ulimits"} {
		if !strings.Contains(got, sub) {
			t.Errorf("missing %q in:\n%s", sub, got)
		}
	}
}

// TestGenerate_ResourcesEmptyAndNoLimitValues pins that an empty string field
// writes cocoon's default (memory: nothing), and that pids_limit -1 and a
// stop_grace_period of 0s are written as they are.
func TestGenerate_ResourcesEmptyAndNoLimitValues(t *testing.T) {
	t.Parallel()
	ptr := func(s string) *string { return &s }
	pids := -1
	cases := []struct {
		name      string
		resources *config.Resources
		want      []string
		dont      []string
	}{
		{
			"empty-strings", &config.Resources{ShmSize: ptr(""), StopGracePeriod: ptr(""), Memory: ptr("")},
			[]string{`shm_size: "1gb"`, `stop_grace_period: "30s"`},
			[]string{"mem_limit", `shm_size: ""`, `stop_grace_period: ""`},
		},
		{
			"no-limit-values", &config.Resources{PidsLimit: &pids, StopGracePeriod: ptr("0s")},
			[]string{"pids_limit: -1", `stop_grace_period: "0s"`},
			nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ws := &config.Workspace{
				Container: config.ContainerSpec{
					ServiceName: "dev", Username: "dev", Image: "ubuntu", ImageVersion: "24.04",
					Resources: tc.resources,
				},
				Plugins: config.PluginsSpec{Enable: []string{}},
			}
			ctx := &generate.WorkspaceContext{WS: ws, Plugins: map[string]*plugin.Plugin{}, Warnings: warn.New()}
			got, err := compose.Generate(ctx, compose.Options{Plugins: map[string]*plugin.Plugin{}, Warnings: warn.New()})
			if err != nil {
				t.Fatalf("Generate: %v", err)
			}
			for _, w := range tc.want {
				if !strings.Contains(got, w) {
					t.Errorf("missing %q in:\n%s", w, got)
				}
			}
			for _, d := range tc.dont {
				if strings.Contains(got, d) {
					t.Errorf("unexpected %q in:\n%s", d, got)
				}
			}
		})
	}
}
