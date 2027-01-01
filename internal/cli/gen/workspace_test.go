package gencli_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/cli/formtest"
	gencli "github.com/sukekyo26/cocoon/internal/cli/gen"
	"github.com/sukekyo26/cocoon/internal/generate/codeworkspace"
)

// setupWorkspace makes <root>/ws/app, a project that mounts mountRoot, beside
// api and web, a hidden directory, a file and a link; makes <root>/home the
// home, and moves to the project. It returns <root>/ws.
func setupWorkspace(t *testing.T, mountRoot string) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	mustDo(t, err)
	ws := filepath.Join(root, "ws")
	for _, d := range []string{"ws/app/cmd", "ws/api", "ws/web", "ws/.hidden", "home/.claude"} {
		mustDo(t, os.MkdirAll(filepath.Join(root, filepath.FromSlash(d)), 0o755))
	}
	mustDo(t, os.WriteFile(filepath.Join(ws, "file"), nil, 0o600))
	mustDo(t, os.Symlink("api", filepath.Join(ws, "link")))
	body := strings.Replace(minimalWorkspaceTOML, `mount_root = "."`, `mount_root = "`+mountRoot+`"`, 1)
	mustDo(t, os.WriteFile(filepath.Join(ws, "app", "cocoon.toml"), []byte(body), 0o600))
	t.Setenv("HOME", filepath.Join(root, "home"))
	pinEnglish(t)
	t.Chdir(filepath.Join(ws, "app"))
	return ws
}

type keys = []tea.KeyPressMsg

var (
	enter = tea.KeyPressMsg{Code: tea.KeyEnter}
	down  = tea.KeyPressMsg{Code: tea.KeyDown}
	space = tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
)

// prompts has the first and the last screen of each prompt.
type prompts struct{ first, last []string }

// typeInto types the answers into the prompts in turn. A prompt that its answer
// does not finish counts as canceled.
func typeInto(t *testing.T, answers ...keys) *prompts {
	t.Helper()
	p := &prompts{}
	gencli.StubPrompts(t, func(field huh.Field) error {
		if len(p.first) == len(answers) {
			t.Fatalf("prompt %d was not expected", len(answers)+1)
		}
		answer := answers[len(p.first)]
		form := huh.NewForm(huh.NewGroup(field))
		form.Init()
		form, view := formtest.Resize(t, form, 200)
		p.first = append(p.first, ansi.Strip(view))
		done := false
		for _, k := range answer {
			model, cmd := form.Update(k)
			form = model.(*huh.Form) //nolint:errcheck,forcetypeassert // Update of a Form returns it
			done = k.Code == tea.KeyEnter && cmd != nil && field.Error() == nil
		}
		p.last = append(p.last, ansi.Strip(form.View()))
		if !done {
			return clihelpers.ErrCanceled
		}
		return nil
	})
	return p
}

func text(s string) keys {
	out := make(keys, 0, len(s))
	for _, r := range s {
		out = append(out, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	return out
}

// labels are the options of a folder screen, those chosen with a "*" before.
func labels(view string) []string {
	var out []string
	for _, row := range formtest.OptionRows(view) {
		row = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(strings.TrimPrefix(row, "┃")), ">"))
		if rest, ok := strings.CutPrefix(row, "✓ "); ok {
			out = append(out, "*"+rest)
		} else {
			out = append(out, strings.TrimPrefix(row, "• "))
		}
	}
	return out
}

func wantLabels(t *testing.T, view string, want ...string) {
	t.Helper()
	if got := labels(view); !slices.Equal(got, want) {
		t.Errorf("offered %q, want %q\n%s", got, want, view)
	}
}

func readBack(t *testing.T, path string) (string, []codeworkspace.Entry) {
	t.Helper()
	src, err := os.ReadFile(path)
	mustDo(t, err)
	f, err := codeworkspace.Parse(src)
	mustDo(t, err)
	return string(src), f.Entries()
}

