package generatecli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	generatecli "github.com/sukekyo26/cocoon/internal/cli/generate"
	"github.com/sukekyo26/cocoon/internal/generate/compose"
)

// TestBuildArtifacts_SharedImageTagCoversTheWrittenFiles computes the tag again
// from the written files the image is built from, so leaving one out, such as
// the entrypoint, which only a new cocoon changes, fails.
func TestBuildArtifacts_SharedImageTagCoversTheWrittenFiles(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := filepath.Join(t.TempDir(), "cocoon.toml")
	if err := os.WriteFile(cfg, []byte(`[container]
service_name = "demo"
username = "alice"
image = "ubuntu"
image_version = "24.04"
shared_image = "ghcr.io/org/app-dev"

[plugins]
enable = ["just=1.40.0"]
`), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, err := generatecli.LoadWorkspaceContext(cfg)
	if err != nil {
		t.Fatal(err)
	}
	arts, err := generatecli.BuildArtifacts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	bodies := map[string]string{}
	var scripts []compose.BuildInput
	for _, a := range arts {
		bodies[a.Rel] = a.Body
		if a.IsPluginScript() {
			name := strings.TrimPrefix(a.Rel, ".devcontainer/plugins/")
			scripts = append(scripts, compose.BuildInput{Name: name, Body: a.Body})
		}
	}
	entrypoint := bodies[".devcontainer/docker-entrypoint.sh"]
	if entrypoint == "" || len(scripts) == 0 {
		t.Fatalf("no entrypoint or no plugin script among the %d artifacts", len(arts))
	}
	want, err := compose.SharedImageRef(ctx, append([]compose.BuildInput{
		{Name: "Dockerfile", Body: bodies[".devcontainer/Dockerfile"]},
		{Name: "docker-entrypoint.sh", Body: entrypoint},
	}, scripts...))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(bodies[".devcontainer/.env"], "\nSHARED_IMAGE="+want+"\n") {
		t.Errorf(".env lacks SHARED_IMAGE=%s:\n%s", want, bodies[".devcontainer/.env"])
	}
}
