package fsx

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

// TargetError is why a file or a directory cannot be put at a path: a
// directory at Path where a file goes, or, with NotDir, something other than a
// directory at Path where a directory is needed.
type TargetError struct {
	Path   string
	NotDir bool
}

func (e *TargetError) Error() string {
	if e.NotDir {
		return e.Path + ": not a directory"
	}
	return e.Path + ": is a directory"
}

// CheckFileTarget returns a *TargetError when a file cannot be written at
// path: a directory there (through a symlink too when follow), or something
// other than a directory at the nearest path above it that exists. A missing
// path is fine.
func CheckFileTarget(path string, follow bool) error {
	stat := os.Lstat
	if follow {
		stat = os.Stat
	}
	info, err := stat(path)
	switch {
	case err == nil && info.IsDir():
		return &TargetError{Path: path, NotDir: false}
	case err == nil:
		return nil
	case !missing(err):
		return fmt.Errorf("fsx: %w", err)
	}
	return checkAbove(path)
}

// CheckDirTarget returns a *TargetError when path, or the nearest path above
// it that exists, is not a directory. A symlink is followed.
func CheckDirTarget(path string) error {
	info, err := os.Stat(path)
	switch {
	case err == nil && info.IsDir():
		return nil
	case err == nil:
		return &TargetError{Path: path, NotDir: true}
	case !missing(err):
		return fmt.Errorf("fsx: %w", err)
	}
	if _, lerr := os.Lstat(path); lerr == nil {
		// A dangling symlink: MkdirAll cannot make a directory through it.
		return &TargetError{Path: path, NotDir: true}
	}
	return checkAbove(path)
}

// checkAbove fails when the nearest path above path that exists is not a
// directory, following a symlink there.
func checkAbove(path string) error {
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		_, err := os.Lstat(dir)
		if missing(err) {
			if dir == filepath.Dir(dir) {
				return nil
			}
			continue
		}
		if err != nil {
			return fmt.Errorf("fsx: %w", err)
		}
		info, err := os.Stat(dir)
		switch {
		case err == nil && info.IsDir():
			return nil
		case err == nil, errors.Is(err, fs.ErrNotExist):
			return &TargetError{Path: dir, NotDir: true}
		default:
			return fmt.Errorf("fsx: %w", err)
		}
	}
}

// missing reports whether err says nothing is at the path: ENOTDIR is what
// lstat returns under a file.
func missing(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}
