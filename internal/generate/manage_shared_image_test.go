package generate_test

import (
	"slices"
	"strings"
	"testing"
)

const (
	sharedRef = "ghcr.io/org/app-dev:0123456789abcdef"
	sharedEnv = "SHARED_IMAGE=" + sharedRef + "\n"

	composeBase  = "compose -p testproj -f $D/docker-compose.yml --env-file $D/.env "
	composeBuild = composeBase + "-f $D/docker-compose.build.yml build"
	composeUp    = composeBase + "up -d"

	inspectCall = "image inspect " + sharedRef
	pullCall    = "pull " + sharedRef
)

// workCalls returns the docker calls that are not probes for a missing tool.
func workCalls(r manageRun) []string {
	var out []string
	for line := range strings.Lines(r.log) {
		_, args, _ := strings.Cut(strings.TrimSpace(line), "\t")
		if args == "compose version" || args == "buildx version" {
			continue
		}
		out = append(out, strings.ReplaceAll(args, r.projDir, "$D"))
	}
	return out
}

// TestManage_GetsSharedImage pins what prepare and up do for each answer to the
// pull: only a tag the registry does not have is built here, and everything else
// stops before the container is touched. The error texts are Docker's.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_GetsSharedImage(t *testing.T) {
	const classic = "Error response from daemon: "
	for _, tc := range []struct {
		name      string
		imageHere bool
		pullErr   string
		want      []string // the calls before up; nil after a stop
		stop      string   // what the error says to do
	}{
		{"on this machine", true, "", []string{inspectCall}, ""},
		{"in the registry", false, "", []string{inspectCall, pullCall}, ""},
		{
			"no such tag", false, classic + "manifest for " + sharedRef + " not found: manifest unknown: manifest unknown",
			[]string{inspectCall, pullCall, composeBuild},
			"",
		},
		{
			"no such tag, containerd store", false,
			classic + "failed to resolve reference \"" + sharedRef + "\": " + sharedRef + ": not found",
			[]string{inspectCall, pullCall, composeBuild},
			"",
		},
		{"denied", false, classic + "denied", nil, "docker login ghcr.io"},
		{
			"unauthorized", false, classic + "Head \"https://ghcr.io/v2/org/app-dev/manifests/x\": unauthorized: authentication required",
			nil, "docker login ghcr.io",
		},
		{
			"unreachable", false, classic + "Get \"https://ghcr.io/v2/\": dial tcp 127.0.0.1:443: connect: connection refused",
			nil, "fix what Docker says above",
		},
		{
			"no such host", false, classic + "Get \"https://ghcr.io/v2/\": dial tcp: lookup ghcr.io: no such host",
			nil, "fix what Docker says above",
		},
		{
			"daemon refuses the user", false,
			"permission denied while trying to connect to the docker API at unix:///var/run/docker.sock",
			nil, "fix what Docker says above",
		},
		{
			"another CPU", false, classic + "no matching manifest for linux/arm64/v8 in the manifest list entries",
			nil, "manage.sh build",
		},
		{"unknown text", false, classic + "something new", nil, "fix what Docker says above"},
	} {
		for _, cmd := range []string{"prepare", "up"} {
			t.Run(tc.name+"/"+cmd, func(t *testing.T) {
				r := runManage(t, manageOpts{
					args: []string{cmd}, envExtra: sharedEnv, imageHere: tc.imageHere, pullErr: tc.pullErr,
				})
				if tc.stop != "" {
					if r.exitCode != 1 || !strings.Contains(r.stderr, tc.stop) || !strings.Contains(r.stderr, tc.pullErr) {
						t.Errorf("exit = %d, want 1, Docker's error and %q\nstderr: %s", r.exitCode, tc.stop, r.stderr)
					}
					if got := workCalls(r); !slices.Equal(got, []string{inspectCall, pullCall}) {
						t.Errorf("docker calls = %q, want a stop after the pull", got)
					}
					return
				}
				want := slices.Clone(tc.want)
				if cmd == "up" {
					want = append(want, composeUp)
				}
				if got := workCalls(r); r.exitCode != 0 || !slices.Equal(got, want) {
					t.Errorf("exit = %d, docker calls = %q, want 0 and %q\nstderr: %s", r.exitCode, got, want, r.stderr)
				}
				if pulled := slices.Contains(want, pullCall); strings.Contains(r.stdout, "progress") != pulled {
					t.Errorf("stdout = %q, want the pull's progress = %v", r.stdout, pulled)
				}
			})
		}
	}
}

// TestManage_SharedImageLoginNamesTheRegistry pins the registry in the login
// hint for the forms of an image name.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_SharedImageLoginNamesTheRegistry(t *testing.T) {
	for image, want := range map[string]string{
		"localhost:5000/app:0": "'docker login localhost:5000'",
		"localhost/app:0":      "'docker login localhost'",
		"org/app:0":            "'docker login docker.io'",
	} {
		r := runManage(t, manageOpts{args: []string{"prepare"}, envExtra: "SHARED_IMAGE=" + image + "\n", pullErr: "denied"})
		if r.exitCode != 1 || !strings.Contains(r.stderr, want) {
			t.Errorf("%s: exit = %d, want 1 and %s\nstderr: %s", image, r.exitCode, want, r.stderr)
		}
	}
}

