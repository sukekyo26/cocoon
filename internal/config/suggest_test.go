package config_test

import (
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/lockfile"
	"github.com/sukekyo26/cocoon/internal/plugin"
)

var rxHint = regexp.MustCompile(` \(did you mean ([^)]*)\?\)`)

// TestStrictUnmarshal_SuggestsNamesOfTheSameTable pins the names offered for an
// unknown key or table: those of the table it stands in, however that table is
// written, and none when no name there is near.
func TestStrictUnmarshal_SuggestsNamesOfTheSameTable(t *testing.T) {
	t.Parallel()
	ws := func() any { return &config.Workspace{} }
	pl := func() any { return &plugin.Plugin{} }
	lk := func() any { return &lockfile.Lock{} }
	cases := []struct {
		name   string
		target func() any
		doc    string
		want   []string // the hints, one for each unknown name that has one
	}{
		{"table", ws, "[plugns]\nenable = []\n", []string{`"plugins"`}},
		{"nested table", ws, "[container.evn]\nA = \"b\"\n", []string{`"env"`}},
		{"first part of a table name", ws, "[plugns.options]\ngo = {}\n", []string{`"plugins"`}},
		{"key", ws, "[container]\nservic_name = \"dev\"\n", []string{`"service_name"`}},
		{"key after CRLF lines", ws, "# c\r\n[container]\r\n  servic_name = \"dev\"\r\n", []string{`"service_name"`}},
		{"quoted key", ws, "[container]\n\"servic_name\" = \"dev\"\n", []string{`"service_name"`}},
		{"dotted key", ws, "container.servic_name = \"dev\"\n", []string{`"service_name"`}},
		{"inline table", ws, "container = { image = \"ubuntu\", servic_name = \"dev\" }\n", []string{`"service_name"`}},
		// "sources" is also near "resources", a name of [container].
		{"array of inline tables", ws, "[container]\nskel = [{ sources = \"a\" }]\n", []string{`"source"`}},
		{"array of tables", ws, "[[mounts]]\nsorce = \"a\"\n", []string{`"source"`}},
		{"table under a map key", ws, "[services.db]\nimgae = \"x\"\n", []string{`"image"`}},
		{"two names", ws, "[plugns]\n[container]\nusrname = \"a\"\n", []string{`"plugins"`, `"username"`}},
		{"one of two is near", ws, "[container]\nnetwork = 1\nusrname = \"a\"\n", []string{`"username"`}},
		{"none near", ws, "[network]\nx = 1\n", nil},
		{"near only in another table", ws, "[workspace]\nservic_name = \"a\"\n", nil},
		{"plugin.toml", pl, "[instal]\nx = 1\n", []string{`"install"`}},
		{"cocoon.lock", lk, "lock_version = 1\n[[plugin]]\nid = \"go\"\n", []string{`"plugins"`}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := config.StrictUnmarshal("x.toml", []byte(tc.doc), tc.target())
			require.ErrorContains(t, err, "unknown fields:\n")
			var got []string
			for _, m := range rxHint.FindAllStringSubmatch(err.Error(), -1) {
				got = append(got, m[1])
			}
			require.Equal(t, tc.want, got, "%v", err)
		})
	}
}

// TestLoadWorkspace_ErrorsInOneOrder pins that the errors of a table the user
// names the keys of come in the order of the keys, on every run.
func TestLoadWorkspace_ErrorsInOneOrder(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, toml string
		want       []string
	}{
		{
			"hosts", "[container.hosts]\nd = \"x\"\nb = \"x\"\nc = \"x\"\na = \"x\"\n",
			[]string{"container.hosts.a", "container.hosts.b", "container.hosts.c", "container.hosts.d"},
		},
		{
			"sysctls", "[container.sysctls]\nD = 1\nB = 1\nC = 1\nA = 1\n",
			[]string{"container.sysctls.A", "container.sysctls.B", "container.sysctls.C", "container.sysctls.D"},
		},
		{
			"services", "[services.d]\nimage = \"\"\n[services.b]\nimage = \"\"\n[services.c]\nimage = \"\"\n[services.a]\nimage = \"\"\n",
			[]string{"services.a.image", "services.b.image", "services.c.image", "services.d.image"},
		},
		{
			"map keys", "[container.shell.aliases]\n\"d d\" = \"x\"\n\"b b\" = \"x\"\n\"c c\" = \"x\"\n\"a a\" = \"x\"\n",
			[]string{"container.shell.aliases.a a", "container.shell.aliases.b b", "container.shell.aliases.c c", "container.shell.aliases.d d"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			for range 5 {
				var verr *config.ValidationError
				require.ErrorAs(t, loadWS(t, minimalWorkspace()+"\n"+tc.toml), &verr)
				got := make([]string, len(verr.Errors))
				for i, fe := range verr.Errors {
					got[i] = fe.LocString()
				}
				require.Equal(t, tc.want, got)
			}
		})
	}
}

// TestLoadWorkspace_ListsEveryUnknownPortKey pins that a long-form port with
// more than one unknown key names them all, in the order of the keys.
func TestLoadWorkspace_ListsEveryUnknownPortKey(t *testing.T) {
	t.Parallel()
	body := minimalWorkspace() + "\n[services.db]\nimage = \"x\"\nports = [{ target = 80, d = 1, b = 1, c = 1, a = 1 }]\n"
	for range 5 {
		var verr *config.ValidationError
		require.ErrorAs(t, loadWS(t, body), &verr)
		keys := make([]any, len(verr.Errors))
		for i, fe := range verr.Errors {
			require.Equal(t, "err_portfld_unknown_key", fe.Code)
			keys[i] = fe.Args[0]
		}
		require.Equal(t, []any{"a", "b", "c", "d"}, keys)
	}
}
