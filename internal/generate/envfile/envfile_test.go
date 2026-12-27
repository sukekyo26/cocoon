package envfile_test

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/generate/envfile"
)

// minimalCtx returns the smallest WorkspaceContext that envfile.Generate
// will accept. ProjectDir is left to the caller because it is the field
// under test.
func minimalCtx(projectDir string) *generate.WorkspaceContext {
	return &generate.WorkspaceContext{
		ProjectDir: projectDir,
		WS: &config.Workspace{
			Container: config.ContainerSpec{
				ServiceName:  "dev",
				Username:     "developer",
				Image:        "ubuntu",
				ImageVersion: "24.04",
			},
		},
	}
}

// TestGenerate_ProjectName pins that COMPOSE_PROJECT_NAME is the project
// directory's name fixed as docker compose fixes it (lowercase, drop what
// is outside [a-z0-9_-], drop leading '-' and '_'), that a name already
// fitting the rule is left unchanged, and that the result always fits.
func TestGenerate_ProjectName(t *testing.T) {
	t.Parallel()

	rule := regexp.MustCompile(envfile.ComposeProjectNamePattern)
	long := strings.Repeat("x", 80)
	cases := []struct{ dir, want string }{
		// Fixed: compose v5.8.1 picks the same name for these directories.
		{"/p/w.dot", "wdot"},
		{"/p/my app", "myapp"},
		{"/p/café", "caf"},
		{"/p/.hidden", "hidden"},
		{"/p/b+c", "bc"},
		{"/p/-lead", "lead"},
		{"/p/_lead", "lead"},
		{"/p/-_x", "x"},
		{"/p/Ünïcode_ok", "ncode_ok"},
		{"/p/My.App", "myapp"},
		{"/p/İstanbul", "istanbul"},
		{"/p/\u212Aelvin", "kelvin"}, // KELVIN SIGN lowercases to an ASCII k
		// Unchanged: these already fit (after lowercasing, as before).
		{"/home/me/MyProject", "myproject"},
		{"/home/me/cocoon", "cocoon"},
		{"/p/a--b", "a--b"},
		{"/p/1abc", "1abc"},
		{"/p/a_b-c", "a_b-c"},
		{"/p/a-", "a-"},
		{"/p/a_", "a_"},
		{"/p/" + long, long},
	}
	for _, tc := range cases {
		t.Run(tc.dir, func(t *testing.T) {
			t.Parallel()
			body, err := envfile.Generate(minimalCtx(tc.dir))
			if err != nil {
				t.Fatalf("Generate: %v", err)
			}
			if !strings.Contains(body, "COMPOSE_PROJECT_NAME="+tc.want+"\n") {
				t.Errorf("want COMPOSE_PROJECT_NAME=%s, got:\n%s", tc.want, body)
			}
			if !rule.MatchString(tc.want) {
				t.Errorf("%q does not fit %s", tc.want, envfile.ComposeProjectNamePattern)
			}
		})
	}
}

// TestGenerate_ProjectNameEmptyFails pins that a directory name keeping
// nothing of a project name fails with ErrEmptyProjectName instead of
// falling back to a name other projects share.
func TestGenerate_ProjectNameEmptyFails(t *testing.T) {
	t.Parallel()

	for _, dir := range []string{"/p/日本語", "/p/...", "/p/__", "/p/-", "/", "", "."} {
		t.Run(dir, func(t *testing.T) {
			t.Parallel()
			body, err := envfile.Generate(minimalCtx(dir))
			if !errors.Is(err, envfile.ErrEmptyProjectName) {
				t.Fatalf("err = %v, want ErrEmptyProjectName", err)
			}
			if body != "" {
				t.Errorf("body = %q, want empty on error", body)
			}
		})
	}
}

