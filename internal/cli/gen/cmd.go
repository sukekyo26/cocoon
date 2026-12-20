// Package gencli implements `cocoon gen`, the central generator command.
//
// `cocoon gen` discovers the config file from the current directory (or
// an explicit --workspace path), assembles the layered plugin catalog
// (embedded < user < project), and writes Dockerfile,
// docker-compose.yml, and (when [workspace].devcontainer is true)
// devcontainer.json into .devcontainer/. Plugin install scripts go into
// .devcontainer/plugins/, which the Dockerfile mounts, so the build needs no
// external context beyond the project tree. Container start-up itself
// is left to the user — `./.devcontainer/manage.sh up` or VS Code's
// "Reopen in Container" both consume the output.
package gencli

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	generatecli "github.com/sukekyo26/cocoon/internal/cli/generate"
	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/fsx"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/i18n"
	"github.com/sukekyo26/cocoon/internal/lockfile"
	"github.com/sukekyo26/cocoon/internal/logx"
)

// dockerCLIPluginID is the catalog id of the Docker CLI plugin. Enabling it
// without docker_socket leaves the in-container client with no daemon to
// reach; warnDockerCLIWithoutSocket flags that combination.
const dockerCLIPluginID = "docker-cli"

func NewCommand(stdout, stderr io.Writer) *cobra.Command {
	cat := i18n.New(i18n.Detect())
	var (
		workspaceFlag string
		outputFlag    string
		locked        bool
		check         bool
	)
	cmd := &cobra.Command{
		Use:           "gen",
		Short:         cat.Msg("cmd_gen_short"),
		Long:          cat.Msg("cmd_gen_long"),
		Args:          clihelpers.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(_ *cobra.Command, _ []string) error {
			return runGen(stdout, stderr, workspaceFlag, outputFlag, locked, check)
		},
	}
	cmd.Flags().StringVar(&workspaceFlag, "workspace", "", cat.Msg("flag_gen_workspace_usage"))
	cmd.Flags().StringVar(&outputFlag, "output", "", cat.Msg("flag_gen_output_usage"))
	cmd.Flags().BoolVar(&locked, "locked", false, cat.Msg("flag_gen_locked_usage"))
	cmd.Flags().BoolVar(&check, "check", false, cat.Msg("flag_gen_check_usage"))
	clihelpers.AttachHelpAlias(cmd)
	cmd.AddCommand(newWorkspaceCmd(stdout, stderr))
	return cmd
}

// loadGenContext resolves the config file from workspaceFlag (falling back
// to discovery from cwd), determines the output directory (defaulting to
// the project root, config.ProjectRoot), assembles the layered plugin FS
// (embedded < user < project), and returns a loaded WorkspaceContext.
// Shared by `cocoon gen` and `cocoon gen workspace` so the discovery
// rules stay in lockstep.
func loadGenContext(workspaceFlag, outputFlag string) (
	outDir string,
	ctx *generate.WorkspaceContext,
	err error,
) {
	wsPath, err := resolveWorkspace(workspaceFlag)
	if err != nil {
		return "", nil, err
	}
	outDir = outputFlag
	if outDir == "" {
		outDir = config.ProjectRoot(wsPath)
	}
	// Normalize to an absolute path so downstream callers can mix it with
	// abs paths (filepath.Rel rejects relative + absolute) and display
	// helpers stay deterministic regardless of cwd-at-print-time.
	outDir, err = filepath.Abs(outDir)
	if err != nil {
		return "", nil, clihelpers.UsageWrap(err, "err_gen_resolve_output")
	}
	ctx, err = generatecli.LoadWorkspaceContext(wsPath)
	if err != nil {
		// Returned as-is: generatecli attaches ErrFailure, so re-wrapping
		// would double the "failure:" prefix (defensive-coding §3).
		return "", nil, err //nolint:wrapcheck // ErrFailure already attached by generatecli
	}
	ctx.BuildContextDir = outDir
	return outDir, ctx, nil
}

