//nolint:testpackage // exercises the cobra wiring of `cocoon init` end-to-end.
package initcli

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/fsx"
	"github.com/sukekyo26/cocoon/internal/fsx/fsxtest"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/i18n"
	"github.com/sukekyo26/cocoon/internal/logx"
	"github.com/sukekyo26/cocoon/internal/plugin"
)

// runInit tests cannot use t.Parallel() because t.Chdir mutates process
// cwd; running them in parallel would race on os.Getwd inside runInit.

func TestRunInit_YesWritesWorkspaceToml(t *testing.T) {
	pinEnglish(t)
	work := t.TempDir()
	t.Chdir(work)

	cmd := NewCommand(io.Discard, io.Discard)
	cmd.SetArgs([]string{
		"--yes", "--service-name", "myapp", "--username", "dev",
		"--image", "ubuntu", "--image-version", "24.04",
		"--mount-root", "..", "--devcontainer=false",
		"--package-categories", "text-editors",
	})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("init --yes: %v", err)
	}
	body, err := os.ReadFile(filepath.Join(work, "cocoon.toml"))
	if err != nil {
		t.Fatalf("read cocoon.toml: %v", err)
	}
	for _, want := range []string{
		`service_name = "myapp"`, `username = "dev"`,
		`image = "ubuntu"`, `image_version = "24.04"`,
		`mount_root = ".."`, `devcontainer = false`,
		`"vim"`, `"nano"`,
	} {
		if !strings.Contains(string(body), want) {
			t.Errorf("cocoon.toml missing %q\n--- got ---\n%s", want, body)
		}
	}
}

// TestRunInit_NextStepsStartWithManageScript pins that init points at
// manage.sh up, which passes the .env project name with -p, rather than a bare
// docker compose that a COMPOSE_PROJECT_NAME in the shell would retarget.
func TestRunInit_NextStepsStartWithManageScript(t *testing.T) {
	pinEnglish(t)
	t.Chdir(t.TempDir())

	var stdout strings.Builder
	cmd := NewCommand(&stdout, io.Discard)
	cmd.SetArgs([]string{"--yes", "--service-name", "myapp", "--username", "dev"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("init --yes: %v", err)
	}
	out := stdout.String()
	if !strings.Contains(out, "  1. cocoon gen\n  2. ./.devcontainer/manage.sh up\n") {
		t.Errorf("next steps do not start the container with manage.sh up:\n%s", out)
	}
	if strings.Contains(out, "docker compose") {
		t.Errorf("next steps still tell the user to run docker compose:\n%s", out)
	}
}

// TestRunInit_NextStepsFromDotCocoon pins that init run inside .cocoon/ (also
// spelled .COCOON, where the file system says it is .cocoon) names the
// manage.sh that `cocoon gen` writes under the project root.
func TestRunInit_NextStepsFromDotCocoon(t *testing.T) {
	for _, tc := range []struct{ lang, dot string }{{"en", ".cocoon"}, {"ja", ".cocoon"}, {"en", ".COCOON"}, {"ja", ".COCOON"}} {
		t.Run(tc.lang+" "+tc.dot, func(t *testing.T) {
			t.Setenv("COCOON_LANG", tc.lang)
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(filepath.Join(root, ".cocoon"), 0o755); err != nil {
				t.Fatal(err)
			}
			fsxtest.LinkOtherCase(t, root, ".cocoon", ".COCOON")
			t.Chdir(filepath.Join(root, tc.dot))

			var stdout strings.Builder
			cmd := NewCommand(&stdout, io.Discard)
			cmd.SetArgs([]string{"--yes", "--service-name", "myapp", "--username", "dev"})
			if err := cmd.Execute(); err != nil {
				t.Fatalf("init --yes: %v", err)
			}
			want := "  1. cocoon gen\n  2. " + filepath.Join(root, ".devcontainer", "manage.sh") + " up\n"
			if !strings.Contains(stdout.String(), want) {
				t.Errorf("stdout missing %q\n--- got ---\n%s", want, stdout.String())
			}
		})
	}
}

func TestRunInit_PackageCategoriesAgentExpands(t *testing.T) {
	pinEnglish(t)
	work := t.TempDir()
	t.Chdir(work)

	cmd := NewCommand(io.Discard, io.Discard)
	cmd.SetArgs([]string{
		"--yes", "--service-name", "myapp", "--username", "dev",
		"--image", "ubuntu", "--image-version", "24.04",
		"--mount-root", "..", "--devcontainer=false",
		"--package-categories", "agent",
	})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("init --yes --package-categories agent: %v", err)
	}
	body, err := os.ReadFile(filepath.Join(work, "cocoon.toml"))
	if err != nil {
		t.Fatalf("read cocoon.toml: %v", err)
	}
	for _, want := range []string{
		`"jq"`, `"yq"`, `"ripgrep"`, `"fd-find"`, `"tree"`,
		`"python3"`, `"python3-pip"`, `"python3-venv"`,
	} {
		if !strings.Contains(string(body), want) {
			t.Errorf("cocoon.toml missing agent package %q\n--- got ---\n%s", want, body)
		}
	}
}

