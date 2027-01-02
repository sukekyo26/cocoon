package plugincli_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	plugincli "github.com/sukekyo26/cocoon/internal/cli/plugin"
)

// TestPluginAdd_NoLongerRegistered locks in the removal of the
// `cocoon plugin add` subcommand: the parent command must surface
// it as an unknown subcommand (ErrUsage) instead of silently
// accepting it. The name is deliberate — "no longer registered"
// signals "used to exist, has been removed", so a future reader
// does not assume `add` is supported behaviour.
//
//nolint:paralleltest // t.Setenv on HOME forbids t.Parallel.
func TestPluginAdd_NoLongerRegistered(t *testing.T) {
	withIsolatedHome(t)
	var stdout, stderr bytes.Buffer
	cmd := plugincli.NewCommand(&stdout, &stderr)
	cmd.SetArgs([]string{"add", "uv"})
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	err := cmd.Execute()
	if err == nil {
		t.Fatalf("plugin add should be unknown after removal; stdout=%s", stdout.String())
	}
	if !errors.Is(err, clihelpers.ErrUsage) {
		t.Errorf("expected ErrUsage, got %v", err)
	}
	if !strings.Contains(err.Error(), "unknown subcommand") {
		t.Errorf("expected unknown-subcommand path, got %v", err)
	}
}

// TestPluginRemove_NoLongerRegistered locks in the removal of the
// `cocoon plugin remove` subcommand. Same shape as the add test
// above; the name mirrors it. The args intentionally omit the old
// `--scope` flag so cobra reaches the unknown-subcommand path
// (clihelpers.NoArgs on the parent) instead of failing earlier on an
// unrecognised flag at the parent `plugin` level.
//
//nolint:paralleltest // t.Setenv on HOME forbids t.Parallel.
func TestPluginRemove_NoLongerRegistered(t *testing.T) {
	withIsolatedHome(t)
	var stdout, stderr bytes.Buffer
	cmd := plugincli.NewCommand(&stdout, &stderr)
	cmd.SetArgs([]string{"remove", "uv"})
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	err := cmd.Execute()
	if err == nil {
		t.Fatalf("plugin remove should be unknown after removal; stdout=%s", stdout.String())
	}
	if !errors.Is(err, clihelpers.ErrUsage) {
		t.Errorf("expected ErrUsage, got %v", err)
	}
	if !strings.Contains(err.Error(), "unknown subcommand") {
		t.Errorf("expected unknown-subcommand path, got %v", err)
	}
}

//nolint:paralleltest // t.Setenv on HOME forbids t.Parallel.
func TestPluginShow_PrintsResolvedManifest(t *testing.T) {
	withIsolatedHome(t)
	var stdout, stderr bytes.Buffer
	cmd := plugincli.NewCommand(&stdout, &stderr)
	cmd.SetArgs([]string{"show", "uv"})
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("show: err=%v stderr=%s", err, stderr.String())
	}
	out := stdout.String()
	for _, w := range []string{"id:           uv", "source:       embedded", "path:         /home/${USERNAME}/.local/bin"} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in:\n%s", w, out)
		}
	}
	if strings.Contains(out, "default:") {
		t.Errorf("show prints a default: row:\n%s", out)
	}
}

// TestPluginShow_Options pins the options: block: every setting
// [plugins.options] takes with its default, sorted, a list as an array, and no
// block for a plugin that takes none.
//
//nolint:paralleltest // t.Setenv on HOME forbids t.Parallel.
func TestPluginShow_Options(t *testing.T) {
	const custom = `[metadata]
name = "Mine"
description = "x"

[install]
requires_root = false

[install.extra_versions]
two = { env = "MINE_TWO", default = "a  b", list = true }
one = { env = "MINE_ONE", default = "1.0" }

[version]
version_capable = `
	for _, tc := range []struct {
		name, id, toml string
		want           string
	}{
		{"built-in", "android-sdk", "", "options:\n  api_level=35\n  build_tools=35.0.0\n  extra_packages=[]\n"},
		{"list with a default", "mine", custom + "true\n", "options:\n  one=1.0\n  two=[\"a\", \"b\"]\n"},
		{"not version_capable", "mine", custom + "false\n", ""},
		{"no settings", "uv", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := withIsolatedHome(t)
			if tc.toml != "" {
				dir := filepath.Join(home, ".cocoon", "plugins", tc.id)
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "plugin.toml"), []byte(tc.toml), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			out, err := runPluginCmd(t, "show", tc.id)
			if err != nil {
				t.Fatalf("show: %v\n%s", err, out)
			}
			got := ""
			if i := strings.Index(out, "options:"); i >= 0 {
				got = out[i:]
			}
			if got != tc.want {
				t.Errorf("options block = %q, want %q\n--- output ---\n%s", got, tc.want, out)
			}
		})
	}
}

//nolint:paralleltest // t.Setenv on HOME forbids t.Parallel.
func TestPluginPin_PrintsConstraintLine(t *testing.T) {
	withIsolatedHome(t)
	var stdout, stderr bytes.Buffer
	cmd := plugincli.NewCommand(&stdout, &stderr)
	cmd.SetArgs([]string{"pin", "uv", "0.5.7"})
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("pin: err=%v stderr=%s", err, stderr.String())
	}
	out := stdout.String()
	for _, w := range []string{
		"[plugins].enable",
		`"uv=0.5.7"`,
	} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in:\n%s", w, out)
		}
	}
}

// errDiskFull is what a write to fullWriter returns.
var errDiskFull = errors.New("no space left on device")

// fullWriter stands in for a stdout on a full disk.
type fullWriter struct{}

func (fullWriter) Write([]byte) (int, error) { return 0, errDiskFull }

// TestPluginResults_FailWhenStdoutFails: a command whose result does not reach
// stdout fails, so a script does not go on with an empty result.
//
//nolint:paralleltest // t.Setenv on HOME forbids t.Parallel.
func TestPluginResults_FailWhenStdoutFails(t *testing.T) {
	for _, args := range [][]string{
		{"list"},
		{"show", "uv"},
		{"show", "android-sdk"},
		{"pin", "go", "1.23.4"},
		{"pin", "aws-cli", "2.15.0", "--method", "archive"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			withIsolatedHome(t)
			cmd := plugincli.NewCommand(fullWriter{}, &bytes.Buffer{})
			cmd.SetArgs(args)
			if err := cmd.Execute(); !errors.Is(err, errDiskFull) {
				t.Errorf("err = %v, want the write error", err)
			}
		})
	}
}
