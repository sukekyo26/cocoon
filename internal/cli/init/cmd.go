package initcli

import (
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sukekyo26/cocoon/internal/aliasbundles"
	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/fsx"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/i18n"
	"github.com/sukekyo26/cocoon/internal/logx"
	"github.com/sukekyo26/cocoon/internal/packagecategories"
	"github.com/sukekyo26/cocoon/internal/plugin"
	"github.com/sukekyo26/cocoon/internal/sudopass"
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
			flags.DevcontainerSet = cmd.Flags().Changed("devcontainer")
			flags.CertificatesSet = cmd.Flags().Changed("certificates")
			flags.ImagePathFixSet = cmd.Flags().Changed("image-path-fix")
			return runInit(cmd, stdout, stderr, &flags)
		},
	}
	cmd.Flags().BoolVar(&flags.AutoYes, "yes", false, cat.Msg("flag_init_yes_usage"))
	cmd.Flags().StringVar(&flags.ServiceName, "service-name", "", cat.Msg("flag_init_service_name_usage"))
	cmd.Flags().StringVar(&flags.Username, "username", "", cat.Msg("flag_init_username_usage"))
	cmd.Flags().StringVar(&flags.Image, "image", "",
		cat.Msg("flag_init_image_usage", strings.Join(config.SupportedImageNames(), ", ")))
	cmd.Flags().StringVar(&flags.ImageVersion, "image-version", "", cat.Msg("flag_init_image_version_usage"))
	cmd.Flags().StringVar(&flags.Shell, "shell", "",
		cat.Msg("flag_init_shell_usage", strings.Join(config.SupportedShells, ", ")))
	cmd.Flags().StringVar(&flags.MountRoot, "mount-root", "", cat.Msg("flag_init_mount_root_usage"))
	cmd.Flags().StringVar(&flags.Dir, "dir", "", cat.Msg("flag_init_dir_usage"))
	cmd.Flags().BoolVar(&flags.Devcontainer, "devcontainer", false, cat.Msg("flag_init_devcontainer_usage"))
	cmd.Flags().BoolVar(&flags.Certificates, "certificates", false, cat.Msg("flag_init_certificates_usage"))
	cmd.Flags().StringVar(&flags.Sudo, "sudo", "",
		cat.Msg("flag_init_sudo_usage", strings.Join(sudoChoices, ", ")))
	cmd.Flags().BoolVar(&flags.ImagePathFix, "image-path-fix", false, cat.Msg("flag_init_image_path_fix_usage"))
	cmd.Flags().StringVar(&flags.PackageCategories, "package-categories", "",
		cat.Msg("flag_init_package_categories_usage"))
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
// terminal, so tests of the password file replace the answers.
var collectAnswersFn = collectAnswers

func runInit(cmd *cobra.Command, stdout, stderr io.Writer, flags *initFlags) error {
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
	if err := checkSudoPasswordTarget(ans); err != nil {
		return err
	}

	image, _ := config.FindImage(ans.Image) // the flag and the prompt offer only supported ones
	pkgs := packagecategories.Expand(ans.PackageCategories, image)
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
	if err := finishSudoPassword(ans, log, cat); err != nil {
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
// error unless force, which overwrites it in place.
func initTarget(cwd string, force bool) (string, error) {
	target := filepath.Join(cwd, config.DefaultConfigFileName)
	root := config.ProjectRoot(target)
	found, err := config.CheckSingleConfig(root)
	if err != nil {
		return "", clihelpers.TargetErr(err, fsx.RoleConfig, initCommand)
	}
	switch {
	case found == "":
		found = target
	case !force:
		return "", clihelpers.UsageErr("err_initcmd_workspace_exists", found)
	}
	err = fsx.CheckWrite(found, fsx.Target{Want: fsx.WantFile, There: fsx.ThereWrite, Missing: fsx.MissingCreate})
	return found, clihelpers.TargetErr(err, fsx.RoleConfig, initCommand)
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

// writeInitFiles writes skel (when non-nil) and then cocoon.toml. initTarget
// has checked that cocoon.toml can be written, so a refusal there writes
// nothing. The skel file goes first: if cocoon.toml still fails, a rerun finds
// the same skel content and passes, while the reverse order would leave a
// cocoon.toml the rerun refuses without --force.
func writeInitFiles(log *logx.Logger, cat *i18n.Catalog, root, target, content string, skel *pathFixSkel) error {
	if skel != nil {
		p := filepath.Join(root, filepath.FromSlash(skel.Source))
		//nolint:gosec // a directory of the project, as readable as the rest of it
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

// checkSudoPasswordTarget fails, before init writes anything, where
// finishSudoPassword could not write the password file.
func checkSudoPasswordTarget(ans initAnswers) error {
	if ans.SudoPassword == "" {
		return nil
	}
	path, err := sudopass.Path()
	if err != nil {
		return clihelpers.FailureWrap(err, "")
	}
	return clihelpers.TargetErr(sudopass.CheckWrite(path), fsx.RoleSudoSecret, initCommand)
}

// finishSudoPassword writes the password asked for, or says what is left to do
// on the host when none was.
func finishSudoPassword(ans initAnswers, log *logx.Logger, cat *i18n.Catalog) error {
	if ans.Sudo != config.SudoModePassword {
		return nil
	}
	if generate.InContainer() {
		log.Warn(cat.Msg("init_sudo_password_in_container"))
		return nil
	}
	path, err := sudopass.Path()
	if err != nil {
		return clihelpers.FailureWrap(err, "")
	}
	if ans.SudoPassword != "" {
		if err := sudopass.Write(path, ans.SudoPassword); err != nil {
			return clihelpers.TargetErr(err, fsx.RoleSudoSecret, initCommand)
		}
		log.Success(cat.Msg("sudo_password_wrote", path))
		return nil
	}
	if sudopass.Check(path) == nil {
		log.Info(cat.Msg("init_sudo_password_kept", path))
		return nil
	}
	log.Warn(cat.Msg("init_sudo_password_needed", path))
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
		ans, err = applyDefaults(ans)
	} else {
		ans, err = promptForMissing(ans, cat, plugins)
	}
	if err != nil {
		return ans, err
	}
	if err := assertPluginsFitImage(ans, plugins); err != nil {
		return ans, err
	}
	return ans, nil
}
