package compose_test

import (
	"reflect"
	"regexp"
	"slices"
	"testing"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/generate/compose"
	"github.com/sukekyo26/cocoon/internal/plugin"
	"github.com/sukekyo26/cocoon/internal/warn"
)

// volWS builds a workspace with service "app", the given [volumes] and
// sidecars (sidecar name → its volumes table).
func volWS(service string, custom map[string]string, sidecars map[string]map[string]string) *config.Workspace {
	ws := overlapWS()
	ws.Container.ServiceName = service
	ws.Volumes = custom
	if len(sidecars) > 0 {
		ws.Services = map[string]config.SidecarService{}
		for name, vols := range sidecars {
			ws.Services[name] = config.SidecarService{Image: "busybox", Volumes: vols}
		}
	}
	return ws
}

func runVolumes(t *testing.T, ws *config.Workspace, plugins map[string]*plugin.Plugin) (string, []warn.Warning, error) {
	t.Helper()
	for id := range plugins {
		ws.Plugins.Enable = append(ws.Plugins.Enable, id)
	}
	slices.Sort(ws.Plugins.Enable)
	ctx := &generate.WorkspaceContext{WS: ws, Plugins: plugins, ConfigPath: "cocoon.toml"}
	sink := warn.New()
	out, err := compose.Generate(ctx, compose.Options{Plugins: plugins, Warnings: sink})
	return out, sink.All(), err
}

// volPlugin returns one plugin "p" with the given volume paths.
func volPlugin(paths ...string) map[string]*plugin.Plugin {
	return map[string]*plugin.Plugin{"p": {
		Metadata: plugin.Metadata{Name: "Plugin P"},
		Install:  plugin.Install{Volumes: paths},
	}}
}

func TestGenerate_RejectsTopVolumeClash(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		ws      *config.Workspace
		plugins map[string]*plugin.Plugin
		code    string
		loc     string
		args    []any // checked when set
	}{
		{
			"volumes-key-vs-sidecar",
			volWS("app", map[string]string{"db_a": home("a")}, map[string]map[string]string{"db": {"a": "/var/lib/a"}}),
			nil, "err_volume_key_clash", "services.db.volumes.a", nil,
		},
		{
			"sidecar-vs-sidecar",
			volWS("app", nil, map[string]map[string]string{"a": {"b_c": "/x"}, "a_b": {"c": "/y"}}),
			nil, "err_volume_key_clash", "services.a_b.volumes.c", nil,
		},
		{
			"plugin-vs-sidecar",
			volWS("app", nil, map[string]map[string]string{"db": {"a": "/var/lib/a"}}),
			volPlugin(home(".db_a")), "err_volume_key_clash", "services.db.volumes.a",
			[]any{"db_a", "[plugins] p"},
		},
		{
			"volumes-name-vs-sidecar",
			volWS("app", map[string]string{"db_a": home("a")}, map[string]map[string]string{"app_db": {"a": "/var/lib/a"}}),
			nil, "err_volume_name_clash", "services.app_db.volumes.a", nil,
		},
		{
			"reserved-name-vs-sidecar",
			volWS("my_app", nil, map[string]map[string]string{"my": {"app_local": "/data"}}),
			nil, "err_volume_name_clash", "services.my.volumes.app_local", nil,
		},
		{
			"plugin-name-vs-sidecar",
			volWS("app", nil, map[string]map[string]string{"app_x": {"y": "/data"}}),
			volPlugin(home(".x_y")), "err_volume_name_clash", "services.app_x.volumes.y", nil,
		},
		{
			"plugin-vs-reserved",
			volWS("app", nil, nil),
			volPlugin(home("data/local")), "err_volume_key_reserved_plugin", "plugins.enable",
			[]any{"p", "local", "cocoon (~/.local)"},
		},
		{
			"plugin-vs-plugin",
			volWS("app", nil, nil),
			map[string]*plugin.Plugin{
				"p": {Metadata: plugin.Metadata{Name: "Plugin P"}, Install: plugin.Install{Volumes: []string{home("a/x")}}},
				"q": {Metadata: plugin.Metadata{Name: "Plugin Q"}, Install: plugin.Install{Volumes: []string{home("b/x")}}},
			},
			"err_volume_key_clash_plugin", "plugins.enable",
			[]any{"q", "x", "[plugins] p"},
		},
		{
			"volumes-vs-plugin-other-path",
			volWS("app", map[string]string{"x": home("mine")}, nil),
			volPlugin(home(".x")), "err_volume_key_clash", "volumes.x", nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, _, err := runVolumes(t, tc.ws, tc.plugins)
			errs := fieldErrors(t, err)
			if len(errs) != 1 || !hasFieldError(errs, tc.code, tc.loc) {
				t.Fatalf("errors = %+v, want one %s at %s", errs, tc.code, tc.loc)
			}
			if tc.args != nil && !reflect.DeepEqual(errs[0].Args, tc.args) {
				t.Errorf("args = %#v, want %#v", errs[0].Args, tc.args)
			}
		})
	}
}

