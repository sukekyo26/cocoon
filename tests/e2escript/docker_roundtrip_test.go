package e2escript_test

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// composeCallRe matches a docker compose call: docker followed by compose, a
// docker continued on the next line, or the v1 docker-compose binary (but not
// the docker-compose.yml file name).
var composeCallRe = regexp.MustCompile(`\bdocker(\s+compose\b|\s*\\$)|\bdocker-compose\s`)

// TestDockerRoundtrip_ComposeGoesThroughDC pins that every docker compose call
// in e2e/docker-roundtrip.sh, the EXIT traps that run down -v included, goes
// through dc(), which passes the .env project name with -p: compose otherwise
// takes a COMPOSE_PROJECT_NAME from the caller's shell and tears down that
// project's containers and volumes.
func TestDockerRoundtrip_ComposeGoesThroughDC(t *testing.T) {
	t.Parallel()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	body, err := os.ReadFile(filepath.Join(filepath.Dir(thisFile), "..", "..", "e2e", "docker-roundtrip.sh"))
	if err != nil {
		t.Fatal(err)
	}
	const want = `docker compose -p "$project" -f .devcontainer/docker-compose.yml "$@"`
	var calls []string
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#") || !composeCallRe.MatchString(line) {
			continue
		}
		calls = append(calls, line)
	}
	if len(calls) != 1 || calls[0] != want {
		t.Errorf("docker compose calls = %q, want only dc()'s %q", calls, want)
	}
}

// roundtripCocoon writes a fake cocoon for docker-roundtrip.sh into dir and
// returns its path. init writes a cocoon.toml with [workspace]. gen copies the
// cocoon.toml it reads to dir/gen.toml and writes what docker-roundtrip.sh
// reads up to its docker-entrypoint.sh check: the Dockerfile with the scripts
// in COPY heredocs when the toml asks for inline and honorInline is set, else
// the Dockerfile and the scripts in .devcontainer/plugins/. Each call's
// command goes to dir/calls.
func roundtripCocoon(t *testing.T, dir string, honorInline bool) string {
	t.Helper()
	inline := "false"
	if honorInline {
		inline = `grep -qx 'plugin_scripts = "inline"' cocoon.toml`
	}
	p := filepath.Join(dir, "cocoon")
	writeFake(t, p, `#!/bin/sh
set -e
echo "$1" >>'`+dir+`/calls'
case "$1" in
init)
  printf '[workspace]\nmount_root = "."\n\n[container]\nservice_name = "dev"\n' >cocoon.toml
  ;;
gen)
  cp cocoon.toml '`+dir+`/gen.toml'
  mkdir -p .devcontainer
  printf 'services: {}\n' >.devcontainer/docker-compose.yml
  if `+inline+`; then
    printf '%s\n' 'FROM scratch AS plugin-scripts' "COPY --chmod=755 <<'COCOON_PLUGIN_EOF' /helm/install.binary.sh" 'echo helm' COCOON_PLUGIN_EOF >.devcontainer/Dockerfile
  else
    mkdir -p .devcontainer/plugins/helm
    echo 'echo helm' >.devcontainer/plugins/helm/install.binary.sh
    printf '%s\n' 'FROM scratch AS plugin-scripts' 'COPY --chmod=755 .devcontainer/plugins /' >.devcontainer/Dockerfile
  fi
  ;;
esac
`)
	return p
}

// TestDockerRoundtrip_PluginScripts pins how docker-roundtrip.sh takes
// PLUGIN_SCRIPTS: inline puts plugin_scripts = "inline" once under
// [workspace] and goes on past the check after gen; unset writes no
// plugin_scripts; a gen that still writes plugins/ fails that check; and an
// unknown value stops it before cocoon runs.
func TestDockerRoundtrip_PluginScripts(t *testing.T) {
	t.Parallel()
	const (
		pastCheck = "+ test -f .devcontainer/docker-compose.yml"
		checkFail = "PLUGIN_SCRIPTS=inline: the generated Dockerfile does not hold the scripts in COPY heredocs"
		inlineRow = `plugin_scripts = "inline"`
	)
	cases := []struct {
		name        string
		env         []string
		honorInline bool
		wantInline  bool // gen got inlineRow right under [workspace]
		wantPast    bool // the run got past the check after gen
		wantOut     string
		wantNoCall  bool // cocoon never ran
	}{
		{name: "inline", env: []string{"PLUGIN_SCRIPTS=inline"}, honorInline: true, wantInline: true, wantPast: true},
		{name: "unset", honorInline: true, wantPast: true},
		{name: "empty", env: []string{"PLUGIN_SCRIPTS="}, honorInline: true, wantPast: true},
		{name: "gen ignores inline", env: []string{"PLUGIN_SCRIPTS=inline"}, wantInline: true, wantOut: checkFail},
		{name: "unknown", env: []string{"PLUGIN_SCRIPTS=Inline"}, honorInline: true, wantOut: "unknown PLUGIN_SCRIPTS: Inline", wantNoCall: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fakes := t.TempDir()
			cocoon := roundtripCocoon(t, fakes, tc.honorInline)
			cmd := exec.CommandContext(t.Context(), "bash", filepath.Join(repoRoot(t), "e2e", "docker-roundtrip.sh")) //nolint:gosec // the repo's own script
			cmd.Dir = t.TempDir()
			cmd.Env = append([]string{
				"COCOON=" + cocoon, "PRESET=single", "PLUGIN=helm", "IMAGE=debian", "IMAGE_VERSION=12",
				"HOME=" + t.TempDir(), "PATH=" + os.Getenv("PATH"),
			}, tc.env...)
			outB, err := combinedOutput(cmd)
			out := string(outB)
			if err == nil {
				t.Fatalf("docker-roundtrip.sh succeeded past the fake gen:\n%s", out)
			}
			if got := strings.Contains(out, pastCheck); got != tc.wantPast {
				t.Errorf("got past the check after gen = %v, want %v\n%s", got, tc.wantPast, out)
			}
			if tc.wantOut != "" && !strings.Contains(out, tc.wantOut) {
				t.Errorf("output does not have %q:\n%s", tc.wantOut, out)
			}
			if tc.wantNoCall {
				if _, serr := os.Stat(filepath.Join(fakes, "calls")); !errors.Is(serr, fs.ErrNotExist) {
					t.Errorf("cocoon ran (stat calls: %v)", serr)
				}
				return
			}
			toml, err := os.ReadFile(filepath.Join(fakes, "gen.toml"))
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(string(toml), "\n")
			i := slices.Index(lines, "[workspace]")
			if i < 0 {
				t.Fatalf("gen got no [workspace]:\n%s", toml)
			}
			gotInline := i+1 < len(lines) && lines[i+1] == inlineRow
			if gotInline != tc.wantInline {
				t.Errorf("%s right under [workspace] = %v, want %v\n%s", inlineRow, gotInline, tc.wantInline, toml)
			}
			if n, want := strings.Count(string(toml), "plugin_scripts"), map[bool]int{true: 1}[tc.wantInline]; n != want {
				t.Errorf("plugin_scripts lines = %d, want %d\n%s", n, want, toml)
			}
		})
	}
}
