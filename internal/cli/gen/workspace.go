package gencli

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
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

const (
	workspaceCommand = "cocoon gen workspace"
	workspaceExt     = ".code-workspace"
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
	if nameFlag != "" && !config.IsValidFileName(nameFlag) {
		return clihelpers.UsageErr("gen_workspace_invalid_name", nameFlag)
	}
	wanted, err := resolveFolderFlags(folderFlags, ctx.ProjectDir, outDir)
	if err != nil {
		return err
	}
	ask := len(wanted) == 0
	if ask {
		if err = ensurePromptable("err_genws_no_tty"); err != nil {
			return err
		}
	}
	name := nameFlag
	if name == "" {
		name = defaultWorkspaceName(ctx.ProjectDir)
		if ask {
			if name, err = askWorkspaceName(cat, outDir, name); err != nil {
				return err
			}
		}
	}
	current, err := readWorkspaceFile(filepath.Join(outDir, name+workspaceExt))
	if err != nil {
		return err
	}
	var change codeworkspace.Change
	if ask {
		if change, err = askFolders(cat, ctx, outDir, current); err != nil {
			return err
		}
	} else {
		change = changeToFolders(current.entries(), wanted, outDir)
	}
	return writeWorkspaceFile(log, cat, current, change)
}

// defaultWorkspaceName is the name of the project directory, or "workspace"
// when that cannot name the file.
func defaultWorkspaceName(projectDir string) string {
	if name := filepath.Base(projectDir); config.IsValidFileName(name) {
		return name
	}
	return "workspace"
}

// workspaceFile is the file at path as it was before the questions; file is
// nil when nothing is there.
type workspaceFile struct {
	path string
	src  []byte
	perm fs.FileMode
	file *codeworkspace.File
}

func (w *workspaceFile) entries() []codeworkspace.Entry {
	if w.file == nil {
		return nil
	}
	return w.file.Entries()
}

// readWorkspaceFile fails where cocoon could not write path, or not edit the
// file there without losing something of it.
func readWorkspaceFile(path string) (*workspaceFile, error) {
	fail := func(err error) (*workspaceFile, error) {
		err = fsx.Classify(path, fsx.OpRead, err)
		return nil, clihelpers.TargetErr(err, fsx.RoleCodeWorkspace, workspaceCommand)
	}
	err := fsx.CheckWrite(path, fsx.Target{Want: fsx.WantFile, There: fsx.ThereReplace, Missing: fsx.MissingCreate})
	if err != nil {
		return fail(err)
	}
	w := &workspaceFile{path: path, src: nil, perm: 0o644, file: nil}
	info, err := os.Lstat(path)
	switch {
	case fsx.Is(err, fsx.KindMissing):
		return w, nil
	case err != nil:
		return fail(err)
	case info.Mode().Type() == fs.ModeSymlink:
		to, lerr := os.Readlink(path)
		if lerr != nil {
			return fail(lerr)
		}
		if !filepath.IsAbs(to) {
			to = filepath.Join(filepath.Dir(path), to)
		}
		return nil, clihelpers.FailureErr("err_genws_symlink", path, to)
	}
	w.perm = info.Mode().Perm()
	if w.src, err = fsx.ReadFile(path); err != nil {
		return fail(err)
	}
	if w.file, err = codeworkspace.Parse(w.src); err != nil {
		return nil, clihelpers.FailureErr("err_genws_unreadable_file", path, err)
	}
	return w, nil
}

// writeWorkspaceFile does change on current and says what changed. It stops
// when the file is no longer the one current was read from.
func writeWorkspaceFile(
	log *logx.Logger, cat *i18n.Catalog, current *workspaceFile, change codeworkspace.Change,
) error {
	var body []byte
	var err error
	if current.file == nil {
		body, err = codeworkspace.New(change.Add)
	} else {
		body, err = current.file.Edit(change)
	}
	if err != nil {
		return clihelpers.FailureWrap(err, "err_genws_edit", current.path)
	}
	cwd, _ := os.Getwd() //nolint:errcheck // cwd is best-effort for pretty-printing only.
	shown := clihelpers.DisplayPath(cwd, current.path)
	if current.file != nil && bytes.Equal(body, current.src) {
		log.Success(cat.Msg("gen_workspace_unchanged", shown))
		return nil
	}
	now, err := readWorkspaceFile(current.path)
	if err != nil {
		return err
	}
	if !bytes.Equal(now.src, current.src) {
		return clihelpers.FailureErr("err_genws_changed_meanwhile", current.path)
	}
	//nolint:gosec // a directory of the project, as readable as the rest of it
	if err := os.MkdirAll(filepath.Dir(current.path), 0o755); err != nil {
		err = fsx.Classify(current.path, fsx.OpCreate, err)
		return clihelpers.TargetErr(err, fsx.RoleCodeWorkspace, workspaceCommand)
	}
	if err := fsx.AtomicWriteFile(current.path, body, now.perm); err != nil {
		return clihelpers.TargetErr(err, fsx.RoleCodeWorkspace, workspaceCommand)
	}
	if current.file == nil {
		log.Success(cat.Msg("gen_workspace_created", shown))
	} else {
		log.Success(cat.Msg("gen_workspace_edited", shown))
		logFolderChange(log, current, change)
	}
	log.Info("")
	log.Info(log.Bold(cat.Msg("gen_workspace_next_header")))
	log.Info(cat.Msg("gen_workspace_next_step", clihelpers.CommandPath(cwd, current.path)))
	return nil
}

