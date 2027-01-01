package gencli

import (
	"cmp"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"charm.land/huh/v2"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/fsx"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/generate/codeworkspace"
	"github.com/sukekyo26/cocoon/internal/i18n"
)

// Test seams: the prompts read only from a terminal.
var (
	ensurePromptable = clihelpers.EnsurePromptable
	runField         = clihelpers.RunField
)

// askWorkspaceName asks for the name of the file, an empty answer being
// suggested, and again in the same prompt when the file of that name cannot be
// edited.
func askWorkspaceName(cat *i18n.Catalog, outDir, suggested string) (string, error) {
	name := suggested
	check := func(s string) error {
		s = cmp.Or(s, suggested)
		if !config.IsValidFileName(s) {
			return errors.New(cat.Msg("gen_workspace_name_chars")) //nolint:err113 // user-facing prompt
		}
		_, err := readWorkspaceFile(filepath.Join(outDir, s+workspaceExt))
		var loc i18n.Localizer
		if errors.As(err, &loc) {
			return errors.New(loc.Localize(cat)) //nolint:err113 // user-facing prompt
		}
		return err
	}
	err := runField(huh.NewInput().
		Title(cat.Msg("gen_workspace_prompt_name", suggested)). // TERM=dumb shows the title alone
		Description(cat.Msg("gen_workspace_desc_name")).
		Validate(check).
		Value(&name))
	if err != nil {
		return "", err
	}
	return cmp.Or(name, suggested), nil
}

// folderRow is one row of the folder prompt: folder number entry of the file,
// or with entry -1 the directory at path.
type folderRow struct {
	label  string
	entry  int
	path   string
	chosen bool
}

// askFolders asks for the folders, those of the current file chosen already.
func askFolders(
	cat *i18n.Catalog, ctx *generate.WorkspaceContext, outDir string, current *workspaceFile,
) (codeworkspace.Change, error) {
	candidates, err := folderCandidates(cat, ctx)
	if err != nil {
		return newChange(), err
	}
	rows := folderRows(cat, candidates, current.entries(), outDir)
	options := make([]huh.Option[string], len(rows))
	var picked []string
	for i, r := range rows {
		options[i] = huh.NewOption(r.label, strconv.Itoa(i))
		if r.chosen {
			picked = append(picked, strconv.Itoa(i))
		}
	}
	description := ""
	if ctx.WS.Workspace.IsNestedMount() {
		description = cat.Msg("gen_workspace_desc_folders_project_only", printable(codeworkspace.BaseName(ctx.ProjectDir)))
	}
	title := cat.Msg("gen_workspace_prompt_folders", filepath.Base(current.path))
	field := clihelpers.NewFitMultiSelect(title, description, options, &picked)
	field.Validate(func(s []string) error {
		if len(s) == 0 {
			return errors.New(cat.Msg("gen_workspace_choose_one")) //nolint:err113 // user-facing prompt
		}
		return nil
	})
	if err := runField(field); err != nil {
		return newChange(), err
	}
	if len(picked) == 0 {
		return newChange(), clihelpers.UsageErr("gen_workspace_choose_one")
	}
	return changeToRows(rows, picked, outDir)
}

func changeToRows(rows []folderRow, picked []string, outDir string) (codeworkspace.Change, error) {
	change := newChange()
	for i, r := range rows {
		chosen := slices.Contains(picked, strconv.Itoa(i))
		switch {
		case r.entry >= 0 && !chosen:
			change.Drop[r.entry] = true
		case r.entry < 0 && chosen:
			entry, err := codeworkspace.Resolve(r.path, "", outDir, outDir, "")
			if err != nil {
				// The only error an absolute path is left with.
				return change, clihelpers.FailureErr("err_genws_folder_not_utf8", r.path)
			}
			change.Add = append(change.Add, entry)
		}
	}
	return change, nil
}

// candidate is a directory offered by the folder prompt.
type candidate struct{ path, label string }