func wantEntries(t *testing.T, path string, want ...codeworkspace.Entry) {
	t.Helper()
	if src, got := readBack(t, path); !slices.Equal(got, want) {
		t.Errorf("folders = %+v, want %+v\n%s", got, want, src)
	}
}

func wantContains(t *testing.T, got string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q in:\n%s", w, got)
		}
	}
}

var (
	appEntry = codeworkspace.Entry{Name: "app", Path: "."}
	apiEntry = codeworkspace.Entry{Name: "api", Path: "../api"}
	webEntry = codeworkspace.Entry{Name: "web", Path: "../web"}
)

//nolint:paralleltest // setupWorkspace uses t.Setenv + t.Chdir
func TestGenWorkspace_ChooseNewFile(t *testing.T) {
	setupWorkspace(t, "..")
	p := typeInto(t, append(text("-1"), enter), keys{down, down, space, enter})
	stdout, _, err := runGenArgs(t, "workspace")
	mustDo(t, err)
	wantContains(t, p.first[0], "File name (app if left empty)", "> app")
	wantLabels(t, p.first[1], "*app (this project)", "api", "web")
	wantEntries(t, "app-1.code-workspace", appEntry, webEntry)
	wantContains(t, stdout, "created app-1.code-workspace", "code ./app-1.code-workspace")
	info, err := os.Stat("app-1.code-workspace")
	mustDo(t, err)
	if info.Mode().Perm() != 0o644 {
		t.Errorf("mode = %o, want 0644", info.Mode().Perm())
	}
}

// TestGenWorkspace_Candidates pins the directories offered for each
// mount_root, and the sentence where the container has the project alone.
//
//nolint:paralleltest // setupWorkspace uses t.Setenv + t.Chdir
func TestGenWorkspace_Candidates(t *testing.T) {
	cases := []struct {
		mountRoot string
		want      []string
		only      bool
	}{
		{".", []string{"*app (this project)", "api", "web"}, true},
		{"..", []string{"*app (this project)", "api", "web"}, false},
		{"../..", []string{"*ws (holds this project)", "home"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.mountRoot, func(t *testing.T) {
			setupWorkspace(t, tc.mountRoot)
			p := typeInto(t, keys{enter}, keys{enter})
			_, _, err := runGenArgs(t, "workspace")
			mustDo(t, err)
			wantLabels(t, p.first[1], tc.want...)
			if got := strings.Contains(p.first[1], "Only app can be opened inside the container"); got != tc.only {
				t.Errorf("says that only the project is in the container: %v, want %v\n%s", got, tc.only, p.first[1])
			}
		})
	}
}

func TestGenWorkspace_HiddenProjectIsOffered(t *testing.T) {
	ws := setupWorkspace(t, "..")
	mustDo(t, os.Rename(filepath.Join(ws, "app"), filepath.Join(ws, ".dot")))
	t.Chdir(filepath.Join(ws, ".dot"))
	p := typeInto(t, keys{enter}, keys{enter})
	_, _, err := runGenArgs(t, "workspace")
	mustDo(t, err)
	wantLabels(t, p.first[1], "*.dot (this project)", "api", "web")
}

// csi is one character that starts an escape sequence on some terminals.
const csi = "\xc2\x9b"

const existingFile = `{
  // work
  "folders": [
    { "path": "../api" },
    { "name": "Claude", "path": "../../home/.claude", "mine": true }, // notes
    { "path": "../docs" },
    { "uri": "vscode-remote://ssh-remote+h/x" },
    { "path": "../api" },
    { "name": "` + csi + `31mred", "path": "../web" }
  ],
  "settings": { "editor.tabSize": 2, }, // mine
}
`

//nolint:paralleltest // setupWorkspace uses t.Setenv + t.Chdir
func TestGenWorkspace_ChangeFile(t *testing.T) {
	setupWorkspace(t, ".")
	const path = "app.code-workspace"
	mustDo(t, os.WriteFile(path, []byte(existingFile), 0o600))
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	mustDo(t, os.Chtimes(path, old, old))

	p := typeInto(t, keys{enter}, keys{enter})
	stdout, _, err := runGenArgs(t, "workspace")
	mustDo(t, err)
	wantLabels(t, p.first[1],
		"*api", "*Claude (../../home/.claude)", "*docs (../docs, not found)", "*vscode-remote://ssh-remote+h/x",
		"*api (../api)", "*"+string(unicode.ReplacementChar)+"31mred (../web)", "app (this project)")
	wantContains(t, stdout, "app.code-workspace is unchanged")
	info, err := os.Stat(path)
	mustDo(t, err)
	if src, _ := readBack(t, path); src != existingFile || !info.ModTime().Equal(old) {
		t.Errorf("the file was written at %v\n%s", info.ModTime(), src)
	}

	// Take out one of the two alike, docs and the one with the odd name, and add the project.
	typeInto(t, keys{enter}, keys{space, down, down, space, down, down, down, space, down, space, enter})
	stdout, _, err = runGenArgs(t, "workspace")
	mustDo(t, err)
	want := strings.NewReplacer(
		"  \"folders\": [\n    { \"path\": \"../api\" },\n", "  \"folders\": [\n",
		"    { \"path\": \"../docs\" },\n", "",
		"    { \"name\": \""+csi+"31mred\", \"path\": \"../web\" }\n",
		"    {\n      \"name\": \"app\",\n      \"path\": \".\"\n    }\n",
	).Replace(existingFile)
	if src, _ := readBack(t, path); src != want {
		t.Errorf("file =\n%s\nwant\n%s", src, want)
	}
	wantContains(t, stdout, "changed the folders of app.code-workspace\n  + app\n  - api\n  - docs\n  - "+
		string(unicode.ReplacementChar)+"31mred\n")
	info, err = os.Stat(path)
	mustDo(t, err)
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %o, want it kept at 0600", info.Mode().Perm())
	}
}

