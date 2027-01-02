package plugincli_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/i18n"
)

// breakPlugin puts a plugin entry that cannot be loaded at dir.
func breakPlugin(t *testing.T, dir, how string) {
	t.Helper()
	tomlPath := filepath.Join(dir, "plugin.toml")
	mkdir := func(p string) {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	put := func(p, body string) {
		mkdir(filepath.Dir(p))
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	switch how {
	case "unknown table":
		put(tomlPath, linkedPluginTOML+"\n[instal]\nx = 1\n")
	case "syntax error":
		put(tomlPath, linkedPluginTOML+"\nfoo = \n")
	case "no plugin.toml":
		mkdir(dir)
	case "file":
		put(dir, "x\n")
	case "broken link":
		mkdir(filepath.Dir(dir))
		if err := os.Symlink(dir+"-gone", dir); err != nil {
			t.Fatal(err)
		}
	case "plugin.toml is a directory":
		mkdir(tomlPath)
	case "no permission":
		if os.Geteuid() == 0 {
			t.Skip("root reads a directory of any mode")
		}
		put(tomlPath, linkedPluginTOML)
		if err := os.Chmod(dir, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := os.Chmod(dir, 0o700); err != nil {
				t.Error(err)
			}
		})
	default:
		t.Fatalf("unknown case %q", how)
	}
}

// TestPluginShowPinList_UnloadablePlugin pins, for each way a project or user
// plugin cannot be loaded, that show and pin fail naming the path on disk and
// never advise on [plugins].enable, and that list keeps one line for the plugin,
// in the user's language, that points at show.
func TestPluginShowPinList_UnloadablePlugin(t *testing.T) {
	cases := []struct {
		how  string
		want string // DIR stands for the plugin's directory
	}{
		{how: "unknown table", want: "DIR/plugin.toml: (root): unknown fields:\n"},
		{how: "syntax error", want: "DIR/plugin.toml: (root): toml decode error at "},
		{how: "no plugin.toml", want: "DIR has no plugin.toml; add plugin.toml there, or remove the directory"},
		{how: "file", want: "DIR is not a directory. So cocoon cannot read it as the plugin directory."},
		{
			how:  "broken link",
			want: "DIR is a symbolic link to DIR-gone, which does not exist. So cocoon cannot read it as the plugin directory.",
		},
		{
			how:  "plugin.toml is a directory",
			want: "DIR/plugin.toml is a directory, not a file. So cocoon cannot read it as the plugin file.",
		},
		{
			how:  "no permission",
			want: "Your user cannot enter the directory DIR (permission denied). So cocoon cannot read the plugin file DIR/plugin.toml.",
		},
	}
	for _, layer := range []string{"project", "user"} {
		for _, tc := range cases {
			t.Run(layer+"/"+tc.how, func(t *testing.T) {
				root := withIsolatedHome(t)
				work := t.TempDir()
				seedWorkspace(t, work, "[plugins]\nenable = []\n")
				if layer == "project" {
					root = work
				}
				dir := filepath.Join(root, ".cocoon", "plugins", "notes")
				breakPlugin(t, dir, tc.how)
				t.Chdir(work)

				want := strings.ReplaceAll(tc.want, "DIR", dir)
				for _, args := range [][]string{{"show", "notes"}, {"pin", "notes", "1.0.0"}} {
					out, err := runPluginCmd(t, args...)
					if !errors.Is(err, clihelpers.ErrFailure) || errors.Is(err, clihelpers.ErrUsage) {
						t.Fatalf("%v: err = %v, want ErrFailure (exit 1)\n%s", args, err, out)
					}
					if !strings.HasPrefix(err.Error(), want) || strings.Contains(err.Error(), "enable") {
						t.Errorf("%v: err = %q, want it to start with %q and not to mention enable", args, err.Error(), want)
					}
				}

				for lang, cell := range map[i18n.Lang]string{
					i18n.LangEN: "<cannot be loaded; run `cocoon plugin show notes` to see why>",
					i18n.LangJA: "<読み込めません。`cocoon plugin show notes` で理由を確かめてください>",
				} {
					t.Setenv("COCOON_LANG", string(lang))
					out, err := runPluginCmd(t, "list", "--source", layer)
					if err != nil {
						t.Fatalf("list: %v\n%s", err, out)
					}
					lines := strings.Split(strings.TrimSpace(out), "\n")
					if len(lines) != 2 || !strings.Contains(lines[1], cell) || strings.Contains(lines[1], " ? ") {
						t.Errorf("list (%s) = %q, want the header and one line with %q", lang, out, cell)
					}
				}
			})
		}
	}
}

// TestPluginShowPin_SuggestID pins that show and pin offer the id near one that
// no layer has, from the built-in and the project plugins, as a usage error.
func TestPluginShowPin_SuggestID(t *testing.T) {
	withIsolatedHome(t)
	work := t.TempDir()
	seedWorkspace(t, work, "[plugins]\nenable = []\n")
	if err := os.MkdirAll(filepath.Join(work, ".cocoon", "plugins", "notes"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(work)
	for id, near := range map[string]string{"terrafrom": "terraform", "ntoes": "notes"} {
		for _, args := range [][]string{{"show", id}, {"pin", id, "1.0.0"}} {
			_, err := runPluginCmd(t, args...)
			if want := `(did you mean "` + near + `"?)`; !errors.Is(err, clihelpers.ErrUsage) || !strings.Contains(err.Error(), want) {
				t.Errorf("%v: err = %v, want ErrUsage with %q", args, err, want)
			}
		}
	}
}
