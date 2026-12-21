package initcli

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sukekyo26/cocoon/internal/aliasbundles"
	"github.com/sukekyo26/cocoon/internal/aptcategories"
	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/fsx"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/i18n"
	"github.com/sukekyo26/cocoon/internal/logx"
	"github.com/sukekyo26/cocoon/internal/plugin"
)

func NewCommand(stdout, stderr io.Writer) *cobra.Command {
	cat := i18n.New(i18n.Detect())
	var flags initFlags
	cmd := &cobra.Command{
		Use:           "init",
		Short:         cat.Msg("cmd_init_short"),
		Long:          cat.Msg("cmd_init_long"),
		Args:          clihelpers.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runInit(cmd, stdout, stderr, &flags)
		},
	}
	cmd.Flags().BoolVar(&flags.AutoYes, "yes", false, cat.Msg("flag_init_yes_usage"))
	cmd.Flags().StringVar(&flags.ServiceName, "service-name", "", cat.Msg("flag_init_service_name_usage"))
	cmd.Flags().StringVar(&flags.Username, "username", "", cat.Msg("flag_init_username_usage"))
	cmd.Flags().StringVar(&flags.Image, "image", "",
		cat.Msg("flag_init_image_usage", strings.Join(config.SupportedImages, ", ")))
	cmd.Flags().StringVar(&flags.ImageVersion, "image-version", "", cat.Msg("flag_init_image_version_usage"))
	cmd.Flags().StringVar(&flags.Shell, "shell", "",
		cat.Msg("flag_init_shell_usage", strings.Join(config.SupportedShells, ", ")))
	cmd.Flags().StringVar(&flags.MountRoot, "mount-root", "", cat.Msg("flag_init_mount_root_usage"))
	cmd.Flags().StringVar(&flags.Dir, "dir", "", cat.Msg("flag_init_dir_usage"))
	cmd.Flags().BoolVar(&flags.Devcontainer, "devcontainer", false, cat.Msg("flag_init_devcontainer_usage"))
	cmd.Flags().BoolVar(&flags.NoDevcontainer, "no-devcontainer", false, cat.Msg("flag_init_no_devcontainer_usage"))
	cmd.Flags().BoolVar(&flags.Certificates, "certificates", false, cat.Msg("flag_init_certificates_usage"))
	cmd.Flags().BoolVar(&flags.NoCertificates, "no-certificates", false, cat.Msg("flag_init_no_certificates_usage"))
	cmd.Flags().StringVar(&flags.Sudo, "sudo", "",
		cat.Msg("flag_init_sudo_usage", strings.Join(sudoChoices, ", ")))
	cmd.Flags().BoolVar(&flags.ImagePathFix, "image-path-fix", false, cat.Msg("flag_init_image_path_fix_usage"))
	cmd.Flags().BoolVar(&flags.NoImagePathFix, "no-image-path-fix", false, cat.Msg("flag_init_no_image_path_fix_usage"))
	cmd.Flags().StringVar(&flags.AptCategories, "apt-categories", "", cat.Msg("flag_init_apt_categories_usage"))
	cmd.Flags().StringVar(&flags.Plugins, "plugins", "", cat.Msg("flag_init_plugins_usage"))
	cmd.Flags().StringVar(&flags.PluginVersions, "plugin-versions", "", cat.Msg("flag_init_plugin_versions_usage"))
	cmd.Flags().StringVar(&flags.PluginMethods, "plugin-methods", "", cat.Msg("flag_init_plugin_methods_usage"))
	cmd.Flags().StringVar(&flags.AliasBundles, "alias-bundles", "", cat.Msg("flag_init_alias_bundles_usage"))
	cmd.Flags().StringVar(&flags.Ports, "ports", "", cat.Msg("flag_init_ports_usage"))
	cmd.Flags().BoolVar(&flags.Force, "force", false, cat.Msg("flag_init_force_usage"))
	return cmd
}

// initCommand is the command named in the errors where init cannot write.
const initCommand = "cocoon init"

// collectAnswersFn is a test seam: the sudo password prompt reads only from a
// terminal, so tests of the password seed replace the answers.
var collectAnswersFn = collectAnswers

