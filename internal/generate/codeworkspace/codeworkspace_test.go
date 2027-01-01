package codeworkspace_test

import (
	"errors"
	"testing"

	"github.com/sukekyo26/cocoon/internal/generate/codeworkspace"
)

const (
	projectDir = "/w/team/app"
	homeDir    = "/w/home"
)

func TestResolve(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, path, folderName, outDir string
		want                           codeworkspace.Entry
	}{
		{"the project", ".", "", projectDir, codeworkspace.Entry{Name: "app", Path: "."}},
		{"a sibling", "../api", "", projectDir, codeworkspace.Entry{Name: "api", Path: "../api"}},
		{"below the home", "~/.claude", "", projectDir, codeworkspace.Entry{Name: ".claude", Path: "../../home/.claude"}},
		{"the home", "~", "", projectDir, codeworkspace.Entry{Name: "home", Path: "../../home"}},
		{"an absolute path", "/etc/nginx/", "", projectDir, codeworkspace.Entry{Name: "nginx", Path: "../../../etc/nginx"}},
		{"the root", "/", "", projectDir, codeworkspace.Entry{Name: "workspace", Path: "../../.."}},
		{"a name of its own", "../api", "API", projectDir, codeworkspace.Entry{Name: "API", Path: "../api"}},
		{"another output directory", "../api", "", "/w", codeworkspace.Entry{Name: "api", Path: "team/api"}},
		{"the project from another output directory", ".", "", "/w/out", codeworkspace.Entry{Name: "app", Path: "../team/app"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := codeworkspace.Resolve(tc.path, tc.folderName, projectDir, tc.outDir, homeDir)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("Resolve(%q) = %+v, want %+v", tc.path, got, tc.want)
			}
		})
	}
}

func TestResolve_Refuses(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]error{
		"":          codeworkspace.ErrEmptyPath,
		"~bob/x":    codeworkspace.ErrUserHome,
		"../a\xffb": codeworkspace.ErrNotUTF8,
	} {
		if _, err := codeworkspace.Resolve(path, "", projectDir, projectDir, homeDir); !errors.Is(err, want) {
			t.Errorf("Resolve(%q) = %v, want %v", path, err, want)
		}
	}
}

// TestEntry_Location pins that a path of a file starts at the directory of the
// file and is taken as written, "~" and "${…}" too.
func TestEntry_Location(t *testing.T) {
	t.Parallel()
	cases := []struct {
		entry  codeworkspace.Entry
		want   string
		isPath bool
	}{
		{codeworkspace.Entry{Path: "../api/./x/.."}, "/w/team/api", true},
		{codeworkspace.Entry{Path: "/srv//x/"}, "/srv/x", true},
		{codeworkspace.Entry{Path: "~/x"}, "/w/team/app/~/x", true},
		{codeworkspace.Entry{Path: "${userHome}/x"}, "/w/team/app/${userHome}/x", true},
		{codeworkspace.Entry{Path: ""}, projectDir, true},
		{codeworkspace.Entry{URI: "vscode-remote://ssh-remote+h/x"}, "", false},
	}
	for _, tc := range cases {
		if got, isPath := tc.entry.Location(projectDir); got != tc.want || isPath != tc.isPath {
			t.Errorf("Location of %+v = %q, %v, want %q, %v", tc.entry, got, isPath, tc.want, tc.isPath)
		}
	}
}

func TestNew(t *testing.T) {
	t.Parallel()
	got, err := codeworkspace.New([]codeworkspace.Entry{{Name: "app", Path: "."}, {Name: "R&D <x>", Path: "../r&d"}})
	if err != nil {
		t.Fatal(err)
	}
	const want = `{
  "folders": [
    {
      "name": "app",
      "path": "."
    },
    {
      "name": "R&D <x>",
      "path": "../r&d"
    }
  ]
}
`
	if string(got) != want {
		t.Errorf("New =\n%s\nwant\n%s", got, want)
	}
	if _, err := codeworkspace.New(nil); !errors.Is(err, codeworkspace.ErrNoFolders) {
		t.Errorf("New without a folder = %v, want ErrNoFolders", err)
	}
}
