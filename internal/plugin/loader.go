package plugin

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/fsx"
)

// Load parses and validates a single plugin TOML file. The parameter is
// named tomlPath so it does not shadow the imported "path" package.
func Load(tomlPath string) (*Plugin, error) {
	data, err := fsx.ReadFile(tomlPath)
	if err != nil {
		return nil, fsx.Describe(err, fileDescription)
	}
	p, err := parsePluginTOML(tomlPath, data)
	if err != nil {
		return nil, err
	}
	dir := filepath.Dir(tomlPath)
	if err := validateMethodScripts(tomlPath, p, os.DirFS(dir), ".", dir); err != nil {
		return nil, err
	}
	return p, nil
}

// ReadPluginTOML reads the plugin.toml of id from src. label names the file in
// errors: the path on disk under pathPrefix or in the project or user layer that
// owns id, else "<id>/plugin.toml". A missing file is an error fsx.Is reads
// as fsx.KindMissing; any other read failure of a file on disk is a
// *fsx.PathError.
func ReadPluginTOML(src fs.FS, id, pathPrefix string) (data []byte, label string, err error) {
	rel := path.Join(id, "plugin.toml")
	label = rel
	onDisk := pathPrefix != ""
	if onDisk {
		label = filepath.Join(pathPrefix, id, "plugin.toml")
	} else if l, ok := src.(*LayeredFS); ok {
		if dir := l.PluginDir(id); dir != "" {
			label, onDisk = filepath.Join(dir, "plugin.toml"), true
		}
	}
	data, err = fs.ReadFile(src, rel)
	switch {
	case err == nil:
		return data, label, nil
	case fsx.Is(err, fsx.KindMissing):
		return nil, label, fmt.Errorf("read %s: %w", label, err)
	case onDisk:
		err = fsx.Classify(label, fsx.OpRead, err)
	}
	return nil, label, fsx.Describe(err, fileDescription)
}

// loadFromFS parses and validates data, the plugin.toml of id in src. label
// names the file in errors, so messages mirror Load.
func loadFromFS(src fs.FS, id, label string, data []byte) (*Plugin, error) {
	p, err := parsePluginTOML(label, data)
	if err != nil {
		return nil, err
	}
	if err := validateMethodScripts(label, p, src, id, ""); err != nil {
		return nil, err
	}
	return p, nil
}

func parsePluginTOML(label string, data []byte) (*Plugin, error) {
	var p Plugin
	if err := config.StrictUnmarshal(label, data, &p); err != nil {
		return nil, err //nolint:wrapcheck // already a *config.ValidationError.
	}
	if err := p.Validate(label); err != nil {
		return nil, err
	}
	return &p, nil
}

// validateMethodScripts enforces three invariants on every plugin:
//
//  1. [install.methods] is non-empty — every plugin declares at least one
//     install method by category name (binary / installer / apt / archive
//     per the docs/plugins.md convention; arbitrary names also accepted).
//  2. each declared method has a matching install.<name>.sh file in scriptDir.
//  3. a literal install.sh file must NOT exist. The legacy single-method
//     shape is dropped — all plugins use the same install.<name>.sh layout
//     so the loader / generator / scaffold / docs don't have to branch on
//     "declared methods" vs "implicit install.sh".
//
// The error message for a stray install.sh names the rename + plugin.toml
// edit the author needs (rather than asking them to read the docs), so a
// user-overlay plugin that pre-dates this rule gets actionable migration
// guidance the first time `cocoon gen` rejects it.
//
// hostDir is the directory on disk fsys reads, for the errors fsys does not
// classify itself; "" when it does (LayeredFS) or has none (embedded).
func validateMethodScripts(label string, p *Plugin, fsys fs.FS, scriptDir, hostDir string) error {
	a := config.NewAccumulator()
	if len(p.Install.Methods) == 0 {
		a.AddCode("err_pval_methods_required", nil, "install", "methods")
	}
	// Sort method names so the accumulator's FieldError ordering is
	// stable across runs — ValidationError.Error() summarises the first
	// entry, and a map-iteration order would make the "leading" error
	// flicker between runs.
	names := slices.Sorted(maps.Keys(p.Install.Methods))
	for _, name := range names {
		scriptPath := path.Join(scriptDir, "install."+name+".sh")
		st, statErr := stat(fsys, scriptPath, hostDir)
		switch {
		case fsx.Is(statErr, fsx.KindMissing):
			a.AddCode("err_pval_method_sh_missing", []any{name}, "install", "methods", name)
		case statErr != nil:
			// Permission / I/O failures surface as themselves so the
			// author can fix the real cause; collapsing them into
			// "does not exist" would send them on a wild-goose chase.
			a.AddCode("err_pval_method_sh_stat", []any{name, statErr}, "install", "methods", name)
		case st.IsDir():
			a.AddCode("err_pval_method_sh_not_file", []any{name}, "install", "methods", name)
		}
	}
	// A stat failure other than a missing file or a broken link (e.g. permission denied,
	// I/O error) must also block the plugin — otherwise a legacy
	// install.sh could slip through whenever its directory entry can't be
	// stat'd, silently rendering a Dockerfile that runs forbidden
	// content. Treat anything other than "definitively absent" as a
	// validation failure.
	switch _, err := stat(fsys, path.Join(scriptDir, "install.sh"), hostDir); {
	case err == nil:
		a.AddCode("err_pval_install_sh_removed", nil, "install")
	case !fsx.Is(err, fsx.KindMissing, fsx.KindBrokenLink): // a broken install.sh cannot run either
		// The sentence sits inside this key's parentheses, with advice after it.
		a.AddCode("err_pval_install_sh_stat", []any{fsx.Describe(err, nestedFileDescription)}, "install")
	}
	errs := a.Errors()
	if len(errs) == 0 {
		return nil
	}
	return &config.ValidationError{Path: label, Errors: errs}
}