func runGen(stdout, stderr io.Writer, workspaceFlag, outputFlag string, locked, check bool) error {
	cat := i18n.New(i18n.Detect())
	log := logx.New(stdout, stderr)
	outDir, ctx, err := loadGenContext(workspaceFlag, outputFlag)
	if err != nil {
		return err
	}
	if lockErr := applyLock(ctx, locked, log, cat); lockErr != nil {
		// The loader's notices (e.g. a plugin overridden by a layer) explain
		// a lock that no longer matches, as lock --check prints them.
		clihelpers.DrainWarnings(log, cat, ctx.Warnings)
		return lockErr
	}
	arts, err := generatecli.BuildArtifacts(ctx)
	if err != nil {
		return err //nolint:wrapcheck // ErrFailure already attached by generatecli
	}
	// Surface collected generator diagnostics (volume dedup, verbatim
	// Dockerfile hooks, plugin overrides, …) before the success lines, matching
	// the order they appeared in when written inline.
	clihelpers.DrainWarnings(log, cat, ctx.Warnings)
	if check {
		return checkGen(ctx, log, cat, outDir, arts)
	}
	if hostErr := checkHostTargets(ctx); hostErr != nil {
		return hostErr
	}
	// Both sides are checked before either is written, so a refusal writes
	// nothing; the host goes first so a permission error there does not stop gen
	// after it has written .devcontainer/.
	others := sudoGitignoreRels(ctx)
	if checkErr := generatecli.CheckTargets(arts, outDir, others); checkErr != nil {
		return checkErr //nolint:wrapcheck // ErrFailure already attached by generatecli
	}
	if ctx.CertificatesEnabled() {
		if certsErr := ensureUserCertsDir(log, cat); certsErr != nil {
			return clihelpers.FailureWrap(certsErr, "")
		}
	}
	if ctx.HasHomeFiles() {
		if homeErr := ensureHomeFiles(ctx, log, cat); homeErr != nil {
			return clihelpers.FailureWrap(homeErr, "")
		}
	}
	removed, err := generatecli.WriteArtifacts(arts, outDir, others...)
	if err != nil {
		return err //nolint:wrapcheck // ErrFailure already attached by generatecli
	}
	if err := ensureSudoGitignore(ctx, outDir, log, cat); err != nil {
		return clihelpers.FailureWrap(err, "")
	}

	warnDockerCLIWithoutSocket(ctx, log, cat)
	warnPasswordSudoMissingSecret(ctx, outDir, log, cat)

	cwd, _ := os.Getwd() //nolint:errcheck // cwd is best-effort for pretty-printing only.
	printArtifacts(log, cat, cwd, outDir, arts, removed)
	managePath := clihelpers.CommandPath(cwd, filepath.Join(outDir, ".devcontainer", "manage.sh"))
	printNextSteps(log, cat, managePath, ctx.WS.Workspace.DevContainerOrDefault())
	if ctx.CertificatesEnabled() {
		printCertNotice(log, cat)
	}
	if ctx.HasHomeFiles() {
		printHomeFilesNotice(log, cat, ctx.HomeFilesEntries())
	}
	return nil
}

// checkGen is runGen with --check: it reports what writing arts and the
// .gitignore line would change under outDir, and writes nothing, neither
// there nor on the host.
func checkGen(
	ctx *generate.WorkspaceContext, log *logx.Logger, cat *i18n.Catalog, outDir string, arts []generatecli.Artifact,
) error {
	diffs, err := generatecli.CheckArtifacts(arts, outDir, sudoGitignoreRels(ctx)...)
	if err != nil {
		return err //nolint:wrapcheck // ErrFailure already attached by generatecli
	}
	if ctx.PasswordSudoEnabled() {
		path := filepath.Join(outDir, filepath.FromSlash(sudoGitignoreRel))
		has, hasErr := fsx.HasGitignoreEntry(path, generate.SudoPasswordSecretFile)
		switch {
		case fsx.Is(hasErr, fsx.KindMissing, fsx.KindBrokenLink):
			diffs = append(diffs, generatecli.Difference{Path: path, Kind: generatecli.DiffMissing})
		case hasErr != nil:
			return clihelpers.FailureWrap(hasErr, "")
		case !has:
			diffs = append(diffs, generatecli.Difference{Path: path, Kind: generatecli.DiffChanged})
		}
	}
	cwd, _ := os.Getwd() //nolint:errcheck // cwd is best-effort for pretty-printing only.
	dir := clihelpers.DisplayPath(cwd, filepath.Join(outDir, ".devcontainer"))
	if len(diffs) > 0 {
		return clihelpers.UsageErr("err_gen_check_differs", dir, diffList{cwd: cwd, diffs: diffs})
	}
	log.Success(cat.Msg("gen_check_up_to_date", dir, len(arts)))
	return nil
}

