package fsx_test

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/sukekyo26/cocoon/internal/fsx"
)

// mkfifoT makes a named pipe at p.
func mkfifoT(t *testing.T, p string) {
	t.Helper()
	if err := syscall.Mkfifo(p, 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
}

// within runs f and fails the test when it does not return in time: a read
// that waits on a named pipe never does.
func within(t *testing.T, f func() error) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- f() }()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("did not return: it waits on the named pipe")
		return nil
	}
}

func wantKind(t *testing.T, err error, kind fsx.Kind, at string) {
	t.Helper()
	var pe *fsx.PathError
	if !errors.As(err, &pe) || pe.Kind != kind || pe.At != at {
		t.Fatalf("err = %#v, want %v at %s", err, kind, at)
	}
}

// TestOpen_NotRegular pins that Open and ReadFile refuse what is neither a
// regular file nor a directory without waiting: a named pipe with nothing
// writing to it, one something writes to (its content is not read), and a
// device.
func TestOpen_NotRegular(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	idle := filepath.Join(dir, "idle")
	mkfifoT(t, idle)
	fed := filepath.Join(dir, "fed")
	mkfifoT(t, fed)
	go func() {
		w, err := os.OpenFile(fed, os.O_WRONLY, 0)
		if err != nil {
			return
		}
		defer w.Close()
		if _, err := w.WriteString("[workspace]\n"); err != nil {
			return
		}
	}()
	for _, p := range []string{idle, fed, os.DevNull} {
		err := within(t, func() error {
			f, openErr := fsx.Open(p)
			if openErr == nil {
				_ = f.Close()
			}
			return openErr
		})
		wantKind(t, err, fsx.KindNotRegular, p)
		err = within(t, func() error {
			_, readErr := fsx.ReadFile(p)
			return readErr
		})
		wantKind(t, err, fsx.KindNotRegular, p)
	}
}

// TestReadFile_Shapes pins that ReadFile returns a regular file as it is (empty,
// one line, no trailing newline, blank lines at the end), that Open opens a
// directory, and that ReadFile names a directory as one.
func TestReadFile_Shapes(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, body := range []string{"", "one\n", "no newline", "a\n\n\n"} {
		p := filepath.Join(dir, "f")
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := fsx.ReadFile(p)
		if err != nil || string(got) != body {
			t.Errorf("ReadFile = %q, %v, want %q", got, err, body)
		}
	}
	f, err := fsx.Open(dir)
	if err != nil {
		t.Fatalf("Open(dir) = %v", err)
	}
	_ = f.Close()
	_, err = fsx.ReadFile(dir)
	wantKind(t, err, fsx.KindIsDir, dir)
}
