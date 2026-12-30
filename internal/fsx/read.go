package fsx

import (
	"io"
	"os"
	"syscall"
)

// Open opens path to read with the error a *PathError. Only a regular file or
// a directory opens: anything else (a FIFO, a device, a socket) is
// KindNotRegular, so a reader never waits on a FIFO with no writer.
func Open(path string) (*os.File, error) {
	//nolint:gosec // to read the path the caller names is what it is for
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, Classify(path, OpRead, err)
	}
	info, err := f.Stat()
	if err != nil {
		closeRead(f)
		return nil, Classify(path, OpRead, err)
	}
	if !info.Mode().IsRegular() && !info.IsDir() {
		closeRead(f)
		return nil, notRegular(path)
	}
	return f, nil
}

// ReadFile reads the regular file at path with the error a *PathError: a
// directory is KindIsDir, and anything else not a regular file KindNotRegular.
func ReadFile(path string) ([]byte, error) {
	f, err := Open(path)
	if err != nil {
		return nil, err
	}
	defer closeRead(f)
	b, err := io.ReadAll(f)
	if err != nil {
		return nil, Classify(path, OpRead, err)
	}
	return b, nil
}

// closeRead drops the error: f was only read, so closing it loses nothing.
func closeRead(f *os.File) {
	_ = f.Close() //nolint:errcheck // see above
}

func notRegular(path string) *PathError {
	return &PathError{
		Path: path, At: path, Link: "", Kind: KindNotRegular, Op: OpRead, Err: nil,
		Role: "", FlagPath: "", Flag: "", Entry: false, Command: "", NoRerun: false,
	}
}
