package clihelpers_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/i18n"
)

func noopRun(*cobra.Command, []string) {}

// newArgsTree builds a fresh tree for each caller: cobra creates a command's
// flag sets lazily inside CommandPath and UseLine, so parallel subtests that
// share one command race.
func newArgsTree() map[string]*cobra.Command {
	root := &cobra.Command{Use: "app"}
	parent := &cobra.Command{Use: "parent", Run: noopRun}
	parent.AddCommand(&cobra.Command{Use: "child", Run: noopRun})
	// A leaf whose only child is the hidden help alias still has no subcommands to name.
	leaf := &cobra.Command{Use: "leaf", Run: noopRun}
	clihelpers.AttachHelpAlias(leaf)
	pair := &cobra.Command{Use: "pair <a> <b>", Run: noopRun}
	root.AddCommand(parent, leaf, pair)
	return map[string]*cobra.Command{"parent": parent, "leaf": leaf, "pair": pair}
}

func TestArgsChecksMessages(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		check  cobra.PositionalArgs
		cmd    string
		args   []string
		wantEN string
		wantJA string
	}{
		{
			"leaf one extra", clihelpers.NoArgs, "leaf",
			[]string{"x"},
			"`app leaf` takes no arguments (extra: \"x\")",
			"`app leaf` は引数を取りません（\"x\" が余っています）",
		},
		{
			"leaf two extra", clihelpers.NoArgs, "leaf",
			[]string{"x", "y z"},
			"`app leaf` takes no arguments (extra: \"x\", \"y z\")",
			"`app leaf` は引数を取りません（\"x\", \"y z\" が余っています）",
		},
		{
			"parent unknown subcommand", clihelpers.NoArgs, "parent",
			[]string{"nope", "x"},
			"unknown subcommand \"nope\" for `app parent` (see `app parent --help`)",
			"`app parent` に \"nope\" というサブコマンドはありません（一覧は `app parent --help`）",
		},
		{
			"exact none", clihelpers.ExactArgs(2), "pair", nil,
			"wrong number of arguments for `app pair`: want 2, got 0 (usage: app pair <a> <b>)",
			"`app pair` の引数は 2 個ですが、0 個渡されました（使い方: app pair <a> <b>）",
		},
		{
			"exact too few", clihelpers.ExactArgs(2), "pair",
			[]string{"a"},
			"wrong number of arguments for `app pair`: want 2, got 1 (usage: app pair <a> <b>)",
			"`app pair` の引数は 2 個ですが、1 個渡されました（使い方: app pair <a> <b>）",
		},
		{
			"exact too many", clihelpers.ExactArgs(2), "pair",
			[]string{"a", "b", "c"},
			"wrong number of arguments for `app pair`: want 2, got 3 (usage: app pair <a> <b>)",
			"`app pair` の引数は 2 個ですが、3 個渡されました（使い方: app pair <a> <b>）",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.check(newArgsTree()[tc.cmd], tc.args)
			if !errors.Is(err, clihelpers.ErrUsage) {
				t.Fatalf("err = %v, want ErrUsage", err)
			}
			var loc i18n.Localizer
			if !errors.As(err, &loc) {
				t.Fatalf("err = %v, want an i18n.Localizer", err)
			}
			if got := loc.Localize(i18n.New(i18n.LangEN)); got != tc.wantEN {
				t.Errorf("en = %q, want %q", got, tc.wantEN)
			}
			if got := loc.Localize(i18n.New(i18n.LangJA)); got != tc.wantJA {
				t.Errorf("ja = %q, want %q", got, tc.wantJA)
			}
		})
	}
}

func TestArgsChecksAccept(t *testing.T) {
	t.Parallel()
	tree := newArgsTree()
	if err := clihelpers.NoArgs(tree["leaf"], nil); err != nil {
		t.Errorf("NoArgs(leaf, none) = %v, want nil", err)
	}
	if err := clihelpers.NoArgs(tree["parent"], []string{}); err != nil {
		t.Errorf("NoArgs(parent, none) = %v, want nil", err)
	}
	if err := clihelpers.ExactArgs(2)(tree["pair"], []string{"a", "b"}); err != nil {
		t.Errorf("ExactArgs(2)(a, b) = %v, want nil", err)
	}
}