// TestGenWorkspace_LabelsDiffer pins that no two rows read the same, as huh
// toggles every option with the text of the one under the cursor.
//
//nolint:paralleltest // setupWorkspace uses t.Setenv + t.Chdir
func TestGenWorkspace_LabelsDiffer(t *testing.T) {
	setupWorkspace(t, ".")
	const path = "app.code-workspace"
	mustDo(t, os.WriteFile(path, []byte(`{"folders": [{"path": "../x"}, {"path": "../x"}, {"path": "../x"}]}`), 0o600))
	p := typeInto(t, keys{enter}, keys{down, space, enter})
	_, _, err := runGenArgs(t, "workspace")
	mustDo(t, err)
	wantLabels(t, p.first[1],
		"*x (../x, not found)", "*x (../x, not found) #2", "*x (../x, not found) #3", "app (this project)", "api", "web")
	wantEntries(t, path, codeworkspace.Entry{Path: "../x"}, codeworkspace.Entry{Path: "../x"})
}

//nolint:paralleltest // setupWorkspace uses t.Setenv + t.Chdir
func TestGenWorkspace_NameFlagAsksForFoldersOnly(t *testing.T) {
	setupWorkspace(t, ".")
	p := typeInto(t, keys{enter})
	_, _, err := runGenArgs(t, "workspace", "--name", "stack")
	mustDo(t, err)
	wantContains(t, p.first[0], "Choose the folders to open with stack.code-workspace")
	wantEntries(t, "stack.code-workspace", appEntry)
}

// TestGenWorkspace_EmptiedName pins that a name field left empty means the name
// its title shows.
//
//nolint:paralleltest // setupWorkspace uses t.Setenv + t.Chdir
func TestGenWorkspace_EmptiedName(t *testing.T) {
	setupWorkspace(t, ".")
	back := tea.KeyPressMsg{Code: tea.KeyBackspace}
	typeInto(t, keys{back, back, back, enter}, keys{enter})
	_, _, err := runGenArgs(t, "workspace")
	mustDo(t, err)
	wantEntries(t, "app.code-workspace", appEntry)
}

