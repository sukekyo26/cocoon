package gencli_test

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
)

const sharedImageTOML = `[container]
service_name = "demo"
username = "alice"
image = "ubuntu"
image_version = "24.04"
shared_image = "ghcr.io/org/app-dev"

[plugins]
enable = ["just=1.40.0"]
`

func readDev(t *testing.T, work, rel string) string {
	t.Helper()
	body, err := os.ReadFile(devPath(work, rel))
	mustDo(t, err)
	return string(body)
}

// regen writes body as the config file and runs gen.
func regen(t *testing.T, work, body string) (stdout string) {
	t.Helper()
	mustDo(t, os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte(body), 0o600))
	stdout, stderr, err := runGenArgs(t)
	if err != nil {
		t.Fatalf("gen: %v\nstderr:\n%s", err, stderr)
	}
	return stdout
}

// TestGen_SharedImage pins that one tag goes into the compose file and .env,
// and which settings change it.
//
//nolint:paralleltest // setupGenCheck uses t.Setenv + t.Chdir
func TestGen_SharedImage(t *testing.T) {
	work := setupGenCheck(t, sharedImageTOML)
	tag := func() string {
		t.Helper()
		m := regexp.MustCompile(`(?m)^SHARED_IMAGE=(ghcr\.io/org/app-dev:[0-9a-f]{16})$`).FindStringSubmatch(readDev(t, work, ".env"))
		if m == nil {
			t.Fatalf("no SHARED_IMAGE in .env:\n%s", readDev(t, work, ".env"))
		}
		if want := "    image: \"" + m[1] + "\"\n"; !strings.Contains(readDev(t, work, "docker-compose.yml"), want) {
			t.Errorf("docker-compose.yml lacks %q", want)
		}
		return m[1]
	}
	first := tag()
	if !strings.Contains(readDev(t, work, "devcontainer.json"), `"initializeCommand": "./.devcontainer/manage.sh prepare"`) {
		t.Error("devcontainer.json does not run manage.sh prepare")
	}
	if _, stderr, err := runGenArgs(t, "--check"); err != nil {
		t.Errorf("gen --check right after gen: %v\n%s", err, stderr)
	}
	for _, tc := range []struct {
		name, add string
		changes   bool
	}{
		{"ports", "\n[ports]\nforward = [\"3000:3000\"]\n", false},
		{"env", "\n[env]\nA = \"b\"\n", false},
		{"resources", "\n[container.resources]\nmemory = \"2g\"\n", false},
		{"devcontainer", "\n[devcontainer]\nremoteEnv = { A = \"b\" }\n", false},
		{"mount below the home", "\n[[mounts]]\nsource = \"./d\"\ntarget = \"/home/alice/d\"\n", true},
		{"apt package", "\n[apt]\npackages = [\"tree\"]\n", true},
	} {
		regen(t, work, sharedImageTOML+tc.add)
		if got := tag(); (got != first) != tc.changes {
			t.Errorf("%s: tag %s, was %s; want a change = %v", tc.name, got, first, tc.changes)
		}
	}
	// The install scripts are outside the Dockerfile.
	regen(t, work, sharedImageTOML)
	dockerfile := readDev(t, work, "Dockerfile")
	dir := filepath.Join(work, ".cocoon", "plugins", "just")
	mustDo(t, os.MkdirAll(dir, 0o755))
	src := filepath.Join("..", "..", "plugin", "catalog", "just")
	copyPluginWithComment(t, filepath.Join(repoGenDir, src), dir)
	regen(t, work, sharedImageTOML)
	if readDev(t, work, "Dockerfile") != dockerfile {
		t.Fatal("the Dockerfile changed; the case no longer tests the script alone")
	}
	if tag() == first {
		t.Error("the tag did not change with a plugin's install script")
	}
}

// repoGenDir is this package's directory, read before a test changes directory.
var repoGenDir = func() string {
	dir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	return dir
}()

