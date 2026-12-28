package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
)

func TestRunUsageErrorsExitTwo(t *testing.T) {
	t.Parallel()

	cases := []struct {
		args       []string
		wantCode   int
		wantStderr string
	}{
		{[]string{"gen", "--nope"}, 2, "--nope"},
		{[]string{"gen", "workspace", "--nope"}, 2, "--nope"},
		{[]string{"-z"}, 2, "-z"},
		{[]string{"init", "--dir"}, 2, "--dir"},
		{[]string{"plugin", "scaffold", "--name"}, 2, "--name"},
		{[]string{"lock", "--check=maybe"}, 2, `"maybe"`},
		{[]string{"completion", "bash", "--nope"}, 2, "--nope"},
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

// The wrong number of arguments is told in the user's language, with exit code 2,
// --help or not.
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
			"`cocoon lock` takes plugin ids only with --upgrade: `cocoon lock --upgrade <id>...`",
			"`cocoon lock` がプラグインの id を取るのは --upgrade を付けたときだけです: `cocoon lock --upgrade <id>...`",
		},
		{
			[]string{"lock", "--check", "x"},
			"--check takes no plugin ids: it checks the whole lock file and upgrades nothing",
			"--check は id を取りません。lock ファイル全体を確かめるだけで、何も上げません",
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
			[]string{"nope", "--help"},
			"unknown subcommand \"nope\" for `cocoon` (see `cocoon --help`)",
			"`cocoon` に \"nope\" というサブコマンドはありません（一覧は `cocoon --help`）",
		},
		{
			[]string{"gen", "--help", "x"},
			"unknown subcommand \"x\" for `cocoon gen` (see `cocoon gen --help`)",
			"`cocoon gen` に \"x\" というサブコマンドはありません（一覧は `cocoon gen --help`）",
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
		t.Setenv("COCOON_LANG", lang)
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

// A flag error is told in the user's language, naming the flag as typed, with
// exit code 2 and none of pflag's English.
//
//nolint:paralleltest // t.Setenv selects the message language.
func TestRunFlagErrorsInBothLanguages(t *testing.T) {
	cases := []struct {
		args   []string
		wantEN string
		wantJA string
	}{
		{
			[]string{"lock", "--nope"},
			"unknown flag --nope for `cocoon lock` (see `cocoon lock --help`)",
			"`cocoon lock` に --nope というフラグはありません（一覧は `cocoon lock --help`）",
		},
		{
			[]string{"lock", "-x"},
			"unknown flag -x for `cocoon lock` (see `cocoon lock --help`)",
			"`cocoon lock` に -x というフラグはありません（一覧は `cocoon lock --help`）",
		},
		{
			[]string{"lock", "-hx"},
			"unknown flag -x for `cocoon lock` (see `cocoon lock --help`)",
			"`cocoon lock` に -x というフラグはありません（一覧は `cocoon lock --help`）",
		},
		{
			[]string{"lock", "-xh"},
			"unknown flag -x in -xh for `cocoon lock` (after one dash, each letter is a flag of its own; write a long flag with two dashes, as --name; see `cocoon lock --help`)",
			"`cocoon lock` に -x というフラグはありません（-xh の先頭。- 1 本の後ろは 1 文字ずつのフラグです。長い名前は --名前 と書きます。一覧は `cocoon lock --help`）",
		},
		{
			[]string{"lock", "-c=true"},
			"unknown flag -c for `cocoon lock` (see `cocoon lock --help`)",
			"`cocoon lock` に -c というフラグはありません（一覧は `cocoon lock --help`）",
		},
		{
			[]string{"lock", "-check"},
			"unknown flag -c in -check for `cocoon lock` (after one dash, each letter is a flag of its own; write a long flag with two dashes, as --name; see `cocoon lock --help`)",
			"`cocoon lock` に -c というフラグはありません（-check の先頭。- 1 本の後ろは 1 文字ずつのフラグです。長い名前は --名前 と書きます。一覧は `cocoon lock --help`）",
		},
		{
			[]string{"lock", "-help"},
			"unknown flag -e in -elp for `cocoon lock` (after one dash, each letter is a flag of its own; write a long flag with two dashes, as --name; see `cocoon lock --help`)",
			"`cocoon lock` に -e というフラグはありません（-elp の先頭。- 1 本の後ろは 1 文字ずつのフラグです。長い名前は --名前 と書きます。一覧は `cocoon lock --help`）",
		},
		{
			[]string{"lock", "-h="},
			"unknown flag -= for `cocoon lock` (see `cocoon lock --help`)",
			"`cocoon lock` に -= というフラグはありません（一覧は `cocoon lock --help`）",
		},
		{
			[]string{"--nope", "lock"},
			"unknown flag --nope for `cocoon` (see `cocoon --help`)",
			"`cocoon` に --nope というフラグはありません（一覧は `cocoon --help`）",
		},
		{
			[]string{"help", "--nope"},
			"unknown flag --nope for `cocoon help` (see `cocoon help --help`)",
			"`cocoon help` に --nope というフラグはありません（一覧は `cocoon help --help`）",
		},
		{
			[]string{"lock", "help", "--nope"},
			"unknown flag --nope for `cocoon lock help` (see `cocoon lock help --help`)",
			"`cocoon lock help` に --nope というフラグはありません（一覧は `cocoon lock help --help`）",
		},
		{
			[]string{"init", "--dir"},
			"--dir of `cocoon init` needs a value (write --dir=<value>)",
			"`cocoon init` の --dir には値が要ります（--dir=<値> と書きます）",
		},
		{
			[]string{"gen", "workspace", "--folder"},
			"--folder of `cocoon gen workspace` needs a value (write --folder=<value>)",
			"`cocoon gen workspace` の --folder には値が要ります（--folder=<値> と書きます）",
		},
		{
			[]string{"lock", "--check=maybe"},
			"--check of `cocoon lock` takes true or false, not \"maybe\" (--check alone means true)",
			"`cocoon lock` の --check に \"maybe\" は使えません。true か false を書きます（--check だけなら true）",
		},
		{
			[]string{"lock", "--check="},
			"--check of `cocoon lock` takes true or false, not \"\" (--check alone means true)",
			"`cocoon lock` の --check に \"\" は使えません。true か false を書きます（--check だけなら true）",
		},
		{
			[]string{"lock", "-h=maybe"},
			"--help of `cocoon lock` takes true or false, not \"maybe\" (--help alone means true)",
			"`cocoon lock` の --help に \"maybe\" は使えません。true か false を書きます（--help だけなら true）",
		},
		{
			[]string{"--version=no"},
			"--version of `cocoon` takes true or false, not \"no\" (--version alone means true)",
			"`cocoon` の --version に \"no\" は使えません。true か false を書きます（--version だけなら true）",
		},
		{
			[]string{"completion", "bash", "--no-descriptions=maybe"},
			"--no-descriptions of `cocoon completion bash` takes true or false, not \"maybe\" (--no-descriptions alone means true)",
			"`cocoon completion bash` の --no-descriptions に \"maybe\" は使えません。true か false を書きます（--no-descriptions だけなら true）",
		},
		{
			[]string{"lock", "---x"},
			"bad flag syntax \"---x\" for `cocoon lock` (write --name, or one letter after -)",
			"`cocoon lock` に渡した \"---x\" はフラグの形になっていません（--名前 か、- の後に 1 文字で書きます）",
		},
		{
			[]string{"lock", "--=x"},
			"bad flag syntax \"--=x\" for `cocoon lock` (write --name, or one letter after -)",
			"`cocoon lock` に渡した \"--=x\" はフラグの形になっていません（--名前 か、- の後に 1 文字で書きます）",
		},
	}
	for _, lang := range []string{"en", "ja"} {
		t.Setenv("COCOON_LANG", lang)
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
				t.Errorf("%s %v: stdout = %q, want nothing", lang, tc.args, stdout.String())
			}
		}
	}
}

