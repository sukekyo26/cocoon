package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunUsageErrorsExitTwo(t *testing.T) {
	t.Parallel()

	cases := []struct {
		args       []string
		wantCode   int
		wantStderr string
	}{
		{[]string{"gen", "--nope"}, 2, "unknown flag: --nope"},
		{[]string{"gen", "workspace", "--nope"}, 2, "unknown flag: --nope"},
		{[]string{"-z"}, 2, "unknown shorthand flag: 'z' in -z"},
		{[]string{"init", "--dir"}, 2, "flag needs an argument: --dir"},
		{[]string{"plugin", "scaffold", "--name"}, 2, "flag needs an argument: --name"},
		{[]string{"lock", "--check=maybe"}, 2, `invalid argument "maybe" for "--check" flag`},
		{[]string{"completion", "bash", "--nope"}, 2, "unknown flag: --nope"},
		{[]string{"lock", "x"}, 2, "`cocoon lock`"},
		{[]string{"gen", "nope"}, 2, "`cocoon gen`"},
		{[]string{"plugin", "show"}, 2, "`cocoon plugin show`"},
		{[]string{"completion", "bash", "x"}, 2, "`cocoon completion bash`"},
		{[]string{"nope"}, 2, `"nope"`},
		{[]string{"help", "nope"}, 2, `"nope"`},
		{[]string{"help", "gen", "nope"}, 2, "`cocoon gen`"},
		{[]string{"gen", "help", "nope"}, 2, "`cocoon gen help`"},
		{[]string{"lock", "help", "x"}, 2, "`cocoon lock help`"},
		{[]string{"completion", "nope"}, 2, "`cocoon completion`"},
		{[]string{"version"}, 0, ""},
	}
	for _, tc := range cases {
		t.Run(strings.Join(tc.args, "_"), func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			if got := run(tc.args, &stdout, &stderr); got != tc.wantCode {
				t.Fatalf("exit code = %d, want %d (stderr %q)", got, tc.wantCode, stderr.String())
			}
			if !strings.Contains(stderr.String(), tc.wantStderr) {
				t.Errorf("stderr = %q, want it to contain %q", stderr.String(), tc.wantStderr)
			}
		})
	}
}

// The wrong number of arguments is told in the user's language, with exit code 2.
//
//nolint:paralleltest // t.Setenv selects the message language.
func TestRunArgsErrorsInBothLanguages(t *testing.T) {
	cases := []struct {
		args   []string
		wantEN string
		wantJA string
	}{
		{
			[]string{"lock", "x"},
			"`cocoon lock` takes no arguments (extra: \"x\")",
			"`cocoon lock` は引数を取りません（\"x\" が余っています）",
		},
		{
			[]string{"lock", "--check", "x"},
			"`cocoon lock` takes no arguments (extra: \"x\")",
			"`cocoon lock` は引数を取りません（\"x\" が余っています）",
		},
		{
			[]string{"plugin", "show"},
			"wrong number of arguments for `cocoon plugin show`: want 1, got 0 (usage: cocoon plugin show <id> [flags])",
			"`cocoon plugin show` の引数は 1 個ですが、0 個渡されました（使い方: cocoon plugin show <id> [flags]）",
		},
		{
			[]string{"plugin", "pin", "a"},
			"wrong number of arguments for `cocoon plugin pin`: want 2, got 1 (usage: cocoon plugin pin <id> <ref> [flags])",
			"`cocoon plugin pin` の引数は 2 個ですが、1 個渡されました（使い方: cocoon plugin pin <id> <ref> [flags]）",
		},
		{
			[]string{"gen", "nope"},
			"unknown subcommand \"nope\" for `cocoon gen` (see `cocoon gen --help`)",
			"`cocoon gen` に \"nope\" というサブコマンドはありません（一覧は `cocoon gen --help`）",
		},
		{
			[]string{"plugin", "nope"},
			"unknown subcommand \"nope\" for `cocoon plugin` (see `cocoon plugin --help`)",
			"`cocoon plugin` に \"nope\" というサブコマンドはありません（一覧は `cocoon plugin --help`）",
		},
		{
			[]string{"completion", "bash", "x"},
			"`cocoon completion bash` takes no arguments (extra: \"x\")",
			"`cocoon completion bash` は引数を取りません（\"x\" が余っています）",
		},
		{
			[]string{"nope"},
			"unknown subcommand \"nope\" for `cocoon` (see `cocoon --help`)",
			"`cocoon` に \"nope\" というサブコマンドはありません（一覧は `cocoon --help`）",
		},
		{
			[]string{"help", "nope"},
			"unknown subcommand \"nope\" for `cocoon` (see `cocoon --help`)",
			"`cocoon` に \"nope\" というサブコマンドはありません（一覧は `cocoon --help`）",
		},
		{
			[]string{"help", "gen", "workspace", "x"},
			"`cocoon help gen workspace` takes no arguments (extra: \"x\")",
			"`cocoon help gen workspace` は引数を取りません（\"x\" が余っています）",
		},
		{
			[]string{"gen", "help", "nope"},
			"`cocoon gen help` takes no arguments (extra: \"nope\")",
			"`cocoon gen help` は引数を取りません（\"nope\" が余っています）",
		},
		{
			[]string{"completion", "nope"},
			"unknown subcommand \"nope\" for `cocoon completion` (see `cocoon completion --help`)",
			"`cocoon completion` に \"nope\" というサブコマンドはありません（一覧は `cocoon completion --help`）",
		},
	}
	for _, lang := range []string{"en", "ja"} {
		t.Setenv("WORKSPACE_LANG", lang)
		for _, tc := range cases {
			want := tc.wantEN
			if lang == "ja" {
				want = tc.wantJA
			}
			var stdout, stderr bytes.Buffer
			if got := run(tc.args, &stdout, &stderr); got != 2 {
				t.Errorf("%s %v: exit code = %d, want 2", lang, tc.args, got)
			}
			if got := strings.TrimSpace(stderr.String()); got != "cocoon: "+want {
				t.Errorf("%s %v: stderr = %q, want %q", lang, tc.args, got, "cocoon: "+want)
			}
			if stdout.Len() != 0 {
				t.Errorf("%s %v: stdout = %q, want nothing (no help beside the error)", lang, tc.args, stdout.String())
			}
		}
	}
}

