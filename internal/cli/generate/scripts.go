package generatecli

import (
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/fsx"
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
			case fsx.Is(err, fsx.KindMissing):
			case err != nil:
				return dirErr(dir, fsx.OpMkdir, err)
			case !info.IsDir():
				return clihelpers.FailureErr("err_generate_script_dir", dir)
			}
		}
	}
	return nil
}

// staleScripts returns the plugin scripts under outDir that cocoon wrote and
// arts does not have, which removeStaleScripts deletes. It only reads: it
// follows no symlink and passes over every file without cocoon's marker.
func staleScripts(arts []Artifact, outDir string) ([]string, error) {
	keep := map[string]bool{}
	for _, a := range arts {
		keep[filepath.Join(outDir, a.Rel)] = true
	}
	root := filepath.Join(outDir, generate.PluginScriptsDir)
	info, err := os.Lstat(root)
	if fsx.Is(err, fsx.KindMissing) || (err == nil && !info.IsDir()) {
		return nil, nil
	}
	if err != nil {
		return nil, dirErr(root, fsx.OpRead, err)
	}
	plugins, err := os.ReadDir(root)
	if err != nil {
		return nil, dirErr(root, fsx.OpRead, err)
	}
	var stale []string
	for _, p := range plugins {
		if !p.IsDir() {
			continue
		}
		found, err := staleIn(filepath.Join(root, p.Name()), keep)
		if err != nil {
			return nil, err
		}
		stale = append(stale, found...)
	}
	return stale, nil
}

func staleIn(dir string, keep map[string]bool) ([]string, error) {
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, dirErr(dir, fsx.OpRead, err)
	}
	var stale []string
	for _, f := range files {
		target := filepath.Join(dir, f.Name())
		if keep[target] || !f.Type().IsRegular() || !isScriptName(f.Name()) {
			continue
		}
		body, err := fsx.ReadFile(target)
		if err != nil {
			return nil, clihelpers.TargetErr(err, fsx.RoleGenerated, GenCommand)
		}
		if dockerfile.IsGeneratedScript(string(body)) {
			stale = append(stale, target)
		}
	}
	return stale, nil
}

// removeStaleScripts deletes the scripts staleScripts finds, with the
// directories that leaves empty, and returns the paths it deleted.
func removeStaleScripts(arts []Artifact, outDir string) ([]string, error) {
	stale, err := staleScripts(arts, outDir)
	if err != nil || len(stale) == 0 {
		return nil, err
	}
	var removed []string
	for _, target := range stale {
		if err := os.Remove(target); err != nil {
			return removed, clihelpers.TargetErr(fsx.Classify(target, fsx.OpRemove, err), fsx.RoleGenerated, GenCommand)
		}
		removed = append(removed, target)
	}
	// staleScripts lists each plugin directory's scripts together, so a change
	// of directory ends the previous one.
	for i, target := range removed {
		if i+1 == len(removed) || filepath.Dir(removed[i+1]) != filepath.Dir(target) {
			if err := removeIfEmpty(filepath.Dir(target)); err != nil {
				return removed, err
			}
		}
	}
	return removed, removeIfEmpty(filepath.Join(outDir, generate.PluginScriptsDir))
}

func isScriptName(name string) bool {
	return name == "install_user.sh" || (strings.HasPrefix(name, "install.") && strings.HasSuffix(name, ".sh"))
}

func removeIfEmpty(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return dirErr(dir, fsx.OpRead, err)
	}
	if len(entries) > 0 {
		return nil
	}
	if err := os.Remove(dir); err != nil {
		return dirErr(dir, fsx.OpRemove, err)
	}
	return nil
}

// dirErr is the failure for err from op on dir, a directory under the output
// directory that cocoon reads, makes or removes.
func dirErr(dir string, op fsx.Op, err error) error {
	return clihelpers.TargetErr(fsx.Classify(dir, op, err), fsx.RoleOutputDir, GenCommand)
}

// checkStaleRemovals fails where removeStaleScripts could not remove a stale
// script, or a plugin directory it empties: the directory above it must let
// your user write to it.
func checkStaleRemovals(arts []Artifact, outDir string) error {
	stale, err := staleScripts(arts, outDir)
	if err != nil {
		return err
	}
	gone := map[string]int{}
	for _, s := range stale {
		err := fsx.CheckWrite(s, fsx.Target{Want: fsx.WantFile, There: fsx.ThereRemove, Missing: fsx.MissingSkip})
		if err != nil {
			return clihelpers.TargetErr(err, fsx.RoleGenerated, GenCommand)
		}
		gone[filepath.Dir(s)]++
	}
	for _, a := range arts {
		delete(gone, filepath.Dir(filepath.Join(outDir, a.Rel)))
	}
	for _, dir := range slices.Sorted(maps.Keys(gone)) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return dirErr(dir, fsx.OpRead, err)
		}
		if len(entries) != gone[dir] {
			continue
		}
		err = fsx.CheckWrite(dir, fsx.Target{Want: fsx.WantDir, There: fsx.ThereRemove, Missing: fsx.MissingSkip})
		if err != nil {
			return clihelpers.TargetErr(err, fsx.RoleOutputDir, GenCommand)
		}
	}
	return nil
}