// copyPluginWithComment copies a plugin, adding a comment line to its scripts.
func copyPluginWithComment(t *testing.T, src, dst string) {
	t.Helper()
	entries, err := os.ReadDir(src)
	mustDo(t, err)
	for _, e := range entries {
		body, err := os.ReadFile(filepath.Join(src, e.Name()))
		mustDo(t, err)
		if strings.HasSuffix(e.Name(), ".sh") {
			body = append(body, "# changed\n"...)
		}
		mustDo(t, os.WriteFile(filepath.Join(dst, e.Name()), body, 0o600)) //nolint:gosec // under t.TempDir
	}
}

// TestGen_SharedImageDropped pins that gen --check finds the build file cocoon
// wrote once shared_image is gone, that gen deletes it, and that a file of the
// user's by that name stays.
//
//nolint:paralleltest // setupGenCheck uses t.Setenv + t.Chdir
func TestGen_SharedImageDropped(t *testing.T) {
	const rel = "docker-compose.build.yml"
	plain := strings.Replace(sharedImageTOML, "shared_image = \"ghcr.io/org/app-dev\"\n", "", 1)
	work := setupGenCheck(t, sharedImageTOML)
	readDev(t, work, rel)

	mustDo(t, os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte(plain), 0o600))
	_, _, err := runGenArgs(t, "--check")
	if !errors.Is(err, clihelpers.ErrOutOfDate) || !strings.Contains(err.Error(), rel+" (cocoon gen deletes it)") {
		t.Errorf("gen --check = %v, want ErrOutOfDate naming %s", err, rel)
	}
	if out := regen(t, work, plain); !strings.Contains(out, "removed .devcontainer/"+rel) {
		t.Errorf("gen does not say it removed %s:\n%s", rel, out)
	}
	if _, err := os.Lstat(devPath(work, rel)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("%s is still there (%v)", rel, err)
	}
	for _, f := range []string{"docker-compose.yml", ".env", "devcontainer.json"} {
		if body := readDev(t, work, f); strings.Contains(body, "app-dev") || strings.Contains(body, "manage.sh") {
			t.Errorf("%s still has the shared image:\n%s", f, body)
		}
	}

	for name, mine := range map[string]string{
		"written by hand":              "services: {}\n",
		"copied from the compose file": readDev(t, work, "docker-compose.yml"),
	} {
		mustDo(t, os.WriteFile(devPath(work, rel), []byte(mine), 0o600))
		if _, stderr, err := runGenArgs(t, "--check"); err != nil {
			t.Errorf("%s: gen --check: %v\n%s", name, err, stderr)
		}
		regen(t, work, plain)
		if got := readDev(t, work, rel); got != mine {
			t.Errorf("%s: gen changed the user's own file: %q", name, got)
		}
	}
}

// TestGen_SharedImageSkelFromTheOutputDir pins that with --output the tag
// follows the skel source there, which is what the build copies, and not the
// one beside the config file.
//
//nolint:paralleltest // setupGenCheck uses t.Setenv + t.Chdir
func TestGen_SharedImageSkelFromTheOutputDir(t *testing.T) {
	work := setupGenCheck(t, sharedImageTOML)
	out := filepath.Join(work, "out")
	mustDo(t, os.Mkdir(out, 0o755))
	mustDo(t, os.WriteFile(filepath.Join(work, "cocoon.toml"),
		[]byte(sharedImageTOML+"\n[[container.skel]]\nsource = \"dot\"\ntarget = \".dot\"\n"), 0o600))
	env := func(projectBody, outBody string) string {
		t.Helper()
		mustDo(t, os.WriteFile(filepath.Join(work, "dot"), []byte(projectBody), 0o600))
		mustDo(t, os.WriteFile(filepath.Join(out, "dot"), []byte(outBody), 0o600))
		if _, stderr, err := runGenArgs(t, "--output", out); err != nil {
			t.Fatalf("gen --output: %v\n%s", err, stderr)
		}
		return readDev(t, out, ".env")
	}
	first := env("one", "one")
	if env("two", "one") != first {
		t.Error("the tag follows the file beside the config file")
	}
	if env("one", "two") == first {
		t.Error("the tag does not follow the file in the output directory")
	}
}