// TestGenWorkspace_PromptStays pins what keeps a prompt open: no folder chosen,
// a name no file can have, and a file that cannot be edited.
//
//nolint:paralleltest // setupWorkspace uses t.Setenv + t.Chdir
func TestGenWorkspace_PromptStays(t *testing.T) {
	const broken = "{\n  oops\n}"
	cases := []struct {
		name    string
		answers []keys
		want    string
	}{
		{"no folder", []keys{append(text("-1"), enter), {space, enter}}, "Choose at least one folder"},
		{"a slash in the name", []keys{append(text("/x"), enter)}, "Use only letters, digits"},
		{"the extension in the name", []keys{append(text(".code-workspace"), enter)}, "without .code-workspace"},
		{"a file that is not JSON", []keys{{enter}}, "cannot be read as JSON near line 2"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setupWorkspace(t, ".")
			mustDo(t, os.WriteFile("app.code-workspace", []byte(broken), 0o600))
			p := typeInto(t, tc.answers...)
			_, _, err := runGenArgs(t, "workspace")
			if !errors.Is(err, clihelpers.ErrCanceled) {
				t.Fatalf("err = %v, want ErrCanceled", err)
			}
			if len(p.last) != len(tc.answers) {
				t.Fatalf("%d prompts, want %d", len(p.last), len(tc.answers))
			}
			wantContains(t, p.last[len(p.last)-1], tc.want)
			files, err := filepath.Glob("*.code-workspace")
			mustDo(t, err)
			src, err := os.ReadFile("app.code-workspace")
			mustDo(t, err)
			if len(files) != 1 || string(src) != broken {
				t.Errorf("wrote a file: %q, %q", files, src)
			}
		})
	}
}

// TestGenWorkspace_ChecksTheAnswers pins the checks after the prompts, which a
// prompt that skips its own check (TERM=dumb) needs.
//
//nolint:paralleltest // setupWorkspace uses t.Setenv + t.Chdir
func TestGenWorkspace_ChecksTheAnswers(t *testing.T) {
	setupWorkspace(t, ".")
	mustDo(t, os.WriteFile("app.code-workspace", []byte("oops"), 0o600))
	gencli.StubPrompts(t, func(huh.Field) error { return nil })
	_, _, err := runGenArgs(t, "workspace")
	if !errors.Is(err, clihelpers.ErrFailure) || !strings.Contains(err.Error(), "near line 1") {
		t.Errorf("err = %v, want a failure naming line 1", err)
	}

	mustDo(t, os.WriteFile("app.code-workspace", []byte("{}"), 0o600))
	gencli.StubPrompts(t, func(field huh.Field) error {
		if _, ok := field.(*clihelpers.FitMultiSelect); ok {
			form := huh.NewForm(huh.NewGroup(field))
			form.Init()
			form, _ = formtest.Resize(t, form, 200)
			formtest.Press(t, form, space)
		}
		return nil
	})
	_, _, err = runGenArgs(t, "workspace")
	if !errors.Is(err, clihelpers.ErrUsage) || !strings.Contains(err.Error(), "Choose at least one folder") {
		t.Errorf("err = %v, want a usage error that asks for a folder", err)
	}
}

// TestGenWorkspace_ChangedMeanwhile pins that a file changed, made or removed
// while the prompts are open is not written over.
//
//nolint:paralleltest // setupWorkspace uses t.Setenv + t.Chdir
func TestGenWorkspace_ChangedMeanwhile(t *testing.T) {
	const path = "app.code-workspace"
	cases := []struct{ name, before, after string }{
		{"changed", `{"folders": []}`, `{"folders": [], "settings": {}}`},
		{"made", "", `{"folders": []}`},
		{"removed", `{"folders": []}`, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setupWorkspace(t, ".")
			put := func(body string) {
				mustDo(t, os.RemoveAll(path))
				if body != "" {
					mustDo(t, os.WriteFile(path, []byte(body), 0o600))
				}
			}
			put(tc.before)
			asked := 0
			gencli.StubPrompts(t, func(huh.Field) error {
				if asked++; asked == 2 {
					put(tc.after)
				}
				return nil
			})
			_, _, err := runGenArgs(t, "workspace")
			if !errors.Is(err, clihelpers.ErrFailure) || !strings.Contains(err.Error(), "Run the command again") {
				t.Errorf("err = %v, want a failure that says to run again", err)
			}
			got, err := os.ReadFile(path)
			if string(got) != tc.after || (tc.after == "") != errors.Is(err, os.ErrNotExist) {
				t.Errorf("file = %q (%v), want %q", got, err, tc.after)
			}
		})
	}
}

