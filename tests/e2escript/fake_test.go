package e2escript_test

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
)

// forkMu keeps the parallel tests from forking while a fake shell is open
// for writing: the child inherits the write fd until its exec, and running
// the fake meanwhile fails with "text file busy". Start returns only after
// the child's exec, so holding the read lock across Start is enough.
var forkMu sync.RWMutex

// writeFake writes an executable fake command at path.
func writeFake(t *testing.T, path, body string) {
	t.Helper()
	forkMu.Lock()
	defer forkMu.Unlock()
	if err := os.WriteFile(path, []byte(body), 0o700); err != nil { //nolint:gosec // test fake must be executable
		t.Fatal(err)
	}
}

// writeTree writes files (slash-separated paths relative to the root) under a
// new temp dir and returns it.
func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// runCommand runs cmd with its fork under forkMu and returns its exit code, its
// stdout and its stderr.
func runCommand(t *testing.T, cmd *exec.Cmd) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	forkMu.RLock()
	err := cmd.Start()
	forkMu.RUnlock()
	if err == nil {
		err = cmd.Wait()
	}
	if exit := (*exec.ExitError)(nil); err != nil && !errors.As(err, &exit) {
		t.Fatalf("run %s: %v", cmd, err)
	}
	return cmd.ProcessState.ExitCode(), stdout.String(), stderr.String()
}

// combinedOutput is cmd.CombinedOutput with the fork under forkMu.
func combinedOutput(cmd *exec.Cmd) ([]byte, error) {
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	forkMu.RLock()
	err := cmd.Start()
	forkMu.RUnlock()
	if err != nil {
		return nil, err
	}
	err = cmd.Wait()
	return out.Bytes(), err
}
