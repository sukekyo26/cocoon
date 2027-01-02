package generate_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/generate/stubtest"
	"github.com/sukekyo26/cocoon/internal/sudopass"
)

// manage.sh drives `docker` against the host daemon, which a unit test must
// not touch. These tests mirror dockerfile/entrypoint_behavior_test.go: the
// embedded script runs as a subprocess with PATH pointing only at a stub
// directory, so `docker` is a logging shim under our control. The docker stub
// appends "docker\t<args>" to $STUB_LOG; assertions read that log to pin which
// compose commands run, with which flags. dirname/grep/cat are passed
// through to the real binaries (manage.sh needs them for SCRIPT_DIR resolution,
// project-name lookup, and usage output).
//
// What only e2e (e2e/docker-roundtrip.sh) can prove — that the real docker
// compose actually tears down / rebuilds the project — is left to e2e. These
// unit tests pin the branching: which command each subcommand maps to, the
// fail-closed guards (no docker / no buildx / missing files), and that every
// invocation stays scoped to the generated compose + env file.

type manageRun struct {
	exitCode int
	stdout   string
	stderr   string
	log      string
	projDir  string
	home     string
}

type manageOpts struct {
	args          []string
	omitDocker    bool   // drop the docker stub so `command -v docker` fails
	omitProjFiles bool   // skip writing docker-compose.yml / .env (preflight guard)
	buildxExit    int    // exit code of the `docker buildx version` probe (0 = present)
	envExtra      string // extra KEY=value lines appended to the generated .env
	envBody       string // replaces the whole .env when replaceEnv is set
	replaceEnv    bool
	shellEnv      []string // extra KEY=value entries in manage.sh's environment
	upExit        int      // exit code of `docker compose ... up`
	secret        *string  // content of ~/.cocoon/sudo-password; nil means no file
	secretDir     bool     // make that file a directory
	inContainer   bool     // whether the /.dockerenv manage.sh looks for exists
	imageHere     bool     // whether `docker image inspect` finds the image
	pullErr       string   // what `docker pull` fails with; empty means it succeeds
	omitBuildFile bool     // skip writing docker-compose.build.yml
}