//nolint:paralleltest // setupWorkspace uses t.Setenv + t.Chdir
func TestGenWorkspace_FolderFlags(t *testing.T) {
	setupWorkspace(t, ".")
	const path = "app.code-workspace"
	claude := codeworkspace.Entry{Name: "Claude", Path: "../../home/.claude"}
	gencli.StubTerminalCheck(t, func(string) error {
		t.Error("looked for a terminal")
		return nil
	})
	run := func(args ...string) string {
		t.Helper()
		stdout, _, err := runGenArgs(t, append([]string{"workspace"}, args...)...)
		mustDo(t, err)
		return stdout
	}

	run("--folder", "../web", "--folder", "~/.claude=Claude", "--folder", ".", "--folder", "../web/")
	wantEntries(t, path, webEntry, claude, appEntry) // the order of the flags, a folder given twice once

	// What the user adds stays, and so does the order of the file.
	src, _ := readBack(t, path)
	const mine = "\"settings\": { \"a\": 1 } // mine"
	mustDo(t, os.WriteFile(path, []byte(strings.Replace(src, "\n  ]\n}", "\n  ],\n  "+mine+"\n}", 1)), 0o600))
	stdout := run("--folder", "../api", "--folder", ".", "--folder", "../web")
	wantContains(t, stdout, "changed the folders of app.code-workspace\n  + api\n  - Claude\n")
	wantEntries(t, path, webEntry, appEntry, apiEntry)
	src, _ = readBack(t, path)
	wantContains(t, src, mine)

	wantContains(t, run("--folder", "../api", "--folder", ".", "--folder", "../web"), "is unchanged")

	stdout = run("--folder", "../api=A", "--folder", "../api=B", "--folder", ".", "--folder", "../web")
	wantContains(t, stdout, "changed the folders of app.code-workspace\n  api → B\n")
	wantEntries(t, path, webEntry, appEntry, codeworkspace.Entry{Name: "B", Path: "../api"})
	wantContains(t, run("--folder", "../api", "--folder", ".", "--folder", "../web"), "is unchanged")

	// A flag that gives the name VS Code shows already leaves the folder as it is written.
	mustDo(t, os.WriteFile(path, []byte(`{"folders": [{"path": "../api", "mine": 1}]}`), 0o600))
	wantContains(t, run("--folder", "../api=api"), "is unchanged")
}

// TestGenWorkspace_Output pins the two starting points of a path: --folder
// starts at the project root, and the file holds paths from where it is. A
// relative --output works too.
func TestGenWorkspace_Output(t *testing.T) {
	ws := setupWorkspace(t, "../..")
	t.Chdir(ws)
	app, api := codeworkspace.Entry{Name: "app", Path: "app"}, codeworkspace.Entry{Name: "api", Path: "api"}
	args := []string{"workspace", "--config", "app/cocoon.toml", "--output", "."}
	_, _, err := runGenArgs(t, append(args, "--folder", ".", "--folder", "../api")...)
	mustDo(t, err)
	wantEntries(t, "app.code-workspace", app, api)

	p := typeInto(t, keys{enter}, keys{down, down, space, enter})
	_, _, err = runGenArgs(t, args...)
	mustDo(t, err)
	wantLabels(t, p.first[1], "*app (app)", "*api (api)", "ws (holds this project)", "home")
	wantEntries(t, "app.code-workspace", app, api, codeworkspace.Entry{Name: "ws", Path: "."})
}