// diffList renders one line per difference, in the language of the catalog
// the error is shown in.
type diffList struct {
	cwd   string
	diffs []generatecli.Difference
}

func (l diffList) Localize(cat *i18n.Catalog) string {
	lines := make([]string, 0, len(l.diffs))
	for _, d := range l.diffs {
		p := clihelpers.DisplayPath(l.cwd, d.Path)
		var line string
		switch d.Kind {
		case generatecli.DiffChanged:
			line = cat.Msg("gen_check_changed", p)
		case generatecli.DiffMissing:
			line = cat.Msg("gen_check_missing", p)
		case generatecli.DiffMode:
			line = cat.Msg("gen_check_mode", p)
		case generatecli.DiffNotRegular:
			line = cat.Msg("gen_check_not_regular", p)
		case generatecli.DiffStale:
			line = cat.Msg("gen_check_stale", p)
		}
		lines = append(lines, "  "+line)
	}
	return strings.Join(lines, "\n")
}

// printArtifacts reports the files written, the plugin scripts in one line as
// there can be dozens, and each plugin script deleted.
func printArtifacts(
	log *logx.Logger, cat *i18n.Catalog, cwd, outDir string, arts []generatecli.Artifact, removed []string,
) {
	scripts := 0
	for _, a := range arts {
		if a.IsPluginScript() {
			scripts++
		}
	}
	if scripts > 0 {
		dir := clihelpers.DisplayPath(cwd, filepath.Join(outDir, generate.PluginScriptsDir))
		log.Success(cat.Msg("gen_wrote_scripts", dir, scripts))
	}
	for _, a := range arts {
		if !a.IsPluginScript() {
			log.Success(cat.Msg("gen_wrote", clihelpers.DisplayPath(cwd, filepath.Join(outDir, a.Rel))))
		}
	}
	for _, p := range removed {
		log.Success(cat.Msg("gen_removed", clihelpers.DisplayPath(cwd, p)))
	}
}

func resolveWorkspace(flag string) (string, error) {
	if flag != "" {
		abs, err := filepath.Abs(flag)
		if err != nil {
			return "", clihelpers.UsageWrap(err, "err_gen_resolve_workspace")
		}
		if _, statErr := os.Stat(abs); statErr != nil {
			return "", clihelpers.UsageWrap(statErr, "err_gen_workspace_stat", abs)
		}
		return abs, nil
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", clihelpers.FailureWrap(err, "")
	}
	found, err := config.Discover(cwd)
	if err != nil {
		return "", clihelpers.FailureWrap(err, "err_gen_discover_workspace")
	}
	if found == "" {
		return "", clihelpers.UsageErr("err_gen_workspace_not_found", cwd)
	}
	return found, nil
}

// checkHostTargets fails, before gen writes anything, where it cannot make
// ~/.cocoon/certs or a [home_files] file. gen --check does not call it: it
// compares .devcontainer/, not the host.
func checkHostTargets(ctx *generate.WorkspaceContext) error {
	files := ctx.HomeFilesEntries()
	if !ctx.CertificatesEnabled() && len(files) == 0 {
		return nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return clihelpers.FailureWrap(fmt.Errorf("resolve home dir: %w", err), "")
	}
	if ctx.CertificatesEnabled() {
		certs := filepath.Join(home, generate.CertsHostPathRelative)
		if err := certsDirErr(home, certs, fsx.CheckDirTarget(certs)); err != nil {
			return err
		}
	}
	for i, rel := range files {
		path := filepath.Join(home, rel)
		// ensureHomeFiles leaves a symlink as it is, so one to a directory is fine.
		if err := homeFileTargetErr(ctx, home, i, path, fsx.CheckFileTarget(path, false)); err != nil {
			return err
		}
	}
	return nil
}