// stat is fs.Stat, with an error of a file under hostDir a *fsx.PathError.
func stat(fsys fs.FS, name, hostDir string) (fs.FileInfo, error) {
	st, err := fs.Stat(fsys, name)
	if err != nil && hostDir != "" {
		err = fsx.Describe(fsx.Classify(filepath.Join(hostDir, filepath.FromSlash(name)), fsx.OpRead, err), fileDescription)
	}
	return st, err
}

// ErrNilPluginsFS lets callers distinguish "forgot to wire PluginsFS" from
// missing plugins via errors.Is.
var ErrNilPluginsFS = errors.New("plugin: source fs is nil")

// LoadEnabledFromFS loads every id in enabled (the [plugins].enable ids, in
// order) from src. An id with no plugin.toml in src is an error, not a skip:
// all such ids are returned together as a *config.ValidationError on
// configPath at plugins.enable.<index>. pathPrefix only labels plugin.toml
// errors (pass "" for the layered or embedded source). Returns ErrNilPluginsFS
// so a nil src surfaces as a clear config bug rather than a fs.Stat panic.
func LoadEnabledFromFS(
	src fs.FS, enabled []string, configPath, pathPrefix string,
) (map[string]*Plugin, error) {
	if src == nil {
		return nil, ErrNilPluginsFS
	}
	out := make(map[string]*Plugin, len(enabled))
	missing := config.NewAccumulator()
	for i, id := range enabled {
		if code, args, ok := NotDirectoryError(src, id, true); ok {
			missing.AddCode(code, args, "plugins", "enable", strconv.Itoa(i))
			continue
		}
		data, label, err := ReadPluginTOML(src, id, pathPrefix)
		if fsx.Is(err, fsx.KindMissing) {
			code, args := MissingPluginError(src, id, true)
			missing.AddCode(code, args, "plugins", "enable", strconv.Itoa(i))
			continue
		}
		if err != nil {
			return nil, err
		}
		p, err := loadFromFS(src, id, label, data)
		if err != nil {
			return nil, fmt.Errorf("load plugin %q: %w", id, err)
		}
		out[id] = p
	}
	if errs := missing.Errors(); len(errs) > 0 {
		return nil, &config.ValidationError{Path: configPath, Errors: errs}
	}
	return out, nil
}

// MissingPluginError returns the i18n code and args for an id whose plugin.toml
// src lacks. It tells apart an id no layer has from one whose project or user
// directory lacks plugin.toml: such a directory still claims the id, so it
// hides a user or built-in plugin of the same id below it. fromEnable says that
// id comes from [plugins].enable, so that removing it from there is advice.
func MissingPluginError(src fs.FS, id string, fromEnable bool) (code string, args []any) {
	l, ok := src.(*LayeredFS)
	if !ok {
		return "err_field_plugins_enable_unknown_plugin", []any{id}
	}
	dir := l.PluginDir(id)
	if dir == "" {
		return "err_field_plugins_enable_unknown_plugin", []any{id}
	}
	switch hidden, hiddenDir := l.HiddenLayer(id); hidden {
	case SourceUser:
		return "err_field_plugins_enable_hides_user", []any{id, dir, hiddenDir}
	case SourceEmbedded:
		return "err_field_plugins_enable_hides_builtin", []any{id, dir}
	}
	if !fromEnable {
		return "err_plugin_dir_no_plugin_toml", []any{id, dir}
	}
	return "err_field_plugins_enable_no_plugin_toml", []any{id, dir}
}

// NotDirectoryError returns the i18n code and args when the project or user
// entry that owns id in src is not a plugin directory (a file, a link to a
// file, a broken link); ok is false otherwise. Like a directory without
// plugin.toml, such an entry hides a plugin of the same id in a lower layer.
// Args are the id, why the entry is not one (a *fsx.PathError) and the hidden
// user plugin's directory. fromEnable is as in [MissingPluginError].
func NotDirectoryError(src fs.FS, id string, fromEnable bool) (code string, args []any, ok bool) {
	l, isLayered := src.(*LayeredFS)
	if !isLayered {
		return "", nil, false
	}
	why, found := l.notDirs[id]
	if !found {
		return "", nil, false
	}
	hidden, hiddenDir := l.HiddenLayer(id)
	switch {
	case hidden == SourceUser:
		code = "err_plugin_entry_hides_user"
	case hidden == SourceEmbedded:
		code = "err_plugin_entry_hides_builtin"
	case fromEnable:
		code = "err_plugin_entry_enable"
	default:
		code = "err_plugin_entry_dir"
	}
	why = fsx.Describe(why, fsx.Description{Role: fsx.RolePluginDir, Flag: "", Entry: false, Command: "", NoRerun: true})
	return code, []any{id, why, hiddenDir}, true
}
