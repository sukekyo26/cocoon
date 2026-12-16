package clihelpers_test

import (
	"testing"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
)

func TestDisplayPathAndCommandPath(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, cwd, path, display, command string
	}{
		{"inside", "/w/p", "/w/p/.devcontainer/manage.sh", ".devcontainer/manage.sh", "./.devcontainer/manage.sh"},
		{"same directory", "/w/p/.devcontainer", "/w/p/.devcontainer/manage.sh", "manage.sh", "./manage.sh"},
		{"parent", "/w/p/sub", "/w/p/manage.sh", "/w/p/manage.sh", "/w/p/manage.sh"},
		{"sibling sharing a prefix", "/w/p", "/w/p2/manage.sh", "/w/p2/manage.sh", "/w/p2/manage.sh"},
		{"unknown cwd", "", "/w/p/manage.sh", "/w/p/manage.sh", "/w/p/manage.sh"},
		{"space inside", "/w", "/w/in side/manage.sh", "in side/manage.sh", "'./in side/manage.sh'"},
		{"space outside", "/w/p", "/w/sp ace/manage.sh", "/w/sp ace/manage.sh", "'/w/sp ace/manage.sh'"},
		{"single quote", "/w", "/w/it's/manage.sh", "it's/manage.sh", `'./it'"'"'s/manage.sh'`},
		{"dollar", "/w", "/w/a$HOME/manage.sh", "a$HOME/manage.sh", "'./a$HOME/manage.sh'"},
		{"tilde", "/w", "/w/~x/manage.sh", "~x/manage.sh", "'./~x/manage.sh'"},
		{"leading dash", "/w", "/w/-x.code-workspace", "-x.code-workspace", "./-x.code-workspace"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := clihelpers.DisplayPath(tc.cwd, tc.path); got != tc.display {
				t.Errorf("DisplayPath(%q, %q) = %q, want %q", tc.cwd, tc.path, got, tc.display)
			}
			if got := clihelpers.CommandPath(tc.cwd, tc.path); got != tc.command {
				t.Errorf("CommandPath(%q, %q) = %q, want %q", tc.cwd, tc.path, got, tc.command)
			}
		})
	}
}
