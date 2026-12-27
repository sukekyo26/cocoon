package installer_test

import (
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

const mockToken = "ghs_dummy_test_token" //nolint:gosec // mock token for test assertion only

// retryEnv is the environment of one run against srv: testdata/bin/sleep stands
// in for the pauses and writes them to sleeps, and tmp is the run's TMPDIR.
func retryEnv(t *testing.T, srv *mockServer) (env map[string]string, dst, tmp, sleeps string) {
	t.Helper()
	bin, err := filepath.Abs(filepath.Join("testdata", "bin"))
	if err != nil {
		t.Fatal(err)
	}
	dst, tmp = t.TempDir(), t.TempDir()
	sleeps = filepath.Join(t.TempDir(), "sleeps")
	return map[string]string{
		"PATH":                   bin + string(os.PathListSeparator) + os.Getenv("PATH"),
		"TMPDIR":                 tmp,
		"FAKE_SLEEP_LOG":         sleeps,
		"COCOON_REPO":            mockRepo,
		"COCOON_API_BASE":        srv.baseURL(),
		"COCOON_RELEASE_BASE":    srv.baseURL(),
		"COCOON_API_TOKEN":       mockToken,
		"COCOON_INSTALL_DIR":     dst,
		"COCOON_INSTALL_TIMEOUT": "60",
		"CURL_CA_BUNDLE":         srv.caBundle,
	}, dst, tmp, sleeps
}

func assertEmptyDir(t *testing.T, dir string) {
	t.Helper()
	left, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Errorf("install.sh left %v in TMPDIR", left)
	}
}

func TestInstallSh_Fetch(t *testing.T) {
	t.Parallel()
	const pinned = "0.2.0"
	tests := []struct {
		name           string
		release        mockRelease
		version        string
		timeout        string
		api, dl, sums  int32
		pauses         string
		installs       bool
		says, saysNots []string
	}{
		{name: "408 once", release: mockRelease{failCode: http.StatusRequestTimeout, failures: 1}, api: 2, dl: 2, sums: 2, pauses: "1 1 1", installs: true},
		{name: "429 once", release: mockRelease{failCode: http.StatusTooManyRequests, failures: 1}, api: 2, dl: 2, sums: 2, pauses: "1 1 1", installs: true},
		{name: "500 once", release: mockRelease{failCode: http.StatusInternalServerError, failures: 1}, api: 2, dl: 2, sums: 2, pauses: "1 1 1", installs: true},
		{name: "502 once", release: mockRelease{failCode: http.StatusBadGateway, failures: 1}, api: 2, dl: 2, sums: 2, pauses: "1 1 1", installs: true},
		{
			name: "503 once", release: mockRelease{failCode: http.StatusServiceUnavailable, failures: 1},
			api: 2, dl: 2, sums: 2, pauses: "1 1 1", installs: true, says: []string{"SHA256SUMS answered 503; trying again in 1 s"},
		},
		{name: "504 three times", release: mockRelease{failCode: http.StatusGatewayTimeout, failures: 3}, version: pinned, dl: 4, sums: 4, pauses: "1 2 4 1 2 4", installs: true},
		{
			name: "503 for good, the API", release: mockRelease{failCode: http.StatusServiceUnavailable, failures: 99}, api: 4, pauses: "1 2 4",
			says: []string{"/releases/latest still answers 503 after 4 tries", "set COCOON_VERSION to a version, which skips the API"},
		},
		{
			name: "429 for good, the API", release: mockRelease{failCode: http.StatusTooManyRequests, failures: 99}, api: 4, pauses: "1 2 4",
			says: []string{"/releases/latest still answers 429 after 4 tries", "rate limit", "set COCOON_VERSION to a version, which skips the API"},
		},
		{
			name: "503 for good, the binary", release: mockRelease{failCode: http.StatusServiceUnavailable, failures: 99}, version: pinned, dl: 4, pauses: "1 2 4",
			says: []string{"still answers 503 after 4 tries; GitHub may be having trouble, try again later", "download failed: "},
		},
		{
			name: "404", release: mockRelease{failCode: http.StatusNotFound, failures: 99}, version: pinned, dl: 1,
			says: []string{"download failed: "}, saysNots: []string{"trying again", "COCOON_INSTALL_TIMEOUT"},
		},
		{
			name: "cut short", release: mockRelease{cut: true}, version: pinned, dl: 1,
			says: []string{"curl: (18)", "download failed: "}, saysNots: []string{"trying again"},
		},
		{
			name: "403 from the API", release: mockRelease{failCode: http.StatusForbidden, failures: 99}, api: 1,
			says: []string{"rate limit", "set COCOON_VERSION"}, saysNots: []string{"trying again"},
		},
		{
			name: "silence", release: mockRelease{stall: true}, timeout: "1", api: 1,
			says: []string{"check your network and proxy", "COCOON_INSTALL_TIMEOUT sets how many seconds", "(now 1)"}, saysNots: []string{"trying again", "rate limit"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			srv := newMockServer(t, tt.release)
			env, dst, tmp, sleeps := retryEnv(t, srv)
			env["COCOON_VERSION"] = tt.version
			if tt.timeout != "" {
				env["COCOON_INSTALL_TIMEOUT"] = tt.timeout
			}

			stderr, exit := runInstallSh(t, env)

			if (exit == 0) != tt.installs {
				t.Errorf("exit=%d, want installed=%v; stderr=%q", exit, tt.installs, stderr)
			}
			if _, err := os.Stat(filepath.Join(dst, "cocoon")); (err == nil) != tt.installs {
				t.Errorf("stat cocoon: %v, want installed=%v", err, tt.installs)
			}
			api, dl, sums := atomic.LoadInt32(srv.apiHits), atomic.LoadInt32(srv.dlHits), atomic.LoadInt32(srv.sumsHits)
			if api != tt.api || dl != tt.dl || sums != tt.sums {
				t.Errorf("hits api=%d dl=%d sums=%d, want %d/%d/%d", api, dl, sums, tt.api, tt.dl, tt.sums)
			}
			paused, err := os.ReadFile(sleeps)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
			if got := strings.Join(strings.Fields(string(paused)), " "); got != tt.pauses {
				t.Errorf("pauses %q, want %q", got, tt.pauses)
			}
			if tt.api > 0 && srv.LastAPIAuth() != "Bearer "+mockToken {
				t.Errorf("the last API request carried Authorization %q", srv.LastAPIAuth())
			}
			if n := atomic.LoadInt32(srv.dlAuths); n != 0 {
				t.Errorf("%d downloads carried the API token", n)
			}
			for _, s := range tt.says {
				if !strings.Contains(stderr, s) {
					t.Errorf("stderr does not say %q: %q", s, stderr)
				}
			}
			for _, s := range append(tt.saysNots, mockToken) {
				if strings.Contains(stderr, s) {
					t.Errorf("stderr says %q: %q", s, stderr)
				}
			}
			assertEmptyDir(t, tmp)
		})
	}
}

