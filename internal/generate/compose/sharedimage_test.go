package compose_test

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/generate/compose"
	"github.com/sukekyo26/cocoon/internal/plugin"
	"github.com/sukekyo26/cocoon/internal/warn"
)

func sharedCtx(buildDir string) *generate.WorkspaceContext {
	name := "ghcr.io/org/app-dev"
	return &generate.WorkspaceContext{
		WS: &config.Workspace{Container: config.ContainerSpec{
			ServiceName: "dev", Username: "dev", Image: "debian", ImageVersion: "13", SharedImage: &name,
			Skel: []config.SkelEntry{{Source: "skel", Target: ".config/x"}},
		}},
		BuildContextDir: buildDir,
		Plugins:         map[string]*plugin.Plugin{},
		Warnings:        warn.New(),
	}
}

func mustRef(t *testing.T, ctx *generate.WorkspaceContext, files []compose.BuildInput) string {
	t.Helper()
	ref, err := compose.SharedImageRef(ctx, files)
	if err != nil {
		t.Fatalf("SharedImageRef: %v", err)
	}
	return ref
}

// TestSharedImageRef_FollowsTheBuildInputs changes one thing at a time and pins
// whether the tag changes.
func TestSharedImageRef_FollowsTheBuildInputs(t *testing.T) {
	t.Parallel()
	type state struct {
		ctx   *generate.WorkspaceContext
		files []compose.BuildInput
		skel  string
	}
	must := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name    string
		change  func(t *testing.T, s *state)
		changes bool
	}{
		{"nothing", func(*testing.T, *state) {}, false},
		{"Dockerfile", func(_ *testing.T, s *state) { s.files[0].Body += "RUN true\n" }, true},
		{"script content", func(_ *testing.T, s *state) { s.files[1].Body = "echo b\n" }, true},
		{"script name", func(_ *testing.T, s *state) { s.files[1].Name = "b/install.sh" }, true},
		{"text moved to the next file", func(_ *testing.T, s *state) {
			s.files[0].Body, s.files[1].Name = "FROM", " x\na/install.sh"
		}, true},
		{"base image", func(_ *testing.T, s *state) { s.ctx.WS.Container.Image = "ubuntu" }, true},
		{"base image version", func(_ *testing.T, s *state) { s.ctx.WS.Container.ImageVersion = "12" }, true},
		{"user name", func(_ *testing.T, s *state) { s.ctx.WS.Container.Username = "me" }, true},
		{"skel content", func(t *testing.T, s *state) {
			t.Helper()
			must(t, os.WriteFile(filepath.Join(s.skel, "run"), []byte("two"), 0o600))
		}, true},
		{"skel owner execute bit", func(t *testing.T, s *state) {
			t.Helper()
			must(t, os.Chmod(filepath.Join(s.skel, "run"), 0o700))
		}, true},
		{"skel group write", func(t *testing.T, s *state) {
			t.Helper()
			must(t, os.Chmod(filepath.Join(s.skel, "run"), 0o660))
		}, false},
		{"skel file added", func(t *testing.T, s *state) {
			t.Helper()
			must(t, os.WriteFile(filepath.Join(s.skel, "sub", "new"), nil, 0o600))
		}, true},
		{"skel file renamed", func(t *testing.T, s *state) {
			t.Helper()
			must(t, os.Rename(filepath.Join(s.skel, "run"), filepath.Join(s.skel, "walk")))
		}, true},
		{"skel link retargeted", func(t *testing.T, s *state) {
			t.Helper()
			must(t, os.Remove(filepath.Join(s.skel, "link")))
			must(t, os.Symlink("sub", filepath.Join(s.skel, "link")))
		}, true},
		{"empty skel directory", func(t *testing.T, s *state) {
			t.Helper()
			must(t, os.Mkdir(filepath.Join(s.skel, "empty"), 0o700))
		}, false},
		{"file beside the skel source", func(t *testing.T, s *state) {
			t.Helper()
			must(t, os.WriteFile(filepath.Join(filepath.Dir(s.skel), "other"), nil, 0o600))
		}, false},
		{"service name", func(_ *testing.T, s *state) { s.ctx.WS.Container.ServiceName = "other" }, false},
		{"env", func(_ *testing.T, s *state) { s.ctx.WS.Env = map[string]string{"A": "b"} }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			s := &state{
				ctx: sharedCtx(dir),
				files: []compose.BuildInput{
					{Name: "Dockerfile", Body: "FROM x\n"}, {Name: "a/install.sh", Body: "echo a\n"},
				},
				skel: filepath.Join(dir, "skel"),
			}
			must(t, os.MkdirAll(filepath.Join(s.skel, "sub"), 0o700))
			must(t, os.WriteFile(filepath.Join(s.skel, "run"), []byte("one"), 0o600))
			must(t, os.WriteFile(filepath.Join(s.skel, "sub", "f"), nil, 0o600))
			must(t, os.Symlink("run", filepath.Join(s.skel, "link")))

			before := mustRef(t, s.ctx, s.files)
			if !regexp.MustCompile(`^ghcr\.io/org/app-dev:[0-9a-f]{16}$`).MatchString(before) {
				t.Errorf("ref = %q, want the name and a 16-digit tag", before)
			}
			tc.change(t, s)
			if after := mustRef(t, s.ctx, s.files); (after != before) != tc.changes {
				t.Errorf("before %s, after %s; want a change = %v", before, after, tc.changes)
			}
		})
	}
}