//nolint:paralleltest // setupWorkspace uses t.Setenv + t.Chdir
func TestGenWorkspace_UsageErrors(t *testing.T) {
	setupWorkspace(t, ".")
	gencli.StubTerminalCheck(t, func(key string) error { return clihelpers.UsageErr(key) })
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"no terminal and no folder", nil, "--folder . --folder ../api"},
		{"an empty folder", []string{"--folder", ""}, "--folder"},
		{"a name without a path", []string{"--folder", "=x"}, "path"},
		{"the home of another user", []string{"--folder", "~bob/x"}, `"~bob/x": the home of another user`},
		{"a path not in UTF-8", []string{"--folder", "a\xff"}, "Rename the folder"},
		{"a name with a slash", []string{"--folder", ".", "--name", "../x"}, `invalid name "../x"`},
		{"a name with a space", []string{"--folder", ".", "--name", "a b"}, "invalid name"},
		{"a name of a dot", []string{"--folder", ".", "--name", "."}, "invalid name"},
		{"a name with the extension", []string{"--folder", ".", "--name", "app.code-workspace"}, "leave out .code-workspace"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := runGenArgs(t, append([]string{"workspace"}, tc.args...)...)
			if !errors.Is(err, clihelpers.ErrUsage) {
				t.Fatalf("err = %v, want ErrUsage", err)
			}
			wantContains(t, err.Error(), tc.want)
			if files, _ := filepath.Glob("*.code-workspace"); len(files) > 0 { //nolint:errcheck // the pattern is valid
				t.Errorf("wrote %q", files)
			}
		})
	}
}

// TestGenWorkspace_RefusesWhatIsThere pins that what is not a plain file cocoon
// can edit stops it and stays as it is.
//
//nolint:paralleltest // setupWorkspace uses t.Setenv + t.Chdir
func TestGenWorkspace_RefusesWhatIsThere(t *testing.T) {
	const path = "app.code-workspace"
	cases := []struct {
		name string
		make func(ws string) error
		want []string
	}{
		{
			"not JSON", func(string) error { return os.WriteFile(path, []byte("{\n\"folders\": [\n"), 0o600) },
			[]string{"near line 2", "--name"},
		},
		{"empty", func(string) error { return os.WriteFile(path, nil, 0o600) }, []string{"near line 1"}},
		{"a link", func(ws string) error {
			return errors.Join(os.WriteFile(filepath.Join(ws, "real.code-workspace"), []byte("{}"), 0o600),
				os.Symlink("../real.code-workspace", path))
		}, []string{"symbolic link to ", "/ws/real.code-workspace", "--output", "--name"}},
		{
			"a broken link", func(string) error { return os.Symlink("nowhere", path) },
			[]string{"symbolic link to ", "/ws/app/nowhere"},
		},
		{"a directory", func(string) error { return os.Mkdir(path, 0o755) }, []string{"directory"}},
		{"a pipe", func(string) error { return syscall.Mkfifo(path, 0o600) }, []string{path}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mustDo(t, tc.make(setupWorkspace(t, ".")))
			before, err := os.Lstat(path)
			mustDo(t, err)
			_, _, err = runGenArgs(t, "workspace", "--folder", ".")
			if !errors.Is(err, clihelpers.ErrFailure) {
				t.Fatalf("err = %v, want ErrFailure", err)
			}
			t.Log(err)
			wantContains(t, err.Error(), tc.want...)
			after, err := os.Lstat(path)
			mustDo(t, err)
			if after.Mode() != before.Mode() || after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
				t.Errorf("the file changed: %v %d, was %v %d", after.Mode(), after.Size(), before.Mode(), before.Size())
			}
		})
	}
}