// mountedDir is the directory whose folders are offered: the one the container
// mounts, or the parent of the project when the project alone is mounted.
func mountedDir(ctx *generate.WorkspaceContext) string {
	if ctx.WS.Workspace.IsNestedMount() {
		return filepath.Dir(ctx.ProjectDir)
	}
	return filepath.Join(ctx.ProjectDir, ctx.WS.Workspace.MountRootOrDefault())
}

// folderCandidates are the directories right below mountedDir, by name, after
// the one that is or holds the project. Hidden ones and symbolic links are left
// out, as the target of a link may not be in the container.
func folderCandidates(cat *i18n.Catalog, ctx *generate.WorkspaceContext) ([]candidate, error) {
	dir := mountedDir(ctx)
	items, err := os.ReadDir(dir)
	if err != nil {
		return nil, clihelpers.FailureErr("err_genws_list_dir", dir, fsx.Classify(dir, fsx.OpRead, err))
	}
	own, key := ctx.ProjectDir, "gen_workspace_this_project"
	for own != dir && filepath.Dir(own) != dir {
		own, key = filepath.Dir(own), "gen_workspace_holds_project"
	}
	out := []candidate{{path: own, label: cat.Msg(key, printable(codeworkspace.BaseName(own)))}}
	for _, item := range items {
		path := filepath.Join(dir, item.Name())
		if item.IsDir() && !strings.HasPrefix(item.Name(), ".") && path != own {
			out = append(out, candidate{path: path, label: printable(item.Name())})
		}
	}
	return out, nil
}

// folderRows are the folders of the file, all chosen, then the candidates that
// are not among them. Without a folder in the file the first candidate, the
// project, is chosen. No two rows have the same label.
func folderRows(
	cat *i18n.Catalog, candidates []candidate, entries []codeworkspace.Entry, outDir string,
) []folderRow {
	labels := map[string]string{}
	for _, c := range candidates {
		labels[c.path] = c.label
	}
	var rows []folderRow
	inFile := map[string]bool{}
	for i, e := range entries {
		location, isPath := e.Location(outDir)
		label, offered := labels[location]
		if !offered || inFile[location] || nameOf(e, outDir) != codeworkspace.BaseName(location) {
			label = entryLabel(cat, e, outDir)
		}
		if isPath {
			inFile[location] = true
		}
		rows = append(rows, folderRow{label: label, entry: i, path: "", chosen: true})
	}
	for i, c := range candidates {
		if !inFile[c.path] {
			rows = append(rows, folderRow{label: c.label, entry: -1, path: c.path, chosen: i == 0 && len(entries) == 0})
		}
	}
	used := map[string]bool{}
	for i := range rows {
		label := rows[i].label
		for n := 2; used[label]; n++ {
			label = rows[i].label + " #" + strconv.Itoa(n)
		}
		used[label], rows[i].label = true, label
	}
	return rows
}

// nameOf is the name VS Code shows for e.
func nameOf(e codeworkspace.Entry, outDir string) string {
	if e.Name != "" {
		return e.Name
	}
	if location, isPath := e.Location(outDir); isPath {
		return codeworkspace.BaseName(location)
	}
	return e.URI
}

func entryName(e codeworkspace.Entry, outDir string) string { return printable(nameOf(e, outDir)) }

// entryLabel names e with its path or URI, and says when nothing is there.
func entryLabel(cat *i18n.Catalog, e codeworkspace.Entry, outDir string) string {
	name := entryName(e, outDir)
	location, isPath := e.Location(outDir)
	if !isPath {
		if e.Name == "" {
			return name
		}
		return cat.Msg("gen_workspace_folder_at", name, printable(e.URI))
	}
	key := "gen_workspace_folder_at"
	if _, err := os.Stat(location); fsx.Is(err, fsx.KindMissing) {
		key = "gen_workspace_folder_missing"
	}
	return cat.Msg(key, name, printable(e.Path))
}

// printable is s with U+FFFD for each character that a terminal would act on
// or not show: names come from files cocoon did not write.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsGraphic(r) {
			return r
		}
		return unicode.ReplacementChar
	}, s)
}
