package sudopass

import (
	"os"
	"path/filepath"
	"strings"
)

// maxLinks ends the walk of a symlink loop, as the kernel's limit does.
const maxLinks = 40

// VisibleThrough reports whether a bind mount of source shows the container
// the password file at path, or a symlink on the way to it: code in the
// container could then replace the file or point the link elsewhere. Both are
// absolute; neither has to exist.
func VisibleThrough(source, path string) bool {
	steps := trail(source)
	source = steps[len(steps)-1]
	info, err := os.Stat(source)
	for _, p := range trail(path) {
		for {
			if p == source {
				return true
			}
			// The same file by another name: a hard link, or another letter case.
			if other, otherErr := os.Stat(p); err == nil && otherErr == nil && os.SameFile(info, other) {
				return true
			}
			parent := filepath.Dir(p)
			if parent == p {
				break
			}
			p = parent
		}
	}
	return false
}

// trail returns path as it reads after each symlink in it is followed, the
// first one first: path itself, …, the path with no symlink left.
func trail(path string) []string {
	path = filepath.Clean(path)
	out := []string{path}
	for range maxLinks {
		next, ok := followFirstLink(path)
		if !ok {
			break
		}
		path = next
		out = append(out, path)
	}
	return out
}

func followFirstLink(path string) (string, bool) {
	const sep = string(filepath.Separator)
	at := sep
	parts := strings.Split(strings.TrimPrefix(path, sep), sep)
	for i, part := range parts {
		dir := at
		at = filepath.Join(at, part)
		to, err := os.Readlink(at)
		if err != nil {
			continue
		}
		if !filepath.IsAbs(to) {
			to = filepath.Join(dir, to)
		}
		return filepath.Join(append([]string{to}, parts[i+1:]...)...), true
	}
	return "", false
}
