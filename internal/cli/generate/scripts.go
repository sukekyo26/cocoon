package generatecli

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/generate/dockerfile"
)

// IsPluginScript reports whether a is a plugin install script.
func (a Artifact) IsPluginScript() bool {
	return strings.HasPrefix(a.Rel, generate.PluginScriptsDir+"/")
}

// checkScriptDirs fails when a directory the plugin scripts of arts go into is
// a symlink or a file: a repository can carry a symlink that leads anywhere in
// the user's files, and MkdirAll would follow it.
func checkScriptDirs(arts []Artifact, outDir string) error {
	for _, a := range arts {
		if !a.IsPluginScript() {
			continue
		}
		for _, rel := range []string{generate.PluginScriptsDir, path.Dir(a.Rel)} {
			dir := filepath.Join(outDir, rel)
			info, err := os.Lstat(dir)
			switch {
			case errors.Is(err, fs.ErrNotExist):
			case err != nil:
				return clihelpers.FailureWrap(err, "")
			case !info.IsDir():
				return clihelpers.FailureErr("err_generate_script_dir", dir)
			}
		}
	}
	return nil
}

// removeStaleScripts deletes the plugin scripts under outDir that cocoon wrote
// and arts does not have, with the directories that leaves empty. It follows
// no symlink and keeps every file without cocoon's marker.
func removeStaleScripts(arts []Artifact, outDir string) ([]string, error) {
	keep := map[string]bool{}
	for _, a := range arts {
		keep[filepath.Join(outDir, a.Rel)] = true
	}
	root := filepath.Join(outDir, generate.PluginScriptsDir)
	info, err := os.Lstat(root)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && !info.IsDir()) {
		return nil, nil
	}
	if err != nil {
		return nil, clihelpers.FailureWrap(err, "")
	}
	plugins, err := os.ReadDir(root)
	if err != nil {
		return nil, clihelpers.FailureWrap(err, "")
	}
	var removed []string
	for _, p := range plugins {
		if !p.IsDir() {
			continue
		}
		dir := filepath.Join(root, p.Name())
		gone, err := removeStaleIn(dir, keep)
		removed = append(removed, gone...)
		if err != nil {
			return removed, err
		}
	}
	if len(removed) > 0 {
		return removed, removeIfEmpty(root)
	}
	return nil, nil
}

func removeStaleIn(dir string, keep map[string]bool) ([]string, error) {
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, clihelpers.FailureWrap(err, "")
	}
	var removed []string
	for _, f := range files {
		target := filepath.Join(dir, f.Name())
		if keep[target] || !f.Type().IsRegular() || !isScriptName(f.Name()) {
			continue
		}
		body, err := os.ReadFile(target)
		if err != nil {
			return removed, clihelpers.FailureWrap(err, "")
		}
		if !dockerfile.IsGeneratedScript(string(body)) {
			continue
		}
		if err := os.Remove(target); err != nil {
			return removed, clihelpers.FailureWrap(err, "")
		}
		removed = append(removed, target)
	}
	if len(removed) > 0 {
		return removed, removeIfEmpty(dir)
	}
	return nil, nil
}

func isScriptName(name string) bool {
	return name == "install_user.sh" || (strings.HasPrefix(name, "install.") && strings.HasSuffix(name, ".sh"))
}

func removeIfEmpty(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return clihelpers.FailureWrap(err, "")
	}
	if len(entries) > 0 {
		return nil
	}
	if err := os.Remove(dir); err != nil {
		return clihelpers.FailureWrap(err, "")
	}
	return nil
}
