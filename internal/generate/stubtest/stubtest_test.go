package stubtest_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/sukekyo26/cocoon/internal/generate/stubtest"
)

//nolint:paralleltest // t.Setenv
func TestExec_WrapperDoesNotReturnToStub(t *testing.T) {
	// The space and the quote pin that PATH and the path are quoted.
	root := filepath.Join(t.TempDir(), "it's a dir")
	wrapDir, realDir, stubDir := filepath.Join(root, "wrap"), filepath.Join(root, "real"), filepath.Join(root, "stub")
	wrapper := filepath.Join(wrapDir, "tool")
	write := func(dir, body string) {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "tool"), []byte("#!/bin/sh\n"+body), 0o700); err != nil { //nolint:gosec // test stub must be executable
			t.Fatal(err)
		}
	}
	// The wrapper runs the first tool on PATH outside its own directory.
	write(wrapDir, `own=${0%/*}
IFS=:
for d in $PATH; do
  [ "$d" = "$own" ] || [ ! -x "$d/tool" ] || exec "$d/tool" "$@"
done
exit 127
`)
	write(realDir, "printf 'real %s' \"$*\"\n")
	t.Setenv("PATH", wrapDir+":"+realDir)
	write(stubDir, stubtest.Exec(wrapper)+" \"$@\"\n")

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(stubDir, "tool"), "a b") //nolint:gosec // test-owned temp path
	cmd.Env = []string{"PATH=" + stubDir}
	out, err := cmd.CombinedOutput()
	if err != nil || string(out) != "real a b" {
		t.Fatalf("out = %q, err = %v (ctx: %v), want the real tool to run once", out, err, ctx.Err())
	}
}

//nolint:paralleltest // stubtest.Write refuses parallel tests
func TestWrite_ExecutableWithGivenBody(t *testing.T) {
	dir := t.TempDir()
	stubs := map[string]string{"one": "#!/bin/sh\necho 1\n", "two": "#!/bin/sh\nexit 2"}
	stubtest.Write(t, dir, stubs)
	for name, want := range stubs {
		path := filepath.Join(dir, name)
		got, err := os.ReadFile(path) //nolint:gosec // test-owned temp path
		if err != nil || string(got) != want {
			t.Errorf("%s = %q, err = %v, want %q", name, got, err, want)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o700 {
			t.Errorf("%s mode = %v, want 0700", name, info.Mode().Perm())
		}
	}
}

//nolint:tparallel // the subtest is serial so that only its parent is parallel
func TestWrite_PanicsInParallelTest(t *testing.T) {
	t.Parallel()
	assertPanics := func(t *testing.T) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Error("Write did not panic")
			}
		}()
		stubtest.Write(t, t.TempDir(), map[string]string{"tool": "#!/bin/sh\n"})
	}
	assertPanics(t)
	t.Run("parent is parallel", func(t *testing.T) { //nolint:paralleltest // the parent alone must be enough
		assertPanics(t)
	})
}
