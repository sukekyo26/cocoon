package dockerfile_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/plugin"
	"github.com/sukekyo26/cocoon/internal/warn"
)

// TestGenerate_PluginToggleKeepsEarlierLayers pins the layer-cache claim:
// enabling a plugin without volumes (uv) leaves every byte before its own
// install RUN unchanged — the rc line, and the RUNs of the plugins emitted
// before it. Only the RUNs after it, the final ENV PATH and the plugin PATH
// file change.
//
//nolint:paralleltest // generateFixture loads the shared snapshot fixture
func TestGenerate_PluginToggleKeepsEarlierLayers(t *testing.T) {
	for _, shell := range []string{"bash", "fish"} {
		t.Run(shell, func(t *testing.T) {
			gen := func(drop string) string {
				return generateFixture(t, func(ws *config.Workspace) {
					ws.Container.Shell = &config.ContainerShellSpec{Default: &shell}
					ws.Plugins.Enable = slices.DeleteFunc(slices.Clone(ws.Plugins.Enable),
						func(e string) bool { return e == drop || strings.HasPrefix(e, drop+"=") })
					delete(ws.Plugins.Versions, drop)
				}, func(m map[string]*plugin.Plugin) {
					// uv's own dir is shared with other plugins; give it one
					// of its own so the plugin set's dir list really changes.
					if p, ok := m["uv"]; ok {
						p.Install.Path = append(slices.Clone(p.Install.Path), "/opt/uv-only/bin")
					}
				}, warn.New())
			}
			with, without := gen("none"), gen("uv")
			i := strings.Index(with, "# Install uv\n")
			if i < 0 || strings.Contains(without, "# Install uv\n") {
				t.Fatal("fixture must enable uv")
			}
			if !strings.Contains(with, "/opt/uv-only/bin") {
				t.Fatal("uv's own dir is missing; the check would prove nothing")
			}
			if with[:i] != without[:i] {
				t.Errorf("enabling uv changed the Dockerfile before its install RUN")
			}
		})
	}
}

// TestGenerate_PluginPathExpandsUsername pins that the rc-side file carries
// the literal user name: ${USERNAME} is a build ARG and empty at runtime.
//
//nolint:paralleltest // generateFixture loads the shared snapshot fixture
func TestGenerate_PluginPathExpandsUsername(t *testing.T) {
	df := generateForDedup(t, "bash", nil, warn.New())
	_, file, ok := strings.Cut(df, "cat >/etc/cocoon/plugin-path.sh <<'COCOON_PLUGIN_PATH'\n")
	if !ok {
		t.Fatal("no plugin PATH file in the Dockerfile")
	}
	file, _, _ = strings.Cut(file, "COCOON_PLUGIN_PATH\n")
	if strings.Contains(file, "${USERNAME}") || !strings.Contains(file, "/home/") {
		t.Errorf("plugin PATH file must carry the expanded user name:\n%s", file)
	}
	if n := strings.Count(df, "/etc/cocoon/plugin-path.sh; fi"); n != 1 {
		t.Errorf("rc line appears %d times, want 1", n)
	}
}