// runManage writes manage.sh next to a stub compose/env pair, stubs PATH, and
// runs `bash manage.sh <args>` as a subprocess.
func runManage(t *testing.T, o manageOpts) manageRun {
	t.Helper()
	lookOrSkip := func(name string) string {
		p, err := exec.LookPath(name)
		if err != nil {
			t.Skipf("%s not on PATH", name)
		}
		return p
	}
	bashPath := lookOrSkip("bash")

	stubDir := t.TempDir()
	projDir := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "calls.log")

	// docker logs every call, honours STUB_BUILDX_EXIT for the buildx probe,
	// and otherwise succeeds. dirname/grep/cat delegate to the real binary.
	passthrough := func(name string) string { return stubtest.Exec(lookOrSkip(name)) + " \"$@\"" }
	stubs := map[string]string{
		"dirname": passthrough("dirname"),
		"grep":    passthrough("grep"),
		"cat":     passthrough("cat"),
	}
	if !o.omitDocker {
		stubs["docker"] = "printf 'docker\\t%s\\n' \"$*\" >> \"$STUB_LOG\"\n" +
			"if [ \"$1\" = buildx ] && [ \"$2\" = version ]; then exit \"${STUB_BUILDX_EXIT:-0}\"; fi\n" +
			"if [ \"$1 $2\" = 'image inspect' ]; then exit \"${STUB_NO_IMAGE:-0}\"; fi\n" +
			"if [ \"$1\" = pull ]; then echo progress; [ -z \"$STUB_PULL_ERR\" ] || { printf '%s\\n' \"$STUB_PULL_ERR\" >&2; exit 1; }; fi\n" +
			"case \" $* \" in *' up '*) exit \"${STUB_UP_EXIT:-0}\" ;; esac\n" +
			"exit 0"
	}
	for name, body := range stubs {
		script := "#!/bin/sh\n" + body + "\n"
		if writeErr := os.WriteFile(filepath.Join(stubDir, name), []byte(script), 0o700); writeErr != nil { //nolint:gosec // test stub must be executable
			t.Fatalf("write stub %s: %v", name, writeErr)
		}
	}

	// manage.sh self-locates SCRIPT_DIR and derives COMPOSE_FILE / ENV_FILE
	// next to itself; preflight requires both to exist.
	managePath := filepath.Join(projDir, "manage.sh")
	// The test itself may run in a container, so point the script at a path the
	// case controls.
	sentinel := filepath.Join(t.TempDir(), "dockerenv")
	if o.inContainer {
		if writeErr := os.WriteFile(sentinel, nil, 0o600); writeErr != nil {
			t.Fatalf("write sentinel: %v", writeErr)
		}
	}
	body := generate.ManageScript()
	if !strings.Contains(body, "/.dockerenv") {
		t.Fatal("manage.sh no longer looks for /.dockerenv; update this substitution")
	}
	body = strings.ReplaceAll(body, "/.dockerenv", sentinel)
	if writeErr := os.WriteFile(managePath, []byte(body), 0o700); writeErr != nil { //nolint:gosec // generated script is executable
		t.Fatalf("write manage.sh: %v", writeErr)
	}
	if !o.omitProjFiles {
		if writeErr := os.WriteFile(filepath.Join(projDir, "docker-compose.yml"), []byte("services: {}\n"), 0o600); writeErr != nil {
			t.Fatalf("write compose: %v", writeErr)
		}
		if !o.omitBuildFile {
			if writeErr := os.WriteFile(filepath.Join(projDir, "docker-compose.build.yml"), []byte("services: {}\n"), 0o600); writeErr != nil {
				t.Fatalf("write build compose: %v", writeErr)
			}
		}
		envBody := "COMPOSE_PROJECT_NAME=testproj\n" + o.envExtra
		if o.replaceEnv {
			envBody = o.envBody
		}
		if writeErr := os.WriteFile(filepath.Join(projDir, ".env"), []byte(envBody), 0o600); writeErr != nil {
			t.Fatalf("write env: %v", writeErr)
		}
	}

	home := t.TempDir()
	secret := filepath.Join(home, filepath.FromSlash(sudopass.RelPath))
	if mkErr := os.Mkdir(filepath.Dir(secret), 0o700); mkErr != nil {
		t.Fatalf("mkdir .cocoon: %v", mkErr)
	}
	if o.secretDir {
		if mkErr := os.Mkdir(secret, 0o700); mkErr != nil {
			t.Fatalf("mkdir secret: %v", mkErr)
		}
	}
	if o.secret != nil {
		if writeErr := os.WriteFile(secret, []byte(*o.secret), 0o600); writeErr != nil {
			t.Fatalf("write secret: %v", writeErr)
		}
	}

	cmd := exec.CommandContext(t.Context(), bashPath, append([]string{managePath}, o.args...)...)
	cmd.Env = append([]string{"PATH=" + stubDir, "STUB_LOG=" + logPath, "HOME=" + home}, o.shellEnv...)
	if o.upExit != 0 {
		cmd.Env = append(cmd.Env, "STUB_UP_EXIT="+strconv.Itoa(o.upExit))
	}
	if !o.imageHere {
		cmd.Env = append(cmd.Env, "STUB_NO_IMAGE=1")
	}
	if o.pullErr != "" {
		cmd.Env = append(cmd.Env, "STUB_PULL_ERR="+o.pullErr)
	}
	if o.buildxExit != 0 {
		cmd.Env = append(cmd.Env, "STUB_BUILDX_EXIT="+strconv.Itoa(o.buildxExit))
	}
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	exitCode := 0
	if runErr := cmd.Run(); runErr != nil {
		var exitErr *exec.ExitError
		if !errors.As(runErr, &exitErr) {
			t.Fatalf("run manage.sh: %v\nstderr: %s", runErr, stderr.String())
		}
		exitCode = exitErr.ExitCode()
	}
	logBytes, _ := os.ReadFile(logPath) //nolint:errcheck // absent log => empty string is a valid assertion target
	return manageRun{
		exitCode: exitCode,
		stdout:   stdout.String(),
		stderr:   stderr.String(),
		log:      string(logBytes),
		projDir:  projDir,
		home:     home,
	}
}

// logHasDocker reports whether any logged docker invocation contains argSub.
// Every stub call is `docker`, so the command name is implicit.
func logHasDocker(log, argSub string) bool {
	for line := range strings.SplitSeq(log, "\n") {
		_, args, ok := strings.Cut(line, "\t")
		if ok && strings.Contains(args, argSub) {
			return true
		}
	}
	return false
}

// TestManage_CleanAllRemovesEverything pins that bare `clean` tears down
// containers, networks, volumes and the locally-built image.
//
//nolint:paralleltest // subprocess + PATH stubs, kept serial for clarity
func TestManage_CleanAllRemovesEverything(t *testing.T) {
	r := runManage(t, manageOpts{args: []string{"-y", "clean"}})
	if r.exitCode != 0 {
		t.Fatalf("exit = %d, want 0\nstderr: %s\nlog:\n%s", r.exitCode, r.stderr, r.log)
	}
	if !logHasDocker(r.log, "down --volumes --rmi local --remove-orphans") {
		t.Errorf("clean did not run `compose down --volumes --rmi local --remove-orphans`\nlog:\n%s", r.log)
	}
}

// TestManage_CleanContainersOnly pins that `clean containers` removes only
// containers (rm --stop --force), leaving networks/volumes/image.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_CleanContainersOnly(t *testing.T) {
	r := runManage(t, manageOpts{args: []string{"-y", "clean", "containers"}})
	if r.exitCode != 0 {
		t.Fatalf("exit = %d, want 0\nstderr: %s", r.exitCode, r.stderr)
	}
	if !logHasDocker(r.log, "rm --stop --force") {
		t.Errorf("clean containers did not run `compose rm --stop --force`\nlog:\n%s", r.log)
	}
	if logHasDocker(r.log, "down") {
		t.Errorf("clean containers must not run `down`\nlog:\n%s", r.log)
	}
}

