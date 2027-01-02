package devcontainerjson_test

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/generate/devcontainerjson"
	"github.com/sukekyo26/cocoon/internal/warn"
)

// updateGolden, when set with `go test -update-golden`, rewrites the
// testdata/*.expected files from the current generator output instead of
// asserting against them. Mirrors the dockerfile package convention.
var updateGolden = flag.Bool("update-golden", false, "rewrite testdata/*.expected from current generator output")

func TestGenerateGoldenSnapshot(t *testing.T) {
	t.Parallel()
	ws, err := config.LoadWorkspace(filepath.Join("..", "..", "..", "tests", "fixtures", "snapshot.cocoon.toml"))
	if err != nil {
		t.Fatalf("load fixture: %v", err)
	}
	ctx := &generate.WorkspaceContext{WS: ws}
	got, err := devcontainerjson.Generate(ctx)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	path := filepath.Join("testdata", "snapshot.expected")
	if *updateGolden {
		if werr := os.WriteFile(path, []byte(got), 0o600); werr != nil {
			t.Fatalf("update golden: %v", werr)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	if got != string(want) {
		t.Errorf("golden mismatch (run with -update-golden to refresh)\n--- got ---\n%s\n--- want ---\n%s", got, string(want))
	}
}

// TestGenerateCertificatesDisabledNoInitializeCommand verifies that
// when [certificates] is absent (or enable=false), the devcontainer.json
// generator emits no `initializeCommand` key. Cert-free workspaces get
// no host-side mkdir hook in their VS Code dev container config.
func TestGenerateCertificatesDisabledNoInitializeCommand(t *testing.T) {
	t.Parallel()
	ws, err := config.LoadWorkspace(filepath.Join("..", "..", "..", "tests", "fixtures", "snapshot.cocoon.toml"))
	if err != nil {
		t.Fatalf("load fixture: %v", err)
	}
	ws.Certificates = nil

	ctx := &generate.WorkspaceContext{WS: ws}
	got, err := devcontainerjson.Generate(ctx)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}

	for _, mustNot := range []string{
		"initializeCommand",
		"mkdir -p",
		".cocoon/certs",
	} {
		if strings.Contains(got, mustNot) {
			t.Errorf("devcontainer.json with [certificates] disabled must not contain %q\n--- got ---\n%s", mustNot, got)
		}
	}
}

// TestGenerateHomeFilesAddsTouchToInitializeCommand verifies that a
// workspace with [home_files] but no [certificates] emits an
// initializeCommand made only of the per-file touch commands
// (umask 077 + touch). No certs mkdir, no leftover `&&` from a missing
// certs prefix.
func TestGenerateHomeFilesAddsTouchToInitializeCommand(t *testing.T) {
	t.Parallel()
	ctx := &generate.WorkspaceContext{
		WS: &config.Workspace{
			HomeFiles: &config.HomeFilesSpec{Files: []string{".claude.json"}},
		},
	}
	got, err := devcontainerjson.Generate(ctx)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	for _, want := range []string{
		`"initializeCommand"`,
		`(umask 077 && mkdir -p \"$(dirname -- \"${HOME:?HOME must be set on the host}/.claude.json\")\" && touch \"${HOME:?HOME must be set on the host}/.claude.json\")`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("expected %q in output:\n%s", want, got)
		}
	}
	for _, mustNot := range []string{
		`mkdir -p \"${HOME:?HOME must be set on the host}/.cocoon/certs\"`,
	} {
		if strings.Contains(got, mustNot) {
			t.Errorf("home_files-only run must not emit %q:\n%s", mustNot, got)
		}
	}
}