// homeFileTargetErr turns a *fsx.TargetError at path, the host file of
// [home_files] entry i under home, or a permission error that deniedDir places,
// into an error on that entry. The path is the user's, not cocoon's, so unlike
// clihelpers.TargetErr it does not say to remove it. Any other error goes
// through TargetErr; nil stays nil.
func homeFileTargetErr(ctx *generate.WorkspaceContext, home string, i int, path string, err error) error {
	loc := []string{"home_files", "files", strconv.Itoa(i)}
	var fe config.FieldError
	var te *fsx.TargetError
	switch {
	case errors.As(err, &te) && te.NotDir:
		fe = config.FieldError{Loc: loc, Code: "err_home_file_parent_not_dir", Args: []any{te.Path, path}}
	case errors.As(err, &te):
		fe = config.FieldError{Loc: loc, Code: "err_home_file_is_dir", Args: []any{path}}
	default:
		dir, ok := deniedDir(home, path, err)
		if !ok {
			return clihelpers.TargetErr(err, generatecli.GenCommand)
		}
		fe = config.FieldError{Loc: loc, Code: "err_home_file_permission", Args: []any{dir, path}}
	}
	return clihelpers.FailureWrap(&config.ValidationError{Path: ctx.ConfigPath, Errors: []config.FieldError{fe}}, "")
}

// certsDirErr is clihelpers.TargetErr for ~/.cocoon/certs (dir) under home,
// but names the directory that a permission error comes from (deniedDir).
func certsDirErr(home, dir string, err error) error {
	if denied, ok := deniedDir(home, dir, err); ok {
		return clihelpers.FailureErr("err_certs_dir_permission", denied, dir)
	}
	return clihelpers.TargetErr(err, generatecli.GenCommand)
}

// deniedDir returns, when err is a permission error in making path under
// home, the directory that refuses it: the nearest one above path, up to home,
// that Lstat reaches, when it is a directory or home itself.
// LIMIT: ok is false, and the caller keeps the raw error, when path is there
// (the error is past it), when that nearest one is a symbolic link (its target
// may be outside home), above home (a HOME that is missing or cannot be
// entered), and at the root.
func deniedDir(home, path string, err error) (string, bool) {
	if !errors.Is(err, fs.ErrPermission) {
		return "", false
	}
	if _, lerr := os.Lstat(path); lerr == nil {
		return "", false
	}
	home = filepath.Clean(home)
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		root := dir == filepath.Dir(dir)
		info, lerr := os.Lstat(dir)
		switch {
		case lerr == nil:
			return dir, !root && (dir == home || info.IsDir())
		case dir == home || root:
			return "", false
		}
	}
}

// ensureUserCertsDir mkdirs ~/.cocoon/certs (0700) so additional_contexts
// resolves before the build starts. Idempotent: re-runs stay quiet.
func ensureUserCertsDir(log *logx.Logger, cat *i18n.Catalog) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("resolve home dir: %w", err)
	}
	dir := filepath.Join(home, generate.CertsHostPathRelative)
	if info, statErr := os.Stat(dir); statErr == nil && info.IsDir() {
		return nil
	}
	if mkErr := os.MkdirAll(dir, 0o700); mkErr != nil {
		return certsDirErr(home, dir, fmt.Errorf("mkdir %s: %w", dir, mkErr))
	}
	log.Success(cat.Msg("gen_certs_dir_created", dir))
	return nil
}

// printNextSteps prints managePath as given: pass clihelpers.CommandPath's form.
func printNextSteps(log *logx.Logger, cat *i18n.Catalog, managePath string, devcontainer bool) {
	log.Info("")
	log.Info(log.Bold(cat.Msg("gen_next_header")))
	log.Info(cat.Msg("gen_next_step_compose", managePath))
	if devcontainer {
		log.Info(cat.Msg("gen_next_step_vscode"))
	}
	log.Info(cat.Msg("gen_next_step_manage", managePath))
}

