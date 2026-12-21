package plugincli_test

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	plugincli "github.com/sukekyo26/cocoon/internal/cli/plugin"
)

// withIsolatedHome points HOME at a fresh tempdir for the test's lifetime so
// ~/.cocoon/plugins is empty (the user-overlay layer starts vacant).
func withIsolatedHome(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	// Pin the locale so runtime-output assertions stay deterministic regardless
	// of the dev's shell language. t.Setenv mutates the process environment, so
	// callers must stay non-parallel (no t.Parallel).
	t.Setenv("WORKSPACE_LANG", "en")
	return dir
}

//nolint:paralleltest // t.Setenv on HOME forbids t.Parallel.
func TestPluginList_DefaultsToEmbeddedSources(t *testing.T) {
	withIsolatedHome(t)

	var stdout, stderr bytes.Buffer
	cmd := plugincli.NewCommand(&stdout, &stderr)
	cmd.SetArgs([]string{"list"})
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("list: err=%v stderr=%s", err, stderr.String())
	}

	out := stdout.String()
	header, _, _ := strings.Cut(out, "\n")
	if got := strings.Fields(header); !slices.Equal(got, []string{"ID", "SOURCE", "DESCRIPTION", "URL"}) {
		t.Errorf("list header = %q, want ID SOURCE DESCRIPTION URL", got)
	}
	if !strings.Contains(out, "embedded") {
		t.Errorf("list output missing embedded\nstdout:\n%s", out)
	}
	// At least one well-known embedded plugin should appear under "embedded".
	if !strings.Contains(out, "go") || !strings.Contains(out, "uv") {
		t.Errorf("expected go / uv plugins in list output, got:\n%s", out)
	}
}

//nolint:paralleltest // t.Setenv on HOME forbids t.Parallel.
func TestPluginList_UserOverlayShowsAsUserSource(t *testing.T) {
	home := withIsolatedHome(t)
	// Drop a user overlay for "uv" so it should now report source=user.
	dir := filepath.Join(home, ".cocoon", "plugins", "uv")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.toml"), []byte(`[metadata]
name = "uv (custom)"
description = "user overlay"

[install]
requires_root = false

[version]
version_capable = false
`), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	var stdout, stderr bytes.Buffer
	cmd := plugincli.NewCommand(&stdout, &stderr)
	cmd.SetArgs([]string{"list", "--source", "user"})
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("list: err=%v stderr=%s", err, stderr.String())
	}

	out := stdout.String()
	if !strings.Contains(out, "uv") {
		t.Errorf("uv missing from --source=user list\n%s", out)
	}
	if strings.Contains(out, "embedded") {
		t.Errorf("--source=user should hide embedded rows, got:\n%s", out)
	}
}

// TestPluginList_OneLinePerPlugin pins that each plugin takes one line of five
// columns, whatever control characters its plugin.toml puts in a cell.
func TestPluginList_OneLinePerPlugin(t *testing.T) {
	const (
		desc = `"Notes"`
		url  = `"https://example.com/n"`
	)
	for _, tc := range []struct {
		name, desc, url   string // TOML values
		wantDesc, wantURL string
	}{
		{"newline", `"one\ntwo"`, url, "one two", "https://example.com/n"},
		{"CRLF and indent", `"one\r\n  two"`, url, "one two", "https://example.com/n"},
		{"multi-line string", "\"\"\"\n\n  one\ntwo\n\"\"\"", url, "one two", "https://example.com/n"},
		{"tab", `"one\ttwo"`, url, "one two", "https://example.com/n"},
		{"form feed", `"one\ftwo"`, url, "one two", "https://example.com/n"},
		{"vertical tab", `"one\u000btwo"`, url, "one two", "https://example.com/n"},
		{"escape", `"one\u001b[31mtwo"`, url, "one [31mtwo", "https://example.com/n"},
		{"line separator", `"one\u2028two"`, url, "one two", "https://example.com/n"},
		{"url newline", desc, `"https://example.com/n\nm"`, "Notes", "https://example.com/n m"},
		{"url tab", desc, `"https://example.com/n\tm"`, "Notes", "https://example.com/n m"},
		{"spaces inside are kept", `"one  two"`, url, "one  two", "https://example.com/n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := withIsolatedHome(t)
			t.Chdir(t.TempDir())
			dir := filepath.Join(home, ".cocoon", "plugins", "notes")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			body := "[metadata]\nname = \"Notes\"\ndescription = " + tc.desc + "\nurl = " + tc.url + "\n"
			if err := os.WriteFile(filepath.Join(dir, "plugin.toml"), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}

			out, err := runPluginCmd(t, "list", "--source", "user")
			if err != nil {
				t.Fatalf("list: %v\n%s", err, out)
			}
			pad := strings.Repeat(" ", max(len(tc.wantDesc), len("DESCRIPTION"))-len(tc.wantDesc))
			want := "notes  user    " + tc.wantDesc + pad + "  " + tc.wantURL
			_, row, _ := strings.Cut(out, "\n")
			if row != want+"\n" {
				t.Errorf("list = %q, want the header and %q", out, want)
			}
		})
	}
}
