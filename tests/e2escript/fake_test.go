package e2escript_test

import (
	"bytes"
	"os"
	"os/exec"
	"sync"
	"testing"
)

// forkMu keeps the parallel tests from forking while a fake shell is open
// for writing: the child inherits the write fd until its exec, and running
// the fake meanwhile fails with "text file busy". Start returns only after
// the child's exec, so holding the read lock across Start is enough.
var forkMu sync.RWMutex //nolint:gochecknoglobals // shared by the package's parallel tests

// writeFake writes an executable fake command at path.
func writeFake(t *testing.T, path, body string) {
	t.Helper()
	forkMu.Lock()
	defer forkMu.Unlock()
	if err := os.WriteFile(path, []byte(body), 0o700); err != nil { //nolint:gosec // test fake must be executable
		t.Fatal(err)
	}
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
