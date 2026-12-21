//nolint:testpackage // exercises the cobra wiring of interactive `cocoon init` end-to-end.
package initcli

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
)

// The interactive `cocoon init` E2E forces huh's accessible (line-based)
// mode with TERM=dumb, then drives it by swapping os.Stdin / os.Stdout.
// promptForMissing runs a sequence of independent single-field huh.Forms;
// in accessible mode each field is answered from stdin a line at a time.
// huh's built-in fields (Input/Select/MultiSelect/Confirm) wrap stdin in a
// bufio.Scanner that over-reads past their own line, so only the custom
// selectOrInputField (which reads with fmt.Fscanln, line-precise) is safe
// to drive across a multi-line script — every built-in-backed field is
// pre-filled by a flag instead.

// setTermDumb forces huh.NewForm down its accessible path so the prompts
// read stdin line-by-line instead of opening a tty. It stands in for the
// terminal the accessible prompts need on stdin, which the scripted pipe is not.
func setTermDumb(t *testing.T) {
	t.Helper()
	t.Setenv("TERM", "dumb")
	orig := ensurePromptable
	ensurePromptable = func(string) error { return nil }
	t.Cleanup(func() { ensurePromptable = orig })
}

// TestRunInit_NoTerminalStops pins that cocoon init without --yes and without
// a terminal stops before its first prompt with a usage error naming the
// flags to pass, and writes no cocoon.toml.
func TestRunInit_NoTerminalStops(t *testing.T) {
	pinEnglish(t)
	work := t.TempDir()
	t.Chdir(work)
	orig := ensurePromptable
	ensurePromptable = func(key string) error { return clihelpers.UsageErr(key) }
	t.Cleanup(func() { ensurePromptable = orig })

	cmd := NewCommand(io.Discard, io.Discard)
	cmd.SetArgs([]string{"--service-name", "app"})
	err := cmd.Execute()
	if !errors.Is(err, clihelpers.ErrUsage) {
		t.Fatalf("cocoon init err = %v, want ErrUsage", err)
	}
	if !strings.Contains(err.Error(), "Run cocoon init with --yes, --service-name and --username") {
		t.Errorf("error should name the flags to pass: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(work, "cocoon.toml")); !errors.Is(statErr, fs.ErrNotExist) {
		t.Errorf("cocoon.toml should not be written: stat err = %v", statErr)
	}
}

// withScriptedStdin points os.Stdin at a pipe preloaded with script and
// restores it via t.Cleanup. The write end is closed after the script so a
// read past the last line observes io.EOF. script must fit the OS pipe
// buffer (~64 KiB); the scripts here are a few bytes. os.Stdin is process-
// global, so callers must not run in parallel.
func withScriptedStdin(t *testing.T, script string) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	if _, err := io.WriteString(w, script); err != nil {
		t.Fatalf("write scripted stdin: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close scripted stdin: %v", err)
	}
	orig := os.Stdin
	os.Stdin = r
	t.Cleanup(func() {
		os.Stdin = orig
		_ = r.Close()
	})
}

// captureStdout redirects os.Stdout to a pipe and returns a read func that
// restores os.Stdout and yields everything written to it — huh's accessible
// prompts land on os.Stdout. os.Stdout is process-global, so callers must
// not run in parallel.
func captureStdout(t *testing.T) func() string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	orig := os.Stdout
	os.Stdout = w
	type result struct {
		text string
		err  error
	}
	done := make(chan result, 1)
	go func() {
		var buf bytes.Buffer
		_, copyErr := io.Copy(&buf, r)
		done <- result{text: buf.String(), err: copyErr}
	}()
	// Safety net: restore os.Stdout and unblock the copier even if the read
	// func is never reached (an earlier t.Fatal). A second Close is a no-op.
	t.Cleanup(func() {
		os.Stdout = orig
		_ = w.Close()
	})
	return func() string {
		os.Stdout = orig
		_ = w.Close()
		res := <-done
		_ = r.Close()
		if res.err != nil {
			t.Errorf("capture stdout: drain pipe: %v", res.err)
		}
		return res.text
	}
}

