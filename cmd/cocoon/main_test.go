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
		{[]string{"lock", "x"}, 2, `unknown command "x" for "cocoon lock"`},
		{[]string{"gen", "nope"}, 2, `unknown command "nope" for "cocoon gen"`},
		{[]string{"plugin", "show"}, 2, "accepts 1 arg(s), received 0"},
		{[]string{"completion", "bash", "x"}, 2, `unknown command "x" for "cocoon completion bash"`},
		{[]string{"nope"}, 2, `unknown command: "nope"`},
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
