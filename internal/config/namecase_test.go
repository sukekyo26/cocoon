package config_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/lockfile"
	"github.com/sukekyo26/cocoon/internal/plugin"
)

const nameCaseBase = "[container]\nimage = \"ubuntu\"\n"

func ws() any { return &config.Workspace{} }
func pl() any { return &plugin.Plugin{} }
func lk() any { return &lockfile.Lock{} }

// TestStrictUnmarshal_RejectsNameCase pins that a table or key name reaching
// a struct field only by case folding is refused in every TOML form, for all
// three schemas, naming the field to write instead.
func TestStrictUnmarshal_RejectsNameCase(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		target func() any
		doc    string
		field  string
	}{
		{"header", ws, "[CONTAINER]\nimage = \"u\"\n", "container"},
		{"key", ws, "[container]\nImage = \"u\"\n", "image"},
		{"quoted-key", ws, "[container]\n\"Image\" = \"u\"\n", "image"},
		{"dotted-key", ws, "container.Image = \"u\"\n", "image"},
		{"inline-table", ws, "container = { Image = \"u\" }\n", "image"},
		{"plugins-table", ws, "[Plugins]\nenable = []\n", "plugins"},
		{"tagged-field-key", ws, "[plugins]\nEnable = []\n", "enable"},
		{"two-env-tables", ws, "[env]\nA = \"1\"\n[ENV]\nA = \"2\"\n", "env"},
		{"array-table", ws, "[[Mounts]]\nsource = \"/a\"\ntarget = \"/b\"\n", "mounts"},
		{"array-table-key", ws, "[[mounts]]\nSource = \"/a\"\ntarget = \"/b\"\n", "source"},
		{"inline-table-in-array", ws, "mounts = [{ source = \"/a\", Target = \"/b\" }]\n", "target"},
		{"struct-under-map-key", ws, "[services.db]\nIMAGE = \"postgres\"\n", "image"},
		// go-toml folds with strings.ToLower, under which U+0130 is "i" and
		// U+212A (Kelvin) is "k"; strings.EqualFold says false for the first.
		{"dotted-capital-i", ws, "[container]\n\"İmage\" = \"u\"\n", "image"},
		{"kelvin-sign", ws, "[[container.\"sKel\"]]\nsource = \"a\"\ntarget = \"b\"\n", "skel"},
		{"plugin-install-env", pl, "[install.ENV]\nX = \"2\"\n", "env"},
		{"plugin-method-struct", pl, "[install.methods.binary]\nDescription = \"x\"\n", "description"},
		{"lock-array-table", lk, "lock_version = 1\n[[Plugins]]\nid = \"go\"\n", "plugins"},
		{"lock-key", lk, "lock_version = 1\n[[plugins]]\nid = \"go\"\nVersion = \"1\"\n", "version"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := config.StrictUnmarshal("x.toml", []byte(tc.doc), tc.target())
			if _, ok := errors.AsType[*config.ValidationError](err); !ok {
				t.Fatalf("err = %v, want *config.ValidationError", err)
			}
			for _, w := range []string{"x.toml: (root): unknown fields: ", fmt.Sprintf("unknown field; names are case-sensitive: write %q", tc.field)} {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("err = %q, want it to contain %q", err, w)
				}
			}
		})
	}
}

// TestStrictUnmarshal_KeepsMapKeysAsWritten pins that keys inside maps are
// user-chosen names: they pass in any case and stay apart.
func TestStrictUnmarshal_KeepsMapKeysAsWritten(t *testing.T) {
	t.Parallel()
	var w config.Workspace
	doc := nameCaseBase + "[env]\nFoo = \"1\"\nFOO = \"2\"\n" +
		"[volumes]\nMyCache = \"/c\"\n" +
		"[plugins.options.lazygit]\nSomeKnob = \"x\"\n" +
		"[devcontainer]\nforwardPorts = [3000]\n" +
		"[code_workspace.settings]\n\"editor.tabSize\" = 2\n" +
		"[services.db]\nimage = \"postgres\"\nports = [\"5432:5432\"]\n[services.db.env]\nPGDATA = \"/d\"\n"
	if err := config.StrictUnmarshal("x.toml", []byte(doc), &w); err != nil {
		t.Fatalf("StrictUnmarshal: %v", err)
	}
	if w.Env["Foo"] != "1" || w.Env["FOO"] != "2" {
		t.Errorf("env = %v, want Foo and FOO kept apart", w.Env)
	}
	if w.Volumes["MyCache"] != "/c" {
		t.Errorf("volumes = %v, want MyCache", w.Volumes)
	}
	var p plugin.Plugin
	if err := config.StrictUnmarshal("p.toml", []byte("[install.env]\nGOPATH = \"/g\"\n[version.source.arch]\namd64 = \"x86_64\"\n"), &p); err != nil {
		t.Fatalf("StrictUnmarshal plugin: %v", err)
	}
	if p.Install.Env["GOPATH"] != "/g" {
		t.Errorf("install.env = %v, want GOPATH", p.Install.Env)
	}
}

// TestCheckNameCase_Layout pins the decoder's error layout (a window of lines,
// the key underlined) and that every miss is listed, in document order.
func TestCheckNameCase_Layout(t *testing.T) {
	t.Parallel()
	doc := "[CONTAINER]\nImage = \"ubuntu\"\nimage_version = \"24.04\"\n"
	err := config.CheckNameCase("x.toml", []byte(doc), (*config.Workspace)(nil))
	want := "x.toml: (root): unknown fields: " +
		"1| [CONTAINER]\n |  ~~~~~~~~~ unknown field; names are case-sensitive: write \"container\"\n2| Image = \"ubuntu\"\n3| image_version = \"24.04\"\n" +
		"---\n" +
		"1| [CONTAINER]\n2| Image = \"ubuntu\"\n | ~~~~~ unknown field; names are case-sensitive: write \"image\"\n3| image_version = \"24.04\""
	if err == nil || err.Error() != want {
		t.Errorf("err =\n%v\nwant\n%s", err, want)
	}
}

// TestStrictUnmarshal_LeavesOtherErrorsToDecoder pins that names no field
// folds to, toml:"-" fields, and syntax errors keep the decoder's messages
// (and the migration hints built on them).
func TestStrictUnmarshal_LeavesOtherErrorsToDecoder(t *testing.T) {
	t.Parallel()
	cases := []struct{ name, doc, want string }{
		{"unknown-table", nameCaseBase + "[containr]\nx = 1\n", "missing table"},
		{"legacy-plugin-versions", nameCaseBase + "[plugins.versions]\ngo = \"=1.22.5\"\n", "[plugins.versions] was removed"},
		{"legacy-shell", nameCaseBase + "[shell]\naliases = {}\n", "top-level [shell] section was removed"},
		{"syntax", "[CONTAINER\nImage = \"u\"\n", "toml decode error at"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := config.StrictUnmarshal("x.toml", []byte(tc.doc), &config.Workspace{})
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "case-sensitive") {
				t.Errorf("err = %v, want the decoder's %q", err, tc.want)
			}
		})
	}
}