// baseInteractiveArgs flags every built-in-backed field so the only prompts
// that fire interactively are the two selectOrInputField pickers: the image
// version, then the `go` plugin version. --ports must be non-empty or
// PortsSet stays false and the ports huh.Input would prompt. `go` declares a
// single [install.methods] entry, so its method picker is auto-skipped.
var baseInteractiveArgs = []string{
	"--service-name", "e2eapp", "--username", "dev",
	"--image", "ubuntu", "--shell", "bash", "--mount-root", ".",
	"--dir", "workspace",
	"--devcontainer=false", "--certificates=false", "--sudo", "nopasswd",
	"--ports", "3000", "--apt-categories", "text-editors",
	"--alias-bundles", "git", "--plugins", "go",
}

// TestRunInit_InteractiveSelectOrInput drives `cocoon init` through its
// interactive path end-to-end: runInit -> collectAnswers -> promptForMissing
// -> runSingleFieldForm -> huh accessible -> selectOrInputField.RunAccessible
// -> renderWorkspaceToml -> os.WriteFile. The image-version prompt comes
// first, the `go` plugin-version prompt second.
func TestRunInit_InteractiveSelectOrInput(t *testing.T) {
	// The version is pinned inline in the enable array: an unpinned `go` (the
	// user kept LATEST, or stdin EOF'd) is the bare element `"go"`, while a
	// pinned one is `"go=<version>"`. Assertions anchor on the exact enable-
	// array block (`enable = [\n    "go"...`) rather than the bare `"go="`
	// substring, which also appears in the [plugins] help comment example.
	cases := []struct {
		name            string
		script          string
		wantContains    []string
		wantNotContains []string
		wantStdout      []string
	}{
		{
			// "2" -> SupportedImageVersions["ubuntu"][1] = "24.04";
			// "1" -> go-version suggestion 1 = LATEST -> go left unpinned.
			name:   "pick_by_number",
			script: "2\n1\n",
			wantContains: []string{
				`image_version = "24.04"`,
				"[plugins]\nenable = [\n    \"go\",\n]",
			},
			wantStdout: []string{
				"Image version",
				"go version",
				"https://github.com/golang/go",
				"Choose by number or type a tag:",
			},
		},
		{
			// Both answers are >2 chars, so tryIndex rejects them as
			// indices and they take the free-text path. Keep them >2
			// chars: a bare "1" would resolve to a suggestion, not a pin.
			name:   "type_free_text",
			script: "24.04-patched\n1.23.4\n",
			wantContains: []string{
				`image_version = "24.04-patched"`,
				"[plugins]\nenable = [\n    \"go=1.23.4\",\n]",
			},
			wantNotContains: []string{"\n    \"go\",\n"},
			wantStdout:      nil,
		},
		{
			// "bad/tag" has a slash -> rxImageVersionInput rejects it,
			// RunAccessible prints the format error and re-prompts;
			// "1" then keeps go on LATEST (unpinned).
			name:   "invalid_then_valid",
			script: "bad/tag\n24.04\n1\n",
			wantContains: []string{
				`image_version = "24.04"`,
				"[plugins]\nenable = [\n    \"go\",\n]",
			},
			wantNotContains: []string{`image_version = "bad/tag"`},
			wantStdout:      []string{"must be a plain Docker tag"},
		},
		{
			// A blank first line -> fmt.Fscanln returns n=0 with a
			// non-EOF error -> "empty input not accepted" + re-prompt.
			name:   "empty_then_valid",
			script: "\n26.04\n1\n",
			wantContains: []string{
				`image_version = "26.04"`,
				"[plugins]\nenable = [\n    \"go\",\n]",
			},
			wantStdout: []string{"empty input not accepted"},
		},
		{
			// Only the image-version answer is scripted; stdin EOFs
			// before the go-version field reads. selectOrInputField
			// returns a wrapped io.EOF, but huh.Form.runAccessible
			// discards every field error and returns nil — so Execute()
			// still succeeds and `go` simply stays unpinned. This pins
			// the observable degradation; the EOF error contract itself
			// is asserted in field_select_or_input_test.go.
			name:   "graceful_eof",
			script: "24.04\n",
			wantContains: []string{
				`image_version = "24.04"`,
				"[plugins]\nenable = [\n    \"go\",\n]",
			},
			wantStdout: nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pinEnglish(t)
			setTermDumb(t)
			work := t.TempDir()
			t.Chdir(work)
			withScriptedStdin(t, tc.script)
			readStdout := captureStdout(t)

			cmd := NewCommand(io.Discard, io.Discard)
			cmd.SetArgs(baseInteractiveArgs)
			err := cmd.Execute()
			out := readStdout()
			if err != nil {
				t.Fatalf("cocoon init (interactive): %v\n--- prompts ---\n%s", err, out)
			}

			target := filepath.Join(work, "cocoon.toml")
			info, statErr := os.Stat(target)
			if statErr != nil {
				t.Fatalf("stat cocoon.toml: %v", statErr)
			}
			if perm := info.Mode().Perm(); perm != 0o644 {
				t.Errorf("cocoon.toml mode = %#o, want 0644", perm)
			}
			body, readErr := os.ReadFile(target)
			if readErr != nil {
				t.Fatalf("read cocoon.toml: %v", readErr)
			}
			got := string(body)
			for _, want := range tc.wantContains {
				if !strings.Contains(got, want) {
					t.Errorf("cocoon.toml missing %q\n--- got ---\n%s", want, got)
				}
			}
			for _, notWant := range tc.wantNotContains {
				if strings.Contains(got, notWant) {
					t.Errorf("cocoon.toml unexpectedly contains %q\n--- got ---\n%s", notWant, got)
				}
			}
			for _, want := range tc.wantStdout {
				if !strings.Contains(out, want) {
					t.Errorf("accessible prompts missing %q\n--- prompts ---\n%s", want, out)
				}
			}
		})
	}
}