// applyLock loads cocoon.lock into ctx and applies the reproducibility policy.
// A lock that is present must match the config file (the same check as
// `cocoon lock --check`); --locked also requires the lock itself. Then any
// enabled plugin whose "latest" constraint has no lock entry resolves
// non-reproducibly at build time: a warning, or with --locked a usage error.
func applyLock(ctx *generate.WorkspaceContext, locked bool, log *logx.Logger, cat *i18n.Catalog) error {
	lockPath := lockfile.PathFor(ctx.ConfigPath, ctx.WS)
	if err := generatecli.LoadLock(ctx, lockPath); err != nil {
		return err //nolint:wrapcheck // LoadLock attaches the error class
	}
	if ctx.Lock != nil || locked {
		if err := generatecli.CheckLock(ctx, lockPath); err != nil {
			return err //nolint:wrapcheck // CheckLock attaches ErrUsage
		}
	}
	unlocked := ctx.UnlockedLatestPlugins()
	if len(unlocked) == 0 {
		return nil
	}
	lockName := ctx.WS.Lockfile.NameOrDefault()
	if locked {
		return clihelpers.UsageErr("err_gen_locked_unresolved", lockName, strings.Join(unlocked, ", "))
	}
	for _, id := range unlocked {
		log.Warn(cat.Msg("gen_unlocked_latest_warning", id, lockName))
	}
	return nil
}

// warnDockerCLIWithoutSocket flags the docker-cli-without-docker_socket
// combination: the in-container docker client has no daemon socket to reach,
// so `docker ...` fails at runtime. Only a warning — using docker-cli against
// a remote DOCKER_HOST is a legitimate socket-less setup.
func warnDockerCLIWithoutSocket(ctx *generate.WorkspaceContext, log *logx.Logger, cat *i18n.Catalog) {
	if slices.Contains(ctx.EnabledPlugins(), dockerCLIPluginID) &&
		!ctx.WS.Container.DockerSocketEnabled() {
		log.Warn(cat.Msg("gen_docker_cli_without_socket_warning"))
	}
}

// sudoGitignoreRel is the .gitignore, relative to outDir, that gen upserts
// the .env.local line into when password sudo is on.
const sudoGitignoreRel = ".devcontainer/.gitignore"

// sudoGitignoreRels returns the files gen writes besides the artifacts, for
// WriteArtifacts and CheckArtifacts to check before anything is written.
func sudoGitignoreRels(ctx *generate.WorkspaceContext) []string {
	if !ctx.PasswordSudoEnabled() {
		return nil
	}
	return []string{sudoGitignoreRel}
}

// ensureSudoGitignore upserts the .env.local ignore line into
// .devcontainer/.gitignore when password sudo is enabled, preserving any
// existing user rules (it appends rather than overwriting, so a user-managed
// .gitignore is never clobbered). No-op when the line is already present or
// password sudo is off.
func ensureSudoGitignore(
	ctx *generate.WorkspaceContext, outDir string, log *logx.Logger, cat *i18n.Catalog,
) error {
	if !ctx.PasswordSudoEnabled() {
		return nil
	}
	path := filepath.Join(outDir, filepath.FromSlash(sudoGitignoreRel))
	changed, err := fsx.EnsureGitignoreEntry(
		path, generate.SudoPasswordSecretFile, generate.SudoPasswordGitignoreComment)
	if err != nil {
		return err //nolint:wrapcheck // runGen attaches ErrFailure once.
	}
	if changed {
		log.Success(cat.Msg("gen_sudo_gitignore_ensured", path))
	}
	return nil
}