// TestManage_CleanImageKeepsVolumes pins that `clean image` removes the image
// but never passes --volumes (user data is kept).
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_CleanImageKeepsVolumes(t *testing.T) {
	r := runManage(t, manageOpts{args: []string{"-y", "clean", "image"}})
	if r.exitCode != 0 {
		t.Fatalf("exit = %d, want 0\nstderr: %s", r.exitCode, r.stderr)
	}
	if !logHasDocker(r.log, "down --rmi local --remove-orphans") {
		t.Errorf("clean image did not run `compose down --rmi local --remove-orphans`\nlog:\n%s", r.log)
	}
	if logHasDocker(r.log, "--volumes") {
		t.Errorf("clean image must NOT pass --volumes (data is kept)\nlog:\n%s", r.log)
	}
}

// TestManage_CleanVolumesKeepsImage pins that `clean volumes` removes volumes
// but never passes --rmi (the locally-built image is kept for fast rebuild).
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_CleanVolumesKeepsImage(t *testing.T) {
	r := runManage(t, manageOpts{args: []string{"-y", "clean", "volumes"}})
	if r.exitCode != 0 {
		t.Fatalf("exit = %d, want 0\nstderr: %s", r.exitCode, r.stderr)
	}
	if !logHasDocker(r.log, "down --volumes --remove-orphans") {
		t.Errorf("clean volumes did not run `compose down --volumes --remove-orphans`\nlog:\n%s", r.log)
	}
	if logHasDocker(r.log, "--rmi") {
		t.Errorf("clean volumes must NOT pass --rmi (image is kept)\nlog:\n%s", r.log)
	}
}

// TestManage_RebuildBuildsNoCacheAndRecreates pins that `rebuild` runs a
// no-cache build followed by a forced recreate.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_RebuildBuildsNoCacheAndRecreates(t *testing.T) {
	r := runManage(t, manageOpts{args: []string{"-y", "rebuild"}})
	if r.exitCode != 0 {
		t.Fatalf("exit = %d, want 0\nstderr: %s\nlog:\n%s", r.exitCode, r.stderr, r.log)
	}
	if !logHasDocker(r.log, "build --no-cache") {
		t.Errorf("rebuild did not run `compose build --no-cache`\nlog:\n%s", r.log)
	}
	if !logHasDocker(r.log, "up -d --force-recreate") {
		t.Errorf("rebuild did not run `compose up -d --force-recreate`\nlog:\n%s", r.log)
	}
}

// TestManage_RebuildFailsClosedWithoutBuildx pins the fail-closed guard: when
// `docker buildx version` fails, rebuild must exit non-zero before building
// rather than fall back to the legacy builder.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_RebuildFailsClosedWithoutBuildx(t *testing.T) {
	r := runManage(t, manageOpts{args: []string{"-y", "rebuild"}, buildxExit: 1})
	if r.exitCode != 1 {
		t.Fatalf("exit = %d, want 1 (missing buildx must fail closed)\nstderr: %s", r.exitCode, r.stderr)
	}
	if !strings.Contains(r.stderr, "docker buildx is not installed") {
		t.Errorf("stderr = %q, want a 'docker buildx is not installed' message", r.stderr)
	}
	if logHasDocker(r.log, "build --no-cache") {
		t.Errorf("rebuild ran the build despite the missing-buildx guard\nlog:\n%s", r.log)
	}
}

// TestManage_PruneCacheTargetsGlobalBuilder pins that `prune-cache` runs the
// GLOBAL `docker builder prune -f` and warns it is host-wide.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_PruneCacheTargetsGlobalBuilder(t *testing.T) {
	r := runManage(t, manageOpts{args: []string{"-y", "prune-cache"}})
	if r.exitCode != 0 {
		t.Fatalf("exit = %d, want 0\nstderr: %s", r.exitCode, r.stderr)
	}
	if !logHasDocker(r.log, "builder prune -f") {
		t.Errorf("prune-cache did not run `docker builder prune -f`\nlog:\n%s", r.log)
	}
	if !strings.Contains(r.stderr, "GLOBAL") {
		t.Errorf("prune-cache must warn the prune is GLOBAL\nstderr: %s", r.stderr)
	}
}

// TestManage_ExecRunsAsRemapUser pins that `exec` runs the command in the
// container as the .env USERNAME (the container starts as root, so without
// --user the user's shell environment is lost), scoped to the .env service.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_ExecRunsAsRemapUser(t *testing.T) {
	r := runManage(t, manageOpts{
		args:     []string{"exec", "zsh", "-c", "whoami"},
		envExtra: "USERNAME=tama\nCONTAINER_SERVICE_NAME=svc\n",
	})
	if r.exitCode != 0 {
		t.Fatalf("exit = %d, want 0\nstderr: %s\nlog:\n%s", r.exitCode, r.stderr, r.log)
	}
	if !logHasDocker(r.log, "exec --user tama svc zsh -c whoami") {
		t.Errorf("exec did not run `compose exec --user tama svc zsh -c whoami`\nlog:\n%s", r.log)
	}
}

