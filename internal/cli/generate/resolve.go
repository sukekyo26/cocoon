package generatecli

import (
	"path/filepath"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/fsx"
)

// ResolveConfig returns the config file of gen, gen workspace and lock:
// the --config value (flag) as an absolute path, else the one Discover
// finds from cwd. A --config value that is not a config file your user can
// read is a usage error naming the path.
func ResolveConfig(flag string) (string, error) {
	if flag != "" {
		abs, err := filepath.Abs(flag)
		if err != nil {
			return "", clihelpers.FailureWrap(err, "err_resolve_config")
		}
		err = fsx.Check(abs, fsx.Target{Want: fsx.WantFile, There: fsx.ThereRead, Missing: fsx.MissingFail})
		if err != nil {
			d := fsx.Description{Role: fsx.RoleConfig, Entry: false, Command: "", NoRerun: false}
			return "", clihelpers.UsageWrap(fsx.WithFlag(fsx.Describe(err, d), "--config", abs), "")
		}
		return abs, nil
	}
	cwd, err := clihelpers.Getwd()
	if err != nil {
		return "", err
	}
	found, err := config.Discover(cwd)
	if err != nil {
		return "", clihelpers.FailureWrap(err, "")
	}
	if found == "" {
		return "", clihelpers.UsageErr("err_workspace_not_found", cwd)
	}
	return found, nil
}
