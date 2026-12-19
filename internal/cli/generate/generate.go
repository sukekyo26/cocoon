// Package generatecli implements the in-process generation pipeline used by
// the `cocoon gen` command. It loads the config file + the enabled plugin
// TOMLs once and produces the generated artifacts (Dockerfile, the plugin
// install scripts it mounts, docker-compose.yml, devcontainer.json when
// enabled, docker-entrypoint.sh, manage.sh, .env) under .devcontainer/. Callers are responsible for atomic
// placement.
package generatecli

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/fsx"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/generate/compose"
	"github.com/sukekyo26/cocoon/internal/generate/devcontainerjson"
	"github.com/sukekyo26/cocoon/internal/generate/dockerfile"
	"github.com/sukekyo26/cocoon/internal/generate/envfile"
	"github.com/sukekyo26/cocoon/internal/plugin"
	"github.com/sukekyo26/cocoon/internal/warn"
)

// Artifact is one generated file. A zero Mode falls back to 0o644.
type Artifact struct {
	Rel  string
	Body string
	Mode fs.FileMode
}

// LoadContext returns a WorkspaceContext ready for BuildArtifacts after
// running plugin conflict checks. pluginsPathHint labels plugin.toml errors;
// pass "" when the source has no on-disk anchor. An enabled plugin no layer
// resolves is a config error on wsPath. Non-fatal diagnostics are collected
// into sink for the caller to drain and localize.
func LoadContext(
	wsPath string,
	pluginsFS fs.FS,
	pluginsPathHint string,
	sink *warn.Sink,
) (*generate.WorkspaceContext, error) {
	ws, err := config.LoadWorkspace(wsPath)
	if err != nil {
		return nil, clihelpers.FailureWrap(err, "")
	}
	plugins, err := plugin.LoadEnabledFromFS(pluginsFS, ws.Plugins.Enable, wsPath, pluginsPathHint)
	if err != nil {
		return nil, clihelpers.FailureWrap(err, "")
	}
	if cerr := plugin.CheckConflicts(plugins); cerr != nil {
		return nil, clihelpers.FailureWrap(cerr, "")
	}
	if serr := plugin.CheckSettings(ws.Plugins, plugins, wsPath); serr != nil {
		return nil, clihelpers.FailureWrap(serr, "")
	}
	// Lock is left nil here so callers that overwrite cocoon.lock (e.g.
	// `cocoon lock`) are not blocked by a malformed existing lock; `cocoon gen`
	// loads + attaches it via loadGenContext.
	ctx := &generate.WorkspaceContext{
		WS:              ws,
		PluginsFS:       pluginsFS,
		ProjectDir:      config.ProjectRoot(wsPath),
		ConfigPath:      wsPath,
		BuildContextDir: config.ProjectRoot(wsPath),
		Plugins:         plugins,
		Lock:            nil,
		Warnings:        sink,
	}
	if verr := compose.CheckMounts(ctx); verr != nil {
		return nil, clihelpers.FailureWrap(verr, "")
	}
	return ctx, nil
}

// LoadWorkspaceContext assembles the layered plugin FS (embedded < user <
// project) for the workspace at wsPath and loads it via LoadContext, so
// `cocoon gen` and `cocoon lock` resolve plugins identically. The returned
// context has a nil Lock; callers that consume cocoon.lock attach it.
func LoadWorkspaceContext(wsPath string) (*generate.WorkspaceContext, error) {
	embedded, err := plugin.CatalogFS()
	if err != nil {
		return nil, clihelpers.FailureWrap(err, "")
	}
	userDir, err := plugin.UserPluginsDir()
	if err != nil {
		return nil, clihelpers.FailureWrap(err, "")
	}
	layered, err := plugin.NewLayeredFS(embedded, userDir, plugin.ProjectPluginsDir(wsPath))
	if err != nil {
		return nil, clihelpers.FailureWrap(err, "")
	}
	// Record "plugin overridden by <source>" notices into the same sink the
	// loader fills, so DrainWarnings surfaces them.
	sink := warn.New()
	layered.LogOverrides(sink)
	return LoadContext(wsPath, layered, "", sink)
}

