package dockerfile_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/warn"
)

const (
	preEnd      = "# === end dockerfile.pre_user_setup ===\n"
	postEnd     = "# === end dockerfile.post_plugins ===\n"
	shellReset  = `SHELL ["/bin/sh", "-c"]`
	userAddHead = `existing_user="$(getent passwd 1000`
	snapHead    = `stamp="$(cat /proc/sys/kernel/random/uuid)"`
)

// generateWithFragments renders the snapshot fixture with the given
// [dockerfile] fragments; "" leaves a fragment out.
func generateWithFragments(t *testing.T, pre, post string) string {
	t.Helper()
	return generateFixture(t, func(ws *config.Workspace) {
		spec := &config.DockerfileSpec{}
		if pre != "" {
			spec.PreUserSetup = &pre
		}
		if post != "" {
			spec.PostPlugins = &post
		}
		ws.Dockerfile = spec
	}, nil, warn.New())
}

// nextStep returns the text of df from at up to the next RUN or COPY.
func nextStep(t *testing.T, df string, at int) string {
	t.Helper()
	next := regexp.MustCompile(`(?m)^(RUN|COPY) `).FindStringIndex(df[at:])
	require.NotNil(t, next, "no RUN or COPY after offset %d", at)
	return df[at : at+next[0]]
}

// runHead returns the commands of the RUN that holds marker, before marker.
func runHead(t *testing.T, df, marker string) string {
	t.Helper()
	at := strings.Index(df, marker)
	require.Positive(t, at, "no %q in the Dockerfile", marker)
	start := strings.LastIndex(df[:at], "\nRUN ") + len("\nRUN ")
	return df[start:at]
}

// TestGenerate_FragmentResetsUserAndShell pins that the generator puts back
// what its later steps rely on right after each [dockerfile] fragment:
// root and /bin/sh after pre_user_setup (the user-creation RUN needs both),
// /bin/sh after post_plugins (the image-sync RUN switches to root itself), and
// nothing when the fragment is absent.
//
//nolint:paralleltest // generateFixture loads the shared snapshot fixture
func TestGenerate_FragmentResetsUserAndShell(t *testing.T) {
	cases := []struct {
		name, pre, post string
	}{
		{name: "none"},
		{name: "pre-only", pre: "USER nobody"},
		{name: "post-only", post: "USER root"},
		{name: "both", pre: `SHELL ["/bin/bash", "-o", "pipefail", "-c"]`, post: "USER root"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			df := generateWithFragments(t, tc.pre, tc.post)
			wantShells := 0
			if tc.pre != "" {
				wantShells++
				at := strings.Index(df, preEnd)
				require.Positive(t, at)
				gap := nextStep(t, df, at)
				require.Contains(t, gap, "\nUSER root\n")
				require.Contains(t, gap, "\n"+shellReset+"\n")
			}
			if tc.post != "" {
				wantShells++
				at := strings.Index(df, postEnd)
				require.Positive(t, at)
				gap := nextStep(t, df, at)
				require.Contains(t, gap, "\n"+shellReset+"\n")
				require.NotContains(t, gap, "\nUSER ${USERNAME}\n", "the image-sync RUN runs as root; no user round trip")
			}
			require.Equal(t, wantShells, strings.Count(df, "\n"+shellReset+"\n")+strings.Count(df, "SHELL [\"/bin/bash\""), df)
		})
	}
}

// TestGenerate_CocoonEnvAfterPostPlugins pins that the generator's COCOON_*
// ENV lines come after post_plugins, so a fragment cannot change what the
// entrypoint reads at start.
//
//nolint:paralleltest // generateFixture loads the shared snapshot fixture
func TestGenerate_CocoonEnvAfterPostPlugins(t *testing.T) {
	df := generateWithFragments(t, "", "ENV COCOON_USER=someone")
	post := strings.Index(df, postEnd)
	require.Positive(t, post)
	snap := strings.Index(df, snapHead)
	for _, k := range []string{"COCOON_USER", "COCOON_WORKSPACE", "COCOON_BIND_PATHS"} {
		at := strings.Index(df, "\nENV "+k+"=")
		require.Positive(t, at, k)
		require.Equal(t, at, strings.LastIndex(df, "\nENV "+k+"="), "%s is set once", k)
		require.Greater(t, at, post, "%s must come after post_plugins", k)
		require.Less(t, at, snap, "%s must come before the image-sync RUN", k)
	}
}