// TestManage_ExecNoArgsErrors pins that `exec` with no command fails closed
// (it must not drop into an unintended default).
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_ExecNoArgsErrors(t *testing.T) {
	r := runManage(t, manageOpts{args: []string{"exec"}})
	if r.exitCode != 1 {
		t.Fatalf("exit = %d, want 1 (exec with no command must fail)\nstderr: %s", r.exitCode, r.stderr)
	}
	if !strings.Contains(r.stderr, "exec needs a command") {
		t.Errorf("stderr = %q, want 'exec needs a command'", r.stderr)
	}
}

// TestManage_ExecPassesThroughDashFlags pins that `exec` forwards its argv to
// the container verbatim — dash-flags must reach docker, not be swallowed by
// manage.sh's option parser.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_ExecPassesThroughDashFlags(t *testing.T) {
	r := runManage(t, manageOpts{
		args:     []string{"exec", "ls", "-la"},
		envExtra: "USERNAME=tama\nCONTAINER_SERVICE_NAME=svc\n",
	})
	if r.exitCode != 0 {
		t.Fatalf("exit = %d, want 0\nstderr: %s\nlog:\n%s", r.exitCode, r.stderr, r.log)
	}
	if !logHasDocker(r.log, "exec --user tama svc ls -la") {
		t.Errorf("exec did not forward `-la` to the container\nlog:\n%s", r.log)
	}
}

// TestManage_ExecAfterGlobalYesFlag pins that a leading `-y` is consumed before
// the exec fast-path (documented grammar `[-y] <command>`), so `-y exec …` still
// forwards the command — including its dash-flags — to the container verbatim
// instead of dying in the option parser.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_ExecAfterGlobalYesFlag(t *testing.T) {
	r := runManage(t, manageOpts{
		args:     []string{"-y", "exec", "ls", "-la"},
		envExtra: "USERNAME=tama\nCONTAINER_SERVICE_NAME=svc\n",
	})
	if r.exitCode != 0 {
		t.Fatalf("exit = %d, want 0\nstderr: %s\nlog:\n%s", r.exitCode, r.stderr, r.log)
	}
	if !logHasDocker(r.log, "exec --user tama svc ls -la") {
		t.Errorf("`-y exec ls -la` did not reach the container verbatim\nlog:\n%s", r.log)
	}
}

// TestManage_ExecFailsClosedWithoutUsername pins that `exec` aborts before
// touching docker when USERNAME is absent from .env — a half-generated env must
// not silently drop the user into the container as the wrong (root) identity.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_ExecFailsClosedWithoutUsername(t *testing.T) {
	r := runManage(t, manageOpts{
		args:     []string{"exec", "zsh"},
		envExtra: "CONTAINER_SERVICE_NAME=svc\n",
	})
	if r.exitCode != 1 {
		t.Fatalf("exit = %d, want 1 (missing USERNAME must fail closed)\nstderr: %s", r.exitCode, r.stderr)
	}
	if !strings.Contains(r.stderr, "USERNAME not set") {
		t.Errorf("stderr = %q, want 'USERNAME not set'", r.stderr)
	}
	if logHasDocker(r.log, "exec --user") {
		t.Errorf("exec ran `compose exec` despite the missing-USERNAME guard\nlog:\n%s", r.log)
	}
}

// TestManage_ExecFailsClosedWithoutService pins that `exec` aborts before
// touching docker when CONTAINER_SERVICE_NAME is absent from .env, rather than
// invoking `compose exec` against an unknown service.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_ExecFailsClosedWithoutService(t *testing.T) {
	r := runManage(t, manageOpts{
		args:     []string{"exec", "zsh"},
		envExtra: "USERNAME=tama\n",
	})
	if r.exitCode != 1 {
		t.Fatalf("exit = %d, want 1 (missing CONTAINER_SERVICE_NAME must fail closed)\nstderr: %s", r.exitCode, r.stderr)
	}
	if !strings.Contains(r.stderr, "CONTAINER_SERVICE_NAME not set") {
		t.Errorf("stderr = %q, want 'CONTAINER_SERVICE_NAME not set'", r.stderr)
	}
	if logHasDocker(r.log, "exec --user") {
		t.Errorf("exec ran `compose exec` despite the missing-service guard\nlog:\n%s", r.log)
	}
}

// TestManage_ComposeScopedToGeneratedFiles pins that every compose invocation
// is scoped to this project via -f <compose> --env-file <env>.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_ComposeScopedToGeneratedFiles(t *testing.T) {
	r := runManage(t, manageOpts{args: []string{"-y", "clean"}})
	if r.exitCode != 0 {
		t.Fatalf("exit = %d, want 0\nstderr: %s", r.exitCode, r.stderr)
	}
	want := "-f " + filepath.Join(r.projDir, "docker-compose.yml") + " --env-file " + filepath.Join(r.projDir, ".env")
	if !logHasDocker(r.log, want) {
		t.Errorf("compose call not scoped to the generated files\nwant substring: %s\nlog:\n%s", want, r.log)
	}
}

// TestManage_PreflightFailsWithoutDocker pins the preflight guard: with no
// docker on PATH the script dies before touching anything.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_PreflightFailsWithoutDocker(t *testing.T) {
	r := runManage(t, manageOpts{args: []string{"-y", "clean"}, omitDocker: true})
	if r.exitCode != 1 {
		t.Fatalf("exit = %d, want 1 (missing docker must fail closed)\nstderr: %s", r.exitCode, r.stderr)
	}
	if !strings.Contains(r.stderr, "docker not found on PATH") {
		t.Errorf("stderr = %q, want 'docker not found on PATH'", r.stderr)
	}
}

