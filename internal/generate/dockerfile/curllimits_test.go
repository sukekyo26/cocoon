package dockerfile //nolint:testpackage // exercises the unexported curl limit helpers directly.

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/generate/stubtest"
)

// TestCurlrcCopy_StopsSilentDownload runs the real curl with the .curlrc the
// stage holds, against a server that sends a part and then nothing: curl must
// end with 28 (timed out) and take every line of the file. Only the 60 seconds
// are shortened.
func TestCurlrcCopy_StopsSilentDownload(t *testing.T) {
	t.Parallel()
	const head, tail = "COPY --chmod=644 <<'COCOON_CURLRC_EOF' /.curlrc\n", "COCOON_CURLRC_EOF"
	body, ok := strings.CutPrefix(curlrcCopy(), head)
	if !ok || !strings.HasSuffix(body, "\n"+tail) {
		t.Fatalf("curlrcCopy = %q", curlrcCopy())
	}
	body = strings.TrimSuffix(body, tail)
	if want := "connect-timeout = 30\nspeed-limit = 1\nspeed-time = 60\n"; body != want {
		t.Fatalf(".curlrc = %q, want %q", body, want)
	}
	curlHome := t.TempDir()
	short := strings.Replace(body, "speed-time = 60", "speed-time = 1", 1)
	if err := os.WriteFile(filepath.Join(curlHome, ".curlrc"), []byte(short), 0o600); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1000")
		if _, err := w.Write([]byte("part")); err != nil {
			t.Error(err)
		}
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Error(err)
		}
		<-r.Context().Done()
	}))
	t.Cleanup(srv.Close)

	// --max-time ends the test with the same 28 but another message when the
	// limits do not work.
	cmd := exec.CommandContext(t.Context(), "curl", "-fsSL", "--max-time", "30", srv.URL) //nolint:gosec // the test's own server
	cmd.Env = append(os.Environ(), "CURL_HOME="+curlHome, "no_proxy=127.0.0.1")
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 28 || !strings.Contains(string(out), "Operation too slow") {
		t.Errorf("curl = %v, want exit 28 for being too slow\n%s", err, out)
	}
	if strings.Contains(strings.ToLower(string(out)), "warning") {
		t.Errorf("curl does not take the whole .curlrc:\n%s", out)
	}
}

// TestCurlHomeEnv_KeepsUsersConfig pins that cocoon's .curlrc is used only when
// the user has none of their own.
func TestCurlHomeEnv_KeepsUsersConfig(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ file, want string }{
		"none":          {"", "/run/cocoon-curl"},
		"home_curlrc":   {".curlrc", ""},
		"config_curlrc": {".config/curlrc", ""},
		"other_file":    {".config/curlrc.bak", "/run/cocoon-curl"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			if tc.file != "" {
				target := filepath.Join(home, tc.file)
				if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(target, nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			cmd := exec.CommandContext(t.Context(), "sh", "-c", curlHomeEnv+` sh -c 'printf %s "$CURL_HOME"'`)
			cmd.Env = append(os.Environ(), "HOME="+home)
			got, err := cmd.CombinedOutput()
			if err != nil || string(got) != tc.want {
				t.Errorf("CURL_HOME = %q, %v, want %q", got, err, tc.want)
			}
		})
	}
}

// TestBuildAptThirdParty_KeyDownloadFails pins that a key cut short stops the
// RUN instead of ending up in the keyring, and that a good one leaves no
// temporary file.
//
//nolint:paralleltest // stubtest.Write refuses parallel tests
func TestBuildAptThirdParty_KeyDownloadFails(t *testing.T) {
	for name, tc := range map[string]struct {
		curlExit string
		wantExit int
	}{"cut_short": {"28", 28}, "good": {"0", 0}} {
		t.Run(name, func(t *testing.T) {
			root, bin := t.TempDir(), t.TempDir()
			stubtest.Write(t, bin, map[string]string{
				"apt-get": "#!/bin/sh\n",
				// Writes to -o, or to stdout without one, then ends as told.
				"curl": "#!/bin/sh\necho \"$*\" >>\"$ARGS\"\nout=/dev/stdout\n" +
					"while [ $# -gt 0 ]; do [ \"$1\" = -o ] && out=$2; shift; done\n" +
					"echo part-of-key >\"$out\"\nexit " + tc.curlExit + "\n",
				"gpg": "#!/bin/sh\ncat \"$4\" >\"$3\"\n",
			})
			for _, dir := range []string{"etc/apt/sources.list.d", "tmp"} {
				if err := os.MkdirAll(filepath.Join(root, dir), 0o750); err != nil {
					t.Fatal(err)
				}
			}
			_, run, ok := strings.Cut(buildAptThirdParty(aptSourceCtx()), "apt-get update")
			if !ok {
				t.Fatal("no apt-get update in the block")
			}
			run = strings.NewReplacer("/etc/apt", root+"/etc/apt", "/tmp/", root+"/tmp/").Replace("apt-get update" + run)
			args := filepath.Join(root, "args")
			cmd := exec.CommandContext(t.Context(), "sh", "-c", run)
			cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "ARGS="+args)
			out, err := cmd.CombinedOutput()
			var exit *exec.ExitError
			if err != nil && !errors.As(err, &exit) {
				t.Fatal(err)
			}
			if got := cmd.ProcessState.ExitCode(); got != tc.wantExit {
				t.Fatalf("exit = %d, want %d\n%s", got, tc.wantExit, out)
			}
			_, keyErr := os.Stat(filepath.Join(root, "etc/apt/keyrings/example.gpg"))
			if hasKey := keyErr == nil; hasKey != (tc.wantExit == 0) {
				t.Errorf("keyring written = %v after exit %d", hasKey, tc.wantExit)
			}
			if tc.wantExit == 0 {
				if _, tmpErr := os.Stat(filepath.Join(root, "tmp/cocoon-apt-key")); !errors.Is(tmpErr, os.ErrNotExist) {
					t.Errorf("temporary key left behind: %v", tmpErr)
				}
			}
			got, err := os.ReadFile(args)
			if err != nil || !strings.Contains(string(got), curlLimitFlags()) {
				t.Errorf("curl args = %q, %v, want %q in them", got, err, curlLimitFlags())
			}
		})
	}
}

func aptSourceCtx() *generate.WorkspaceContext {
	return &generate.WorkspaceContext{WS: &config.Workspace{Apt: &config.AptSpec{Sources: []config.AptSource{{
		Name: "example", Suite: "stable", Components: []string{"main"},
		URL: "https://apt.example.invalid/", KeyURL: "https://apt.example.invalid/key.asc",
	}}}}}
}