// TestGenerate_ReservedKeysCovered ties the generator's own ENV / ARG to
// config.ContainerEnvKeyReserved: every reserved key the Dockerfile sets is
// either checked after the fragments (USERNAME) or set after post_plugins
// (COCOON_*), and HOME / USER are never set, since the generator relies on
// the passwd values.
//
//nolint:paralleltest // generateFixture loads the shared snapshot fixture
func TestGenerate_ReservedKeysCovered(t *testing.T) {
	df := generateWithFragments(t, "RUN true", "RUN true")
	post := strings.Index(df, postEnd)
	require.Positive(t, post)
	checked := `if [ "${USERNAME}" != "testuser" ]`
	require.Contains(t, runHead(t, df, userAddHead), checked)
	require.Contains(t, runHead(t, df, snapHead), checked)

	seen := 0
	for _, m := range regexp.MustCompile(`(?m)^(ENV|ARG) ([A-Za-z_][A-Za-z0-9_]*)`).FindAllStringSubmatchIndex(df, -1) {
		k := df[m[4]:m[5]]
		if !config.ContainerEnvKeyReserved(k) {
			continue
		}
		seen++
		switch {
		case k == "USERNAME":
		case strings.HasPrefix(k, "COCOON_"):
			require.Greater(t, m[0], post, "%s is reserved: set it after post_plugins or check it", k)
		default:
			t.Errorf("the generator sets reserved %s, which nothing checks after the fragments", k)
		}
	}
	require.Positive(t, seen, "no reserved key found; the scan is broken")
}

// TestGenerate_FragmentCheckRuns runs the check the generator puts at the head
// of the user-creation and image-sync RUNs, with getent stubbed: it passes
// when HOME is the passwd home and USERNAME is the configured name, and
// otherwise exits 1 with a message that names the fragment only when there is
// one (with none, the cause is the build itself, not the config).
//
//nolint:paralleltest // subprocess
func TestGenerate_FragmentCheckRuns(t *testing.T) {
	withFrag := generateWithFragments(t, "RUN true", "RUN true")
	noFrag := generateWithFragments(t, "", "")

	stubDir := t.TempDir()
	stub := "#!/bin/sh\n[ \"$1\" = passwd ] && echo \"u:x:$2:0::/passwd/home:/bin/sh\"\n"
	require.NoError(t, os.WriteFile(filepath.Join(stubDir, "getent"), []byte(stub), 0o700)) //nolint:gosec // test stub must be executable

	cases := []struct {
		name, home, username string
		wantRC               int
		want                 []string
	}{
		{name: "ok", home: "/passwd/home", username: "testuser", wantRC: 0},
		{name: "home-changed", home: "/tmp/h", username: "testuser", wantRC: 1, want: []string{"HOME is '/tmp/h'", "not '/passwd/home'"}},
		{name: "username-changed", home: "/passwd/home", username: "foo", wantRC: 1, want: []string{"USERNAME is 'foo'", "not 'testuser'"}},
		{name: "username-empty", home: "/passwd/home", username: "", wantRC: 1, want: []string{"USERNAME is ''"}},
	}
	steps := []struct {
		marker, fragment string
	}{
		{marker: userAddHead, fragment: "[dockerfile].pre_user_setup"},
		{marker: snapHead, fragment: "[dockerfile].post_plugins"},
	}
	for _, step := range steps {
		for _, frag := range []bool{true, false} {
			df := noFrag
			if frag {
				df = withFrag
			}
			script := runHead(t, df, step.marker) + "true"
			for _, tc := range cases {
				name := strings.Fields(step.fragment)[0] + "/" + map[bool]string{true: "fragment", false: "no-fragment"}[frag] + "/" + tc.name
				t.Run(name, func(t *testing.T) {
					cmd := exec.CommandContext(t.Context(), "sh", "-c", script) //nolint:gosec // runs the generator's own check
					cmd.Env = []string{"PATH=" + stubDir + ":" + os.Getenv("PATH"), "HOME=" + tc.home, "USERNAME=" + tc.username}
					out, err := cmd.CombinedOutput()
					rc := 0
					if err != nil {
						var exitErr *exec.ExitError
						require.ErrorAs(t, err, &exitErr, string(out))
						rc = exitErr.ExitCode()
					}
					require.Equal(t, tc.wantRC, rc, string(out))
					for _, w := range tc.want {
						require.Contains(t, string(out), w)
					}
					if tc.wantRC == 0 {
						require.Empty(t, string(out))
						return
					}
					if frag {
						require.Contains(t, string(out), step.fragment)
					} else {
						require.NotContains(t, string(out), "[dockerfile]", "with no fragment the message must not blame one")
					}
				})
			}
		}
	}
}
