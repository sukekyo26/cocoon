package fsx

import "os"

// Open is os.Open with the error a *PathError.
func Open(path string) (*os.File, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, Classify(path, OpRead, err)
	}
	return f, nil
}

// ReadFile is os.ReadFile with the error a *PathError: a directory is
// KindIsDir.
func ReadFile(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, Classify(path, OpRead, err)
	}
	return b, nil
}
