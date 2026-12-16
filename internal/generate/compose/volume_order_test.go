package compose_test

import (
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/generate/compose"
	"github.com/sukekyo26/cocoon/internal/plugin"
	"github.com/sukekyo26/cocoon/internal/warn"
)

// orderPlugins: studio and gh share ~/.config, so which of them comes first in
// enable decides where an unsorted list puts it.
func orderPlugins() map[string]*plugin.Plugin {
	plug := func(name string, paths ...string) *plugin.Plugin {
		return &plugin.Plugin{Metadata: plugin.Metadata{Name: name}, Install: plugin.Install{Volumes: paths}}
	}
	return map[string]*plugin.Plugin{
		"node":   plug("Node", home(".npm-global"), home(".npm")),
		"go":     plug("Go", home("go")),
		"gh":     plug("GitHub CLI", home(".config")),
		"studio": plug("Studio", home(".config")),
	}
}

// generateEnabled runs Generate with enable in the given order; volCtx would
// sort it.
func generateEnabled(t *testing.T, custom map[string]string, enable ...string) (string, []warn.Warning) {
	t.Helper()
	plugins := orderPlugins()
	ctx := volCtx(volWS("app", custom, nil), plugins)
	ctx.WS.Plugins.Enable = enable
	out, err := compose.Generate(ctx, compose.Options{Plugins: plugins, Warnings: ctx.Warnings})
	if err != nil {
		t.Fatalf("Generate(enable = %v) error = %v, want nil", enable, err)
	}
	return out, ctx.Warnings.All()
}

var volumeMountLine = regexp.MustCompile(`(?m)^      - "([\w-]+):/home/`)

func submatches(rx *regexp.Regexp, s string) []string {
	found := rx.FindAllStringSubmatch(s, -1)
	out := make([]string, 0, len(found))
	for _, m := range found {
		out = append(out, m[1])
	}
	return out
}

// TestGenerate_PluginVolumesInNameOrder pins both volume lists: cocoon's own,
// then the plugins' by volume name, then [volumes] by name.
func TestGenerate_PluginVolumesInNameOrder(t *testing.T) {
	t.Parallel()
	out, _ := generateEnabled(t, map[string]string{"zeta": home("zeta"), "alpha": home("alpha")}, "node", "go", "gh")
	want := []string{"local", "cocoon", "config", "go", "npm", "npm-global", "alpha", "zeta"}
	if got := submatches(volumeMountLine, out); !slices.Equal(got, want) {
		t.Errorf("service volumes = %v, want %v", got, want)
	}
	if got := submatches(volumeKeyLine, out); !slices.Equal(got, want) {
		t.Errorf("top-level volumes = %v, want %v", got, want)
	}
}

func TestGenerate_EnableOrderDoesNotChangeCompose(t *testing.T) {
	t.Parallel()
	want, _ := generateEnabled(t, nil, "node", "go", "gh", "studio")
	for _, enable := range [][]string{
		{"studio", "gh", "go", "node"},
		{"gh", "studio", "node", "go"},
	} {
		if got, _ := generateEnabled(t, nil, enable...); got != want {
			t.Errorf("enable = %v gave another compose:\n%s\nwant:\n%s", enable, got, want)
		}
	}
}

// TestGenerate_EnablingPluginMovesNoLine pins what a reviewer of .devcontainer
// sees: enabling a plugin only adds the lines of its own new volumes.
func TestGenerate_EnablingPluginMovesNoLine(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		added  string
		volume string // the volume it adds; "" when another plugin has it already
	}{
		{"shared-path", "studio", ""},
		{"own-path", "go", "go"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			before, _ := generateEnabled(t, nil, "node", "gh")
			got, _ := generateEnabled(t, nil, tc.added, "node", "gh")
			if tc.volume != "" {
				for _, added := range []string{
					"      - \"" + tc.volume + ":/home/u/" + tc.volume + "\"\n",
					"  " + tc.volume + ":\n    name: \"${COMPOSE_PROJECT_NAME}_app_" + tc.volume + "\"\n",
				} {
					if strings.Count(got, added) != 1 {
						t.Fatalf("compose lacks %q:\n%s", added, got)
					}
					got = strings.Replace(got, added, "", 1)
				}
			}
			if got != before {
				t.Errorf("enabling %s changed other lines:\n%s\nwant:\n%s", tc.added, got, before)
			}
		})
	}
}

// TestGenerate_SharedVolumeWarningNamesFirstEnabled pins that the name order
// of the output leaves the plugin a message names alone.
func TestGenerate_SharedVolumeWarningNamesFirstEnabled(t *testing.T) {
	t.Parallel()
	cases := []struct {
		want   string
		enable []string
	}{
		{"Studio", []string{"studio", "gh"}},
		{"GitHub CLI", []string{"gh", "studio"}},
	}
	for _, tc := range cases {
		t.Run(tc.want, func(t *testing.T) {
			t.Parallel()
			_, warns := generateEnabled(t, map[string]string{"mine": home(".config")}, tc.enable...)
			if len(warns) != 1 || warns[0].Code != warn.VolumeDupWorkspace {
				t.Fatalf("diagnostics = %+v, want one %s", warns, warn.VolumeDupWorkspace)
			}
			if want := warn.Reason(warn.VolLabelPlugin, tc.want); !slices.ContainsFunc(warns[0].Args, func(a any) bool {
				return reflect.DeepEqual(a, want)
			}) {
				t.Errorf("warning args = %+v, want the plugin %s", warns[0].Args, tc.want)
			}
		})
	}
}
