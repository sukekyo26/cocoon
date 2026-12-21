package fsx_test

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/sukekyo26/cocoon/internal/fsx"
	"github.com/sukekyo26/cocoon/internal/i18n"
)

var update = flag.Bool("update", false, "rewrite testdata/messages.golden")

// TestMessages renders every kind, with At the path or a directory above it,
// for each op and each way Describe can set the error, in English and
// Japanese, and compares them with testdata/messages.golden.
func TestMessages(t *testing.T) {
	t.Parallel()
	variants := []struct {
		name string
		d    fsx.Description
		flag string
	}{
		{"bare", fsx.Description{}, ""},
		{"role", fsx.Description{Role: fsx.RoleConfig}, ""},
		{"command", fsx.Description{Role: fsx.RoleLock, Command: "cocoon lock"}, ""},
		{"flag", fsx.Description{Role: fsx.RoleOutputDir, Command: "cocoon gen"}, "--output"},
		{"entry", fsx.Description{Role: fsx.RoleHomeFile, Entry: true, Command: "cocoon gen"}, ""},
		{"warning", fsx.Description{Role: fsx.RoleSudoSecret, NoRerun: true}, ""},
	}
	ops := []struct {
		name string
		op   fsx.Op
	}{{"read", fsx.OpRead}, {"create", fsx.OpCreate}, {"mkdir", fsx.OpMkdir}, {"overwrite", fsx.OpOverwrite}, {"remove", fsx.OpRemove}}
	var b strings.Builder
	for k := fsx.KindMissing; k <= fsx.KindOther; k++ {
		for _, at := range []string{"/p/x", "/p"} {
			for _, op := range ops {
				for _, v := range variants {
					pe := &fsx.PathError{Path: "/p/x", At: at, Link: "/p/l", Kind: k, Op: op.op, Err: syscall.EIO}
					err := fsx.WithFlag(fsx.Describe(pe, v.d), v.flag, "/p/x")
					for _, lang := range []i18n.Lang{i18n.LangEN, i18n.LangJA} {
						loc, ok := err.(i18n.Localizer)
						if !ok {
							t.Fatal("a *PathError is not an i18n.Localizer")
						}
						msg := loc.Localize(i18n.New(lang))
						if strings.Contains(msg, "%!") || strings.Contains(msg, "path_") {
							t.Errorf("%v %s %s %s %s: %s", k, at, op.name, v.name, lang, msg)
						}
						fmt.Fprintf(&b, "%s %s %s %s %s\t%s\n", k, at, op.name, v.name, lang, msg)
					}
				}
			}
		}
	}
	gold := filepath.Join("testdata", "messages.golden")
	if *update {
		if err := os.WriteFile(gold, []byte(b.String()), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(gold)
	if err != nil {
		t.Fatal(err)
	}
	if got := b.String(); got != string(want) {
		gl, wl := strings.Split(got, "\n"), strings.Split(string(want), "\n")
		for i := range min(len(gl), len(wl)) {
			if gl[i] != wl[i] {
				t.Fatalf("line %d:\n got  %s\n want %s\nrewrite with: go test ./internal/fsx -run TestMessages -update", i+1, gl[i], wl[i])
			}
		}
		t.Fatalf("%d lines, want %d", len(gl), len(wl))
	}
}

// TestErrorIsEnglish: Error, for logs and %v, is the English text.
func TestErrorIsEnglish(t *testing.T) {
	t.Parallel()
	pe := &fsx.PathError{Path: "/p/x", At: "/p/x", Kind: fsx.KindIsDir, Role: fsx.RoleLock, Command: "cocoon lock"}
	want := "/p/x is a directory, not a file. So cocoon cannot read it as the lock file. Remove or rename it. " +
		"Then run `cocoon lock`."
	if got := pe.Error(); got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}
}

// TestEveryRoleAndKindHasText: a Role or Kind added without its sentences
// fails here instead of showing the key.
func TestEveryRoleAndKindHasText(t *testing.T) {
	t.Parallel()
	for _, lang := range []i18n.Lang{i18n.LangEN, i18n.LangJA} {
		cat := i18n.New(lang)
		for _, r := range fsx.Roles {
			if msg := cat.Msg("path_role_" + string(r)); strings.HasPrefix(msg, "path_") {
				t.Errorf("%s: no text for role %s", lang, r)
			}
		}
		for k := fsx.KindMissing; k <= fsx.KindOther; k++ {
			if msg := cat.Msg("path_kind_" + k.String()); strings.HasPrefix(msg, "path_") {
				t.Errorf("%s: no text for kind %s", lang, k)
			}
		}
	}
}

// TestWithFlagNamesOnlyItsPath pins when the fix names the flag: the error is
// on the path the flag passed or below it, and what is wrong is that path or
// a directory above it. A wrong shape there asks for another path only.
func TestWithFlagNamesOnlyItsPath(t *testing.T) {
	t.Parallel()
	const another, orAnother = "Pass another path to --output.", "Or pass another path to --output."
	for _, tc := range []struct {
		name           string
		pe             fsx.PathError
		flagPath, want string // want: the sentence about --output, "" for none
	}{
		{"wrong shape at the flag path", fsx.PathError{Path: "/o", At: "/o", Kind: fsx.KindNotDir}, "/o", another},
		{"wrong shape above the flag path", fsx.PathError{Path: "/o/x/f", At: "/p", Kind: fsx.KindNotDir}, "/p/o", ""},
		{"wrong shape above, below it", fsx.PathError{Path: "/p/o/f", At: "/p", Kind: fsx.KindNotDir}, "/p/o", another},
		{"permission at the root", fsx.PathError{Path: "/nope/out/f", At: "/", Kind: fsx.KindUnwritable}, "/nope/out", orAnother},
		{"wrong shape at the root", fsx.PathError{Path: "/o/f", At: "/", Kind: fsx.KindNotDir}, "/o", another},
		{"below the flag path", fsx.PathError{Path: "/o/.devcontainer/f", At: "/o/.devcontainer", Kind: fsx.KindIsDir}, "/o", ""},
		{"outside the flag path", fsx.PathError{Path: "/h/.cocoon/certs", At: "/h/.cocoon", Kind: fsx.KindUnwritable}, "/h/p/out", ""},
		{"a sibling with the same prefix", fsx.PathError{Path: "/o2/f", At: "/o2", Kind: fsx.KindUnwritable}, "/o", ""},
		{"below a sibling with the same prefix", fsx.PathError{Path: "/x/out2/f", At: "/x", Kind: fsx.KindUnwritable}, "/x/out", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			pe := tc.pe
			msg := fsx.WithFlag(&pe, "--output", tc.flagPath).Error()
			has := strings.Contains(msg, "--output")
			if tc.want == "" && has || tc.want != "" && !strings.Contains(msg, tc.want) {
				t.Fatalf("%s: want %q", msg, tc.want)
			}
			if tc.want == another && strings.Contains(msg, "Remove") {
				t.Fatalf("%s: tells to remove the path passed with --output", msg)
			}
		})
	}
}