func TestInstallSh_RefusesTimeout(t *testing.T) {
	t.Parallel()
	for _, v := range []string{"abc", "0", "08", "-5", "1.5", " 5", "100000", "5\n"} {
		t.Run(v, func(t *testing.T) {
			t.Parallel()
			srv := newMockServer(t, mockRelease{})
			env, _, _, _ := retryEnv(t, srv)
			env["COCOON_INSTALL_TIMEOUT"] = v
			stderr, exit := runInstallSh(t, env)
			if exit == 0 || !strings.Contains(stderr, "COCOON_INSTALL_TIMEOUT must be a number of seconds from 1 to 99999") {
				t.Errorf("exit=%d, stderr=%q", exit, stderr)
			}
			if hits := atomic.LoadInt32(srv.apiHits); hits != 0 {
				t.Errorf("%d requests before the value was refused", hits)
			}
		})
	}
}

// TestInstallSh_Signal pins that a stopped install removes its temporary
// directory: dash does not run the EXIT trap when a signal ends it.
func TestInstallSh_Signal(t *testing.T) {
	t.Parallel()
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		t.Run(sig.String(), func(t *testing.T) {
			t.Parallel()
			srv := newMockServer(t, mockRelease{stall: true})
			env, _, tmp, _ := retryEnv(t, srv)
			cmd := exec.CommandContext(t.Context(), "sh", installShPath(t)) //nolint:gosec // installShPath is repo-internal, not user input
			cmd.Env = mergedEnv(env)
			cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			for deadline := time.Now().Add(20 * time.Second); atomic.LoadInt32(srv.apiHits) == 0; time.Sleep(10 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Error("no request in 20 s")
					break
				}
			}
			// The whole group, as Ctrl+C reaches it: curl too.
			if err := syscall.Kill(-cmd.Process.Pid, sig); err != nil {
				t.Error(err)
			}
			// Ended by the signal itself, so that what runs install.sh (a loop) sees it.
			_ = cmd.Wait() //nolint:errcheck // the state below says how it ended
			if ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); !ok || !ws.Signaled() || ws.Signal() != sig {
				t.Errorf("install.sh ended with %v, want %v", cmd.ProcessState, sig)
			}
			assertEmptyDir(t, tmp)
		})
	}
}