// TestGenerate_OmitsHostSpecificKeys pins the host-independent contract:
// the generated .env carries no UID/GID/DOCKER_GID, so committing it does
// not pin the generator's host identity onto the rest of the team.
func TestGenerate_OmitsHostSpecificKeys(t *testing.T) {
	t.Parallel()

	body, err := envfile.Generate(minimalCtx("/home/me/proj"))
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	for _, line := range strings.Split(body, "\n") {
		key, _, _ := strings.Cut(line, "=")
		switch key {
		case "UID", "GID", "DOCKER_GID":
			t.Errorf("host-specific key %q must not appear in .env:\n%s", key, body)
		}
	}
}

// TestGenerate_WritesOnlyReadKeys pins the keys of .env to the ones the
// generated manage.sh reads; IMAGE and IMAGE_VERSION had no reader.
func TestGenerate_WritesOnlyReadKeys(t *testing.T) {
	t.Parallel()

	body, err := envfile.Generate(minimalCtx("/home/me/proj"))
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	var got []string
	for _, line := range strings.Split(body, "\n") {
		if line != "" && !strings.HasPrefix(line, "#") {
			got = append(got, line)
		}
	}
	want := []string{
		"COMPOSE_PROJECT_NAME=proj",
		"CONTAINER_SERVICE_NAME=dev",
		"USERNAME=developer",
	}
	if !slices.Equal(got, want) {
		t.Errorf(".env keys = %q, want %q", got, want)
	}
}

// TestGenerate_SudoModeOnlyWithPassword pins that .env tells manage.sh about
// password sudo, and says nothing for the default.
func TestGenerate_SudoModeOnlyWithPassword(t *testing.T) {
	t.Parallel()

	for mode, want := range map[string]bool{config.SudoModePassword: true, config.SudoModeNoPasswd: false} {
		ctx := minimalCtx("/home/me/proj")
		ctx.WS.Container.Sudo = &config.SudoSpec{Mode: &mode}
		body, err := envfile.Generate(ctx)
		if err != nil {
			t.Fatalf("Generate: %v", err)
		}
		if got := strings.Contains(body, "\nSUDO_MODE=password\n"); got != want {
			t.Errorf("mode %s: SUDO_MODE=password present = %v, want %v:\n%s", mode, got, want, body)
		}
	}
}

// TestGenerate_SharedImage pins the SHARED_IMAGE line, and the error for a
// context whose tag was not computed.
func TestGenerate_SharedImage(t *testing.T) {
	t.Parallel()

	name := "ghcr.io/org/app"
	ctx := minimalCtx("/home/me/proj")
	ctx.WS.Container.SharedImage = &name
	if _, err := envfile.Generate(ctx); !errors.Is(err, generate.ErrNoSharedImageRef) {
		t.Errorf("without a tag: err = %v, want ErrNoSharedImageRef", err)
	}
	ctx.SharedImageRef = name + ":0123456789abcdef"
	body, err := envfile.Generate(ctx)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if want := "\nSHARED_IMAGE=" + ctx.SharedImageRef + "\n"; !strings.Contains(body, want) {
		t.Errorf("want %q in:\n%s", want, body)
	}
}

// TestGenerate_HeaderMarksHostIndependent pins the header claim that the
// file is safe to commit.
func TestGenerate_HeaderMarksHostIndependent(t *testing.T) {
	t.Parallel()

	body, err := envfile.Generate(minimalCtx("/home/me/proj"))
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if !strings.Contains(body, "# Host-independent: no UID/GID/docker-gid; safe to commit and share.\n") {
		t.Errorf("expected host-independent header, got:\n%s", body)
	}
}

// TestGenerate_NilContextReturnsSentinel verifies the entry guard returns a
// sentinel callers can match with errors.Is.
func TestGenerate_NilContextReturnsSentinel(t *testing.T) {
	t.Parallel()

	if _, err := envfile.Generate(nil); !errors.Is(err, envfile.ErrNilContext) {
		t.Errorf("Generate(nil) err = %v, want ErrNilContext", err)
	}
}
