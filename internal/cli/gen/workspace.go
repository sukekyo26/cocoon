package gencli

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/fsx"
	"github.com/sukekyo26/cocoon/internal/generate/codeworkspace"
	"github.com/sukekyo26/cocoon/internal/i18n"
	"github.com/sukekyo26/cocoon/internal/logx"
)

func newWorkspaceCmd(stdout, stderr io.Writer) *cobra.Command {
	cat := i18n.New(i18n.Detect())
	var (
		configFlag  string
		outputFlag  string
		nameFlag    string
		folderFlags []string
	)
	cmd := &cobra.Command{
		Use:           "workspace",
		Short:         cat.Msg("cmd_gen_workspace_short"),
		Long:          cat.Msg("cmd_gen_workspace_long"),
		Args:          clihelpers.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(_ *cobra.Command, _ []string) error {
			return runGenWorkspace(stdout, stderr, configFlag, outputFlag, nameFlag, folderFlags)
		},
	}
	cmd.Flags().StringVar(&configFlag, "config", "", cat.Msg("flag_gen_workspace_config_usage"))
	cmd.Flags().StringVar(&outputFlag, "output", "", cat.Msg("flag_gen_workspace_output_usage"))
	cmd.Flags().StringVar(&nameFlag, "name", "", cat.Msg("flag_gen_workspace_name_usage"))
	cmd.Flags().StringArrayVar(&folderFlags, "folder", nil, cat.Msg("flag_gen_workspace_folder_usage"))
	clihelpers.AttachHelpAlias(cmd)
	return cmd
}

func runGenWorkspace(
	stdout, stderr io.Writer,
	configFlag, outputFlag, nameFlag string,
	folderFlags []string,
) (retErr error) {
	cat := i18n.New(i18n.Detect())
	log := logx.New(stdout, stderr)
	outDir, ctx, err := loadGenContext(configFlag, outputFlag)
	if err != nil {
		return err
	}
	if outputFlag != "" {
		defer func() { retErr = fsx.WithFlag(retErr, "--output", outDir) }()
	}
	clihelpers.DrainWarnings(log, cat, ctx.Warnings)
	name, err := resolveWorkspaceName(nameFlag, ctx.WS.CodeWorkspace, ctx.ProjectDir, cat)
	if err != nil {
		return err
	}
	extras, err := parseFolderFlags(folderFlags)
	if err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return clihelpers.FailureWrap(err, "err_genws_resolve_home")
	}
	target := filepath.Join(outDir, name+".code-workspace")
	// The .code-workspace file resolves relative paths from its own
	// directory, so anchor relativization on filepath.Dir(target) — which
	// matches outDir but stays explicit if a future tweak nests deeper.
	body, err := codeworkspace.Generate(ctx, codeworkspace.Options{
		ExtraFolders: extras,
		HomeDir:      home,
		OutputDir:    filepath.Dir(target),
	})
	if err != nil {
		return mapWorkspaceErr(err, cat)
	}
	const command = "cocoon gen workspace"
	err = fsx.CheckWrite(target, fsx.Target{Want: fsx.WantFile, There: fsx.ThereReplace, Missing: fsx.MissingCreate})
	if err != nil {
		return clihelpers.TargetErr(err, fsx.RoleCodeWorkspace, command)
	}
	//nolint:gosec // a directory of the project, as readable as the rest of it
	if mkErr := os.MkdirAll(filepath.Dir(target), 0o755); mkErr != nil {
		return clihelpers.TargetErr(fsx.Classify(target, fsx.OpCreate, mkErr), fsx.RoleCodeWorkspace, command)
	}
	if wErr := fsx.AtomicWriteFile(target, []byte(body), 0o644); wErr != nil {
		return clihelpers.TargetErr(wErr, fsx.RoleCodeWorkspace, command)
	}

	cwd, _ := os.Getwd() //nolint:errcheck // cwd is best-effort for pretty-printing only.
	log.Success(cat.Msg("gen_workspace_wrote", clihelpers.DisplayPath(cwd, target)))
	log.Info("")
	log.Info(log.Bold(cat.Msg("gen_workspace_next_header")))
	log.Info(cat.Msg("gen_workspace_next_step", clihelpers.CommandPath(cwd, target)))
	return nil
}

// resolveWorkspaceName follows the precedence: --name > [code_workspace].name
// > filepath.Base(projectDir). Explicit values (--name or spec.Name) must
// pass the same validator as the config file field — passing "." or
// "/foo" would otherwise produce a broken or escape-the-root output path.
// Derived values (basename of projectDir) are *sanitized* rather than
// validated, since a basename like "my-project" is benign but a quirky
// tempdir name should not block generation.
func resolveWorkspaceName(
	flag string,
	spec *config.CodeWorkspaceSpec,
	projectDir string,
	cat *i18n.Catalog,
) (string, error) {
	if flag != "" {
		if !config.IsValidCodeWorkspaceName(flag) {
			return "", clihelpers.UsageErr("err_genws_invalid_name", cat.Msg("gen_workspace_invalid_name", flag))
		}
		return flag, nil
	}
	if spec != nil && spec.Name != "" {
		// spec.Name was already validated by config.Validate at load time.
		return spec.Name, nil
	}
	name := filepath.Base(projectDir)
	if name == "" || name == "." || name == "/" || !config.IsValidCodeWorkspaceName(name) {
		return "workspace", nil
	}
	return name, nil
}

// parseFolderFlags converts repeated --folder values into CodeWorkspaceFolder
// records. Each value may be "<path>" (name auto-derived later) or
// "<path>=<name>" (explicit override). Empty values are an ErrUsage.
func parseFolderFlags(flags []string) ([]config.CodeWorkspaceFolder, error) {
	if len(flags) == 0 {
		return nil, nil
	}
	out := make([]config.CodeWorkspaceFolder, 0, len(flags))
	for _, raw := range flags {
		if raw == "" {
			return nil, clihelpers.UsageErr("err_genws_folder_empty")
		}
		path, name, _ := strings.Cut(raw, "=")
		if path == "" {
			return nil, clihelpers.UsageErr("err_genws_folder_empty_path", raw)
		}
		out = append(out, config.CodeWorkspaceFolder{Path: path, Name: name})
	}
	return out, nil
}

// mapWorkspaceErr translates codeworkspace.Err* sentinels into CLI errors
// with usage vs failure classification and localized messages where
// helpful. Unmatched errors fall through as ErrFailure-wrapped.
func mapWorkspaceErr(err error, cat *i18n.Catalog) error {
	switch {
	case errors.Is(err, codeworkspace.ErrNoFolders):
		return clihelpers.UsageErr("err_genws_no_folders", cat.Msg("gen_workspace_no_folders"))
	case errors.Is(err, codeworkspace.ErrInvalidFolderPath):
		return clihelpers.UsageWrap(err, "")
	case errors.Is(err, codeworkspace.ErrMissingHomeDir):
		return clihelpers.FailureWrap(err, "")
	default:
		return clihelpers.FailureWrap(err, "")
	}
}