func runInit(cmd *cobra.Command, stdout, stderr io.Writer, flags *initFlags) error {
	if flags.Devcontainer && flags.NoDevcontainer {
		return clihelpers.UsageErr("err_initcmd_devcontainer_conflict")
	}
	if flags.Certificates && flags.NoCertificates {
		return clihelpers.UsageErr("err_initcmd_certificates_conflict")
	}
	if flags.ImagePathFix && flags.NoImagePathFix {
		return clihelpers.UsageErr("err_initcmd_image_path_fix_conflict")
	}
	cat := i18n.New(i18n.Detect())

	cwd, err := clihelpers.Getwd()
	if err != nil {
		return err
	}
	target, err := initTarget(cwd, flags.Force)
	if err != nil {
		return err
	}
	root := config.ProjectRoot(target)

	plugins, err := loadEmbeddedPlugins()
	if err != nil {
		return clihelpers.FailureErr("err_initcmd_plugin_load", cat.Msg("init_err_plugin_load_fmt", err))
	}

	ans, err := collectAnswersFn(flags, cat, plugins)
	if err != nil {
		return err
	}

	skel, err := skelFileToWrite(root, imagePathFixSkelFor(ans.Image, ans.ImagePathFix), flags.Force)
	if err != nil {
		return err
	}
	if err := checkSudoSeedTargets(root, ans); err != nil {
		return err
	}

	pkgs := aptcategories.ExpandAptCategories(ans.AptCategories)
	aliases := aliasbundles.ExpandAliasBundles(ans.AliasBundles)
	content := renderWorkspaceToml(containerSpec{
		ServiceName:    ans.ServiceName,
		Username:       ans.Username,
		Image:          ans.Image,
		ImageVersion:   ans.ImageVersion,
		Shell:          ans.Shell,
		Aliases:        aliases,
		MountRoot:      ans.MountRoot,
		Dir:            ans.Dir,
		Devcontainer:   ans.Devcontainer,
		Certificates:   ans.Certificates,
		Sudo:           ans.Sudo,
		ImagePathFix:   ans.ImagePathFix,
		Packages:       pkgs,
		Plugins:        ans.Plugins,
		PluginVersions: ans.PluginVersions,
		PluginMethods:  ans.PluginMethods,
		Ports:          ans.Ports,
	}, cat)
	log := logx.New(stdout, stderr)
	if err := writeInitFiles(log, cat, root, target, content, skel); err != nil {
		return err
	}
	if err := seedSudoPasswordIfRequested(target, ans, log, cat); err != nil {
		return err
	}
	managePath := clihelpers.CommandPath(cwd, filepath.Join(root, ".devcontainer", "manage.sh"))
	printNextSteps(log, cat, managePath, ans.Devcontainer)
	_ = cmd // reserved for future ctx-aware flows
	return nil
}

// initTarget returns the config file init writes, <cwd>/cocoon.toml unless
// one already exists for the same project root (config.ProjectRoot, so cwd
// may be <root>/.cocoon). It follows config.CheckSingleConfig, so a config
// file both in <root> and in <root>/.cocoon stops init (with or without
// force) and init never leaves such a pair behind. An existing one is a usage
// error unless force, which overwrites it in place. A <root>/workspace.toml
// is not counted when the target is <root>/cocoon.toml: written beside it,
// cocoon.toml wins discovery (it may belong to another tool).
func initTarget(cwd string, force bool) (string, error) {
	target := filepath.Join(cwd, config.DefaultConfigFileName)
	root := config.ProjectRoot(target)
	found, err := config.CheckSingleConfig(root)
	if err != nil {
		return "", clihelpers.FailureWrap(err, "")
	}
	inRoot := target == filepath.Join(root, config.DefaultConfigFileName)
	if inRoot && found == filepath.Join(root, config.LegacyConfigFileName) {
		found = ""
	}
	if found != "" {
		if !force {
			return "", clihelpers.UsageErr("err_initcmd_workspace_exists", found)
		}
		return found, nil
	}
	// CheckSingleConfig counts regular files only; refuse a directory (or
	// other non-file) at the target before anything is written.
	info, err := os.Stat(target)
	switch {
	case fsx.Is(err, fsx.KindMissing):
		return target, nil
	case err != nil:
		return "", clihelpers.TargetErr(fsx.Classify(target, fsx.OpOverwrite, err), fsx.RoleConfig, initCommand)
	case !info.Mode().IsRegular():
		return "", clihelpers.UsageErr("err_initcmd_config_not_file", target)
	}
	return target, nil
}

