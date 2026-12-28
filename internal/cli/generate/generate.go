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
	"path/filepath"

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
// checking the plugin settings. pluginsPathHint labels plugin.toml errors;
// pass "" when the source has no on-disk anchor. An enabled plugin no layer
// resolves is a config error on wsPath. Non-fatal diagnostics are collected
// into sink for the caller to drain and localize; when pluginsFS is a
// *plugin.LayeredFS they start with the enabled plugins it overrides.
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
	if l, ok := pluginsFS.(*plugin.LayeredFS); ok {
		l.LogOverrides(sink, ws.Plugins.Enable)
	}
	image, _ := config.FindImage(ws.Container.Image) // LoadWorkspace refused an unsupported one
	if serr := plugin.CheckSettings(ws.Plugins, plugins, image, wsPath); serr != nil {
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
		SharedImageRef:  "",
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
	return LoadContext(wsPath, layered, "", warn.New())
}

// BuildArtifacts produces the in-memory list of generated files
// (the plugin install scripts, docker-compose.yml, docker-compose.build.yml
// with a shared image, Dockerfile, devcontainer.json when enabled,
// docker-entrypoint.sh, manage.sh, .env) for the given loaded WorkspaceContext,
// whose SharedImageRef it sets.
func BuildArtifacts(ctx *generate.WorkspaceContext) ([]Artifact, error) {
	// The Dockerfile first: the tag of a shared image, which the compose file
	// names, is made from it. Its warnings still come after the compose ones.
	dockerWarnings := warn.New()
	dockerBody, scripts, err := dockerfile.Generate(ctx, dockerfile.Options{
		WorkspaceRoot: ctx.ProjectDir,
		RepoDir:       "",
		Plugins:       ctx.Plugins,
		Warnings:      dockerWarnings,
	})
	if err != nil {
		return nil, clihelpers.FailureWrap(err, "")
	}
	ctx.SharedImageRef, err = compose.SharedImageRef(ctx, imageFiles(dockerBody, scripts))
	if err != nil {
		return nil, clihelpers.FailureWrap(err, "")
	}

	body, err := compose.Generate(ctx, compose.Options{Plugins: ctx.Plugins, Warnings: ctx.Warnings})
	if err != nil {
		// Each generator already prefixes its error with the artifact name
		// ("compose: …", "dockerfile: …", …), so wrap with an empty key to
		// render the cause verbatim; an i18n key here would double the prefix
		// (defensive-coding §3).
		return nil, clihelpers.FailureWrap(err, "")
	}
	ctx.Warnings.Append(dockerWarnings)
	composeArt := Artifact{Rel: ".devcontainer/docker-compose.yml", Body: body, Mode: 0}

	arts := make([]Artifact, 0, len(scripts)+7)
	// First, so that a gen that stops midway leaves no Dockerfile naming a
	// script that is not there.
	for _, s := range scripts {
		arts = append(arts, Artifact{Rel: generate.PluginScriptsDir + "/" + s.Path, Body: s.Body, Mode: 0})
	}
	arts = append(arts, composeArt)
	if ctx.SharedImageEnabled() {
		body, err = compose.GenerateBuild(ctx)
		if err != nil {
			return nil, clihelpers.FailureWrap(err, "")
		}
		arts = append(arts, Artifact{Rel: buildComposeRel, Body: body, Mode: 0})
	}
	arts = append(arts, Artifact{Rel: ".devcontainer/Dockerfile", Body: dockerBody, Mode: 0})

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

// buildComposeRel is written only with [container].shared_image, and deleted
// when that is gone.
const buildComposeRel = ".devcontainer/docker-compose.build.yml"

// imageFiles returns the generated files the image is built from.
func imageFiles(dockerBody string, scripts []dockerfile.Script) []compose.BuildInput {
	files := make([]compose.BuildInput, 0, 2+len(scripts))
	files = append(files,
		compose.BuildInput{Name: "Dockerfile", Body: dockerBody},
		compose.BuildInput{Name: "docker-entrypoint.sh", Body: dockerfile.EntrypointScript()})
	for _, s := range scripts {
		files = append(files, compose.BuildInput{Name: s.Path, Body: s.Body})
	}
	return files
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
	// DiffStale is a plugin script or a docker-compose.build.yml cocoon wrote
	// that WriteArtifacts deletes.
	DiffStale
)

// Difference is a path under outDir that WriteArtifacts would change.
type Difference struct {
	Path string
	Kind DiffKind
}

// CheckArtifacts compares arts with what is under outDir and returns what
// WriteArtifacts would change, in the order it writes, then the files it
// deletes. It writes nothing and follows no symlink at an artifact's path. It
// fails with CheckTargets' error where a path is not of the shape
// WriteArtifacts needs, but does not ask whether your user may write there.
// others are compared with nothing.
func CheckArtifacts(arts []Artifact, outDir string, others ...string) ([]Difference, error) {
	if err := checkTargetsWith(arts, outDir, others, fsx.Check); err != nil {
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
	stale, err := staleFiles(arts, outDir)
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
	case fsx.Is(err, fsx.KindMissing):
		return DiffMissing, nil
	case err != nil:
		return 0, clihelpers.TargetErr(fsx.Classify(target, fsx.OpRead, err), fsx.RoleGenerated, GenCommand)
	case !info.Mode().IsRegular():
		return DiffNotRegular, nil
	}
	body, err := fsx.ReadFile(target)
	if err != nil {
		return 0, clihelpers.TargetErr(err, fsx.RoleGenerated, GenCommand)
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
// deletes the plugin scripts and the docker-compose.build.yml cocoon wrote
// before that are not in arts, and returns their paths. Each artifact uses its own Mode (defaulting to 0o644
// when unset). others are the paths, relative to outDir, of the other files
// the caller writes there after arts; they are checked as arts are, and not
// written. It writes nothing when CheckTargets fails.
func WriteArtifacts(arts []Artifact, outDir string, others ...string) (removed []string, err error) {
	if err := CheckTargets(arts, outDir, others); err != nil {
		return nil, err
	}
	for _, a := range arts {
		target := filepath.Join(outDir, a.Rel)
		if mkErr := os.MkdirAll(filepath.Dir(target), 0o755); mkErr != nil {
			return nil, clihelpers.TargetErr(fsx.Classify(target, fsx.OpCreate, mkErr), fsx.RoleGenerated, GenCommand)
		}
		if wErr := fsx.AtomicWriteFile(target, []byte(a.Body), artifactMode(a)); wErr != nil {
			return nil, clihelpers.TargetErr(wErr, fsx.RoleGenerated, GenCommand)
		}
	}
	return removeStale(arts, outDir)
}

// GenCommand is the command named in the errors of CheckTargets.
const GenCommand = "cocoon gen"

// CheckTargets fails where arts or others cannot be written: a directory at
// one's path, or something other than a directory (a file, or a symlink to one
// or to nothing) at the nearest path above it that exists, outDir and
// .devcontainer included. The artifacts outside the plugin scripts directory
// go first: they always include one in .devcontainer, which then fails before
// checkScriptDirs would lstat a path under a file. Then your user must be able
// to write to the directory each artifact goes in and remove each stale
// file. others are checked through a symlink, as the caller reads them
// there, then renames a new file over the path itself, the symlink too;
// whether it may write there is the caller's check (fsx.CheckGitignoreEntry),
// as it may not write. WriteArtifacts
// calls it first; a caller that writes elsewhere before WriteArtifacts calls
// it before that too.
func CheckTargets(arts []Artifact, outDir string, others []string) error {
	if err := checkTargetsWith(arts, outDir, others, fsx.CheckWrite); err != nil {
		return err
	}
	return checkStaleRemovals(arts, outDir)
}

func checkTargetsWith(arts []Artifact, outDir string, others []string, check func(string, fsx.Target) error) error {
	for _, a := range arts {
		if a.IsPluginScript() {
			continue
		}
		if err := checkTarget(check, filepath.Join(outDir, a.Rel), fsx.ThereReplace, fsx.RoleGenerated); err != nil {
			return err
		}
	}
	for _, rel := range others {
		if err := checkTarget(fsx.Check, filepath.Join(outDir, rel), fsx.ThereOverwrite, fsx.RoleGitignore); err != nil {
			return err
		}
	}
	if err := checkScriptDirs(arts, outDir); err != nil {
		return err
	}
	for _, a := range arts {
		if !a.IsPluginScript() {
			continue
		}
		if err := checkTarget(check, filepath.Join(outDir, a.Rel), fsx.ThereReplace, fsx.RoleGenerated); err != nil {
			return err
		}
	}
	return nil
}

func checkTarget(check func(string, fsx.Target) error, target string, there fsx.IfThere, role fsx.Role) error {
	err := check(target, fsx.Target{Want: fsx.WantFile, There: there, Missing: fsx.MissingCreate})
	return clihelpers.TargetErr(err, role, GenCommand)
}
