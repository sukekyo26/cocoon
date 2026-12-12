package dockerfile //nolint:testpackage // exercises unexported generatePluginInstalls / pluginPathScript directly.

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/plugin"
	"github.com/sukekyo26/cocoon/internal/warn"
)

var rxRunPath = regexp.MustCompile(` PATH="([^"]*):\$PATH" bash <<'COCOON_PLUGIN_EOF'`)

// runPathAfter returns the PATH prefix of the first install RUN after header
// ("" when that RUN carries none).
func runPathAfter(t *testing.T, out, header string) string {
	t.Helper()
	i := strings.Index(out, header+"\n")
	if i < 0 {
		t.Fatalf("no %q in:\n%s", header, out)
	}
	run, _, ok := strings.Cut(out[i:], "<<'COCOON_PLUGIN_EOF'")
	if !ok {
		t.Fatalf("no install RUN after %q", header)
	}
	m := rxRunPath.FindStringSubmatch(run + "<<'COCOON_PLUGIN_EOF'")
	if m == nil {
		return ""
	}
	return m[1]
}

func pathPlugin(name string, root bool, dirs ...string) *plugin.Plugin {
	return &plugin.Plugin{
		Metadata: plugin.Metadata{Name: name},                    //nolint:exhaustruct // unused metadata fields
		Install:  plugin.Install{RequiresRoot: root, Path: dirs}, //nolint:exhaustruct // unused install fields
	} //nolint:exhaustruct // Apt / Version not exercised
}

// TestGeneratePluginInstalls_BuildPathMatchesInstallOrder pins the PATH each
// install RUN gets: the dirs of the plugins whose RUNs come before it in the
// emitted order (root bucket, then the rest), the later first, as the old
// per-plugin ENV PATH lines gave it. install_user.sh gets every dir, and the
// final ENV appends them all behind the image's PATH.
func TestGeneratePluginInstalls_BuildPathMatchesInstallOrder(t *testing.T) {
	t.Parallel()
	plugins := map[string]*plugin.Plugin{
		"a": pathPlugin("A", true, "/a"),
		"b": pathPlugin("B", true, "/b1", "/b2"),
		"c": pathPlugin("C", false, "/c"),
		"d": pathPlugin("D", false, "/d", "/a"),
		"e": pathPlugin("E", false, "/e"),
		"f": pathPlugin("F", false, "/f"), // path only: no script, no env
	}
	dir := t.TempDir()
	for _, id := range []string{"a", "b", "c", "d", "e"} {
		seedPluginInstall(t, dir, id)
	}
	if err := os.WriteFile(filepath.Join(dir, "e", "install_user.sh"), []byte("true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := generatePluginInstalls(
		plugins, []string{"c", "a", "d", "f", "b", "e"}, os.DirFS(dir), nil,
		map[string]config.PluginVersionOverride{}, nil, warn.New(),
		shellEnv{rcFileAbs: "/home/${USERNAME}/.bashrc", rcSyntax: "posix", loginShell: "bash"},
	)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct{ header, want string }{
		{"# Install A", ""},
		{"# Install B", "/a"},
		{"# Install C", "/b1:/b2:/a"},
		{"# Install D", "/c:/b1:/b2:/a"},
		{"# Install E", "/f:/d:/a:/c:/b1:/b2"},
		{"# Configure E (user)", "/e:/f:/d:/a:/c:/b1:/b2"},
	}
	for _, tc := range cases {
		if got := runPathAfter(t, out, tc.header); got != tc.want {
			t.Errorf("%s: PATH prefix = %q, want %q", tc.header, got, tc.want)
		}
	}
	const env = `ENV PATH="$PATH:/e:/f:/d:/a:/c:/b1:/b2"`
	if strings.Count(out, "ENV PATH") != 1 || !strings.HasSuffix(out, env) {
		t.Errorf("want one ENV PATH, last, = %s:\n%s", env, out)
	}
}

// TestGeneratePluginInstalls_NoPathNoEnv pins that plugins without
// [install].path add neither a RUN prefix nor an ENV PATH line.
func TestGeneratePluginInstalls_NoPathNoEnv(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	seedPluginInstall(t, dir, "a")
	out, err := generatePluginInstalls(
		map[string]*plugin.Plugin{"a": pathPlugin("A", false)}, []string{"a"}, os.DirFS(dir), nil,
		map[string]config.PluginVersionOverride{}, nil, warn.New(),
		shellEnv{rcFileAbs: "/home/${USERNAME}/.bashrc", rcSyntax: "posix", loginShell: "bash"},
	)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "PATH") {
		t.Errorf("unexpected PATH in:\n%s", out)
	}
}

// TestPluginPathScript_Shells runs the generated rc file in each shell from a
// PATH that already holds some of the dirs, twice, as a nested shell would:
// the dirs come first, then the rest without them, each dir once, and the
// second read leaves PATH unchanged. A dir that does not exist yet stays.
func TestPluginPathScript_Shells(t *testing.T) {
	t.Parallel()
	dirs := []string{"/p/one", "/p/missing", "/usr/bin"}
	start := "/x:/p/one:/usr/bin:/bin::/x"
	want := "/p/one:/p/missing:/usr/bin:/x:/bin"
	for _, sh := range []string{"bash", "zsh", "dash", "fish"} {
		t.Run(sh, func(t *testing.T) {
			t.Parallel()
			bin, err := exec.LookPath(sh)
			if err != nil {
				t.Skipf("%s not installed", sh)
			}
			syntax := "posix"
			if sh == "fish" {
				syntax = "fish"
			}
			rcLine, _, script := pluginPathScript(dirs, syntax)
			f := filepath.Join(t.TempDir(), "plugin-path")
			if werr := os.WriteFile(f, []byte(script), 0o600); werr != nil {
				t.Fatal(werr)
			}
			src := ". " + f + "; . " + f + `; printf '%s\n' "$PATH"`
			args := []string{"-c", src}
			if sh == "fish" {
				src = "source " + f + "; source " + f + "; string join : $PATH"
				args = []string{"--no-config", "-c", src}
			}
			cmd := exec.CommandContext(t.Context(), bin, args...) //nolint:gosec // test runs fixed shells
			cmd.Env = []string{"PATH=" + start}
			if sh == "fish" {
				// fish drops empty PATH elements itself.
				cmd.Env = []string{"PATH=/x:/p/one:/usr/bin:/bin:/x"}
			}
			got, err := cmd.Output()
			if err != nil {
				t.Fatalf("%s: %v", sh, err)
			}
			if strings.TrimSpace(string(got)) != want {
				t.Errorf("%s: PATH = %s, want %s", sh, got, want)
			}
			if !strings.Contains(rcLine, "/etc/cocoon/plugin-path.") {
				t.Errorf("rc line %q does not source the plugin PATH file", rcLine)
			}
		})
	}
}

// TestPluginPathScript_Empty pins that no plugin dirs means no rc line and
// no file, so a workspace without such plugins renders as before.
func TestPluginPathScript_Empty(t *testing.T) {
	t.Parallel()
	for _, syntax := range []string{"posix", "fish"} {
		if a, b, c := pluginPathScript(nil, syntax); a+b+c != "" {
			t.Errorf("%s: got %q %q %q, want empty", syntax, a, b, c)
		}
	}
}
