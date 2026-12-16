package plugin

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/sukekyo26/cocoon/internal/config"
)

// UserPluginsDir is the LayeredFS user-layer root (~/.cocoon/plugins).
func UserPluginsDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home dir: %w", err)
	}
	return filepath.Join(home, ".cocoon", "plugins"), nil
}

// ProjectPluginsDir is the LayeredFS project-layer root for the workspace
// whose config file lives at wsPath: <project root>/.cocoon/plugins, the
// root being config.ProjectRoot(wsPath) like a WorkspaceContext's ProjectDir.
func ProjectPluginsDir(wsPath string) string {
	return filepath.Join(config.ProjectRoot(wsPath), ".cocoon", "plugins")
}