// TestManage_PreflightFailsWithoutComposeFile pins that a missing generated
// compose/env pair fails with guidance to run `cocoon gen`.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_PreflightFailsWithoutComposeFile(t *testing.T) {
	r := runManage(t, manageOpts{args: []string{"-y", "clean"}, omitProjFiles: true})
	if r.exitCode != 1 {
		t.Fatalf("exit = %d, want 1 (missing compose file must fail)\nstderr: %s", r.exitCode, r.stderr)
	}
	if !strings.Contains(r.stderr, "run 'cocoon gen' first") {
		t.Errorf("stderr = %q, want it to point at `cocoon gen`", r.stderr)
	}
}

// TestManage_ConfirmRequiresTerminalOrYes pins that a destructive command
// without -y refuses to proceed when stdin is not a terminal.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_ConfirmRequiresTerminalOrYes(t *testing.T) {
	r := runManage(t, manageOpts{args: []string{"clean"}}) // no -y, stdin is not a tty
	if r.exitCode != 1 {
		t.Fatalf("exit = %d, want 1 (no -y + no tty must abort)\nstderr: %s", r.exitCode, r.stderr)
	}
	if !strings.Contains(r.stderr, "no terminal for confirmation") {
		t.Errorf("stderr = %q, want 'no terminal for confirmation'", r.stderr)
	}
	if logHasDocker(r.log, "down") {
		t.Errorf("destructive command ran without confirmation\nlog:\n%s", r.log)
	}
}

// TestManage_UnknownCommandExitsUsage pins that an unknown command exits 2.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_UnknownCommandExitsUsage(t *testing.T) {
	r := runManage(t, manageOpts{args: []string{"-y", "bogus"}})
	if r.exitCode != 2 {
		t.Fatalf("exit = %d, want 2\nstderr: %s", r.exitCode, r.stderr)
	}
	if !strings.Contains(r.stderr, "unknown command") {
		t.Errorf("stderr = %q, want 'unknown command'", r.stderr)
	}
}

// TestManage_NoArgsExitsUsage pins that invoking with no command exits 2 with
// usage on stderr.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_NoArgsExitsUsage(t *testing.T) {
	r := runManage(t, manageOpts{args: []string{}})
	if r.exitCode != 2 {
		t.Fatalf("exit = %d, want 2\nstderr: %s", r.exitCode, r.stderr)
	}
	if !strings.Contains(r.stderr, "Usage:") {
		t.Errorf("stderr = %q, want usage text", r.stderr)
	}
}

// TestManage_HelpFlagExitsZero pins that -h prints usage to stdout and exits 0.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_HelpFlagExitsZero(t *testing.T) {
	r := runManage(t, manageOpts{args: []string{"-h"}})
	if r.exitCode != 0 {
		t.Fatalf("exit = %d, want 0\nstderr: %s", r.exitCode, r.stderr)
	}
	if !strings.Contains(r.stdout, "Usage:") {
		t.Errorf("stdout = %q, want usage text", r.stdout)
	}
}

// TestManage_PinsProjectNameOverShellEnv pins that every compose call names the
// .env project with -p, so a COMPOSE_PROJECT_NAME exported in the shell (which
// compose otherwise prefers over --env-file) cannot retarget clean / rebuild /
// exec at another project.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_PinsProjectNameOverShellEnv(t *testing.T) {
	for _, args := range [][]string{
		{"-y", "clean"},
		{"-y", "clean", "containers"},
		{"-y", "clean", "image"},
		{"-y", "clean", "volumes"},
		{"-y", "rebuild"},
		{"exec", "zsh"},
		{"up"},
		{"build"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			r := runManage(t, manageOpts{
				args:     args,
				envExtra: "USERNAME=tama\nCONTAINER_SERVICE_NAME=svc\n",
				shellEnv: []string{"COMPOSE_PROJECT_NAME=otherproj"},
			})
			if r.exitCode != 0 {
				t.Fatalf("exit = %d, want 0\nstderr: %s", r.exitCode, r.stderr)
			}
			if strings.Contains(r.log, "otherproj") {
				t.Errorf("a docker call used the shell's project name\nlog:\n%s", r.log)
			}
			calls := 0
			for line := range strings.SplitSeq(r.log, "\n") {
				if !strings.HasPrefix(line, "docker\tcompose ") || line == "docker\tcompose version" {
					continue
				}
				calls++
				if !strings.HasPrefix(line, "docker\tcompose -p testproj -f ") {
					t.Errorf("compose call not pinned to the .env project: %q", line)
				}
			}
			if calls == 0 {
				t.Fatalf("no compose call logged\nlog:\n%s", r.log)
			}
		})
	}
}