// helpTree builds app → parent → leaf with the help command and aliases that
// cocoon's root wires, and returns the help command.
func helpTree(t *testing.T, rootArgs cobra.PositionalArgs) *cobra.Command {
	t.Helper()
	root := &cobra.Command{Use: "app", Args: rootArgs, Run: noopRun}
	parent := &cobra.Command{Use: "parent", Run: noopRun}
	leaf := &cobra.Command{Use: "leaf", Run: noopRun}
	clihelpers.AttachHelpAlias(leaf)
	parent.AddCommand(leaf)
	root.AddCommand(parent)
	root.InitDefaultHelpCmd()
	clihelpers.LocalizeAutoHelpCmd(root, i18n.New(i18n.LangEN))
	help, _, err := root.Find([]string{"help"})
	if err != nil {
		t.Fatal(err)
	}
	return help
}

func TestHelpTopicArgsAcceptsCommandPaths(t *testing.T) {
	t.Parallel()
	help := helpTree(t, clihelpers.NoArgs)
	for _, args := range [][]string{nil, {"parent"}, {"parent", "leaf"}, {"parent", "leaf", "help"}, {"help"}} {
		if err := help.Args(help, args); err != nil {
			t.Errorf("help %v = %v, want nil", args, err)
		}
	}
}

func TestHelpTopicArgsRejectsUnknownTopic(t *testing.T) {
	t.Parallel()
	help := helpTree(t, clihelpers.NoArgs)
	cases := []struct {
		args   []string
		wantEN string
		wantJA string
	}{
		{
			[]string{"nope"},
			"unknown subcommand \"nope\" for `app` (see `app --help`)",
			"`app` に \"nope\" というサブコマンドはありません（一覧は `app --help`）",
		},
		{
			[]string{"parent", "nope", "x"},
			"unknown subcommand \"nope\" for `app parent` (see `app parent --help`)",
			"`app parent` に \"nope\" というサブコマンドはありません（一覧は `app parent --help`）",
		},
		// Under a command with no subcommands there is no list to point to:
		// the words are extra arguments of the help topic.
		{
			[]string{"parent", "leaf", "x", "y"},
			"`app help parent leaf` takes no arguments (extra: \"x\", \"y\")",
			"`app help parent leaf` は引数を取りません（\"x\", \"y\" が余っています）",
		},
		{
			[]string{"help", "nope"},
			"`app help help` takes no arguments (extra: \"nope\")",
			"`app help help` は引数を取りません（\"nope\" が余っています）",
		},
	}
	for _, tc := range cases {
		err := help.Args(help, tc.args)
		if !errors.Is(err, clihelpers.ErrUsage) {
			t.Fatalf("help %v: err = %v, want ErrUsage", tc.args, err)
		}
		var loc i18n.Localizer
		if !errors.As(err, &loc) {
			t.Fatalf("help %v: err = %v, want an i18n.Localizer", tc.args, err)
		}
		if got := loc.Localize(i18n.New(i18n.LangEN)); got != tc.wantEN {
			t.Errorf("help %v: en = %q, want %q", tc.args, got, tc.wantEN)
		}
		if got := loc.Localize(i18n.New(i18n.LangJA)); got != tc.wantJA {
			t.Errorf("help %v: ja = %q, want %q", tc.args, got, tc.wantJA)
		}
	}
}

// Under a root with no Args, cobra's Find itself refuses an unknown first
// word; that error must come back as a usage error, not be dropped.
func TestHelpTopicArgsKeepsFindError(t *testing.T) {
	t.Parallel()
	help := helpTree(t, nil)
	err := help.Args(help, []string{"nope"})
	if !errors.Is(err, clihelpers.ErrUsage) {
		t.Fatalf("err = %v, want ErrUsage", err)
	}
	if !strings.Contains(err.Error(), `unknown command "nope"`) {
		t.Errorf("err = %q, want cobra's own error, not one built from the leftover", err)
	}
}

func TestHelpAliasTakesNoArguments(t *testing.T) {
	t.Parallel()
	help := helpTree(t, clihelpers.NoArgs)
	alias, _, err := help.Root().Find([]string{"parent", "leaf", "help"})
	if err != nil {
		t.Fatal(err)
	}
	if err = alias.Args(alias, nil); err != nil {
		t.Errorf("leaf help = %v, want nil", err)
	}
	err = alias.Args(alias, []string{"x"})
	if !errors.Is(err, clihelpers.ErrUsage) {
		t.Fatalf("leaf help x: err = %v, want ErrUsage", err)
	}
	var loc i18n.Localizer
	if !errors.As(err, &loc) {
		t.Fatalf("leaf help x: err = %v, want an i18n.Localizer", err)
	}
	if got, want := loc.Localize(i18n.New(i18n.LangEN)), "`app parent leaf help` takes no arguments (extra: \"x\")"; got != want {
		t.Errorf("en = %q, want %q", got, want)
	}
}