// TestGenerateHomeFilesAndCertsMergeInitializeCommand verifies that when
// both [certificates] and [home_files] are configured, the generator
// emits a single initializeCommand key with `&&`-joined steps (certs
// mkdir first, then each home_files touch in declaration order). The
// orderedMap must not contain duplicate keys.
func TestGenerateHomeFilesAndCertsMergeInitializeCommand(t *testing.T) {
	t.Parallel()
	certsOn := true
	ctx := &generate.WorkspaceContext{
		WS: &config.Workspace{
			Certificates: &config.CertificatesSpec{Enable: &certsOn},
			HomeFiles:    &config.HomeFilesSpec{Files: []string{".claude.json", ".gemini/oauth_creds.json"}},
		},
	}
	got, err := devcontainerjson.Generate(ctx)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	wantLine := `"initializeCommand": "mkdir -p \"${HOME:?HOME must be set on the host}/.cocoon/certs\" && (umask 077 && mkdir -p \"$(dirname -- \"${HOME:?HOME must be set on the host}/.claude.json\")\" && touch \"${HOME:?HOME must be set on the host}/.claude.json\") && (umask 077 && mkdir -p \"$(dirname -- \"${HOME:?HOME must be set on the host}/.gemini/oauth_creds.json\")\" && touch \"${HOME:?HOME must be set on the host}/.gemini/oauth_creds.json\")"`
	if !strings.Contains(got, wantLine) {
		t.Errorf("merged initializeCommand mismatch.\nwant line: %s\n--- got ---\n%s", wantLine, got)
	}
	if n := strings.Count(got, `"initializeCommand"`); n != 1 {
		t.Errorf("initializeCommand should appear exactly once, got %d:\n%s", n, got)
	}
}

// TestGeneratePasswordSudoRunsPrepare pins that password sudo makes VS Code run
// manage.sh prepare on the host, after the other steps, and that a
// user-written initializeCommand still replaces the whole command.
func TestGeneratePasswordSudoRunsPrepare(t *testing.T) {
	t.Parallel()
	mode := config.SudoModePassword
	const prepare = "./.devcontainer/manage.sh prepare"
	for _, tc := range []struct {
		name string
		ws   *config.Workspace
		want string
	}{
		{"alone", &config.Workspace{}, `"initializeCommand": "` + prepare + `"`},
		{
			"after home_files",
			&config.Workspace{HomeFiles: &config.HomeFilesSpec{Files: []string{".claude.json"}}},
			`/.claude.json\") && ` + prepare + `"`,
		},
		{
			"replaced by the user's",
			&config.Workspace{Devcontainer: config.Devcontainer{"initializeCommand": "echo mine"}},
			`"initializeCommand": "echo mine"`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tc.ws.Container.Sudo = &config.SudoSpec{Mode: &mode}
			got, err := devcontainerjson.Generate(&generate.WorkspaceContext{WS: tc.ws})
			if err != nil {
				t.Fatalf("generate: %v", err)
			}
			if !strings.Contains(got, tc.want) {
				t.Errorf("want %s\n--- got ---\n%s", tc.want, got)
			}
		})
	}
}

// TestGenerateSharedImageRunsPrepare pins that a shared image alone makes VS
// Code run manage.sh prepare, which gets the image.
func TestGenerateSharedImageRunsPrepare(t *testing.T) {
	t.Parallel()
	name := "ghcr.io/org/app"
	ws := &config.Workspace{Container: config.ContainerSpec{SharedImage: &name}}
	got, err := devcontainerjson.Generate(&generate.WorkspaceContext{WS: ws})
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if want := `"initializeCommand": "./.devcontainer/manage.sh prepare"`; !strings.Contains(got, want) {
		t.Errorf("want %s\n--- got ---\n%s", want, got)
	}
}

// TestGenerateBothCertsAndHomeFilesDisabledOmitsInitializeCommand pins
// that the initializeCommand key is omitted entirely when neither
// [certificates] nor [home_files] is configured. Pairs with the existing
// TestGenerateCertificatesDisabledNoInitializeCommand which exercises
// the same omission for the certs-only branch.
func TestGenerateBothCertsAndHomeFilesDisabledOmitsInitializeCommand(t *testing.T) {
	t.Parallel()
	ctx := &generate.WorkspaceContext{WS: &config.Workspace{}}
	got, err := devcontainerjson.Generate(ctx)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if strings.Contains(got, "initializeCommand") {
		t.Errorf("initializeCommand must not appear when no host hooks are configured:\n%s", got)
	}
}