// TestManage_StopsOnUnusableProjectName pins that an .env whose project name
// is absent, duplicated, or in a form compose reads differently from manage.sh
// stops every command before any compose call, instead of passing a name to -p
// that differs from the project compose (or VS Code) created.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_StopsOnUnusableProjectName(t *testing.T) {
	const invalid = "not a valid compose project name"
	cases := []struct {
		name, env, want string
	}{
		{"missing", "USERNAME=tama\n", invalid},
		{"empty", "COMPOSE_PROJECT_NAME=\n", invalid},
		{"double-quoted", "COMPOSE_PROJECT_NAME=\"bproj\"\n", invalid},
		{"single-quoted", "COMPOSE_PROJECT_NAME='bproj'\n", invalid},
		{"crlf", "COMPOSE_PROJECT_NAME=bproj\r\n", invalid},
		{"trailing-comment", "COMPOSE_PROJECT_NAME=bproj # note\n", invalid},
		{"trailing-space", "COMPOSE_PROJECT_NAME=bproj \n", invalid},
		{"uppercase", "COMPOSE_PROJECT_NAME=Bproj\n", invalid},
		{"dot", "COMPOSE_PROJECT_NAME=b.proj\n", invalid},
		{"leading-underscore", "COMPOSE_PROJECT_NAME=_bproj\n", invalid},
		{"export-prefix", "export COMPOSE_PROJECT_NAME=bproj\n", invalid},
		{"spaced-equals", "COMPOSE_PROJECT_NAME = bproj\n", invalid},
		{"duplicate", "COMPOSE_PROJECT_NAME=first\nCOMPOSE_PROJECT_NAME=second\n", "set more than once"},
	}
	for _, tc := range cases {
		for _, args := range [][]string{{"-y", "clean"}, {"-y", "rebuild"}, {"exec", "zsh"}} {
			t.Run(tc.name+"/"+args[len(args)-1], func(t *testing.T) {
				r := runManage(t, manageOpts{args: args, replaceEnv: true, envBody: tc.env})
				if r.exitCode != 1 {
					t.Fatalf("exit = %d, want 1\nstderr: %s\nlog:\n%s", r.exitCode, r.stderr, r.log)
				}
				if !strings.Contains(r.stderr, "COMPOSE_PROJECT_NAME") || !strings.Contains(r.stderr, tc.want) {
					t.Errorf("stderr = %q, want COMPOSE_PROJECT_NAME and %q", r.stderr, tc.want)
				}
				if logHasDocker(r.log, "compose -") {
					t.Errorf("compose ran despite the unusable project name\nlog:\n%s", r.log)
				}
			})
		}
	}
}

// TestManage_ExecStopsOnDuplicateUsername pins that env_value refuses a key
// set twice for every key it reads, not only the project name.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_ExecStopsOnDuplicateUsername(t *testing.T) {
	r := runManage(t, manageOpts{
		args:     []string{"exec", "zsh"},
		envExtra: "USERNAME=a\nUSERNAME=b\nCONTAINER_SERVICE_NAME=svc\n",
	})
	if r.exitCode != 1 || !strings.Contains(r.stderr, "USERNAME is set more than once") {
		t.Fatalf("exit = %d, stderr = %q; want 1 and 'USERNAME is set more than once'", r.exitCode, r.stderr)
	}
	if logHasDocker(r.log, "exec --user") {
		t.Errorf("exec ran despite the duplicate USERNAME\nlog:\n%s", r.log)
	}
}

// composeCalls returns the logged compose invocations other than the version
// probe, with the project directory written as $D.
func composeCalls(r manageRun) []string {
	var calls []string
	for line := range strings.SplitSeq(r.log, "\n") {
		args, ok := strings.CutPrefix(line, "docker\t")
		if !ok || !strings.HasPrefix(args, "compose ") || args == "compose version" {
			continue
		}
		calls = append(calls, strings.ReplaceAll(args, r.projDir, "$D"))
	}
	return calls
}

// TestManage_UpAndBuildRunOneComposeCall pins that up starts the container
// detached and build reuses the cache, each with one compose call and without
// asking for confirmation (no -y, stdin is not a terminal): they remove nothing.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_UpAndBuildRunOneComposeCall(t *testing.T) {
	const prefix = "compose -p testproj -f $D/docker-compose.yml --env-file $D/.env "
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"up"}, prefix + "up -d"},
		{[]string{"build"}, prefix + "build"},
		{[]string{"-y", "up"}, prefix + "up -d"},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			r := runManage(t, manageOpts{args: tc.args})
			if r.exitCode != 0 {
				t.Fatalf("exit = %d, want 0\nstderr: %s", r.exitCode, r.stderr)
			}
			if got := composeCalls(r); len(got) != 1 || got[0] != tc.want {
				t.Errorf("compose calls = %q, want [%q]", got, tc.want)
			}
		})
	}
}