// skelFileToWrite returns skel when runInit must write it, nil when skel is
// nil or the file already holds its content. A file with other content is a
// usage error unless force; runInit checks this before writing cocoon.toml,
// so a refusal leaves no cocoon.toml behind.
func skelFileToWrite(root string, skel *pathFixSkel, force bool) (*pathFixSkel, error) {
	if skel == nil {
		return nil, nil //nolint:nilnil // nil skel: nothing to write.
	}
	p := filepath.Join(root, filepath.FromSlash(skel.Source))
	t := fsx.Target{Want: fsx.WantFile, There: fsx.ThereOverwrite, Missing: fsx.MissingCreate}
	if err := fsx.Check(p, t); err != nil {
		return nil, clihelpers.TargetErr(err, fsx.RoleSkelSeed, initCommand)
	}
	got, err := fsx.ReadFile(p)
	switch {
	case fsx.Is(err, fsx.KindMissing, fsx.KindBrokenLink):
	case err != nil:
		return nil, clihelpers.TargetErr(err, fsx.RoleSkelSeed, initCommand)
	case string(got) == skel.Content:
		return nil, nil //nolint:nilnil // same content: nothing to write.
	case !force:
		return nil, clihelpers.UsageErr("err_initcmd_skel_exists", p)
	}
	if err := fsx.CheckWrite(p, t); err != nil {
		return nil, clihelpers.TargetErr(err, fsx.RoleSkelSeed, initCommand)
	}
	return skel, nil
}

// writeInitFiles writes skel (when non-nil) and then cocoon.toml. The skel
// file goes first: if cocoon.toml then fails, a rerun finds the same skel
// content and passes, while the reverse order would leave a cocoon.toml the
// rerun refuses without --force.
func writeInitFiles(log *logx.Logger, cat *i18n.Catalog, root, target, content string, skel *pathFixSkel) error {
	if skel != nil {
		p := filepath.Join(root, filepath.FromSlash(skel.Source))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return clihelpers.TargetErr(fsx.Classify(p, fsx.OpCreate, err), fsx.RoleSkelSeed, initCommand)
		}
		if err := fsx.AtomicWriteFile(p, []byte(skel.Content), 0o644); err != nil {
			return clihelpers.TargetErr(err, fsx.RoleSkelSeed, initCommand)
		}
		log.Success(cat.Msg("init_wrote", p))
	}
	if err := os.WriteFile(target, []byte(content), 0o644); err != nil { //nolint:gosec // cocoon.toml is user-readable.
		op := fsx.OpCreate
		if _, statErr := os.Stat(target); statErr == nil {
			op = fsx.OpOverwrite
		}
		return clihelpers.TargetErr(fsx.Classify(target, op, err), fsx.RoleConfig, initCommand)
	}
	log.Success(cat.Msg("init_wrote", target))
	return nil
}

// seedsSudoPassword reports whether init seeds .env.local: only when password
// sudo was chosen interactively (a password was collected). `--yes --sudo
// password` sets the mode but collects no password, so it leaves the file to
// the user.
func seedsSudoPassword(ans initAnswers) bool {
	return ans.Sudo == config.SudoModePassword && ans.SudoPassword != ""
}

// checkSudoSeedTargets fails, before init writes anything, where
// seedSudoPasswordEnvLocal cannot write the .gitignore or .env.local: the
// .gitignore is read through a symlink and written when it lacks the entry,
// and .env.local is left as it is when anything is there, but made in its
// directory otherwise.
func checkSudoSeedTargets(root string, ans initAnswers) error {
	if !seedsSudoPassword(ans) {
		return nil
	}
	devDir := filepath.Join(root, ".devcontainer")
	if err := fsx.CheckGitignoreEntry(filepath.Join(devDir, ".gitignore"), generate.SudoPasswordSecretFile); err != nil {
		return clihelpers.TargetErr(err, fsx.RoleGitignore, initCommand)
	}
	err := fsx.CheckWrite(filepath.Join(devDir, generate.SudoPasswordSecretFile), fsx.Target{
		Want: fsx.WantFile, There: fsx.ThereUse, Missing: fsx.MissingCreate,
	})
	return clihelpers.TargetErr(err, fsx.RoleSudoSecret, initCommand)
}