var volumeKeyLine = regexp.MustCompile(`(?m)^  ([^ ].*):\n    name: "(.*)"$`)

// TestGenerate_AcceptsDistinctTopVolumes pins the clash check to whole keys
// and names: these differ, so gen writes every one of them.
func TestGenerate_AcceptsDistinctTopVolumes(t *testing.T) {
	t.Parallel()
	const p = "${COMPOSE_PROJECT_NAME}_"
	cases := []struct {
		name    string
		ws      *config.Workspace
		plugins map[string]*plugin.Plugin
		want    []string // key=name pairs after local and cocoon
	}{
		{
			"same-key-in-volumes-and-sidecar",
			volWS("app", map[string]string{"a": home("a")}, map[string]map[string]string{"db": {"a": "/var/lib/a"}}),
			nil,
			[]string{"a=" + p + "app_a", "db_a=" + p + "db_a"},
		},
		{
			"same-key-in-two-sidecars",
			volWS("app", nil, map[string]map[string]string{"db": {"a": "/x"}, "db2": {"a": "/y"}}),
			nil,
			[]string{"db_a=" + p + "db_a", "db2_a=" + p + "db2_a"},
		},
		{
			"sidecar-prefixed-with-service",
			volWS("app", nil, map[string]map[string]string{"app_db": {"x": "/x"}}),
			nil,
			[]string{"app_db_x=" + p + "app_db_x"},
		},
		{
			"case-differs",
			volWS("app", map[string]string{"DB_A": home("a")}, map[string]map[string]string{"db": {"a": "/var/lib/a"}}),
			nil,
			[]string{"DB_A=" + p + "app_DB_A", "db_a=" + p + "db_a"},
		},
		{
			"two-plugins-one-path",
			volWS("app", nil, nil),
			map[string]*plugin.Plugin{
				"p1": {Metadata: plugin.Metadata{Name: "p1"}, Install: plugin.Install{Volumes: []string{home(".x")}}},
				"p2": {Metadata: plugin.Metadata{Name: "p2"}, Install: plugin.Install{Volumes: []string{home(".x")}}},
			},
			[]string{"x=" + p + "app_x"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			out, _, err := runVolumes(t, tc.ws, tc.plugins)
			if err != nil {
				t.Fatalf("Generate() error = %v, want nil", err)
			}
			var got []string
			for _, m := range volumeKeyLine.FindAllStringSubmatch(out, -1) {
				got = append(got, m[1]+"="+m[2])
			}
			want := append([]string{"local=" + p + "app_local", "cocoon=" + p + "app_cocoon"}, tc.want...)
			if !slices.Equal(got, want) {
				t.Errorf("volumes = %v, want %v", got, want)
			}
		})
	}
}

// TestGenerate_VolumesSamePathAndNameAsPluginWarns pins that a [volumes] entry
// naming a plugin's volume at the plugin's own place merges into it with a
// warning: the compose has one such volume, so there is nothing to refuse.
func TestGenerate_VolumesSamePathAndNameAsPluginWarns(t *testing.T) {
	t.Parallel()
	_, warns, err := runVolumes(t, volWS("app", map[string]string{"x": home(".x")}, nil), volPlugin(home(".x")))
	if err != nil {
		t.Fatalf("Generate() error = %v, want nil", err)
	}
	if len(warns) != 1 || warns[0].Code != warn.VolumeDupWorkspace {
		t.Errorf("diagnostics = %+v, want one %s", warns, warn.VolumeDupWorkspace)
	}
}