// TestGenWorkspace_UnreadableDirectory pins that a directory whose folders
// cannot be listed stops the prompt, which would offer too few of them.
//
//nolint:paralleltest // setupWorkspace uses t.Setenv + t.Chdir
func TestGenWorkspace_UnreadableDirectory(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads every directory")
	}
	ws := setupWorkspace(t, "..")
	typeInto(t, keys{enter})
	mustDo(t, os.Chmod(ws, 0o300))
	t.Cleanup(func() { mustDo(t, os.Chmod(ws, 0o700)) })
	_, _, err := runGenArgs(t, "workspace")
	if !errors.Is(err, clihelpers.ErrFailure) {
		t.Fatalf("err = %v, want ErrFailure", err)
	}
	t.Log(err)
	wantContains(t, err.Error(), "cannot list the folders in "+ws, "--folder <path>")
}

// TestGenWorkspace_CodeWorkspaceTableRefused pins that the [code_workspace]
// table, which no longer exists, stops each command, with no other table
// offered in its place.
//
//nolint:paralleltest // setupWorkspace uses t.Setenv + t.Chdir
func TestGenWorkspace_CodeWorkspaceTableRefused(t *testing.T) {
	setupWorkspace(t, ".")
	mustDo(t, os.WriteFile("cocoon.toml", []byte(minimalWorkspaceTOML+"\n[code_workspace]\nname = \"x\"\n"), 0o600))
	for _, args := range [][]string{nil, {"--check"}, {"workspace", "--folder", "."}} {
		_, _, err := runGenArgs(t, args...)
		if !errors.Is(err, clihelpers.ErrFailure) {
			t.Fatalf("gen %v = %v, want ErrFailure", args, err)
		}
		wantContains(t, err.Error(), "code_workspace")
		if strings.Contains(err.Error(), "did you mean") {
			t.Errorf("gen %v offers another table:\n%s", args, err)
		}
	}
}

// TestGenWorkspace_IgnoresLockFile pins that gen workspace, which does not use
// cocoon.lock, runs with one this cocoon cannot read.
//
//nolint:paralleltest // setupWorkspace uses t.Setenv + t.Chdir
func TestGenWorkspace_IgnoresLockFile(t *testing.T) {
	setupWorkspace(t, ".")
	mustDo(t, os.WriteFile("cocoon.lock", []byte("lock_version = 99\ninputs_hash = 'x'\n"), 0o600))
	_, _, err := runGenArgs(t, "workspace", "--folder", ".")
	mustDo(t, err)
	wantEntries(t, "app.code-workspace", appEntry)
}

// TestGenWorkspace_DumbTerminal pins that an empty answer takes the name that
// the prompt shows, where huh reads lines instead of keys.
//
//nolint:paralleltest // setupWorkspace uses t.Setenv + t.Chdir
func TestGenWorkspace_DumbTerminal(t *testing.T) {
	setupWorkspace(t, ".")
	var screen strings.Builder
	answers := []string{"\n", "2\n0\n"}
	gencli.StubPrompts(t, func(field huh.Field) error {
		answer := answers[0]
		answers = answers[1:]
		return field.RunAccessible(&screen, strings.NewReader(answer))
	})
	_, _, err := runGenArgs(t, "workspace")
	mustDo(t, err)
	wantContains(t, screen.String(), "File name (app if left empty)")
	wantEntries(t, "app.code-workspace", appEntry, apiEntry)

	// The name taken for an empty answer is checked like one typed.
	mustDo(t, os.WriteFile("app.code-workspace", []byte("oops"), 0o600))
	screen.Reset()
	answers = []string{"\nother\n", "0\n"}
	_, _, err = runGenArgs(t, "workspace")
	mustDo(t, err)
	wantContains(t, screen.String(), "near line 1")
	wantEntries(t, "other.code-workspace", appEntry)
}