// BuildArtifacts produces the in-memory list of generated files
// (the plugin install scripts, docker-compose.yml, Dockerfile,
// devcontainer.json when enabled, docker-entrypoint.sh, manage.sh, .env) for
// the given loaded WorkspaceContext.
func BuildArtifacts(ctx *generate.WorkspaceContext) ([]Artifact, error) {
	body, err := compose.Generate(ctx, compose.Options{Plugins: ctx.Plugins, Warnings: ctx.Warnings})
	if err != nil {
		// Each generator already prefixes its error with the artifact name
		// ("compose: …", "dockerfile: …", …), so wrap with an empty key to
		// render the cause verbatim; an i18n key here would double the prefix
		// (defensive-coding §3).
		return nil, clihelpers.FailureWrap(err, "")
	}
	composeArt := Artifact{Rel: ".devcontainer/docker-compose.yml", Body: body, Mode: 0}

	body, scripts, err := dockerfile.Generate(ctx, dockerfile.Options{
		WorkspaceRoot: ctx.ProjectDir,
		RepoDir:       "",
		Plugins:       ctx.Plugins,
		Warnings:      ctx.Warnings,
	})
	if err != nil {
		return nil, clihelpers.FailureWrap(err, "")
	}
	arts := make([]Artifact, 0, len(scripts)+6)
	// First, so that a gen that stops midway leaves no Dockerfile naming a
	// script that is not there.
	for _, s := range scripts {
		arts = append(arts, Artifact{Rel: generate.PluginScriptsDir + "/" + s.Path, Body: s.Body, Mode: 0})
	}
	arts = append(arts, composeArt, Artifact{Rel: ".devcontainer/Dockerfile", Body: body, Mode: 0})

	if ctx.WS.Workspace.DevContainerOrDefault() {
		body, err = devcontainerjson.Generate(ctx)
		if err != nil {
			return nil, clihelpers.FailureWrap(err, "")
		}
		arts = append(arts, Artifact{Rel: ".devcontainer/devcontainer.json", Body: body, Mode: 0})
	}

	arts = append(arts, Artifact{
		Rel:  ".devcontainer/docker-entrypoint.sh",
		Body: dockerfile.EntrypointScript(),
		Mode: 0o755,
	})

	arts = append(arts, Artifact{
		Rel:  ".devcontainer/manage.sh",
		Body: generate.ManageScript(),
		Mode: 0o755,
	})

	envBody, err := envfile.Generate(ctx)
	if errors.Is(err, envfile.ErrEmptyProjectName) {
		return nil, clihelpers.FailureErr("err_gen_project_name_empty", filepath.Base(ctx.ProjectDir), ctx.ProjectDir)
	}
	if err != nil {
		return nil, clihelpers.FailureWrap(err, "")
	}
	arts = append(arts, Artifact{Rel: ".devcontainer/.env", Body: envBody, Mode: 0o600})
	// NB: in password sudo mode .devcontainer/.gitignore is NOT a generated
	// artifact — WriteArtifacts overwrites artifacts, which would clobber a
	// user-managed .gitignore. `cocoon gen` upserts the .env.local ignore line
	// host-side instead (ensureSudoGitignore), preserving existing rules.
	return arts, nil
}

// DiffKind is how a file under outDir differs from what WriteArtifacts would
// leave there.
type DiffKind int

const (
	// DiffChanged is a file whose content differs.
	DiffChanged DiffKind = iota + 1
	// DiffMissing is a file that is not there.
	DiffMissing
	// DiffMode is a file whose owner execute bit differs, the one permission
	// git records.
	DiffMode
	// DiffNotRegular is a symlink or other non-regular file, not a directory,
	// where a file is written.
	DiffNotRegular
	// DiffStale is a plugin script cocoon wrote that WriteArtifacts deletes.
	DiffStale
)

// Difference is a path under outDir that WriteArtifacts would change.
type Difference struct {
	Path string
	Kind DiffKind
}

// CheckArtifacts compares arts with what is under outDir and returns what
// WriteArtifacts would change, in the order it writes, then the scripts it
// deletes. It writes nothing and follows no symlink at an artifact's path. It
// fails as WriteArtifacts does, with the same error, where WriteArtifacts
// cannot write arts or others (checkTargets). others are compared with nothing.
func CheckArtifacts(arts []Artifact, outDir string, others ...string) ([]Difference, error) {
	if err := checkTargets(arts, outDir, others); err != nil {
		return nil, err
	}
	var diffs []Difference
	for _, a := range arts {
		target := filepath.Join(outDir, a.Rel)
		kind, err := checkArtifact(a, target)
		if err != nil {
			return nil, err
		}
		if kind != 0 {
			diffs = append(diffs, Difference{Path: target, Kind: kind})
		}
	}
	stale, err := staleScripts(arts, outDir)
	if err != nil {
		return nil, err
	}
	for _, p := range stale {
		diffs = append(diffs, Difference{Path: p, Kind: DiffStale})
	}
	return diffs, nil
}

