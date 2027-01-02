// Package codeworkspace writes the VS Code .code-workspace files of
// `cocoon gen workspace`: the body of a new one (New), and an edit of the
// folders of one that is there (Parse, File.Edit).
package codeworkspace

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// Errors of Resolve, for errors.Is.
var (
	// ErrUserHome is a path of the form "~user": only the home of the current
	// user is expanded, and VS Code does not expand it.
	ErrUserHome = errors.New(`a "~user" path is not supported`)
	// ErrEmptyPath is a folder without a path.
	ErrEmptyPath = errors.New("empty folder path")
	// ErrNotUTF8 is a path that JSON cannot hold.
	ErrNotUTF8 = errors.New("the path is not valid UTF-8")
	// ErrNoFolders is a new file without a folder, which VS Code refuses.
	ErrNoFolders = errors.New("no folders")
)

// Entry is one item of "folders" as the file writes it: a folder by its Path,
// relative to the directory of the file, or by its URI. Name may be empty.
type Entry struct {
	Name string `json:"name,omitempty"`
	Path string `json:"path,omitempty"`
	URI  string `json:"uri,omitempty"`
}

// Location is the absolute path e opens when its file is in dir, an absolute
// path, and false for a URI. "~" and "${…}" are plain characters here.
func (e Entry) Location(dir string) (string, bool) {
	switch {
	case e.Path == "" && e.URI != "":
		return "", false
	case filepath.IsAbs(e.Path):
		return filepath.Clean(e.Path), true
	}
	return filepath.Join(dir, e.Path), true
}

// Resolve returns the entry for the folder at path, in a file written to
// outputDir. "~" is home, and a relative path starts at projectDir; all three
// directories are absolute. An empty name becomes the last element of the path.
func Resolve(path, name, projectDir, outputDir, home string) (Entry, error) {
	abs, err := expand(path, projectDir, home)
	if err != nil {
		return Entry{}, err
	}
	rel, err := filepath.Rel(outputDir, abs)
	if err != nil {
		return Entry{}, fmt.Errorf("relative path of %s: %w", abs, err)
	}
	if !utf8.ValidString(rel) || !utf8.ValidString(name) {
		return Entry{}, fmt.Errorf("%w: %q", ErrNotUTF8, abs)
	}
	if name == "" {
		name = BaseName(abs)
	}
	return Entry{Name: name, Path: filepath.ToSlash(rel), URI: ""}, nil
}

// BaseName is the last element of the absolute path abs, and "workspace" for
// the root directory, which has none.
func BaseName(abs string) string {
	if name := filepath.Base(abs); name != "/" {
		return name
	}
	return "workspace"
}

func expand(path, projectDir, home string) (string, error) {
	switch {
	case path == "":
		return "", ErrEmptyPath
	case path == "~":
		return filepath.Clean(home), nil
	case strings.HasPrefix(path, "~/"):
		return filepath.Join(home, path[2:]), nil
	case strings.HasPrefix(path, "~"):
		return "", fmt.Errorf("%w: %q", ErrUserHome, path)
	case filepath.IsAbs(path):
		return filepath.Clean(path), nil
	}
	return filepath.Join(projectDir, path), nil
}

// New returns the body of a new file with entries, indented by 2 spaces and
// ending in one newline. Without entries it returns ErrNoFolders.
func New(entries []Entry) ([]byte, error) {
	if len(entries) == 0 {
		return nil, ErrNoFolders
	}
	body, err := render(map[string][]Entry{foldersKey: entries}, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(body, '\n'), nil
}

// render is v as indented JSON, without a newline at the end and with "&",
// "<" and ">" as they are.
func render(v any, prefix, indent string) ([]byte, error) {
	var raw, out bytes.Buffer
	enc := json.NewEncoder(&raw)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, fmt.Errorf("encode: %w", err)
	}
	if err := json.Indent(&out, bytes.TrimRight(raw.Bytes(), "\n"), prefix, indent); err != nil {
		return nil, fmt.Errorf("indent: %w", err)
	}
	return out.Bytes(), nil
}