// TestSharedImageRef_SkelSourceThroughALink pins that a source that is a link
// counts by the content it leads to, as COPY takes it.
func TestSharedImageRef_SkelSourceThroughALink(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	target := filepath.Join(dir, "real")
	if err := os.WriteFile(target, []byte("one"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real", filepath.Join(dir, "skel")); err != nil {
		t.Fatal(err)
	}
	ctx := sharedCtx(dir)
	before := mustRef(t, ctx, nil)
	if err := os.WriteFile(target, []byte("two"), 0o600); err != nil {
		t.Fatal(err)
	}
	if after := mustRef(t, ctx, nil); after == before {
		t.Error("the tag did not change with the file behind the link")
	}
}

// TestSharedImageRef_Edges pins the empty result without shared_image, and that
// a missing skel source is an error on its entry.
func TestSharedImageRef_Edges(t *testing.T) {
	t.Parallel()
	ctx := sharedCtx(t.TempDir())
	_, err := compose.SharedImageRef(ctx, nil)
	var ve *config.ValidationError
	if !errors.As(err, &ve) || ve.Errors[0].LocString() != "container.skel.0.source" {
		t.Errorf("err = %v, want a ValidationError at container.skel.0.source", err)
	}
	ctx.WS.Container.SharedImage = nil
	if ref, err := compose.SharedImageRef(ctx, nil); ref != "" || err != nil {
		t.Errorf("without shared_image = %q, %v, want nothing", ref, err)
	}
}

// TestGenerate_SharedImage pins that the compose file names the image and has no
// build section, which is in GenerateBuild's file as it was without
// shared_image.
func TestGenerate_SharedImage(t *testing.T) {
	t.Parallel()
	ctx := sharedCtx("")
	ctx.WS.Container.Skel = nil
	opts := compose.Options{Plugins: ctx.Plugins, Warnings: ctx.Warnings}
	if _, err := compose.Generate(ctx, opts); !errors.Is(err, generate.ErrNoSharedImageRef) {
		t.Errorf("without a tag: err = %v, want ErrNoSharedImageRef", err)
	}

	parse := func(body string, err error) map[string]any {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Services map[string]map[string]any `yaml:"services"`
		}
		if err := yaml.Unmarshal([]byte(body), &doc); err != nil {
			t.Fatal(err)
		}
		return doc.Services["dev"]
	}
	const ref = "ghcr.io/org/app-dev:0123456789abcdef"
	ctx.SharedImageRef = ref
	shared := parse(compose.Generate(ctx, opts))
	buildBody, err := compose.GenerateBuild(ctx)
	build := parse(buildBody, err)
	if !compose.IsGeneratedBuild(buildBody) {
		t.Errorf("IsGeneratedBuild is false for:\n%s", buildBody)
	}
	ctx.WS.Container.SharedImage = nil
	local := parse(compose.Generate(ctx, opts))

	if shared["image"] != ref || shared["build"] != nil {
		t.Errorf("image = %v, build = %v; want %s and no build", shared["image"], shared["build"], ref)
	}
	if local["image"] != nil || local["build"] == nil {
		t.Errorf("without shared_image: image = %v, build = %v; want a build only", local["image"], local["build"])
	}
	asYAML := func(v any) string {
		out, err := yaml.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	if len(build) != 1 || asYAML(build["build"]) != asYAML(local["build"]) {
		t.Errorf("build file service = %v, want only the build section %v", build, local["build"])
	}
	delete(shared, "image")
	delete(local, "build")
	if asYAML(shared) != asYAML(local) {
		t.Errorf("shared_image changed more than where the image comes from:\n%s\nwant\n%s", asYAML(shared), asYAML(local))
	}
}

// TestIsGeneratedBuild_NeedsItsOwnHeader pins that the header of the other
// compose file, or the right one further down, is not enough.
func TestIsGeneratedBuild_NeedsItsOwnHeader(t *testing.T) {
	t.Parallel()
	ctx := sharedCtx("")
	build, err := compose.GenerateBuild(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ctx.WS.Container.SharedImage, ctx.WS.Container.Skel = nil, nil
	main, err := compose.Generate(ctx, compose.Options{Plugins: ctx.Plugins, Warnings: ctx.Warnings})
	if err != nil {
		t.Fatal(err)
	}
	for body, want := range map[string]bool{
		build: true, build + "# edited\n": true,
		main: false, "# mine\n" + build: false, "services: {}\n": false, "": false,
	} {
		if got := compose.IsGeneratedBuild(body); got != want {
			t.Errorf("IsGeneratedBuild = %v, want %v for:\n%s", got, want, body)
		}
	}
}

// TestSharedImageRef_FileMovedToAnotherSkelEntry pins that a file counts with
// the entry it belongs to: the image puts it below that entry's target.
func TestSharedImageRef_FileMovedToAnotherSkelEntry(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, f := range []string{"a/x", "b/y", "b/z"} {
		p := filepath.Join(dir, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(f), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ctx := sharedCtx(dir)
	ctx.WS.Container.Skel = []config.SkelEntry{{Source: "a", Target: ".a"}, {Source: "b", Target: ".b"}}
	before := mustRef(t, ctx, nil)
	if err := os.Rename(filepath.Join(dir, "b/y"), filepath.Join(dir, "a/y")); err != nil {
		t.Fatal(err)
	}
	if after := mustRef(t, ctx, nil); after == before {
		t.Error("the tag did not change when a file moved to another entry's source")
	}
}