func logFolderChange(log *logx.Logger, current *workspaceFile, change codeworkspace.Change) {
	dir := filepath.Dir(current.path)
	for i, e := range current.entries() {
		if r, ok := change.Replace[i]; ok {
			log.Info("  " + entryName(e, dir) + " → " + entryName(r, dir))
		}
	}
	for _, e := range change.Add {
		log.Info("  + " + entryName(e, dir))
	}
	for i, e := range current.entries() {
		if change.Drop[i] {
			log.Info("  - " + entryName(e, dir))
		}
	}
}

// wantedFolder is one folder of the --folder flags.
type wantedFolder struct {
	entry    codeworkspace.Entry
	location string
	named    bool // the flag gives the name
}

// resolveFolderFlags reads the --folder values, "<path>" or "<path>=<name>". A
// folder given twice stays once, at its first place, with the last name given.
func resolveFolderFlags(flags []string, projectDir, outDir string) ([]wantedFolder, error) {
	if len(flags) == 0 {
		return nil, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, clihelpers.FailureWrap(err, "err_genws_resolve_home")
	}
	var out []wantedFolder
	for _, raw := range flags {
		if raw == "" {
			return nil, clihelpers.UsageErr("err_genws_folder_empty")
		}
		path, name, _ := strings.Cut(raw, "=")
		entry, err := codeworkspace.Resolve(path, name, projectDir, outDir, home)
		switch {
		case errors.Is(err, codeworkspace.ErrEmptyPath):
			return nil, clihelpers.UsageErr("err_genws_folder_empty_path", raw)
		case errors.Is(err, codeworkspace.ErrUserHome):
			return nil, clihelpers.UsageErr("err_genws_folder_user_home", raw)
		case errors.Is(err, codeworkspace.ErrNotUTF8):
			return nil, clihelpers.UsageErr("err_genws_folder_not_utf8", raw)
		case err != nil:
			return nil, clihelpers.UsageWrap(err, "err_genws_folder", raw)
		}
		location, _ := entry.Location(outDir) // an entry of Resolve has a path
		w := wantedFolder{entry: entry, location: location, named: name != ""}
		if i := indexOfLocation(out, location); i < 0 {
			out = append(out, w)
		} else if w.named {
			out[i] = w
		}
	}
	return out, nil
}

func indexOfLocation(folders []wantedFolder, location string) int {
	for i, w := range folders {
		if w.location == location {
			return i
		}
	}
	return -1
}

// changeToFolders makes the folders of a file exactly wanted. One that is there
// already stays as it is written, unless a flag gives it another name.
func changeToFolders(entries []codeworkspace.Entry, wanted []wantedFolder, outDir string) codeworkspace.Change {
	change := newChange()
	there := make([][]int, len(wanted)) // the entries at the location of each
	for i, e := range entries {
		w := -1
		if location, ok := e.Location(outDir); ok {
			w = indexOfLocation(wanted, location)
		}
		if w < 0 {
			change.Drop[i] = true
			continue
		}
		there[w] = append(there[w], i)
	}
	for w, folder := range wanted {
		if len(there[w]) == 0 {
			change.Add = append(change.Add, folder.entry)
			continue
		}
		named := false
		for _, i := range there[w] {
			named = named || nameOf(entries[i], outDir) == folder.entry.Name
		}
		if folder.named && !named {
			change.Replace[there[w][0]] = folder.entry
		}
	}
	return change
}

func newChange() codeworkspace.Change {
	return codeworkspace.Change{Drop: map[int]bool{}, Replace: map[int]codeworkspace.Entry{}, Add: nil}
}