// seedSudoPasswordIfRequested seeds .env.local when seedsSudoPassword.
func seedSudoPasswordIfRequested(cfgPath string, ans initAnswers, log *logx.Logger, cat *i18n.Catalog) error {
	if !seedsSudoPassword(ans) {
		return nil
	}
	return seedSudoPasswordEnvLocal(config.ProjectRoot(cfgPath), ans.SudoPassword, log, cat)
}

// seedSudoPasswordEnvLocal writes the interactively-entered sudo password into
// .devcontainer/.env.local (mode 0600) and upserts the .env.local line into the
// matching .gitignore so the secret is excluded from git from the moment it is
// created. .env.local is NEVER overwritten (it is the user's secret); the
// .gitignore is upserted (existing rules preserved), not rewritten.
func seedSudoPasswordEnvLocal(root, password string, log *logx.Logger, cat *i18n.Catalog) error {
	devDir := filepath.Join(root, ".devcontainer")
	if err := os.MkdirAll(devDir, 0o755); err != nil {
		return clihelpers.FailureWrap(err, "")
	}
	gitignore := filepath.Join(devDir, ".gitignore")
	// Upsert rather than overwrite so an existing user-managed .gitignore keeps
	// its rules (cocoon gen does the same host-side).
	if _, err := fsx.EnsureGitignoreEntry(
		gitignore, generate.SudoPasswordSecretFile, generate.SudoPasswordGitignoreComment); err != nil {
		return clihelpers.TargetErr(err, fsx.RoleGitignore, initCommand)
	}
	envLocal := filepath.Join(devDir, generate.SudoPasswordSecretFile)
	f, err := os.OpenFile(envLocal, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, os.ErrExist) {
		log.Warn(cat.Msg("init_sudo_env_local_exists", envLocal))
		return nil
	}
	if err != nil {
		return clihelpers.FailureWrap(err, "err_initcmd_create_env_local", envLocal)
	}
	_, writeErr := f.WriteString(generate.SudoPasswordEnvKey + "=" + password + "\n")
	closeErr := f.Close()
	if writeErr != nil || closeErr != nil {
		// Roll back the file we just created so a failed seed leaves "secret
		// missing", not a partial/empty .env.local — the latter would look
		// present to `cocoon gen` (and to this function's overwrite guard on a
		// retry), masking the real cause. Best-effort: the write/close error is
		// the one worth surfacing.
		_ = os.Remove(envLocal)
		if writeErr != nil {
			return clihelpers.FailureWrap(writeErr, "err_initcmd_write_env_local", envLocal)
		}
		return clihelpers.FailureWrap(closeErr, "err_initcmd_close_env_local", envLocal)
	}
	log.Success(cat.Msg("init_sudo_env_local_wrote", envLocal))
	return nil
}

// printNextSteps prints managePath as given: pass clihelpers.CommandPath's form.
func printNextSteps(log *logx.Logger, cat *i18n.Catalog, managePath string, devcontainer bool) {
	log.Info("")
	log.Info(log.Bold(cat.Msg("init_next_header")))
	log.Info(cat.Msg("init_next_step_gen"))
	log.Info(cat.Msg("init_next_step_compose", managePath))
	if devcontainer {
		log.Info(cat.Msg("init_next_step_vscode"))
	}
}

// collectAnswers runs the cross-check on both paths so the non-interactive
// route (`--plugins go --image golang`) fails fast instead of writing a
// cocoon.toml that `cocoon gen` would later reject. The interactive
// picker already filters conflicts; the check is a no-op there.
func collectAnswers(flags *initFlags, cat *i18n.Catalog, plugins map[string]*plugin.Plugin) (initAnswers, error) {
	ans, err := applyFlags(flags, plugins)
	if err != nil {
		return ans, err
	}
	if flags.AutoYes {
		ans, err = applyDefaults(ans, plugins)
	} else {
		ans, err = promptForMissing(ans, cat, plugins)
	}
	if err != nil {
		return ans, err
	}
	if err := assertNoImagePluginConflict(ans); err != nil {
		return ans, err
	}
	return ans, nil
}