// A help topic that names a command, and --help with anything after it, still
// print that command's help and exit 0.
func TestRunHelpOfKnownTopicExitsZero(t *testing.T) {
	t.Setenv("WORKSPACE_LANG", "en")
	const (
		root       = "cocoon — project-aware container workspace generator"
		gen        = "cocoon gen — generate .devcontainer/{Dockerfile, docker-compose.yml, devcontainer.json}"
		completion = "Generate the autocompletion script for cocoon for the specified shell."
	)
	cases := []struct {
		args      []string
		wantFirst string
	}{
		{[]string{"help"}, root},
		{[]string{"help", "gen"}, gen},
		{[]string{"help", "gen", "workspace"}, "cocoon gen workspace — generate a VS Code .code-workspace file"},
		{[]string{"help", "help"}, "Help provides help for any command in the application."},
		{[]string{"gen", "help"}, gen},
		{[]string{"plugin", "help"}, "cocoon plugin — inspect and author cocoon plugins"},
		{[]string{"completion"}, completion},
		{[]string{"completion", "help"}, completion},
		{[]string{"help", "completion", "help"}, "Show usage for this command"},
		{[]string{"gen", "--help", "x"}, gen},
		{[]string{"nope", "--help"}, root},
	}
	for _, tc := range cases {
		var stdout, stderr bytes.Buffer
		if got := run(tc.args, &stdout, &stderr); got != 0 {
			t.Errorf("%v: exit code = %d, want 0 (stderr %q)", tc.args, got, stderr.String())
		}
		if got, _, _ := strings.Cut(stdout.String(), "\n"); got != tc.wantFirst {
			t.Errorf("%v: first line = %q, want %q", tc.args, got, tc.wantFirst)
		}
	}
}

// Shell completion of help topics walks the same tree, so it must still offer
// the subcommands after the help command got its Args.
func TestRunCompletesHelpTopics(t *testing.T) {
	t.Parallel()
	var stdout, stderr bytes.Buffer
	if got := run([]string{"__complete", "help", "g"}, &stdout, &stderr); got != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr %q)", got, stderr.String())
	}
	if !strings.HasPrefix(stdout.String(), "gen\t") {
		t.Errorf("stdout = %q, want it to offer gen first", stdout.String())
	}
}

// After `<cmd> help` nothing can follow, so the shell must not offer file names.
func TestRunCompletesNoFilesAfterHelpAlias(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"completion", "help", ""}, {"gen", "help", ""}} {
		var stdout, stderr bytes.Buffer
		if got := run(append([]string{"__complete"}, args...), &stdout, &stderr); got != 0 {
			t.Fatalf("%v: exit code = %d, want 0 (stderr %q)", args, got, stderr.String())
		}
		if got := strings.TrimSpace(stdout.String()); got != ":4" {
			t.Errorf("%v: stdout = %q, want only the NoFileComp directive :4", args, got)
		}
	}
}

// A failure inside a command that was invoked correctly must keep exit code 1.
func TestRunFailureAfterValidInvocationExitsOne(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "cocoon.toml"), []byte("[workspace\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", t.TempDir())
	t.Chdir(dir)

	var stdout, stderr bytes.Buffer
	if got := run([]string{"gen"}, &stdout, &stderr); got != 1 {
		t.Fatalf("exit code = %d, want 1 (stderr %q)", got, stderr.String())
	}
}