// TestManage_SharedImageNeedsBuildxOnlyToBuild pins that buildx is asked for
// where the image is built here, and not to run one that is there.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_SharedImageNeedsBuildxOnlyToBuild(t *testing.T) {
	for _, tc := range []struct {
		name string
		o    manageOpts
		exit int
	}{
		{"up with the image", manageOpts{args: []string{"up"}, imageHere: true}, 0},
		{"up building it", manageOpts{args: []string{"up"}, pullErr: "manifest unknown"}, 1},
		{"build", manageOpts{args: []string{"build"}, imageHere: true}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.o.envExtra, tc.o.buildxExit = sharedEnv, 1
			r := runManage(t, tc.o)
			if r.exitCode != tc.exit || strings.Contains(r.stderr, "docker buildx is not installed") != (tc.exit == 1) {
				t.Errorf("exit = %d, want %d\nstderr: %s", r.exitCode, tc.exit, r.stderr)
			}
			if slices.Contains(workCalls(r), composeBuild) {
				t.Error("compose built without buildx")
			}
		})
	}
}

// TestManage_SharedImageBuildsWithBothFiles pins that build and rebuild lay the
// build file over the compose file, that rebuild neither pulls nor keeps quiet
// about running a local image, and that a missing build file stops them.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_SharedImageBuildsWithBothFiles(t *testing.T) {
	const back = "manage.sh clean image"
	r := runManage(t, manageOpts{args: []string{"build"}, envExtra: sharedEnv})
	if got := workCalls(r); r.exitCode != 0 || !slices.Equal(got, []string{composeBuild}) {
		t.Errorf("build: exit = %d, calls = %q, want %q", r.exitCode, got, composeBuild)
	}
	r = runManage(t, manageOpts{args: []string{"-y", "rebuild"}, envExtra: sharedEnv})
	want := []string{composeBuild + " --no-cache", composeUp + " --force-recreate"}
	if got := workCalls(r); r.exitCode != 0 || !slices.Equal(got, want) {
		t.Errorf("rebuild: exit = %d, calls = %q, want %q", r.exitCode, got, want)
	}
	if !strings.Contains(r.stdout, back) {
		t.Errorf("rebuild does not say how to go back to the shared image:\n%s", r.stdout)
	}
	if r = runManage(t, manageOpts{args: []string{"-y", "rebuild"}}); strings.Contains(r.stdout, back) {
		t.Errorf("rebuild without shared_image speaks of a shared one:\n%s", r.stdout)
	}
	r = runManage(t, manageOpts{args: []string{"build"}, envExtra: sharedEnv, omitBuildFile: true})
	if r.exitCode != 1 || !strings.Contains(r.stderr, "docker-compose.build.yml (run 'cocoon gen' first)") || len(workCalls(r)) != 0 {
		t.Errorf("without the build file: exit = %d, calls = %q\nstderr: %s", r.exitCode, workCalls(r), r.stderr)
	}
}

// TestManage_CleanRemovesTheSharedImage pins that the cleans that remove the
// image remove a pulled one by name, after compose let go of it, and the others
// leave it.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_CleanRemovesTheSharedImage(t *testing.T) {
	const rm = "image rm " + sharedRef
	for _, tc := range []struct {
		target    string
		imageHere bool
		removes   bool
	}{
		{"", true, true},
		{"image", true, true},
		{"image", false, false},
		{"containers", true, false},
		{"volumes", true, false},
	} {
		t.Run(tc.target, func(t *testing.T) {
			args := []string{"-y", "clean"}
			if tc.target != "" {
				args = append(args, tc.target)
			}
			r := runManage(t, manageOpts{args: args, envExtra: sharedEnv, imageHere: tc.imageHere})
			got := workCalls(r)
			if r.exitCode != 0 || slices.Contains(got, rm) != tc.removes {
				t.Errorf("exit = %d, calls = %q, want 0 and %q = %v\nstderr: %s", r.exitCode, got, rm, tc.removes, r.stderr)
			}
			if tc.removes && !strings.Contains(got[0], " down ") {
				t.Errorf("calls = %q, want compose down first", got)
			}
		})
	}
}

// TestManage_PrepareNeedsDockerOnlyForASharedImage pins that prepare asks for
// docker with shared_image, and still not without it.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_PrepareNeedsDockerOnlyForASharedImage(t *testing.T) {
	r := runManage(t, manageOpts{args: []string{"prepare"}, envExtra: sharedEnv, omitDocker: true})
	if r.exitCode != 1 || !strings.Contains(r.stderr, "docker not found on PATH") {
		t.Errorf("shared image: exit = %d, want 1 and a missing docker\nstderr: %s", r.exitCode, r.stderr)
	}
	r = runManage(t, manageOpts{args: []string{"prepare"}, omitDocker: true})
	if r.exitCode != 0 || r.stdout+r.stderr != "" {
		t.Errorf("without one: exit = %d, want 0 and no message\n%s%s", r.exitCode, r.stdout, r.stderr)
	}
}

// TestManage_PasswordComesBeforeTheSharedImage pins that a missing password
// stops before a pull of gigabytes.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_PasswordComesBeforeTheSharedImage(t *testing.T) {
	for _, cmd := range []string{"prepare", "up"} {
		r := runManage(t, manageOpts{args: []string{cmd}, envExtra: "SUDO_MODE=password\n" + sharedEnv})
		if r.exitCode != 1 || len(workCalls(r)) != 0 {
			t.Errorf("%s: exit = %d, calls = %q, want 1 and none", cmd, r.exitCode, workCalls(r))
		}
	}
}
