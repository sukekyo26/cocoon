package plugincli

import (
	"errors"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/fsx"
	"github.com/sukekyo26/cocoon/internal/plugin"
)

// ErrWorkspaceNotFound lets callers map "outside a cocoon project" to
// clihelpers.ErrUsage and genuine system failures to clihelpers.ErrFailure.
var ErrWorkspaceNotFound = errors.New("config file not found in tree")

// resolveLayered drops the project layer silently when no config file
// is discoverable (read-only views like list/show still work from
// embedded + user alone).
func resolveLayered() (*plugin.LayeredFS, error) {
	embedded, err := plugin.CatalogFS()
	if err != nil {
		return nil, clihelpers.FailureWrap(err, "")
	}
	userDir, err := plugin.UserPluginsDir()
	if err != nil {
		return nil, clihelpers.FailureWrap(err, "")
	}
	projectDir, projErr := projectPluginsDir()
	switch {
	case errors.Is(projErr, ErrWorkspaceNotFound):
		projectDir = ""
	case projErr != nil:
		// Surface system errors (Getwd / stat); don't pretend the layer
		// is just absent.
		return nil, clihelpers.FailureWrap(projErr, "")
	}
	layered, err := plugin.NewLayeredFS(embedded, userDir, projectDir)
	if err != nil {
		return nil, clihelpers.FailureWrap(err, "")
	}
	return layered, nil
}

// projectPluginsDir returns ErrWorkspaceNotFound when discovery walks all
// the way up without finding the config file (caller is outside a cocoon
// project), and an error that says what to do for genuine system failures.
func projectPluginsDir() (string, error) {
	cwd, err := clihelpers.Getwd()
	if err != nil {
		return "", err
	}
	wsPath, err := config.Discover(cwd)
	if err != nil {
		return "", err //nolint:wrapcheck // a *fsx.PathError or the two-configs error names the path.
	}
	if wsPath == "" {
		return "", ErrWorkspaceNotFound
	}
	return plugin.ProjectPluginsDir(wsPath), nil
}

// loadPluginFromLayer reads and decodes the plugin.toml of id, which a layer must
// own ([plugin.LayeredFS.Source]), without validating it. Errors name the file on
// disk as gen's do, but never mention [plugins].enable: these commands take an id that need not be listed there.
func loadPluginFromLayer(layered *plugin.LayeredFS, id string) (*plugin.Plugin, error) {
	if code, args, ok := plugin.NotDirectoryError(layered, id, false); ok {
		return nil, clihelpers.FailureErr(code, args...)
	}
	data, label, err := plugin.ReadPluginTOML(layered, id, "")
	if fsx.Is(err, fsx.KindMissing) {
		code, args := plugin.MissingPluginError(layered, id, false)
		return nil, clihelpers.FailureErr(code, args...)
	}
	if err != nil {
		return nil, err //nolint:wrapcheck // a *fsx.PathError already names the file.
	}
	var p plugin.Plugin
	if uerr := config.StrictUnmarshal(label, data, &p); uerr != nil {
		return nil, uerr //nolint:wrapcheck // a *config.ValidationError already names the file.
	}
	return &p, nil
}