// checkArtifact returns how target differs from a, or 0 when it does not.
func checkArtifact(a Artifact, target string) (DiffKind, error) {
	info, err := os.Lstat(target)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return DiffMissing, nil
	case err != nil:
		return 0, clihelpers.FailureWrap(err, "")
	case !info.Mode().IsRegular():
		return DiffNotRegular, nil
	}
	body, err := os.ReadFile(target)
	if err != nil {
		return 0, clihelpers.FailureWrap(err, "")
	}
	if string(body) != a.Body {
		return DiffChanged, nil
	}
	// git writes a file with 0666 or 0777 masked by the umask, so only the
	// owner execute bit is the same on every checkout.
	if info.Mode().Perm()&0o100 != artifactMode(a)&0o100 {
		return DiffMode, nil
	}
	return 0, nil
}

func artifactMode(a Artifact) fs.FileMode {
	if a.Mode == 0 {
		return 0o644
	}
	return a.Mode
}

// WriteArtifacts atomically lays the artifact set down under outDir, then
// deletes the plugin scripts cocoon wrote before that are not in arts, and
// returns their paths. Each artifact uses its own Mode (defaulting to 0o644
// when unset). others are the paths, relative to outDir, of the other files
// the caller writes there after arts; they are checked as arts are, and not
// written. It writes nothing when checkTargets fails.
func WriteArtifacts(arts []Artifact, outDir string, others ...string) (removed []string, err error) {
	if err := checkTargets(arts, outDir, others); err != nil {
		return nil, err
	}
	for _, a := range arts {
		target := filepath.Join(outDir, a.Rel)
		if mkErr := os.MkdirAll(filepath.Dir(target), 0o755); mkErr != nil {
			return nil, clihelpers.FailureWrap(mkErr, "err_generate_mkdir", target)
		}
		if wErr := fsx.AtomicWriteFile(target, []byte(a.Body), artifactMode(a)); wErr != nil {
			return nil, clihelpers.FailureWrap(wErr, "err_generate_write", target)
		}
	}
	return removeStaleScripts(arts, outDir)
}

// checkTargets fails where arts or others cannot be written: a directory at
// one's path, or something other than a directory (a file, or a symlink to one
// or to nothing) at outDir or at a directory they go into above the plugin
// scripts directory. checkScriptDirs checks that directory and those below it.
// Directories above are checked first, as the later checks cannot lstat a path
// under a file. others are checked through a symlink: the caller reads and
// appends to them where they are, while an artifact's rename replaces the
// symlink itself.
func checkTargets(arts []Artifact, outDir string, others []string) error {
	rels := make([]string, 0, len(arts)+len(others))
	for _, a := range arts {
		rels = append(rels, a.Rel)
	}
	rels = append(rels, others...)
	for _, rel := range rels {
		if err := checkParentDirs(outDir, rel); err != nil {
			return err
		}
	}
	if err := checkScriptDirs(arts, outDir); err != nil {
		return err
	}
	for _, a := range arts {
		if err := checkTarget(filepath.Join(outDir, a.Rel), os.Lstat); err != nil {
			return err
		}
	}
	for _, rel := range others {
		if err := checkTarget(filepath.Join(outDir, rel), os.Stat); err != nil {
			return err
		}
	}
	return nil
}

// checkTarget fails when stat finds a directory at target. A missing target is
// fine: it is written.
func checkTarget(target string, stat func(string) (fs.FileInfo, error)) error {
	info, err := stat(target)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return clihelpers.FailureWrap(err, "")
	case info.IsDir():
		// Neither a rename nor an append can put a file over a directory.
		return clihelpers.FailureErr("err_generate_artifact_dir", target)
	}
	return nil
}

// checkParentDirs checks outDir and the directories from it down to the one
// rel goes into, stopping at the first missing one and at the plugin scripts
// directory. Unlike checkScriptDirs it follows a symlink: gen writes only
// files of fixed names there and deletes nothing.
func checkParentDirs(outDir, rel string) error {
	dirs := []string{outDir}
	if d := path.Dir(rel); d != "." {
		parts := strings.Split(d, "/")
		for i := range parts {
			if strings.Join(parts[:i+1], "/") == generate.PluginScriptsDir {
				break
			}
			dirs = append(dirs, filepath.Join(outDir, filepath.FromSlash(strings.Join(parts[:i+1], "/"))))
		}
	}
	for _, dir := range dirs {
		if _, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
			return nil
		} else if err != nil {
			return clihelpers.FailureWrap(err, "")
		}
		info, err := os.Stat(dir)
		switch {
		case err == nil && info.IsDir():
		case err == nil, errors.Is(err, fs.ErrNotExist):
			return clihelpers.FailureErr("err_generate_not_dir", dir)
		default:
			return clihelpers.FailureWrap(err, "")
		}
	}
	return nil
}