func TestGenerateMinimalDefaults(t *testing.T) {
	t.Parallel()
	ctx := &generate.WorkspaceContext{WS: &config.Workspace{}}
	got, err := devcontainerjson.Generate(ctx)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	for _, want := range []string{
		`"service": "dev"`,
		`"workspaceFolder": "/home/developer/workspace/dev"`,
		`"shutdownAction": "stopCompose"`,
		`"remoteUser": "developer"`,
		`"updateRemoteUserUID": false`,
		`"extensions": []`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("expected %q in output:\n%s", want, got)
		}
	}
	// With no [ports] section and no devcontainer.forward_ports override,
	// the forwardPorts key must be omitted entirely — emitting [3000]
	// (the historic default) silently forwarded a port the user never
	// declared, polluting `docker compose ps` and VS Code's "Ports" panel.
	if strings.Contains(got, `"forwardPorts"`) {
		t.Errorf("forwardPorts should be omitted when no ports are declared, got:\n%s", got)
	}
}

// TestGenerateWorkspaceDirOverride locks the path expansion of
// [workspace].dir into workspaceFolder. The cwd-mount branch ("." default)
// must append the service segment after the configured dir; multi-segment
// dirs flow through verbatim.
func TestGenerateWorkspaceDirOverride(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		spec   *config.WorkspaceSpec
		svc    string
		expect string
	}{
		{
			name:   "single_segment_cwd_mount",
			spec:   &config.WorkspaceSpec{MountRoot: ".", Dir: "myapp"},
			svc:    "svc",
			expect: `"workspaceFolder": "/home/developer/myapp/svc"`,
		},
		{
			name:   "nested_segment_cwd_mount",
			spec:   &config.WorkspaceSpec{MountRoot: ".", Dir: "work/myapp"},
			svc:    "svc",
			expect: `"workspaceFolder": "/home/developer/work/myapp/svc"`,
		},
		{
			name:   "single_segment_parent_mount",
			spec:   &config.WorkspaceSpec{MountRoot: "..", Dir: "myapp"},
			svc:    "svc",
			expect: `"workspaceFolder": "/home/developer/myapp"`,
		},
		{
			name:   "chain_mount_is_flat",
			spec:   &config.WorkspaceSpec{MountRoot: "../..", Dir: "myapp"},
			svc:    "svc",
			expect: `"workspaceFolder": "/home/developer/myapp"`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := &generate.WorkspaceContext{WS: &config.Workspace{
				Workspace: tc.spec,
				Container: config.ContainerSpec{ServiceName: tc.svc},
			}}
			got, err := devcontainerjson.Generate(ctx)
			if err != nil {
				t.Fatalf("generate: %v", err)
			}
			if !strings.Contains(got, tc.expect) {
				t.Errorf("missing %q in output:\n%s", tc.expect, got)
			}
		})
	}
}

// TestGenerateForwardPortsFromOverrideOnly verifies the key is emitted
// when devcontainer.forward_ports supplies values but [ports] is absent —
// the override path is the sole source.
func TestGenerateForwardPortsFromOverrideOnly(t *testing.T) {
	t.Parallel()
	ctx := &generate.WorkspaceContext{
		WS: &config.Workspace{
			Devcontainer: config.Devcontainer{
				"forwardPorts": []any{int64(9000)},
			},
		},
	}
	got, err := devcontainerjson.Generate(ctx)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if !strings.Contains(got, "\"forwardPorts\": [\n\t\t9000\n\t]") {
		t.Errorf("expected forwardPorts=[9000] from override, got:\n%s", got)
	}
}

func TestGenerateForwardPortsUnion(t *testing.T) {
	t.Parallel()
	ctx := &generate.WorkspaceContext{
		WS: &config.Workspace{
			Ports: &config.PortsSpec{Forward: []any{"3000:3000", "5173:5173"}},
			Devcontainer: config.Devcontainer{
				"forwardPorts": []any{int64(5173), int64(9000)},
			},
		},
	}
	got, err := devcontainerjson.Generate(ctx)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	want := "\"forwardPorts\": [\n\t\t3000,\n\t\t5173,\n\t\t9000\n\t]"
	if !strings.Contains(got, want) {
		t.Errorf("expected union %q, got:\n%s", want, got)
	}
}