// TestManage_RefusesArgumentsTheCommandDoesNotTake pins that an extra argument
// (an empty one too) and an empty clean target stop with a usage error before
// any docker call, the check for docker included.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_RefusesArgumentsTheCommandDoesNotTake(t *testing.T) {
	const emptyTarget = "the target after 'clean' is empty; nothing was run (to remove everything, write 'clean' or 'clean all')"
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"-y", "clean", "containers", "volumes"}, "unexpected argument 'volumes' after 'clean containers'; nothing was run"},
		{[]string{"clean", "volumes", "-y", "extra"}, "unexpected argument 'extra' after 'clean volumes'"},
		{[]string{"-y", "clean", "volumes", ""}, "unexpected argument '' after 'clean volumes'"},
		{[]string{"-y", "clean", "", "volumes"}, "unexpected argument 'volumes' after 'clean '"},
		{[]string{"-y", "clean", ""}, emptyTarget},
		{[]string{"clean", "", "-y"}, emptyTarget},
		{[]string{"clean", ""}, emptyTarget},
		{[]string{"-y", "rebuild", "now"}, "unexpected argument 'now' after 'rebuild'"},
		{[]string{"-y", "prune-cache", "all"}, "unexpected argument 'all' after 'prune-cache'"},
		{[]string{"prepare", "foo"}, "unexpected argument 'foo' after 'prepare'"},
		{[]string{"build", "foo"}, "unexpected argument 'foo' after 'build'"},
		{[]string{"up", "foo", "bar"}, "unexpected argument 'foo' after 'up'"},
		{[]string{"up", ""}, "unexpected argument '' after 'up'"},
		{[]string{"foo", "bar"}, "unknown command: foo"},
	} {
		t.Run(strings.Join(tc.args, "_"), func(t *testing.T) {
			r := runManage(t, manageOpts{args: tc.args})
			if r.exitCode != 2 {
				t.Errorf("exit = %d, want 2\nstderr: %s", r.exitCode, r.stderr)
			}
			if !strings.Contains(r.stderr, tc.want) {
				t.Errorf("stderr = %q, want %q", r.stderr, tc.want)
			}
			if r.log != "" {
				t.Errorf("docker ran despite the refused arguments:\n%s", r.log)
			}
		})
	}
}

// TestManage_CleanTargetWithYesAnywhere pins that -y is not counted as an
// argument, and that a clean target still selects what is removed.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_CleanTargetWithYesAnywhere(t *testing.T) {
	const prefix = "compose -p testproj -f $D/docker-compose.yml --env-file $D/.env "
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"clean", "-y", "volumes"}, prefix + "down --volumes --remove-orphans"},
		{[]string{"clean", "volumes", "-y"}, prefix + "down --volumes --remove-orphans"},
		{[]string{"clean", "-y"}, prefix + "down --volumes --rmi local --remove-orphans"},
		{[]string{"-y", "clean", "all"}, prefix + "down --volumes --rmi local --remove-orphans"},
	} {
		t.Run(strings.Join(tc.args, "_"), func(t *testing.T) {
			r := runManage(t, manageOpts{args: tc.args})
			if r.exitCode != 0 {
				t.Fatalf("exit = %d, want 0\nstderr: %s", r.exitCode, r.stderr)
			}
			if got := composeCalls(r); len(got) != 1 || got[0] != tc.want {
				t.Errorf("compose calls = %q, want [%q]", got, tc.want)
			}
		})
	}
}

// TestManage_UpAndBuildRefuseOptions pins that up and build take no compose
// options (up is always detached; rebuild is the --no-cache path).
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_UpAndBuildRefuseOptions(t *testing.T) {
	for _, args := range [][]string{{"up", "-d"}, {"build", "--no-cache"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			r := runManage(t, manageOpts{args: args})
			if r.exitCode != 1 {
				t.Fatalf("exit = %d, want 1\nstderr: %s", r.exitCode, r.stderr)
			}
			if !strings.Contains(r.stderr, "unknown option: "+args[1]) {
				t.Errorf("stderr = %q, want 'unknown option: %s'", r.stderr, args[1])
			}
			if got := composeCalls(r); len(got) != 0 {
				t.Errorf("compose ran despite the refused option: %q", got)
			}
		})
	}
}

// TestManage_UpAndBuildFailClosedWithoutBuildx pins that up (which builds a
// missing image) and build stop before compose when buildx is missing.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_UpAndBuildFailClosedWithoutBuildx(t *testing.T) {
	for _, cmd := range []string{"up", "build"} {
		t.Run(cmd, func(t *testing.T) {
			r := runManage(t, manageOpts{args: []string{cmd}, buildxExit: 1})
			if r.exitCode != 1 {
				t.Fatalf("exit = %d, want 1\nstderr: %s", r.exitCode, r.stderr)
			}
			if !strings.Contains(r.stderr, "docker buildx is not installed") {
				t.Errorf("stderr = %q, want a 'docker buildx is not installed' message", r.stderr)
			}
			if got := composeCalls(r); len(got) != 0 {
				t.Errorf("compose ran despite the missing-buildx guard: %q", got)
			}
		})
	}
}

