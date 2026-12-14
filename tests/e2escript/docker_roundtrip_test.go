package e2escript_test

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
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