// A help topic or a help word that names a command prints that command's help
// and exits 0.
func TestRunHelpOfKnownTopicExitsZero(t *testing.T) {
	t.Setenv("COCOON_LANG", "en")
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

// A canceled prompt exits 130 and says so in the user's language.
func TestExitCodeCanceled(t *testing.T) {
	for _, tc := range []struct{ lang, want string }{
		{"en", "cocoon: canceled"},
		{"ja", "cocoon: 中断しました"},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			t.Setenv("COCOON_LANG", tc.lang)
			var stderr bytes.Buffer
			if got := exitCode(clihelpers.CanceledErr(), &stderr); got != 130 {
				t.Fatalf("exit code = %d, want 130", got)
			}
			if !strings.Contains(stderr.String(), tc.want) {
				t.Errorf("stderr = %q, want it to contain %q", stderr.String(), tc.want)
			}
		})
	}
}

// exitTestConfig is a config file enabling the given [plugins].enable entries.
const exitTestConfig = "[container]\nservice_name = \"dev\"\nusername = \"dev\"\n" +
	"image = \"ubuntu\"\nimage_version = \"24.04\"\n\n[plugins]\nenable = [%s]\n"

// exitTestGoLock is the cocoon.lock `cocoon lock` writes for enable = ["go=1.23.4"].
const exitTestGoLock = `lock_version = 2
inputs_hash = '0e0b405f279b536ae0b57312c89ade183e7dd2ad6866adaea64a7fecdf2e0284'

[[plugins]]
id = 'go'
requested = '=1.23.4'
version = '1.23.4'
checksum_amd64 = '6924efde5de86fe277676e929dc9917d466efa02fb934197bc2eba35d5680971'
checksum_arm64 = '16e5017863a7f6071363782b1b8042eb12c6ca4f4cd71528b2123f0a1275b13e'
checksum_source_hash = '8df836f70d01b81ff152fa3e3b9cbfdc38169275a2b67b37dd160831ec5ed5e8'
`

