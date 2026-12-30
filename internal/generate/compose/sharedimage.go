package compose

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/fsx"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/generate/yamlx"
)

// BuildInput is one generated file the image is built from.
type BuildInput struct {
	Name string
	Body string
}

const sharedTagLen = 16

// SharedImageRef returns [container].shared_image with its tag, or "" when it
// is not set. The tag is a hash of what the image is built from: files (the
// Dockerfile and the generated files it copies), BuildArgs, and the content and
// owner execute bit of the [[container.skel]] sources in ctx.BuildContextDir.
// An empty directory of a source does not count, as git does not keep it.
//
// LIMIT: what a [dockerfile] fragment copies by itself, .dockerignore, and what
// the build downloads are not in the hash. Read the Dockerfile's COPY lines if
// people miss a changed file.
func SharedImageRef(ctx *generate.WorkspaceContext, files []BuildInput) (string, error) {
	if !ctx.SharedImageEnabled() {
		return "", nil
	}
	h := sha256.New()
	// Each field goes in with its length, so no two lists of fields read alike.
	add := func(fields ...string) {
		for _, f := range fields {
			h.Write(fmt.Appendf(nil, "%d:%s", len(f), f))
		}
	}
	for _, f := range files {
		add("file", f.Name, f.Body)
	}
	for _, arg := range BuildArgs(ctx) {
		add("arg", arg)
	}
	for i, s := range ctx.SkelEntries() {
		fe := checkSkelSource(ctx, i, s)
		if fe == nil {
			if err := addSkelSource(ctx.BuildContextDir, i, s, add); err != nil {
				e := skelSourceErr(i, err)
				fe = &e
			}
		}
		if fe != nil {
			return "", &config.ValidationError{Path: ctx.ConfigPath, Errors: []config.FieldError{*fe}}
		}
	}
	return ctx.WS.Container.SharedImageName() + ":" + hex.EncodeToString(h.Sum(nil))[:sharedTagLen], nil
}

// addSkelSource adds the files and symbolic links of skel entry i, in name
// order. The build copies a link inside a source as a link, so its target text
// counts, not what it leads to.
func addSkelSource(buildDir string, i int, s config.SkelEntry, add func(...string)) error {
	// checkSkelSource has made sure that the build follows a link here as the
	// host does.
	source := filepath.Join(buildDir, filepath.FromSlash(s.Source))
	root, err := filepath.EvalSymlinks(source)
	if err != nil {
		return fsx.Classify(source, fsx.OpRead, err)
	}
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return fsx.Classify(p, fsx.OpRead, err)
		}
		name := strconv.Itoa(i) + filepath.ToSlash(strings.TrimPrefix(p, root))
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			target, err := os.Readlink(p)
			if err != nil {
				return fsx.Classify(p, fsx.OpRead, err)
			}
			add("skel link", name, target)
		case d.Type().IsRegular():
			info, err := d.Info()
			if err != nil {
				return fsx.Classify(p, fsx.OpRead, err)
			}
			body, err := fsx.ReadFile(p)
			if err != nil {
				return err
			}
			// git keeps only this permission bit, so the others differ between checkouts.
			add("skel file", name, strconv.FormatBool(info.Mode().Perm()&0o100 != 0), string(body))
		}
		return nil
	})
	return err //nolint:wrapcheck // the *fsx.PathError of the walk above
}

// GenerateBuild renders docker-compose.build.yml, which holds the build section
// that Generate leaves out with [container].shared_image. It is a file of its
// own because the Dev Containers CLI builds whenever it sees a build section,
// even when the image is there.
func GenerateBuild(ctx *generate.WorkspaceContext) (string, error) {
	service := yamlx.Map(yamlx.Pair{Key: "build", Value: buildSection(ctx)})
	body, err := yamlx.Marshal(yamlx.Map(yamlx.Pair{
		Key: "services", Value: yamlx.Map(yamlx.Pair{Key: ctx.ServiceName(), Value: service}),
	}))
	if err != nil {
		return "", fmt.Errorf("compose: %w", err)
	}
	return buildHeader + string(body), nil
}

// buildHeader has a line of its own, so that a user's copy of docker-compose.yml
// under this name is not taken for cocoon's file.
const buildHeader = header +
	"# Only for building the shared image; cocoon gen deletes this file when shared_image is gone.\n"

// IsGeneratedBuild reports whether body is a docker-compose.build.yml cocoon
// wrote: it starts with the header lines only that file has.
func IsGeneratedBuild(body string) bool { return strings.HasPrefix(body, buildHeader) }