// TestGenerateForwardPortsSkipsNonInt verifies that compose-only entries
// (port ranges, host-mode long-form) are skipped from forwardPorts and a
// warning is emitted to ctx.Warnings, but the remaining single-port entries
// still flow through.
func TestGenerateForwardPortsSkipsNonInt(t *testing.T) {
	t.Parallel()
	sink := warn.New()
	ctx := &generate.WorkspaceContext{
		Warnings: sink,
		WS: &config.Workspace{
			Ports: &config.PortsSpec{Forward: []any{
				"3000:3000",
				"3000-3005:3000-3005",
				map[string]any{"target": int64(8080), "mode": "host"},
				map[string]any{"target": int64(5432), "published": int64(15432)},
			}},
		},
	}
	got, err := devcontainerjson.Generate(ctx)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	// The long-form entry contributes its container-side `target` (5432),
	// not the published host port (15432).
	if !strings.Contains(got, "\"forwardPorts\": [\n\t\t3000,\n\t\t5432\n\t]") {
		t.Errorf("forwardPorts should be [3000, 5432], got:\n%s", got)
	}
	reasons := skipReasonCodes(t, sink)
	if !slices.Contains(reasons, warn.PortReasonRange) {
		t.Errorf("expected range skip reason, got %v", reasons)
	}
	if !slices.Contains(reasons, warn.PortReasonHostMode) {
		t.Errorf("expected host-mode skip reason, got %v", reasons)
	}
}

// skipReasonCodes returns the reason code of each PortSkip diagnostic in sink.
func skipReasonCodes(t *testing.T, sink *warn.Sink) []string {
	t.Helper()
	var out []string
	for _, w := range sink.All() {
		if w.Code != warn.PortSkip {
			continue
		}
		ref, ok := w.Args[len(w.Args)-1].(warn.Ref)
		if !ok {
			t.Fatalf("PortSkip reason arg is %T, want warn.Ref", w.Args[len(w.Args)-1])
		}
		out = append(out, ref.Code)
	}
	return out
}

func TestGenerateDeepMergeReplacesScalarsAndLists(t *testing.T) {
	t.Parallel()
	ctx := &generate.WorkspaceContext{
		WS: &config.Workspace{
			Devcontainer: config.Devcontainer{
				"name": "Custom Name",
				"customizations": map[string]any{
					"vscode": map[string]any{
						"extensions": []any{"foo.bar"},
						"settings":   map[string]any{"editor.tabSize": int64(4)},
					},
				},
			},
		},
	}
	got, err := devcontainerjson.Generate(ctx)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	for _, want := range []string{
		`"name": "Custom Name"`,
		`"extensions": [` + "\n\t\t\t\t\"foo.bar\"\n\t\t\t]",
		`"settings": {`,
		`"editor.tabSize": 4`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("expected %q in:\n%s", want, got)
		}
	}
}

// TestGenerateRemoteUserOverrideWins verifies a [devcontainer] override of
// remoteUser replaces the cocoon default (deepMerge keeps the existing slot).
func TestGenerateRemoteUserOverrideWins(t *testing.T) {
	t.Parallel()
	ctx := &generate.WorkspaceContext{
		WS: &config.Workspace{
			Devcontainer: config.Devcontainer{"remoteUser": "root"},
		},
	}
	got, err := devcontainerjson.Generate(ctx)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if !strings.Contains(got, `"remoteUser": "root"`) {
		t.Errorf("expected overridden remoteUser, got:\n%s", got)
	}
	if strings.Contains(got, `"remoteUser": "developer"`) {
		t.Errorf("the override must replace the default remoteUser:\n%s", got)
	}
}

// TestGenerateOwnKeysAreKnown pins that no key cocoon writes itself would bring
// a warning in [devcontainer].
func TestGenerateOwnKeysAreKnown(t *testing.T) {
	t.Parallel()
	certsOn := true
	got, err := devcontainerjson.Generate(&generate.WorkspaceContext{WS: &config.Workspace{
		Certificates: &config.CertificatesSpec{Enable: &certsOn},
		Ports:        &config.PortsSpec{Forward: []any{"3000:3000"}},
	}})
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	_, body, _ := strings.Cut(got, "\n")
	var written config.Devcontainer
	if err := json.Unmarshal([]byte(body), &written); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for _, k := range []string{"initializeCommand", "forwardPorts", "customizations"} {
		if _, ok := written[k]; !ok {
			t.Fatalf("the fixture does not write %q", k)
		}
	}
	sink := warn.New()
	written.WarnKeys(sink)
	if all := sink.All(); len(all) != 0 {
		t.Errorf("warnings on cocoon's own keys: %+v", all)
	}
}