// A command that read the config file and the lock but found them, or
// .devcontainer/, out of date exits 3; a lock it cannot read, and a state
// `cocoon gen` or `cocoon lock` cannot fix by running, exit 1; a wrong
// invocation stays 2.
func TestRunExitCodesSplitOutOfDateFromFailure(t *testing.T) {
	cases := []struct {
		name       string
		config     string // "" writes no config file
		lock       string // "" writes no lock file
		args       []string
		wantCode   int
		wantStderr string
	}{
		{"gen_check_differs", fmt.Sprintf(exitTestConfig, ""), "", []string{"gen", "--check"}, 3, "differs from what `cocoon gen` writes"},
		{"lock_check_lock_missing", fmt.Sprintf(exitTestConfig, `"go=1.23.4"`), "", []string{"lock", "--check"}, 3, "cocoon.lock is missing"},
		{"gen_locked_lock_missing", fmt.Sprintf(exitTestConfig, `"go=1.23.4"`), "", []string{"gen", "--locked"}, 3, "cocoon.lock is missing"},
		{"lock_check_drift", fmt.Sprintf(exitTestConfig, `"go=1.23.5"`), exitTestGoLock, []string{"lock", "--check"}, 3, `but the config file asks "=1.23.5"`},
		{"gen_drift", fmt.Sprintf(exitTestConfig, `"go=1.23.5"`), exitTestGoLock, []string{"gen"}, 3, `but the config file asks "=1.23.5"`},
		{"gen_check_drift", fmt.Sprintf(exitTestConfig, `"go=1.23.5"`), exitTestGoLock, []string{"gen", "--check"}, 3, `but the config file asks "=1.23.5"`},
		{"gen_in_sync", fmt.Sprintf(exitTestConfig, `"go=1.23.4"`), exitTestGoLock, []string{"lock", "--check"}, 0, ""},
		{"gen_locked_sourceless_unpinned", fmt.Sprintf(exitTestConfig, `"aws-cli"`), "", []string{"gen", "--locked"}, 1, "determined automatically: aws-cli; set a version in [plugins].enable"},
		{"gen_malformed_lock", fmt.Sprintf(exitTestConfig, `"go=1.23.4"`), "garbage = [\n", []string{"gen"}, 1, "is malformed"},
		{"gen_newer_lock", fmt.Sprintf(exitTestConfig, `"go=1.23.4"`), "lock_version = 99\n", []string{"gen"}, 1, "written by a newer cocoon"},
		{"lock_newer_lock", fmt.Sprintf(exitTestConfig, `"go=1.23.4"`), "lock_version = 99\n", []string{"lock"}, 1, "written by a newer cocoon"},
		{
			"pin_write_unsupported_form", "plugins.enable = [\"go\"]\n" + strings.Split(fmt.Sprintf(exitTestConfig, ""), "\n[plugins]")[0] + "\n", "",
			[]string{"plugin", "pin", "go", "1.23.4", "--write"},
			1, "as a dotted key",
		},
		{"gen_no_config", "", "", []string{"gen"}, 2, "no cocoon.toml found"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if tc.config != "" {
				writeExitTestFile(t, filepath.Join(dir, "cocoon.toml"), tc.config)
			}
			if tc.lock != "" {
				writeExitTestFile(t, filepath.Join(dir, "cocoon.lock"), tc.lock)
			}
			t.Setenv("HOME", t.TempDir())
			t.Setenv("COCOON_LANG", "en")
			t.Chdir(dir)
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

// A path cocoon cannot make absolute because the current directory is gone is
// a failure (1), as for every other command run there, not a usage error.
func TestRunRemovedCurrentDirectoryExitsOne(t *testing.T) {
	proj := t.TempDir()
	config := filepath.Join(proj, "cocoon.toml")
	writeExitTestFile(t, config, fmt.Sprintf(exitTestConfig, ""))
	t.Setenv("HOME", t.TempDir())
	for _, args := range [][]string{
		{"gen", "--config", "./cocoon.toml"},
		{"gen", "--config", config, "--output", "./x"},
	} {
		gone := filepath.Join(t.TempDir(), "gone")
		if err := os.Mkdir(gone, 0o755); err != nil {
			t.Fatal(err)
		}
		t.Chdir(gone)
		if err := os.Remove(gone); err != nil {
			t.Fatal(err)
		}
		var stdout, stderr bytes.Buffer
		if got := run(args, &stdout, &stderr); got != 1 {
			t.Errorf("%v: exit code = %d, want 1 (stderr %q)", args, got, stderr.String())
		}
	}
}

func writeExitTestFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// An out-of-date error keeps exit code 3 even when a usage error wraps it.
func TestExitCodeOutOfDate(t *testing.T) {
	t.Setenv("COCOON_LANG", "en")
	inner := clihelpers.OutOfDateErr("err_gen_check_differs", ".devcontainer", "")
	for _, err := range []error{inner, clihelpers.UsageWrap(inner, "")} {
		var stderr bytes.Buffer
		if got := exitCode(err, &stderr); got != 3 {
			t.Errorf("exitCode(%v) = %d, want 3", err, got)
		}
	}
}