// TestRunInit_InteractiveTypedTogglesSkipPrompts pins the prompt path without
// --yes: a typed --devcontainer / --certificates / --image-path-fix, false
// included, is written as typed and its confirm prompt is not asked.
func TestRunInit_InteractiveTypedTogglesSkipPrompts(t *testing.T) {
	for _, suffix := range []string{"", "=true", "=false"} {
		t.Run("toggles"+suffix, func(t *testing.T) {
			pinEnglish(t)
			setTermDumb(t)
			work := t.TempDir()
			t.Chdir(work)
			// "1" keeps the go plugin on LATEST; it is the only prompt left.
			withScriptedStdin(t, "1\n")
			readStdout := captureStdout(t)

			cmd := NewCommand(io.Discard, io.Discard)
			cmd.SetArgs([]string{
				"--service-name", "e2eapp", "--username", "dev",
				"--image", "node", "--image-version", "22-bookworm-slim",
				"--shell", "bash", "--mount-root", ".", "--dir", "workspace",
				"--sudo", "nopasswd", "--ports", "3000", "--apt-categories", "text-editors",
				"--alias-bundles", "git", "--plugins", "go",
				"--devcontainer" + suffix, "--certificates" + suffix, "--image-path-fix" + suffix,
			})
			err := cmd.Execute()
			out := readStdout()
			if err != nil {
				t.Fatalf("cocoon init (interactive): %v\n--- prompts ---\n%s", err, out)
			}
			for _, prompt := range []string{
				"Generate .devcontainer/devcontainer.json",
				"Bake user TLS certificates",
				"Auto-configure user-local install prefix",
			} {
				if strings.Contains(out, prompt) {
					t.Errorf("typed flag should skip the prompt %q\n--- prompts ---\n%s", prompt, out)
				}
			}
			body, readErr := os.ReadFile(filepath.Join(work, "cocoon.toml"))
			if readErr != nil {
				t.Fatalf("read cocoon.toml: %v", readErr)
			}
			on := suffix != "=false"
			for needle, want := range map[string]bool{
				"\ndevcontainer = true\n":           on,
				"\ndevcontainer = false\n":          !on,
				"\n[certificates]\nenable = true\n": on,
				"source = \".cocoon/skel/npmrc\"":   on,
			} {
				if got := strings.Contains(string(body), needle); got != want {
					t.Errorf("%q present = %v, want %v\n--- got ---\n%s", needle, got, want, body)
				}
			}
		})
	}
}
