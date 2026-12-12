package generatecli_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// hostInterpolationVars are the variables the compose file deliberately
// reads from the host shell instead of .env (certs / home_files mount roots).
var hostInterpolationVars = []string{"HOME"}

var (
	interpolationRe = regexp.MustCompile(`\$(\$|\{([A-Za-z_][A-Za-z0-9_]*)|([A-Za-z_][A-Za-z0-9_]*))`)
	// LIMIT: reads only the first key of an ENV line; fine while the
	// generator emits one `ENV KEY=value` per line.
	dockerfileEnvRe = regexp.MustCompile(`(?m)^ENV ([A-Za-z_][A-Za-z0-9_]*)[= ]`)
)

// interpolationNames returns the variable names compose would interpolate
// in s, skipping the `$$` escape.
func interpolationNames(s string) []string {
	var out []string
	for _, m := range interpolationRe.FindAllStringSubmatch(s, -1) {
		if m[1] == "$" {
			continue
		}
		out = append(out, m[2]+m[3])
	}
	return out
}

func TestInterpolationNames(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		in   string
		want []string
	}{
		{"braced", "${A}", []string{"A"}},
		{"braced_required", "${B:?msg}", []string{"B"}},
		{"braced_default", "${C:-d}", []string{"C"}},
		{"bare", "$D/x", []string{"D"}},
		{"escaped_braced", "$${E}", nil},
		{"escaped_bare", "$$F", nil},
		{"escape_then_bare", "$$$G", []string{"G"}},
		{"host_home", "${HOME:?HOME must be set on the host}/.cocoon/certs", []string{"HOME"}},
		{"none", "plain text", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := interpolationNames(c.in); !slices.Equal(got, c.want) {
				t.Errorf("interpolationNames(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

// TestGen_InterpolatedVarsAreNotPassedIntoContainer guards #264: compose lets
// a shell variable win over .env, so a name the compose file interpolates
// must never be one cocoon exports inside the container, or a cocoon project
// started from inside another cocoon container picks up the outer value.
func TestGen_InterpolatedVarsAreNotPassedIntoContainer(t *testing.T) {
	t.Parallel()

	work := t.TempDir()
	pluginsDir := filepath.Join(repoRoot(t), "internal", "plugin", "catalog")
	ws := tomlBase("svc-interp", "alice", []string{"bun"}) + `
[volumes]
my-data = "/home/${USERNAME}/.my-tool"

[certificates]
enable = true
`
	wsPath := filepath.Join(work, "workspace.toml")
	if err := os.WriteFile(wsPath, []byte(ws), 0o600); err != nil {
		t.Fatalf("write workspace.toml: %v", err)
	}
	if err := runPipeline(t, wsPath, pluginsDir, work); err != nil {
		t.Fatalf("Run: %v", err)
	}
	read := func(rel string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(work, ".devcontainer", rel))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		return string(b)
	}
	composeBody := read("docker-compose.yml")

	envKeys := map[string]bool{}
	for line := range strings.SplitSeq(read(".env"), "\n") {
		if k, _, ok := strings.Cut(line, "="); ok && !strings.HasPrefix(line, "#") {
			envKeys[k] = true
		}
	}

	exported := map[string]string{}
	var compose struct {
		Services map[string]struct {
			Environment []string `yaml:"environment"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal([]byte(composeBody), &compose); err != nil {
		t.Fatalf("parse docker-compose.yml: %v", err)
	}
	for svc, s := range compose.Services {
		for _, kv := range s.Environment {
			k, _, _ := strings.Cut(kv, "=")
			exported[k] = "environment of service " + svc
		}
	}
	for _, m := range dockerfileEnvRe.FindAllStringSubmatch(read("Dockerfile"), -1) {
		exported[m[1]] = "Dockerfile ENV"
	}

	names := interpolationNames(composeBody)
	slices.Sort(names)
	names = slices.Compact(names)
	if len(names) == 0 {
		t.Fatalf("no interpolated variables found in docker-compose.yml:\n%s", composeBody)
	}
	if !slices.Contains(names, "HOME") {
		t.Errorf("expected ${HOME} from [certificates] in docker-compose.yml:\n%s", composeBody)
	}
	for _, n := range names {
		if !envKeys[n] && !slices.Contains(hostInterpolationVars, n) {
			t.Errorf("docker-compose.yml interpolates ${%s}, which is neither a .env key nor an allowed host variable", n)
		}
		if where, ok := exported[n]; ok {
			t.Errorf("docker-compose.yml interpolates ${%s}, which is also passed into the container (%s); a shell inside a cocoon container would override it", n, where)
		}
	}
}