// TestGenWorkspace_ScreenIsPrintable pins that no name, path or URI reaches
// the screen with a control character in it, and that other text does.
func TestGenWorkspace_ScreenIsPrintable(t *testing.T) {
	ws := setupWorkspace(t, ".")
	const wide = "\xe3\x80\x80" // the ideographic space
	mustDo(t, os.Rename(filepath.Join(ws, "app"), filepath.Join(ws, "app"+csi)))
	mustDo(t, os.Rename(filepath.Join(ws, "api"), filepath.Join(ws, "api"+csi)))
	mustDo(t, os.Rename(filepath.Join(ws, "web"), filepath.Join(ws, "web"+wide+"x")))
	t.Chdir(filepath.Join(ws, "app"+csi))
	mustDo(t, os.WriteFile("f.code-workspace", []byte(`{"folders": [
  {"name": "p", "path": "../p`+csi+`"}, {"name": "u", "uri": "x:`+csi+`"}, {"uri": "y:`+csi+`"}
]}`), 0o600))
	p := typeInto(t, keys{enter})
	_, _, err := runGenArgs(t, "workspace", "--name", "f")
	mustDo(t, err)
	bad := string(unicode.ReplacementChar)
	wantLabels(t, p.first[0], "*p (../p"+bad+", not found)", "*u (x:"+bad+")", "*y:"+bad,
		"app"+bad+" (this project)", "api"+bad, "web"+wide+"x")
	wantContains(t, p.first[0], "Only app"+bad+" can be opened")
}

// TestGenWorkspace_FolderFlagKeepsBothAlike pins that a folder the file has
// twice stays twice.
//
//nolint:paralleltest // setupWorkspace uses t.Setenv + t.Chdir
func TestGenWorkspace_FolderFlagKeepsBothAlike(t *testing.T) {
	setupWorkspace(t, ".")
	const src = `{"folders": [{"path": "../api"}, {"path": "."}, {"name": "again", "path": "../api/"}]}`
	mustDo(t, os.WriteFile("app.code-workspace", []byte(src), 0o600))
	stdout, _, err := runGenArgs(t, "workspace", "--folder", ".", "--folder", "../api")
	mustDo(t, err)
	wantContains(t, stdout, "is unchanged")
}

// TestGenWorkspace_UnwritableDirectory pins that a directory the file cannot be
// written in stops the command before it asks for folders.
//
//nolint:paralleltest // setupWorkspace uses t.Setenv + t.Chdir
func TestGenWorkspace_UnwritableDirectory(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes in every directory")
	}
	ws := setupWorkspace(t, ".")
	app := filepath.Join(ws, "app")
	mustDo(t, os.Chmod(app, 0o500))
	t.Cleanup(func() { mustDo(t, os.Chmod(app, 0o700)) })
	p := typeInto(t, keys{enter})
	_, _, err := runGenArgs(t, "workspace", "--name", "app")
	if !errors.Is(err, clihelpers.ErrFailure) {
		t.Fatalf("err = %v, want ErrFailure", err)
	}
	wantContains(t, err.Error(), "app.code-workspace")
	if len(p.first) != 0 {
		t.Errorf("asked first:\n%s", p.first[0])
	}
}

// TestGenWorkspace_ChosenNameNotUTF8 pins that a folder JSON cannot name stops
// the command in the language of the user, with what to do.
//
//nolint:paralleltest // setupWorkspace uses t.Setenv + t.Chdir
func TestGenWorkspace_ChosenNameNotUTF8(t *testing.T) {
	ws := setupWorkspace(t, ".")
	if err := os.Mkdir(filepath.Join(ws, "a\xff"), 0o755); err != nil {
		t.Skipf("the file system refuses the name: %v", err)
	}
	typeInto(t, keys{down, down, space, enter})
	_, _, err := runGenArgs(t, "workspace", "--name", "app")
	if !errors.Is(err, clihelpers.ErrFailure) {
		t.Fatalf("err = %v, want ErrFailure", err)
	}
	wantContains(t, err.Error(), `a\xff" is not valid UTF-8`, "Rename the folder")
	if _, err := os.Lstat("app.code-workspace"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("wrote a file: %v", err)
	}
}