// TestManage_FailedUpInContainerSaysWhereToRun pins that a failed start names
// the host as the place to run only inside a container, and that compose's exit
// code survives.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_FailedUpInContainerSaysWhereToRun(t *testing.T) {
	const hint = "the Docker daemon looks up bind mounts on the host"
	for _, args := range [][]string{{"up"}, {"-y", "rebuild"}} {
		for _, tc := range []struct {
			name        string
			upExit      int
			inContainer bool
			wantHint    bool
		}{
			{"failed-in-container", 17, true, true},
			{"failed-on-host", 17, false, false},
			{"ok-in-container", 0, true, false},
		} {
			t.Run(args[len(args)-1]+"/"+tc.name, func(t *testing.T) {
				r := runManage(t, manageOpts{args: args, upExit: tc.upExit, inContainer: tc.inContainer})
				if r.exitCode != tc.upExit {
					t.Errorf("exit = %d, want %d\nstderr: %s", r.exitCode, tc.upExit, r.stderr)
				}
				if got := strings.Contains(r.stderr, hint); got != tc.wantHint {
					t.Errorf("hint shown = %v, want %v\nstderr: %s", got, tc.wantHint, r.stderr)
				}
			})
		}
	}
}

const sudoHash = "$2a$12$abcdefghijklmnopqrstuvABCDEFGHIJKLMNOPQRSTUVWXYZ01234"

// TestManage_PreparePasswordSudo pins which contents of the password file
// prepare accepts, by the rule the entrypoint reads it with, and that it never
// shows what the file holds.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_PreparePasswordSudo(t *testing.T) {
	text := func(s string) *string { return &s }
	const (
		mode    = "SUDO_MODE=password\n"
		notHash = "does not hold the hash of a password"
	)
	for _, tc := range []struct {
		name   string
		env    string
		secret *string
		want   string // "" when prepare passes
	}{
		{"not password mode", "", nil, ""},
		{"a hash", mode, text(sudoHash + "\n"), ""},
		{"no final newline", mode, text(sudoHash), ""},
		{"no file", mode, nil, "no sudo password yet"},
		{"empty file", mode, text(""), notHash},
		{"a password in plain text", mode, text("hunter2\n"), notHash},
		{"the line of older versions", mode, text("SUDO_PASSWORD=hunter2\n"), notHash},
		{"a second line", mode, text(sudoHash + "\nroot:x\n"), notHash},
		{"CRLF", mode, text(sudoHash + "\r\n"), notHash},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := runManage(t, manageOpts{args: []string{"prepare"}, envExtra: tc.env, secret: tc.secret})
			if tc.want == "" {
				if r.exitCode != 0 || r.stderr != "" {
					t.Errorf("exit = %d, want 0 and no message\nstderr: %s", r.exitCode, r.stderr)
				}
				return
			}
			if r.exitCode != 1 || !strings.Contains(r.stderr, tc.want) || !strings.Contains(r.stderr, "run 'cocoon sudo-password' on the host") {
				t.Errorf("exit = %d, want 1 and %q\nstderr: %s", r.exitCode, tc.want, r.stderr)
			}
			if strings.Contains(r.stderr, "hunter2") {
				t.Errorf("stderr shows the file's content: %s", r.stderr)
			}
		})
	}
}

// TestManage_UpAndRebuildStopWithoutPassword pins that up and rebuild check the
// password before any compose call, and that build, whose image holds no
// password, does not.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_UpAndRebuildStopWithoutPassword(t *testing.T) {
	for cmd, wantExit := range map[string]int{"up": 1, "rebuild": 1, "build": 0} {
		t.Run(cmd, func(t *testing.T) {
			r := runManage(t, manageOpts{args: []string{"-y", cmd}, envExtra: "SUDO_MODE=password\n"})
			if r.exitCode != wantExit {
				t.Errorf("exit = %d, want %d\nstderr: %s", r.exitCode, wantExit, r.stderr)
			}
			if calls := composeCalls(r); wantExit != 0 && len(calls) != 0 {
				t.Errorf("compose ran without a password: %q", calls)
			}
		})
	}
}

// TestManage_PrepareRefusesAPasswordFileThatIsADirectory pins that prepare says
// it cannot read the file instead of that there is none.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_PrepareRefusesAPasswordFileThatIsADirectory(t *testing.T) {
	r := runManage(t, manageOpts{args: []string{"prepare"}, envExtra: "SUDO_MODE=password\n", secretDir: true})
	want := "cannot read " + filepath.Join(r.home, ".cocoon", "sudo-password")
	if r.exitCode != 1 || !strings.Contains(r.stderr, want) {
		t.Errorf("exit = %d, want 1 and %q\nstderr: %s", r.exitCode, want, r.stderr)
	}
}

// TestManage_PrepareRunsWithoutDocker pins that prepare works where docker is
// not on PATH, and still needs the generated .env.
//
//nolint:paralleltest // subprocess + PATH stubs
func TestManage_PrepareRunsWithoutDocker(t *testing.T) {
	secret := sudoHash
	r := runManage(t, manageOpts{args: []string{"prepare"}, envExtra: "SUDO_MODE=password\n", secret: &secret, omitDocker: true})
	if r.exitCode != 0 || r.stderr != "" {
		t.Errorf("exit = %d, want 0 and no message\nstderr: %s", r.exitCode, r.stderr)
	}
	r = runManage(t, manageOpts{args: []string{"prepare"}, omitDocker: true, omitProjFiles: true})
	if r.exitCode != 1 || !strings.Contains(r.stderr, "(run 'cocoon gen' first)") {
		t.Errorf("without .env: exit = %d, want 1 and a hint to run cocoon gen\nstderr: %s", r.exitCode, r.stderr)
	}
}