func TestRunInit_YesRejectsMissingServiceName(t *testing.T) {
	pinEnglish(t)
	work := t.TempDir()
	t.Chdir(work)

	cmd := NewCommand(io.Discard, io.Discard)
	cmd.SetArgs([]string{"--yes", "--username", "dev"})
	err := cmd.Execute()
	if !errors.Is(err, clihelpers.ErrUsage) {
		t.Errorf("expected ErrUsage, got %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(work, "cocoon.toml")); statErr == nil {
		t.Error("cocoon.toml should NOT have been written when --yes lacks --service-name")
	}
}

func TestRunInit_YesRejectsMissingUsername(t *testing.T) {
	pinEnglish(t)
	work := t.TempDir()
	t.Chdir(work)

	cmd := NewCommand(io.Discard, io.Discard)
	cmd.SetArgs([]string{"--yes", "--service-name", "myapp"})
	err := cmd.Execute()
	if !errors.Is(err, clihelpers.ErrUsage) {
		t.Errorf("expected ErrUsage, got %v", err)
	}
}

func TestRunInit_RefusesOverwriteWithoutForce(t *testing.T) {
	pinEnglish(t)
	work := t.TempDir()
	t.Chdir(work)
	if err := os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte("# pre-existing\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := NewCommand(io.Discard, io.Discard)
	cmd.SetArgs([]string{"--yes", "--service-name", "svc", "--username", "y"})
	if err := cmd.Execute(); !errors.Is(err, clihelpers.ErrUsage) {
		t.Errorf("expected ErrUsage for existing file, got %v", err)
	}
	body, readErr := os.ReadFile(filepath.Join(work, "cocoon.toml"))
	if readErr != nil {
		t.Fatalf("read cocoon.toml: %v", readErr)
	}
	if string(body) != "# pre-existing\n" {
		t.Error("existing cocoon.toml was overwritten despite --force not being set")
	}
}

func TestRunInit_ForceOverwrites(t *testing.T) {
	pinEnglish(t)
	work := t.TempDir()
	t.Chdir(work)
	if err := os.WriteFile(filepath.Join(work, "cocoon.toml"), []byte("# stale\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := NewCommand(io.Discard, io.Discard)
	cmd.SetArgs([]string{
		"--yes", "--force", "--service-name", "newapp", "--username", "dev",
	})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("init --force: %v", err)
	}
	body, readErr := os.ReadFile(filepath.Join(work, "cocoon.toml"))
	if readErr != nil {
		t.Fatalf("read cocoon.toml: %v", readErr)
	}
	if !strings.Contains(string(body), `service_name = "newapp"`) {
		t.Errorf("--force should overwrite, got:\n%s", body)
	}
}

// TestRunInit_ProceedsWhenLegacyWorkspaceTomlExists pins that the overwrite
// guard looks only at cocoon.toml: a workspace.toml (the name of older
// versions, or a file of another tool) does not block init, and is left
// untouched while cocoon.toml is created beside it.
func TestRunInit_ProceedsWhenLegacyWorkspaceTomlExists(t *testing.T) {
	pinEnglish(t)
	work := t.TempDir()
	t.Chdir(work)
	legacy := filepath.Join(work, "workspace.toml")
	if err := os.WriteFile(legacy, []byte("# other tool's file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := NewCommand(io.Discard, io.Discard)
	cmd.SetArgs([]string{"--yes", "--service-name", "newapp", "--username", "dev"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("init must not block on a pre-existing workspace.toml: %v", err)
	}
	body, err := os.ReadFile(filepath.Join(work, "cocoon.toml"))
	if err != nil {
		t.Fatalf("read cocoon.toml: %v", err)
	}
	if !strings.Contains(string(body), `service_name = "newapp"`) {
		t.Errorf("cocoon.toml missing expected content:\n%s", body)
	}
	legacyBody, err := os.ReadFile(legacy)
	if err != nil {
		t.Fatalf("read workspace.toml: %v", err)
	}
	if string(legacyBody) != "# other tool's file\n" {
		t.Errorf("legacy workspace.toml was modified: %q", legacyBody)
	}
}

// TestRunInit_ToggleFlags pins that each of --devcontainer, --certificates
// and --image-path-fix is read by whether it was typed: omitted takes the
// --yes default, --x and --x=true turn it on, and --x=false turns it off.
func TestRunInit_ToggleFlags(t *testing.T) {
	pinEnglish(t)
	type toggle struct {
		flag     string
		onNeedle string // in cocoon.toml only when the toggle is on
		defOn    bool   // the --yes default
	}
	toggles := []toggle{
		{"--devcontainer", "\ndevcontainer = true\n", true},
		{"--certificates", "\n[certificates]\nenable = true\n", false},
		{"--image-path-fix", "GOPATH = ", true},
	}
	forms := []struct {
		suffix string
		typed  bool
		on     bool
	}{
		{"", false, false},
		{"", true, true},
		{"=true", true, true},
		{"=false", true, false},
	}
	for _, tg := range toggles {
		for _, fm := range forms {
			name, want := tg.flag+fm.suffix, fm.on
			if !fm.typed {
				name, want = "omitted "+tg.flag, tg.defOn
			}
			t.Run(name, func(t *testing.T) {
				work := t.TempDir()
				t.Chdir(work)
				args := []string{"--yes", "--service-name", "dev", "--username", "dev", "--image", "golang"}
				if fm.typed {
					args = append(args, tg.flag+fm.suffix)
				}
				cmd := NewCommand(io.Discard, io.Discard)
				cmd.SetArgs(args)
				if err := cmd.Execute(); err != nil {
					t.Fatalf("init %v: %v", args, err)
				}
				body, err := os.ReadFile(filepath.Join(work, "cocoon.toml"))
				if err != nil {
					t.Fatalf("read cocoon.toml: %v", err)
				}
				if got := strings.Contains(string(body), tg.onNeedle); got != want {
					t.Errorf("init %v: %q present = %v, want %v\n--- got ---\n%s", args, tg.onNeedle, got, want, body)
				}
			})
		}
	}
}

// TestInit_PluginMethodOfAnotherFamily pins that a method the image cannot use is
// a usage error that writes nothing, with the words of cocoon gen.
func TestInit_PluginMethodOfAnotherFamily(t *testing.T) {
	t.Setenv("COCOON_LANG", "en")
	for _, tc := range []struct{ image, method, want string }{
		{"amazonlinux", "apt", `plugin "docker-cli": install method "apt" cannot be used with image = "amazonlinux"; use one of: dnf`},
		{"debian", "dnf", `plugin "docker-cli": install method "dnf" cannot be used with image = "debian"; use one of: apt`},
		{"amazonlinux", "dnf", ""},
		{"debian", "apt", ""},
	} {
		t.Run(tc.image+"/"+tc.method, func(t *testing.T) {
			work := t.TempDir()
			t.Chdir(work)
			cmd := NewCommand(io.Discard, io.Discard)
			cmd.SetArgs([]string{
				"--yes", "--service-name", "dev", "--username", "dev", "--image", tc.image,
				"--plugins", "docker-cli", "--plugin-methods", "docker-cli=" + tc.method,
			})
			err := cmd.Execute()
			_, statErr := os.Stat(filepath.Join(work, "cocoon.toml"))
			if tc.want == "" {
				if err != nil || statErr != nil {
					t.Fatalf("init: %v, cocoon.toml: %v", err, statErr)
				}
				return
			}
			if !errors.Is(err, clihelpers.ErrUsage) || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want ErrUsage with %q", err, tc.want)
			}
			if !errors.Is(statErr, os.ErrNotExist) {
				t.Errorf("cocoon.toml: %v, want none", statErr)
			}
		})
	}
}

// TestSeedSudoPasswordEnvLocal pins the interactive seed: .env.local is
// written with the password (verbatim, including a ':' which chpasswd handles)
// at mode 0600, .gitignore ignores it, and a second call never overwrites the
// existing secret.
func TestSeedSudoPasswordEnvLocal(t *testing.T) {
	t.Parallel()
	cat := i18n.New(i18n.LangEN)
	log := logx.New(io.Discard, io.Discard)
	work := t.TempDir()

	if err := seedSudoPasswordEnvLocal(work, "s3cr3t:pw", log, cat); err != nil {
		t.Fatalf("seed: %v", err)
	}
	envLocal := filepath.Join(work, ".devcontainer", ".env.local")
	body, err := os.ReadFile(envLocal)
	if err != nil {
		t.Fatalf("read .env.local: %v", err)
	}
	if string(body) != "SUDO_PASSWORD=s3cr3t:pw\n" {
		t.Errorf(".env.local body = %q, want SUDO_PASSWORD=s3cr3t:pw", body)
	}
	info, err := os.Stat(envLocal)
	if err != nil {
		t.Fatalf("stat .env.local: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf(".env.local mode = %o, want 0600", info.Mode().Perm())
	}
	gi, err := os.ReadFile(filepath.Join(work, ".devcontainer", ".gitignore"))
	if err != nil {
		t.Fatalf("read .gitignore: %v", err)
	}
	if !strings.Contains(string(gi), ".env.local") {
		t.Errorf(".gitignore does not ignore .env.local:\n%s", gi)
	}

	// Second call must NOT overwrite the existing secret.
	if reErr := seedSudoPasswordEnvLocal(work, "different", log, cat); reErr != nil {
		t.Fatalf("second seed: %v", reErr)
	}
	body2, err := os.ReadFile(envLocal)
	if err != nil {
		t.Fatalf("re-read .env.local: %v", err)
	}
	if string(body2) != "SUDO_PASSWORD=s3cr3t:pw\n" {
		t.Errorf(".env.local was overwritten on second seed: %q", body2)
	}
}

func TestRunInit_SudoInvalid(t *testing.T) {
	pinEnglish(t)
	work := t.TempDir()
	t.Chdir(work)
	cmd := NewCommand(io.Discard, io.Discard)
	cmd.SetArgs([]string{
		"--yes", "--service-name", "svc", "--username", "y",
		"--sudo", "bogus",
	})
	if err := cmd.Execute(); !errors.Is(err, clihelpers.ErrUsage) {
		t.Errorf("invalid --sudo value should be ErrUsage, got %v", err)
	}
}

// TestRunInit_ImagePathFixFlagAgainstNonLanguageImage pins that the
// flag-against-ubuntu gate fires at the CLI layer for both values, so a
// script that misses the image guard fails fast instead of writing an
// inconsistent cocoon.toml.
func TestRunInit_ImagePathFixFlagAgainstNonLanguageImage(t *testing.T) {
	pinEnglish(t)
	for _, flag := range []string{"--image-path-fix", "--image-path-fix=true", "--image-path-fix=false"} {
		t.Run(flag, func(t *testing.T) {
			work := t.TempDir()
			t.Chdir(work)
			cmd := NewCommand(io.Discard, io.Discard)
			cmd.SetArgs([]string{
				"--yes", "--service-name", "svc", "--username", "y",
				"--image", "ubuntu", "--image-version", "22.04",
				flag,
			})
			err := cmd.Execute()
			if !errors.Is(err, clihelpers.ErrUsage) {
				t.Fatalf("--image=ubuntu %s should be ErrUsage, got %v", flag, err)
			}
			want := "--image-path-fix only"
			if strings.HasSuffix(flag, "=false") {
				want = "--image-path-fix=false only"
			}
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error %q should name %q", err, want)
			}
		})
	}
}

// TestRunInit_CertificatesFlag verifies that --certificates emits the
// live [certificates] section and the absence of the flag emits the
// commented template. Both branches sit through the same renderer so
// this protects against regressions where the toggle desyncs from the
// emit path.
func TestRunInit_CertificatesFlag(t *testing.T) {
	pinEnglish(t)

	cases := []struct {
		name           string
		extraArgs      []string
		mustContain    []string
		mustNotContain []string
	}{
		{
			name:      "enabled",
			extraArgs: []string{"--certificates"},
			mustContain: []string{
				"\n[certificates]\nenable = true\n",
			},
			mustNotContain: []string{
				// Commented template (init_toml_template_certificates)
				// uses "opt in to" wording; the live section header
				// (init_toml_section_certificates) does not.
				"opt in to TLS certificate auto-bake",
				"# enable = true",
			},
		},
		{
			name:           "default-off",
			extraArgs:      nil,
			mustContain:    []string{"opt in to TLS certificate auto-bake", "# enable = true"},
			mustNotContain: []string{"\n[certificates]\nenable = true\n"},
		},
		{
			name:      "explicit-off",
			extraArgs: []string{"--certificates=false"},
			mustContain: []string{
				"opt in to TLS certificate auto-bake",
				"# enable = true",
			},
			mustNotContain: []string{"\n[certificates]\nenable = true\n"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			work := t.TempDir()
			t.Chdir(work)
			args := append([]string{
				"--yes", "--service-name", "dev", "--username", "dev",
				"--image", "ubuntu", "--image-version", "22.04",
				"--mount-root", ".", "--devcontainer=false",
			}, tc.extraArgs...)
			cmd := NewCommand(io.Discard, io.Discard)
			cmd.SetArgs(args)
			if err := cmd.Execute(); err != nil {
				t.Fatalf("init: %v", err)
			}
			body, err := os.ReadFile(filepath.Join(work, "cocoon.toml"))
			if err != nil {
				t.Fatalf("read cocoon.toml: %v", err)
			}
			out := string(body)
			for _, want := range tc.mustContain {
				if !strings.Contains(out, want) {
					t.Errorf("cocoon.toml missing %q\n--- got ---\n%s", want, out)
				}
			}
			for _, mustNot := range tc.mustNotContain {
				if strings.Contains(out, mustNot) {
					t.Errorf("cocoon.toml must not contain %q\n--- got ---\n%s", mustNot, out)
				}
			}
		})
	}
}

// TestRunInit_SudoFlag verifies that --sudo emits the matching live block —
// none → [container.security_opt] no_new_privileges = true; password →
// [container.sudo] mode = "password" — while the unchosen section stays a
// commented template, and the default (nopasswd) leaves both commented. All
// branches go through the same renderer, so this guards the selection from
// desyncing from the emit path.
func TestRunInit_SudoFlag(t *testing.T) {
	pinEnglish(t)

	cases := []struct {
		name           string
		extraArgs      []string
		mustContain    []string
		mustNotContain []string
	}{
		{
			name:      "none",
			extraArgs: []string{"--sudo", "none"},
			mustContain: []string{
				"\n[container.security_opt]\nno_new_privileges = true\n",
			},
			mustNotContain: []string{
				`# seccomp           = "unconfined"`,
				"# no_new_privileges = true",
				"\n[container.sudo]\nmode = \"password\"\n",
			},
		},
		{
			name:      "password",
			extraArgs: []string{"--sudo", "password"},
			mustContain: []string{
				"\n[container.sudo]\nmode = \"password\"\n",
			},
			mustNotContain: []string{
				"\n[container.security_opt]\nno_new_privileges = true\n",
				`# mode = "password"`,
			},
		},
		{
			name:      "default-nopasswd",
			extraArgs: nil,
			mustContain: []string{
				"# no_new_privileges = true",
				`# mode = "password"`,
			},
			mustNotContain: []string{
				"\n[container.security_opt]\nno_new_privileges = true\n",
				"\n[container.sudo]\nmode = \"password\"\n",
			},
		},
		{
			name:      "explicit-nopasswd",
			extraArgs: []string{"--sudo", "nopasswd"},
			mustContain: []string{
				"# no_new_privileges = true",
				`# mode = "password"`,
			},
			mustNotContain: []string{
				"\n[container.sudo]\nmode = \"password\"\n",
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			work := t.TempDir()
			t.Chdir(work)
			args := append([]string{
				"--yes", "--service-name", "dev", "--username", "dev",
				"--image", "ubuntu", "--image-version", "22.04",
				"--mount-root", ".", "--devcontainer=false",
			}, tc.extraArgs...)
			cmd := NewCommand(io.Discard, io.Discard)
			cmd.SetArgs(args)
			if err := cmd.Execute(); err != nil {
				t.Fatalf("init: %v", err)
			}
			body, err := os.ReadFile(filepath.Join(work, "cocoon.toml"))
			if err != nil {
				t.Fatalf("read cocoon.toml: %v", err)
			}
			out := string(body)
			for _, want := range tc.mustContain {
				if !strings.Contains(out, want) {
					t.Errorf("cocoon.toml missing %q\n--- got ---\n%s", want, out)
				}
			}
			for _, mustNot := range tc.mustNotContain {
				if strings.Contains(out, mustNot) {
					t.Errorf("cocoon.toml must not contain %q\n--- got ---\n%s", mustNot, out)
				}
			}
		})
	}
}

func TestRunInit_PluginsFlagWritesEnable(t *testing.T) {
	pinEnglish(t)
	work := t.TempDir()
	t.Chdir(work)

	cmd := NewCommand(io.Discard, io.Discard)
	cmd.SetArgs([]string{
		"--yes", "--service-name", "myapp", "--username", "dev",
		"--plugins", "go,uv,github-cli",
		"--package-categories", "text-editors",
	})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("init --yes --plugins: %v", err)
	}
	body, err := os.ReadFile(filepath.Join(work, "cocoon.toml"))
	if err != nil {
		t.Fatalf("read cocoon.toml: %v", err)
	}
	want := "[plugins]\nenable = [\n    \"go\",\n    \"uv\",\n    \"github-cli\",\n]"
	if !strings.Contains(string(body), want) {
		t.Errorf("cocoon.toml missing %q\n--- got ---\n%s", want, body)
	}
}

func TestRunInit_PluginsFlagRejectsUnknown(t *testing.T) {
	pinEnglish(t)
	work := t.TempDir()
	t.Chdir(work)

	cmd := NewCommand(io.Discard, io.Discard)
	cmd.SetArgs([]string{
		"--yes", "--service-name", "svc", "--username", "y",
		"--plugins", "does-not-exist",
	})
	if err := cmd.Execute(); !errors.Is(err, clihelpers.ErrUsage) {
		t.Errorf("unknown plugin should be ErrUsage, got %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(work, "cocoon.toml")); statErr == nil {
		t.Error("cocoon.toml should NOT have been written when --plugins lists an unknown id")
	}
}

func TestRunInit_YesNoDefaultPlugins(t *testing.T) {
	// `--yes` with no --plugins enables nothing.
	pinEnglish(t)
	work := t.TempDir()
	t.Chdir(work)

	cmd := NewCommand(io.Discard, io.Discard)
	cmd.SetArgs([]string{"--yes", "--service-name", "svc", "--username", "y"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("init --yes: %v", err)
	}
	body, err := os.ReadFile(filepath.Join(work, "cocoon.toml"))
	if err != nil {
		t.Fatalf("read cocoon.toml: %v", err)
	}
	want := "[plugins]\nenable = []"
	if !strings.Contains(string(body), want) {
		t.Errorf("cocoon.toml missing %q\n--- got ---\n%s", want, body)
	}
}

func TestRunInit_PluginVersionsFlagWritesConstraintLines(t *testing.T) {
	pinEnglish(t)
	work := t.TempDir()
	t.Chdir(work)

	cmd := NewCommand(io.Discard, io.Discard)
	cmd.SetArgs([]string{
		"--yes", "--service-name", "myapp", "--username", "dev",
		"--plugins", "go,uv,starship",
		"--plugin-versions", "go=1.23.4,starship=1.21.1",
	})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("init --plugin-versions: %v", err)
	}
	body, err := os.ReadFile(filepath.Join(work, "cocoon.toml"))
	if err != nil {
		t.Fatalf("read cocoon.toml: %v", err)
	}
	// Versions are pinned inline in the enable array, in --plugins order
	// (go, uv, starship); uv is left unpinned, the others carry their pin.
	want := "enable = [\n    \"go=1.23.4\",\n    \"uv\",\n    \"starship=1.21.1\",\n]"
	if !strings.Contains(string(body), want) {
		t.Errorf("cocoon.toml missing pinned enable array\n--- want ---\n%s\n--- got ---\n%s", want, body)
	}
	// init does not collect [plugins.options], so the table stays commented
	// (no uncommented [plugins.options] header).
	if strings.Contains(string(body), "\n[plugins.options]\n") {
		t.Errorf("init must not emit an active [plugins.options] table\n--- got ---\n%s", body)
	}
}

// --plugin-versions <id>=latest leaves the plugin unpinned (the bare id), and
// "*" stops with a usage error.
func TestRunInit_PluginVersionsLatestWritesBareID(t *testing.T) {
	pinEnglish(t)
	work := t.TempDir()
	t.Chdir(work)

	cmd := NewCommand(io.Discard, io.Discard)
	cmd.SetArgs([]string{
		"--yes", "--service-name", "myapp", "--username", "dev",
		"--plugins", "go,starship",
		"--plugin-versions", "go=latest,starship=1.21.1",
	})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("init --plugin-versions: %v", err)
	}
	body, err := os.ReadFile(filepath.Join(work, "cocoon.toml"))
	if err != nil {
		t.Fatalf("read cocoon.toml: %v", err)
	}
	want := "enable = [\n    \"go\",\n    \"starship=1.21.1\",\n]"
	if !strings.Contains(string(body), want) {
		t.Errorf("cocoon.toml missing enable array\n--- want ---\n%s\n--- got ---\n%s", want, body)
	}

	other := t.TempDir()
	t.Chdir(other)
	cmd = NewCommand(io.Discard, io.Discard)
	cmd.SetArgs([]string{
		"--yes", "--service-name", "myapp", "--username", "dev",
		"--plugins", "go", "--plugin-versions", "go=*",
	})
	if err := cmd.Execute(); !errors.Is(err, clihelpers.ErrUsage) {
		t.Fatalf("go=*: err = %v, want ErrUsage", err)
	}
	if _, err := os.Stat(filepath.Join(other, "cocoon.toml")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("go=*: cocoon.toml must not be written (stat err %v)", err)
	}
}

// --plugin-versions gives the reason of a bad version in the user's language.
func TestRunInit_PluginVersionsReasonIsLocalized(t *testing.T) {
	pinEnglish(t)
	t.Chdir(t.TempDir())
	cmd := NewCommand(io.Discard, io.Discard)
	cmd.SetArgs([]string{
		"--yes", "--service-name", "myapp", "--username", "dev",
		"--plugins", "go", "--plugin-versions", "go==1.23.4",
	})
	err := cmd.Execute()
	if !errors.Is(err, clihelpers.ErrUsage) {
		t.Fatalf("err = %v, want ErrUsage", err)
	}
	var loc i18n.Localizer
	if !errors.As(err, &loc) {
		t.Fatalf("err %T is not localizable", err)
	}
	want := `--plugin-versions: "go==1.23.4": 版が "=" で始まっています`
	if got := loc.Localize(i18n.New(i18n.LangJA)); !strings.Contains(got, want) {
		t.Errorf("ja err should contain %q: %s", want, got)
	}
}

func TestRunInit_PluginVersionsRejectsUnknownPlugin(t *testing.T) {
	pinEnglish(t)
	work := t.TempDir()
	t.Chdir(work)
	cmd := NewCommand(io.Discard, io.Discard)
	cmd.SetArgs([]string{
		"--yes", "--service-name", "svc", "--username", "y",
		"--plugins", "go",
		"--plugin-versions", "does-not-exist=1.0",
	})
	if err := cmd.Execute(); !errors.Is(err, clihelpers.ErrUsage) {
		t.Errorf("expected ErrUsage, got %v", err)
	}
}

func TestRunInit_PluginVersionsRejectsNonVersionCapable(t *testing.T) {
	pinEnglish(t)
	work := t.TempDir()
	t.Chdir(work)
	cmd := NewCommand(io.Discard, io.Discard)
	cmd.SetArgs([]string{
		"--yes", "--service-name", "svc", "--username", "y",
		"--plugins", "docker-cli",
		"--plugin-versions", "docker-cli=1.0",
	})
	if err := cmd.Execute(); !errors.Is(err, clihelpers.ErrUsage) {
		t.Errorf("expected ErrUsage for non-version-capable docker-cli, got %v", err)
	}
}

func TestRunInit_PluginVersionsRejectsMissingFromEnable(t *testing.T) {
	pinEnglish(t)
	work := t.TempDir()
	t.Chdir(work)
	cmd := NewCommand(io.Discard, io.Discard)
	cmd.SetArgs([]string{
		"--yes", "--service-name", "svc", "--username", "y",
		"--plugins", "uv",
		"--plugin-versions", "go=1.23.4",
	})
	if err := cmd.Execute(); !errors.Is(err, clihelpers.ErrUsage) {
		t.Errorf("expected ErrUsage when pin is for a non-enabled plugin, got %v", err)
	}
}

func TestRunInit_ShellFlagWritesContainerShell(t *testing.T) {
	pinEnglish(t)
	work := t.TempDir()
	t.Chdir(work)

	cmd := NewCommand(io.Discard, io.Discard)
	cmd.SetArgs([]string{
		"--yes", "--service-name", "svc", "--username", "y", "--shell", "zsh",
	})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("init --shell zsh: %v", err)
	}
	body, err := os.ReadFile(filepath.Join(work, "cocoon.toml"))
	if err != nil {
		t.Fatalf("read cocoon.toml: %v", err)
	}
	want := "[container.shell]\ndefault = \"zsh\""
	if !strings.Contains(string(body), want) {
		t.Errorf("cocoon.toml missing %q\n--- got ---\n%s", want, body)
	}
}

func TestRunInit_ShellFlagRejectsInvalid(t *testing.T) {
	pinEnglish(t)
	work := t.TempDir()
	t.Chdir(work)
	cmd := NewCommand(io.Discard, io.Discard)
	cmd.SetArgs([]string{
		"--yes", "--service-name", "svc", "--username", "y", "--shell", "csh",
	})
	if err := cmd.Execute(); !errors.Is(err, clihelpers.ErrUsage) {
		t.Errorf("--shell csh should be ErrUsage, got %v", err)
	}
}

func TestRunInit_DefaultsShellToBash(t *testing.T) {
	// `--yes` without --shell should bake the bash default into the
	// generated `[container.shell]` block, mirroring the other defaults
	// that always materialize literally.
	pinEnglish(t)
	work := t.TempDir()
	t.Chdir(work)
	cmd := NewCommand(io.Discard, io.Discard)
	cmd.SetArgs([]string{"--yes", "--service-name", "svc", "--username", "y"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("init --yes: %v", err)
	}
	body, err := os.ReadFile(filepath.Join(work, "cocoon.toml"))
	if err != nil {
		t.Fatalf("read cocoon.toml: %v", err)
	}
	want := "[container.shell]\ndefault = \"bash\""
	if !strings.Contains(string(body), want) {
		t.Errorf("cocoon.toml missing %q\n--- got ---\n%s", want, body)
	}
}

func TestRunInit_AliasBundlesFlagWritesShellAliases(t *testing.T) {
	pinEnglish(t)
	work := t.TempDir()
	t.Chdir(work)
	cmd := NewCommand(io.Discard, io.Discard)
	cmd.SetArgs([]string{
		"--yes", "--service-name", "svc", "--username", "y",
		"--alias-bundles", "git,ls",
	})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("init --alias-bundles: %v", err)
	}
	body, err := os.ReadFile(filepath.Join(work, "cocoon.toml"))
	if err != nil {
		t.Fatalf("read cocoon.toml: %v", err)
	}
	for _, want := range []string{
		`ga = "git add"`,
		`gs = "git status"`,
		`ll = "ls -lah"`,
		`la = "ls -A"`,
	} {
		if !strings.Contains(string(body), want) {
			t.Errorf("cocoon.toml missing %q\n--- got ---\n%s", want, body)
		}
	}
	if !strings.Contains(string(body), "aliases = {") {
		t.Errorf("expected inline-table aliases line, got:\n%s", body)
	}
}

func TestRunInit_NoAliasBundles_OmitsAliasesLine(t *testing.T) {
	pinEnglish(t)
	work := t.TempDir()
	t.Chdir(work)
	cmd := NewCommand(io.Discard, io.Discard)
	cmd.SetArgs([]string{"--yes", "--service-name", "svc", "--username", "y"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("init --yes: %v", err)
	}
	body, err := os.ReadFile(filepath.Join(work, "cocoon.toml"))
	if err != nil {
		t.Fatalf("read cocoon.toml: %v", err)
	}
	if strings.Contains(string(body), "aliases =") {
		t.Errorf("expected no aliases line when --alias-bundles unset, got:\n%s", body)
	}
}

func TestRunInit_AliasBundlesFlagRejectsUnknown(t *testing.T) {
	pinEnglish(t)
	work := t.TempDir()
	t.Chdir(work)
	cmd := NewCommand(io.Discard, io.Discard)
	cmd.SetArgs([]string{
		"--yes", "--service-name", "svc", "--username", "y",
		"--alias-bundles", "k8s",
	})
	if err := cmd.Execute(); !errors.Is(err, clihelpers.ErrUsage) {
		t.Errorf("--alias-bundles k8s should be ErrUsage, got %v", err)
	}
}

func TestRunInit_PortsFlagWritesActiveBlock(t *testing.T) {
	pinEnglish(t)
	work := t.TempDir()
	t.Chdir(work)
	cmd := NewCommand(io.Discard, io.Discard)
	cmd.SetArgs([]string{
		"--yes", "--service-name", "svc", "--username", "y",
		"--ports", "3000:3000,5432:5432",
	})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("init --ports: %v", err)
	}
	body, err := os.ReadFile(filepath.Join(work, "cocoon.toml"))
	if err != nil {
		t.Fatalf("read cocoon.toml: %v", err)
	}
	got := string(body)
	for _, want := range []string{
		"\n[ports]\n",
		"forward = [\n    \"3000:3000\",\n    \"5432:5432\",\n]\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("cocoon.toml missing %q\n--- got ---\n%s", want, got)
		}
	}
	// Active block replaces the commented template; the literal example
	// "# forward = [\"3000:3000\", \"5432:5432\"]" must not also appear,
	// or readers would see two competing port lists.
	if strings.Contains(got, "# forward = [\"3000:3000\", \"5432:5432\"]") {
		t.Errorf("active --ports should suppress the commented template, got:\n%s", got)
	}
}

func TestRunInit_NoPorts_EmitsCommentedTemplate(t *testing.T) {
	pinEnglish(t)
	work := t.TempDir()
	t.Chdir(work)
	cmd := NewCommand(io.Discard, io.Discard)
	cmd.SetArgs([]string{"--yes", "--service-name", "svc", "--username", "y"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("init --yes: %v", err)
	}
	body, err := os.ReadFile(filepath.Join(work, "cocoon.toml"))
	if err != nil {
		t.Fatalf("read cocoon.toml: %v", err)
	}
	got := string(body)
	// No --ports = template commented out; no live `forward = [...]`
	// (the active line would lack a leading `#`).
	for _, line := range strings.Split(got, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "forward = ") &&
			!strings.HasPrefix(strings.TrimSpace(line), "#") {
			t.Errorf("unexpected active forward line: %q", line)
		}
	}
	if !strings.Contains(got, "# forward = [\"3000:3000\", \"5432:5432\"]") {
		t.Errorf("expected commented [ports] template to remain when --ports unset, got:\n%s", got)
	}
}

func TestRunInit_PortsFlagRejectsInvalid(t *testing.T) {
	pinEnglish(t)
	cases := []struct {
		name string
		flag string
	}{
		{"garbage", "abc"},
		{"out_of_range", "99999:80"},
		{"bad_ip", "999.999.999.999:80:80"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			work := t.TempDir()
			t.Chdir(work)
			cmd := NewCommand(io.Discard, io.Discard)
			cmd.SetArgs([]string{
				"--yes", "--service-name", "svc", "--username", "y",
				"--ports", tc.flag,
			})
			if err := cmd.Execute(); !errors.Is(err, clihelpers.ErrUsage) {
				t.Errorf("--ports %q should be ErrUsage, got %v", tc.flag, err)
			}
		})
	}
}

func nodeInitArgs(extra ...string) []string {
	return append([]string{
		"--yes", "--service-name", "svc", "--username", "dev",
		"--image", "node", "--image-version", "22-bookworm-slim",
		"--mount-root", ".", "--devcontainer=false",
	}, extra...)
}

func TestRunInit_NodeImageWritesNpmrcSkel(t *testing.T) {
	pinEnglish(t)
	work := t.TempDir()
	t.Chdir(work)
	cmd := NewCommand(io.Discard, io.Discard)
	cmd.SetArgs(nodeInitArgs())
	if err := cmd.Execute(); err != nil {
		t.Fatalf("init: %v", err)
	}
	body, err := os.ReadFile(filepath.Join(work, ".cocoon", "skel", "npmrc"))
	if err != nil {
		t.Fatalf("read skel file: %v", err)
	}
	if string(body) != "prefix=${HOME}/.npm-global\n" {
		t.Errorf("skel file = %q", body)
	}
	toml, err := os.ReadFile(filepath.Join(work, "cocoon.toml"))
	if err != nil {
		t.Fatalf("read cocoon.toml: %v", err)
	}
	if !strings.Contains(string(toml), "[[container.skel]]\nsource = \".cocoon/skel/npmrc\"\ntarget = \".npmrc\"\n") {
		t.Errorf("cocoon.toml lacks the skel entry\n%s", toml)
	}
}

// TestRunInit_NpmrcSkelBrokenLinkIsReplaced pins that a skel seed that is a
// broken symbolic link is no seed yet: init succeeds and writes the seed in
// the link's place.
func TestRunInit_NpmrcSkelBrokenLinkIsReplaced(t *testing.T) {
	pinEnglish(t)
	work := t.TempDir()
	t.Chdir(work)
	p := filepath.Join(work, ".cocoon", "skel", "npmrc")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("gone", p); err != nil {
		t.Fatal(err)
	}
	cmd := NewCommand(io.Discard, io.Discard)
	cmd.SetArgs(nodeInitArgs())
	if err := cmd.Execute(); err != nil {
		t.Fatalf("init: %v", err)
	}
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() {
		t.Fatalf("npmrc = %v, %v; want a regular file", fi, err)
	}
	if body, err := os.ReadFile(p); err != nil || string(body) != "prefix=${HOME}/.npm-global\n" {
		t.Errorf("npmrc = %q, %v; want the seed", body, err)
	}
}

func TestRunInit_ImagePathFixFalseWritesNoNpmrcSkel(t *testing.T) {
	pinEnglish(t)
	work := t.TempDir()
	t.Chdir(work)
	cmd := NewCommand(io.Discard, io.Discard)
	cmd.SetArgs(nodeInitArgs("--image-path-fix=false"))
	if err := cmd.Execute(); err != nil {
		t.Fatalf("init: %v", err)
	}
	if _, err := os.Stat(filepath.Join(work, ".cocoon")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf(".cocoon should not exist with --image-path-fix=false, stat err = %v", err)
	}
}

func writeSkelFixture(t *testing.T, work, content string) string {
	t.Helper()
	p := filepath.Join(work, ".cocoon", "skel", "npmrc")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRunInit_NpmrcSkelSameContentIsKept(t *testing.T) {
	pinEnglish(t)
	work := t.TempDir()
	t.Chdir(work)
	p := writeSkelFixture(t, work, npmrcPrefixLine+"\n")
	cmd := NewCommand(io.Discard, io.Discard)
	cmd.SetArgs(nodeInitArgs())
	if err := cmd.Execute(); err != nil {
		t.Fatalf("init must accept a skel file with the same content: %v", err)
	}
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	// 0o600 is the fixture's mode; a rewrite would make it 0o644.
	if info.Mode().Perm() != 0o600 {
		t.Errorf("same-content skel file was rewritten (mode %v)", info.Mode().Perm())
	}
}

// A skel file with other content stops init before cocoon.toml is written,
// so the rerun with --force is not refused for the cocoon.toml init made.
func TestRunInit_NpmrcSkelOtherContentRefusedBeforeCocoonToml(t *testing.T) {
	pinEnglish(t)
	work := t.TempDir()
	t.Chdir(work)
	p := writeSkelFixture(t, work, "registry=https://example.invalid/\n")
	cmd := NewCommand(io.Discard, io.Discard)
	cmd.SetArgs(nodeInitArgs())
	err := cmd.Execute()
	if !errors.Is(err, clihelpers.ErrUsage) {
		t.Fatalf("err = %v, want ErrUsage", err)
	}
	var locErr *clihelpers.LocError
	if !errors.As(err, &locErr) || !strings.Contains(locErr.Localize(i18n.New(i18n.LangEN)), "--force") {
		t.Errorf("error does not name --force: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(work, "cocoon.toml")); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("cocoon.toml must not be written when the skel file is refused, stat err = %v", statErr)
	}
	body, readErr := os.ReadFile(p)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(body) != "registry=https://example.invalid/\n" {
		t.Errorf("refused skel file was changed: %q", body)
	}
}

func TestRunInit_NpmrcSkelOtherContentForceOverwrites(t *testing.T) {
	pinEnglish(t)
	work := t.TempDir()
	t.Chdir(work)
	p := writeSkelFixture(t, work, "registry=https://example.invalid/\n")
	cmd := NewCommand(io.Discard, io.Discard)
	cmd.SetArgs(nodeInitArgs("--force"))
	if err := cmd.Execute(); err != nil {
		t.Fatalf("init --force: %v", err)
	}
	body, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != npmrcPrefixLine+"\n" {
		t.Errorf("--force left skel file = %q", body)
	}
}

func writeFileT(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readFileT(t *testing.T, p string) string {
	t.Helper()
	body, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read %s: %v", p, err)
	}
	return string(body)
}

// TestRunInit_ConfigTable pins init's decision for every pairing of a root
// config (none / cocoon.toml / workspace.toml, which is no config file) and a
// .cocoon/ one, with and without --force, from the root and from inside
// .cocoon/: where it writes,
// "already exists" (usage), ErrTwoConfigs, or a config place that is a
// directory, which stops init (failure) as it stops discovery. Seeded files
// stay unchanged unless rewritten, no other config file appears, and nothing
// (not even the skel) is written on a refusal, so Discover never ends up with
// two config files after init.
func TestRunInit_ConfigTable(t *testing.T) {
	const (
		rc = "cocoon.toml"
		rw = "workspace.toml"
		dc = ".cocoon/cocoon.toml"
		dw = ".cocoon/workspace.toml"
	)
	type want struct {
		write, exists, notFile string
		two                    bool
	}
	cases := []struct {
		name  string
		seed  []string // config files; a trailing "/" seeds a directory
		cwd   string
		force bool
		want  want
	}{
		{name: "none", want: want{write: rc}},
		{name: "none force", force: true, want: want{write: rc}},
		{name: "root cocoon", seed: []string{rc}, want: want{exists: rc}},
		{name: "root cocoon force", seed: []string{rc}, force: true, want: want{write: rc}},
		{name: "root workspace", seed: []string{rw}, want: want{write: rc}},
		{name: "root workspace force", seed: []string{rw}, force: true, want: want{write: rc}},
		{name: "dot cocoon", seed: []string{dc}, want: want{exists: dc}},
		{name: "dot cocoon force", seed: []string{dc}, force: true, want: want{write: dc}},
		{name: "dot workspace", seed: []string{dw}, want: want{write: rc}},
		{name: "dot workspace force", seed: []string{dw}, force: true, want: want{write: rc}},
		{name: "root cocoon + dot cocoon", seed: []string{rc, dc}, want: want{two: true}},
		{name: "root cocoon + dot cocoon force", seed: []string{rc, dc}, force: true, want: want{two: true}},
		{name: "root cocoon + dot workspace force", seed: []string{rc, dw}, force: true, want: want{write: rc}},
		{name: "root workspace + dot cocoon", seed: []string{rw, dc}, want: want{exists: dc}},
		{name: "root workspace + dot workspace force", seed: []string{rw, dw}, force: true, want: want{write: rc}},
		{name: "in .cocoon: none", cwd: ".cocoon", want: want{write: dc}},
		{name: "in .cocoon: root cocoon", seed: []string{rc}, cwd: ".cocoon", want: want{exists: rc}},
		{name: "in .cocoon: root cocoon force", seed: []string{rc}, cwd: ".cocoon", force: true, want: want{write: rc}},
		{name: "in .cocoon: root workspace", seed: []string{rw}, cwd: ".cocoon", want: want{write: dc}},
		{name: "in .cocoon: root workspace force", seed: []string{rw}, cwd: ".cocoon", force: true, want: want{write: dc}},
		{name: "in .cocoon: dot cocoon force", seed: []string{dc}, cwd: ".cocoon", force: true, want: want{write: dc}},
		{name: "in .cocoon: both force", seed: []string{rc, dc}, cwd: ".cocoon", force: true, want: want{two: true}},
		{name: "in .COCOON: none", cwd: ".COCOON", want: want{write: dc}},
		{name: "in .COCOON: root cocoon", seed: []string{rc}, cwd: ".COCOON", want: want{exists: rc}},
		{name: "in .COCOON: root cocoon force", seed: []string{rc}, cwd: ".COCOON", force: true, want: want{write: rc}},
		{name: "in .COCOON: both force", seed: []string{rc, dc}, cwd: ".COCOON", force: true, want: want{two: true}},
		{name: "dot cocoon is a directory, root cocoon force", seed: []string{rc, dc + "/"}, force: true, want: want{notFile: dc}},
		{name: "in .cocoon: dot cocoon is a directory", seed: []string{dc + "/"}, cwd: ".cocoon", force: true, want: want{notFile: dc}},
		{name: "root cocoon is a directory", seed: []string{rc + "/"}, force: true, want: want{notFile: rc}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pinEnglish(t)
			root := t.TempDir()
			if err := os.MkdirAll(filepath.Join(root, ".cocoon"), 0o755); err != nil {
				t.Fatal(err)
			}
			fsxtest.LinkOtherCase(t, root, ".cocoon", ".COCOON")
			seeded := map[string]bool{}
			for _, s := range tc.seed {
				if strings.HasSuffix(s, "/") {
					if err := os.MkdirAll(filepath.Join(root, s), 0o755); err != nil {
						t.Fatal(err)
					}
					continue
				}
				writeFileT(t, filepath.Join(root, s), "# seed\n")
				seeded[s] = true
			}
			t.Chdir(filepath.Join(root, tc.cwd))
			args := []string{"--yes", "--service-name", "newapp", "--username", "dev", "--image", "node", "--image-version", "22"}
			if tc.force {
				args = append(args, "--force")
			}
			cmd := NewCommand(io.Discard, io.Discard)
			cmd.SetArgs(args)
			err := cmd.Execute()
			switch {
			case tc.want.write != "":
				if err != nil {
					t.Fatalf("init: %v", err)
				}
			case tc.want.exists != "":
				if !errors.Is(err, clihelpers.ErrUsage) || !strings.Contains(err.Error(), filepath.Join(root, tc.want.exists)) {
					t.Fatalf("err = %v, want ErrUsage naming %s", err, tc.want.exists)
				}
			case tc.want.notFile != "":
				if !errors.Is(err, clihelpers.ErrFailure) || !strings.Contains(err.Error(), filepath.Join(root, tc.want.notFile)+" is a directory") {
					t.Fatalf("err = %v, want ErrFailure: %s is a directory", err, tc.want.notFile)
				}
			case tc.want.two:
				if !errors.Is(err, config.ErrTwoConfigs) || !errors.Is(err, clihelpers.ErrFailure) {
					t.Fatalf("err = %v, want ErrTwoConfigs as ErrFailure", err)
				}
			}
			for _, rel := range []string{rc, rw, dc, dw} {
				p := filepath.Join(root, rel)
				body, readErr := os.ReadFile(p)
				switch {
				case rel == tc.want.write:
					if !strings.Contains(string(body), `service_name = "newapp"`) {
						t.Errorf("%s not written: %q (%v)", rel, body, readErr)
					}
				case seeded[rel]:
					if string(body) != "# seed\n" {
						t.Errorf("%s changed: %q (%v)", rel, body, readErr)
					}
				case os.IsNotExist(readErr):
				default:
					var pe *fs.PathError
					if !errors.As(readErr, &pe) { // a seeded directory reads as an error
						t.Errorf("%s created: %q", rel, body)
					}
				}
			}
			_, skelErr := os.Stat(filepath.Join(root, ".cocoon", "skel", "npmrc"))
			if wrote := tc.want.write != ""; wrote == os.IsNotExist(skelErr) {
				t.Errorf("skel written = %v, want %v", !os.IsNotExist(skelErr), wrote)
			}
		})
	}
}

// TestSeedSudoPasswordIfRequested_DotCocoonRoot pins that .env.local goes to
// <root>/.devcontainer for a config file in <root>/.cocoon/, as gen reads it.
//
//nolint:paralleltest // shares the process-wide catalog detection with init tests.
func TestSeedSudoPasswordIfRequested_DotCocoonRoot(t *testing.T) {
	root := t.TempDir()
	ans := initAnswers{Sudo: config.SudoModePassword, SudoPassword: "pw"}
	cfg := filepath.Join(root, ".cocoon", "cocoon.toml")
	if err := seedSudoPasswordIfRequested(cfg, ans, logx.New(io.Discard, io.Discard), i18n.New(i18n.LangEN)); err != nil {
		t.Fatal(err)
	}
	if got := readFileT(t, filepath.Join(root, ".devcontainer", ".env.local")); !strings.Contains(got, "=pw") {
		t.Errorf(".env.local = %q", got)
	}
	if _, err := os.Stat(filepath.Join(root, ".cocoon", ".devcontainer")); !os.IsNotExist(err) {
		t.Errorf(".cocoon/.devcontainer exists (err = %v)", err)
	}
}

// TestRunInit_InDotCocoonWritesSkelUnderRoot pins that init run inside a
// directory named .cocoon writes the config there and the skel file relative
// to the project root (<root>/.cocoon/skel/npmrc, where gen's build context
// reads it), not under .cocoon/.cocoon/.
func TestRunInit_InDotCocoonWritesSkelUnderRoot(t *testing.T) {
	pinEnglish(t)
	root := t.TempDir()
	dotDir := filepath.Join(root, ".cocoon")
	if err := os.MkdirAll(dotDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dotDir)
	cmd := NewCommand(io.Discard, io.Discard)
	cmd.SetArgs([]string{"--yes", "--service-name", "app", "--username", "dev", "--image", "node", "--image-version", "22"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("init: %v", err)
	}
	if body := readFileT(t, filepath.Join(dotDir, "cocoon.toml")); !strings.Contains(body, `source = ".cocoon/skel/npmrc"`) {
		t.Fatalf("cocoon.toml lacks the skel entry:\n%s", body)
	}
	readFileT(t, filepath.Join(root, ".cocoon", "skel", "npmrc"))
	if _, err := os.Stat(filepath.Join(dotDir, ".cocoon")); !os.IsNotExist(err) {
		t.Errorf(".cocoon/.cocoon exists (err = %v)", err)
	}
}

// TestRunInit_SkelBlockedWritesNothing pins that where init cannot write the
// skel file — a directory there, or a file where its directory goes — init
// fails naming the path and saying to remove it, before writing cocoon.toml.
func TestRunInit_SkelBlockedWritesNothing(t *testing.T) {
	for _, tc := range []struct {
		name, blocked, want, kind string
	}{
		{"directory at the skel file", ".cocoon/skel/npmrc", " is a directory, not a file. So cocoon cannot write the skel file", "dir"},
		{"symlink to a directory at the skel file", ".cocoon/skel/npmrc", " is a directory, not a file. So cocoon cannot write the skel file", "link"},
		{"file at the skel directory", ".cocoon/skel", " is not a directory. So cocoon cannot write the skel file", "file"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pinEnglish(t)
			work := t.TempDir()
			t.Chdir(work)
			blocked := filepath.Join(work, filepath.FromSlash(tc.blocked))
			switch tc.kind {
			case "file":
				writeFileT(t, blocked, "x")
			case "link":
				dir := filepath.Join(work, "elsewhere")
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.MkdirAll(filepath.Dir(blocked), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(dir, blocked); err != nil {
					t.Fatal(err)
				}
			default:
				if err := os.MkdirAll(filepath.Join(blocked, "sub"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			cmd := NewCommand(io.Discard, io.Discard)
			cmd.SetArgs(nodeInitArgs())
			err := cmd.Execute()
			if !errors.Is(err, clihelpers.ErrFailure) {
				t.Fatalf("err = %v, want ErrFailure", err)
			}
			if !strings.HasPrefix(err.Error(), blocked+tc.want) || !strings.Contains(err.Error(), "Remove or rename") {
				t.Errorf("error does not name %s and say to remove or rename it: %v", blocked, err)
			}
			if _, statErr := os.Lstat(filepath.Join(work, config.DefaultConfigFileName)); !errors.Is(statErr, fs.ErrNotExist) {
				t.Errorf("cocoon.toml was written before init failed (lstat err = %v)", statErr)
			}
		})
	}
}

// TestRunInit_SudoSeedBlockedWritesNothing pins that where init cannot seed the
// password-sudo .gitignore or .env.local — a directory there or behind a
// symlink, or a file at .devcontainer — init fails naming the path and saying
// to remove it, before writing cocoon.toml. The password prompt reads only
// from a terminal, so the answers are replaced.
// TestCheckSudoSeedTargets_BothWrongNamesGitignore pins that, when the
// .gitignore and the secret file are both wrong, init always names the
// .gitignore, so the message does not change from run to run.
func TestCheckSudoSeedTargets_BothWrongNamesGitignore(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeFileT(t, filepath.Join(root, ".devcontainer", ".gitignore", "sub"), "x")
	writeFileT(t, filepath.Join(root, ".devcontainer", generate.SudoPasswordSecretFile, "sub"), "x")
	ans := initAnswers{Sudo: config.SudoModePassword, SudoPassword: "pw"}
	want := filepath.Join(root, ".devcontainer", ".gitignore")
	for range 100 {
		var pe *fsx.PathError
		if err := checkSudoSeedTargets(root, ans); !errors.As(err, &pe) || pe.Role != fsx.RoleGitignore || pe.Path != want {
			t.Fatalf("err = %v, want a PathError naming %s as the .gitignore", err, want)
		}
	}
}

func TestRunInit_SudoSeedBlockedWritesNothing(t *testing.T) {
	orig := collectAnswersFn
	t.Cleanup(func() { collectAnswersFn = orig })
	collectAnswersFn = func(flags *initFlags, cat *i18n.Catalog, plugins map[string]*plugin.Plugin) (initAnswers, error) {
		ans, err := orig(flags, cat, plugins)
		ans.SudoPassword = "s3cret-pw"
		return ans, err
	}
	for _, tc := range []struct {
		name, blocked, want string
		setup               func(t *testing.T, work string)
	}{
		{".gitignore is a directory", ".devcontainer/.gitignore", " is a directory, not a file.", func(t *testing.T, work string) {
			t.Helper()
			writeFileT(t, filepath.Join(work, ".devcontainer", ".gitignore", "sub"), "x")
		}},
		{".env.local is a symlink to a directory", ".devcontainer/.env.local", " is a directory, not a file.", func(t *testing.T, work string) {
			t.Helper()
			writeFileT(t, filepath.Join(work, "d", "f"), "x")
			writeFileT(t, filepath.Join(work, ".devcontainer", ".gitignore"), "")
			if err := os.Symlink(filepath.Join(work, "d"), filepath.Join(work, ".devcontainer", ".env.local")); err != nil {
				t.Skipf("symlink not supported: %v", err)
			}
		}},
		{".devcontainer is a file", ".devcontainer", " is not a directory.", func(t *testing.T, work string) {
			t.Helper()
			writeFileT(t, filepath.Join(work, ".devcontainer"), "x")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pinEnglish(t)
			work := t.TempDir()
			t.Chdir(work)
			tc.setup(t, work)
			cmd := NewCommand(io.Discard, io.Discard)
			cmd.SetArgs([]string{
				"--yes", "--service-name", "svc", "--username", "dev",
				"--image", "ubuntu", "--image-version", "24.04", "--sudo", "password",
			})
			err := cmd.Execute()
			if !errors.Is(err, clihelpers.ErrFailure) {
				t.Fatalf("err = %v, want ErrFailure", err)
			}
			blocked := filepath.Join(work, filepath.FromSlash(tc.blocked))
			if !strings.HasPrefix(err.Error(), blocked+tc.want) || !strings.HasSuffix(err.Error(), "Then run `cocoon init`.") {
				t.Errorf("error does not name %s and say to run cocoon init: %v", blocked, err)
			}
			if _, statErr := os.Lstat(filepath.Join(work, config.DefaultConfigFileName)); !errors.Is(statErr, fs.ErrNotExist) {
				t.Errorf("cocoon.toml was written before init failed (lstat err = %v)", statErr)
			}
		})
	}
}

// TestRunInit_ConfigWriteErrorNamesTheFile pins that init names cocoon.toml as
// the config file it cannot write, and the directory when it would make the
// file there, instead of a raw error, and that it writes nothing, not even the
// skel file in a .cocoon/ it can write to.
func TestRunInit_ConfigWriteErrorNamesTheFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes to any file")
	}
	for _, tc := range []struct {
		name   string
		setup  func(t *testing.T, work string)
		extra  []string
		denied func(work string) string
		want   func(work string) string
	}{
		{
			name: "existing file it cannot write", extra: []string{"--force"},
			setup: func(t *testing.T, work string) {
				t.Helper()
				p := filepath.Join(work, config.DefaultConfigFileName)
				writeFileT(t, p, "x")
				chmodT(t, p, 0o444)
			},
			denied: func(work string) string { return filepath.Join(work, config.DefaultConfigFileName) },
			want:   func(string) string { return " (permission denied). So cocoon cannot write the config file there." },
		},
		{
			name: "directory it cannot write",
			setup: func(t *testing.T, work string) {
				t.Helper()
				if err := os.Mkdir(filepath.Join(work, ".cocoon"), 0o755); err != nil {
					t.Fatal(err)
				}
				chmodT(t, work, 0o555)
			},
			denied: func(work string) string { return work },
			want: func(work string) string {
				return " (permission denied). So cocoon cannot write the config file " + filepath.Join(work, config.DefaultConfigFileName) + "."
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pinEnglish(t)
			work := t.TempDir()
			t.Chdir(work)
			tc.setup(t, work)
			cmd := NewCommand(io.Discard, io.Discard)
			cmd.SetArgs(nodeInitArgs(tc.extra...))
			err := cmd.Execute()
			if !errors.Is(err, clihelpers.ErrFailure) {
				t.Fatalf("err = %v, want ErrFailure", err)
			}
			want := "Your user cannot write to " + tc.denied(work) + tc.want(work)
			if !strings.HasPrefix(err.Error(), want) || !strings.HasSuffix(err.Error(), "Then run `cocoon init`.") {
				t.Errorf("err = %v\nwant it to start with %q and say to run cocoon init", err, want)
			}
			if _, statErr := os.Lstat(filepath.Join(work, ".cocoon", "skel")); !errors.Is(statErr, fs.ErrNotExist) {
				t.Errorf("the skel was written before init failed (lstat err = %v)", statErr)
			}
		})
	}
}

func chmodT(t *testing.T, p string, mode os.FileMode) {
	t.Helper()
	if err := os.Chmod(p, mode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(p, 0o755); err != nil {
			t.Error(err)
		}
	})
}

// TestRunInit_SudoSeedShapes pins what interactive init does with the
// password-sudo seeds when something is already there: a broken link at the
// .gitignore is replaced with a file, a .env.local that is a broken link or
// a file your user cannot read is left as it is, and one that is a link
// through a file, or a .gitignore lacking the line or a missing .env.local in
// a .devcontainer your user cannot write to, stops init before it writes
// cocoon.toml.
func TestRunInit_SudoSeedShapes(t *testing.T) {
	orig := collectAnswersFn
	t.Cleanup(func() { collectAnswersFn = orig })
	collectAnswersFn = func(flags *initFlags, cat *i18n.Catalog, plugins map[string]*plugin.Plugin) (initAnswers, error) {
		ans, err := orig(flags, cat, plugins)
		ans.SudoPassword = "s3cret-pw"
		return ans, err
	}
	dev := func(work string, rel ...string) string {
		return filepath.Join(append([]string{work, ".devcontainer"}, rel...)...)
	}
	for _, tc := range []struct {
		name  string
		perm  bool
		setup func(t *testing.T, work string)
		want  func(work string) string // the start of the error; "" for none
	}{
		{name: ".gitignore is a broken link", setup: func(t *testing.T, work string) {
			t.Helper()
			mkdirAllT(t, dev(work))
			symlinkInitT(t, filepath.Join(work, "gone"), dev(work, ".gitignore"))
		}},
		{name: ".env.local is a broken link", setup: func(t *testing.T, work string) {
			t.Helper()
			mkdirAllT(t, dev(work))
			symlinkInitT(t, filepath.Join(work, "gone"), dev(work, ".env.local"))
		}},
		{name: ".env.local cannot be read", perm: true, setup: func(t *testing.T, work string) {
			t.Helper()
			writeFileT(t, dev(work, ".env.local"), "x")
			chmodT(t, dev(work, ".env.local"), 0o000)
		}},
		{name: ".env.local is a link through a file", setup: func(t *testing.T, work string) {
			t.Helper()
			writeFileT(t, filepath.Join(work, "f"), "x")
			mkdirAllT(t, dev(work))
			symlinkInitT(t, filepath.Join(work, "f", "x"), dev(work, ".env.local"))
		}, want: func(work string) string { return dev(work, ".env.local") + " is a symbolic link to " }},
		{name: ".gitignore lacks the line in a .devcontainer it cannot write", perm: true, setup: func(t *testing.T, work string) {
			t.Helper()
			writeFileT(t, dev(work, ".gitignore"), "x\n")
			writeFileT(t, dev(work, ".env.local"), "SUDO_PASSWORD=pw\n")
			chmodT(t, dev(work), 0o555)
		}, want: func(work string) string { return "Your user cannot write to " + dev(work) + " (permission denied)." }},
		{name: ".gitignore has the line, no .env.local, in a .devcontainer it cannot write", perm: true, setup: func(t *testing.T, work string) {
			t.Helper()
			writeFileT(t, dev(work, ".gitignore"), ".env.local\n")
			chmodT(t, dev(work), 0o555)
		}, want: func(work string) string { return "Your user cannot write to " + dev(work) + " (permission denied)." }},
		{name: ".gitignore has the line in a .devcontainer it cannot write", perm: true, setup: func(t *testing.T, work string) {
			t.Helper()
			writeFileT(t, dev(work, ".gitignore"), ".env.local\n")
			writeFileT(t, dev(work, ".env.local"), "SUDO_PASSWORD=pw\n")
			chmodT(t, dev(work), 0o555)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.perm && os.Geteuid() == 0 {
				t.Skip("root reads and writes any file")
			}
			pinEnglish(t)
			work := t.TempDir()
			t.Chdir(work)
			tc.setup(t, work)
			cmd := NewCommand(io.Discard, io.Discard)
			cmd.SetArgs([]string{
				"--yes", "--service-name", "svc", "--username", "dev",
				"--image", "ubuntu", "--image-version", "24.04", "--sudo", "password",
			})
			err := cmd.Execute()
			_, statErr := os.Lstat(filepath.Join(work, config.DefaultConfigFileName))
			if tc.want == nil {
				if err != nil || statErr != nil {
					t.Fatalf("init = %v (cocoon.toml lstat err = %v), want it to pass", err, statErr)
				}
				if info, lerr := os.Lstat(dev(work, ".gitignore")); lerr != nil || !info.Mode().IsRegular() {
					t.Errorf(".gitignore is not a regular file after init (err = %v)", lerr)
				}
				return
			}
			if !errors.Is(err, clihelpers.ErrFailure) || !strings.HasPrefix(err.Error(), tc.want(work)) {
				t.Fatalf("err = %v, want ErrFailure starting with %q", err, tc.want(work))
			}
			if !errors.Is(statErr, fs.ErrNotExist) {
				t.Errorf("cocoon.toml was written before init failed (lstat err = %v)", statErr)
			}
		})
	}
}

func mkdirAllT(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
}

func symlinkInitT(t *testing.T, oldname, newname string) {
	t.Helper()
	if err := os.Symlink(oldname, newname); err != nil {
		t.Skipf("symlink not supported: %v", err)
	}
}