// warnPasswordSudoMissingSecret flags password sudo enabled without a usable
// .env.local secret file — absent or empty (size 0), matching the Dockerfile's
// `[ ! -s "$secret" ]` guard, which fails the build in both cases. This
// surfaces the cause early. Only a warning — cocoon does not create the file
// (it is the user's secret) and does not read its contents; a non-empty file
// with no usable SUDO_PASSWORD= line is left for the build to reject. Stat
// errors other than ErrNotExist are ignored: a best-effort nudge, not a gate.
func warnPasswordSudoMissingSecret(
	ctx *generate.WorkspaceContext, outDir string, log *logx.Logger, cat *i18n.Catalog,
) {
	if !ctx.PasswordSudoEnabled() {
		return
	}
	secret := filepath.Join(outDir, ".devcontainer", generate.SudoPasswordSecretFile)
	info, err := os.Stat(secret)
	missing := errors.Is(err, os.ErrNotExist)
	empty := err == nil && info.Size() == 0
	if missing || empty {
		log.Warn(cat.Msg("gen_password_sudo_missing_secret", secret))
	}
}

// printCertNotice surfaces ~/.cocoon/certs/ as the user-CA drop zone.
func printCertNotice(log *logx.Logger, cat *i18n.Catalog) {
	log.Info("")
	log.Info(log.Bold(cat.Msg("gen_certs_notice_header")))
	log.Info(cat.Msg("gen_certs_notice_path"))
	log.Info(cat.Msg("gen_certs_notice_team"))
}

// ensureHomeFiles touches each [home_files] entry (mode 0600), because
// `docker compose up` stops on a missing one. It leaves a file or a symlink
// there as it is, and stops on a directory.
// When run inside a container the host is unreachable, so we warn but
// still try (contained loops where HOME matches still work).
func ensureHomeFiles(ctx *generate.WorkspaceContext, log *logx.Logger, cat *i18n.Catalog) error {
	files := ctx.HomeFilesEntries()
	if len(files) == 0 {
		return nil
	}
	if generate.InContainer() {
		log.Warn(cat.Msg("gen_home_files_in_container_warning"))
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("resolve home dir: %w", err)
	}
	for i, rel := range files {
		path := filepath.Join(home, rel)
		info, statErr := os.Lstat(path)
		switch {
		case statErr == nil && info.Mode()&os.ModeSymlink != 0:
			continue
		case statErr == nil && info.IsDir():
			// checkHostTargets refuses it first; this catches one made after it, such as
			// ~/.cocoon/certs reached through a symlink (.foo/certs with ~/.foo -> ~/.cocoon).
			return homeFileTargetErr(ctx, home, i, path, &fsx.TargetError{Path: path, NotDir: false})
		case statErr == nil:
			continue
		case !errors.Is(statErr, os.ErrNotExist):
			return homeFileTargetErr(ctx, home, i, path, fmt.Errorf("lstat %s: %w", path, statErr))
		}
		if mkErr := os.MkdirAll(filepath.Dir(path), 0o700); mkErr != nil {
			return homeFileTargetErr(ctx, home, i, path, fmt.Errorf("mkdir parent of %s: %w", path, mkErr))
		}
		f, openErr := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if errors.Is(openErr, os.ErrExist) {
			// Lost a TOCTOU race against another writer; the desired
			// state (file exists) is already satisfied.
			continue
		}
		if openErr != nil {
			return homeFileTargetErr(ctx, home, i, path, fmt.Errorf("create %s: %w", path, openErr))
		}
		if closeErr := f.Close(); closeErr != nil {
			return fmt.Errorf("close %s: %w", path, closeErr)
		}
		log.Success(cat.Msg("gen_home_file_touched", path))
	}
	return nil
}

// printHomeFilesNotice surfaces the configured [home_files] entries so
// users who skip VS Code Dev Containers (and therefore initializeCommand)
// can verify the host files exist before `docker compose up`.
func printHomeFilesNotice(log *logx.Logger, cat *i18n.Catalog, files []string) {
	log.Info("")
	log.Info(log.Bold(cat.Msg("gen_home_files_notice_header")))
	log.Info(cat.Msg("gen_home_files_notice_check"))
	for _, rel := range files {
		log.Info(cat.Msg("gen_home_files_notice_item", rel))
	}
}
