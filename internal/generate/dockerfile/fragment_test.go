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
	rcHead      = `mkdir -p "$(dirname "$HOME/`
	historyHead = `echo 'export HISTFILE=`
	cocoonUser  = "\nENV COCOON_USER=${USERNAME}\n"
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
			require.Equal(t, wantShells, strings.Count(df, "\n"+shellReset+"\n"), df)
		})
	}
}

// TestGenerate_CocoonEnvPutBack pins where the generator's COCOON_* ENV lines
// go: right after user creation (so [container.env], plugin installs and
// post_plugins see them), and once more after post_plugins when it is
// present, so a fragment cannot change what the entrypoint reads at start.
//
//nolint:paralleltest // generateFixture loads the shared snapshot fixture
func TestGenerate_CocoonEnvPutBack(t *testing.T) {
	for _, post := range []string{"", "ENV COCOON_USER=someone"} {
		t.Run("post="+post, func(t *testing.T) {
			df := generateWithFragments(t, "", post)
			first := strings.Index(df, cocoonUser)
			require.Positive(t, first)
			require.Less(t, first, strings.Index(df, rcHead), "COCOON_* must be set before the plugin installs")
			if post == "" {
				require.Equal(t, 1, strings.Count(df, cocoonUser))
				return
			}
			require.Equal(t, 2, strings.Count(df, cocoonUser))
			at := strings.Index(df, postEnd)
			require.Positive(t, at)
			again := nextStep(t, df, at)
			for _, k := range []string{"COCOON_USER", "COCOON_WORKSPACE", "COCOON_BIND_PATHS"} {
				require.Contains(t, again, "\nENV "+k+"=", "%s must be put back after post_plugins", k)
			}
		})
	}
}

// TestGenerate_ContainerEnvSeesCocoonEnv pins that [container.env] can refer
// to COCOON_WORKSPACE: the ENV that defines it comes first.
//
//nolint:paralleltest // generateFixture loads the shared snapshot fixture
func TestGenerate_ContainerEnvSeesCocoonEnv(t *testing.T) {
	df := generateFixture(t, func(ws *config.Workspace) {
		ws.Container.Env = map[string]string{"PROJ_BIN": "${COCOON_WORKSPACE}/bin"}
	}, nil, warn.New())
	use := strings.Index(df, `PROJ_BIN="${COCOON_WORKSPACE}/bin"`)
	require.Positive(t, use)
	def := strings.Index(df, "\nENV COCOON_WORKSPACE=")
	require.Positive(t, def)
	require.Less(t, def, use)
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
	for _, head := range []string{userAddHead, rcHead, snapHead, historyHead} {
		require.Contains(t, runHead(t, df, head), checked)
	}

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
			require.Greater(t, strings.LastIndex(df, "\nENV "+k+"="), post, "%s is reserved: put it back after post_plugins or check it", k)
		default:
			t.Errorf("the generator sets reserved %s, which nothing checks after the fragments", k)
		}
	}
	require.Positive(t, seen, "no reserved key found; the scan is broken")
}

// TestGenerate_FragmentCheckRuns runs the checks the generator puts at the
// head of the first root RUN and the first user RUN after each fragment, with
// id and getent stubbed: a check passes when HOME is the passwd home of the
// RUN's uid and USERNAME is the configured name, and otherwise exits 1. A HOME
// fixed with ENV matches at most one of the two uids, so ENV HOME=/root gets
// past the root check and is stopped by the user one. The message names the
// fragment only when there is one, and before the plugins run it does not
// blame a plugin.
//
//nolint:paralleltest // subprocess
func TestGenerate_FragmentCheckRuns(t *testing.T) {
	withFrag := generateWithFragments(t, "RUN true", "RUN true")
	noFrag := generateWithFragments(t, "", "")

	stubDir := t.TempDir()
	stubs := map[string]string{
		"id":     "[ \"$1\" = -u ] && echo \"$FAKE_UID\"\n",
		"getent": "[ \"$1\" = passwd ] || exit 2\nif [ \"$2\" = 0 ]; then echo 'root:x:0:0::/root:/bin/sh'; else echo \"testuser:x:$2:$2::/home/testuser:/bin/sh\"; fi\n",
	}
	for name, body := range stubs {
		require.NoError(t, os.WriteFile(filepath.Join(stubDir, name), []byte("#!/bin/sh\n"+body), 0o700)) //nolint:gosec // test stub must be executable
	}

	steps := []struct {
		marker, fragment, uid string
	}{
		{marker: userAddHead, fragment: "pre_user_setup", uid: "0"},
		{marker: rcHead, fragment: "pre_user_setup", uid: "1000"},
		{marker: snapHead, fragment: "post_plugins", uid: "0"},
		{marker: historyHead, fragment: "post_plugins", uid: "1000"},
	}
	cases := []struct {
		name, home, username string
		failRoot, failUser   bool
		want                 string
	}{
		{name: "ok", username: "testuser"},
		{name: "env-home-root", home: "/root", username: "testuser", failUser: true, want: "HOME is '/root'"},
		{name: "env-home-user", home: "/home/testuser", username: "testuser", failRoot: true, want: "HOME is '/home/testuser'"},
		{name: "env-home-other", home: "/tmp/h", username: "testuser", failRoot: true, failUser: true, want: "HOME is '/tmp/h'"},
		{name: "username-changed", username: "foo", failRoot: true, failUser: true, want: "USERNAME is 'foo'"},
		{name: "username-empty", username: "", failRoot: true, failUser: true, want: "USERNAME is ''"},
	}
	for _, step := range steps {
		for _, frag := range []bool{true, false} {
			df := noFrag
			if frag {
				df = withFrag
			}
			script := runHead(t, df, step.marker) + "true"
			for _, tc := range cases {
				name := step.fragment + "/uid" + step.uid + "/" + map[bool]string{true: "fragment", false: "no-fragment"}[frag] + "/" + tc.name
				t.Run(name, func(t *testing.T) {
					home := tc.home
					if home == "" {
						home = map[string]string{"0": "/root", "1000": "/home/testuser"}[step.uid]
					}
					cmd := exec.CommandContext(t.Context(), "sh", "-c", script) //nolint:gosec // runs the generator's own check
					cmd.Env = []string{
						"PATH=" + stubDir + ":" + os.Getenv("PATH"),
						"FAKE_UID=" + step.uid, "HOME=" + home, "USERNAME=" + tc.username,
					}
					out, err := cmd.CombinedOutput()
					rc := 0
					if err != nil {
						var exitErr *exec.ExitError
						require.ErrorAs(t, err, &exitErr, string(out))
						rc = exitErr.ExitCode()
					}
					wantFail := tc.failUser
					if step.uid == "0" {
						wantFail = tc.failRoot
					}
					if !wantFail {
						require.Equal(t, 0, rc, string(out))
						require.Empty(t, string(out))
						return
					}
					require.Equal(t, 1, rc, string(out))
					require.Contains(t, string(out), tc.want)
					if frag {
						require.Contains(t, string(out), "[dockerfile]."+step.fragment)
						return
					}
					require.NotContains(t, string(out), "[dockerfile]", "with no fragment the message must not blame one")
					if step.fragment == "pre_user_setup" {
						require.NotContains(t, string(out), "plugin", "no plugin has run before the user exists")
					}
				})
			}
		}
	}
}
