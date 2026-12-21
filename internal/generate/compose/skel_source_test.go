package compose_test

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/fsx"
)

// skelTree builds what a skel source case needs: dirs, files (with
// "mode:path" for a file of that mode) and links "link=target", all relative
// to root, the directory that holds the build context p.
type skelTree struct {
	dirs, files, links []string
}

func (s skelTree) build(t *testing.T, root string) {
	t.Helper()
	for _, d := range s.dirs {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range s.files {
		p := filepath.Join(root, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, l := range s.links {
		link, target, _ := cut(l, "=")
		p := filepath.Join(root, link)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if filepath.IsAbs(target) || target[0] == '@' {
			target = filepath.Join(root, target[1:]) // "@x": the absolute path of root/x
		}
		if err := os.Symlink(target, p); err != nil {
			t.Skipf("symlink: %v", err)
		}
	}
}

func cut(s, sep string) (string, string, bool) {
	for i := 0; i+len(sep) <= len(s); i++ {
		if s[i:i+len(sep)] == sep {
			return s[:i], s[i+len(sep):], true
		}
	}
	return s, "", false
}

// TestGenerate_SkelSourceLinks pins which symbolic links on the way to a skel
// source gen lets through: the image build reads the build context as "/", so
// a link must be relative, with any ".." only at its start, and stay inside
// it; otherwise the build follows it elsewhere than the host and gen names the
// link (err_skel_source_link), the one that holds the offending target. The
// cases A-W are the shapes run against docker 29.10.2 while designing this.
func TestGenerate_SkelSourceLinks(t *testing.T) {
	t.Parallel()
	const src = "p/.cocoon/skel/gh"
	cases := []struct {
		name string
		tree skelTree
		link string // the link gen names, relative to root; "" when gen passes
	}{
		{"A up to the root and down", skelTree{files: []string{"p/data/gh"}, links: []string{src + "=../../data/gh"}}, ""},
		{"B absolute, inside", skelTree{files: []string{"p/data/gh"}, links: []string{src + "=@p/data/gh"}}, src},
		{"C above and back", skelTree{files: []string{"p/data/gh"}, links: []string{src + "=../../../p/data/gh"}}, src},
		{"C2 one .. too many", skelTree{files: []string{"p/data/gh", "data/gh"}, links: []string{src + "=../../../data/gh"}}, src},
		{"D chain", skelTree{files: []string{"p/data/gh"}, links: []string{src + "=gh2", "p/.cocoon/skel/gh2=../../data/gh"}}, ""},
		{"E .. after a directory link", skelTree{
			dirs: []string{"p/data/x/y"}, files: []string{"p/data/x/e"},
			links: []string{"p/data/d=x/y", src + "=../../data/d/../e"},
		}, src},
		{"E2 .. after a name, the folded path there too", skelTree{
			dirs: []string{"p/data/x/y"}, files: []string{"p/data/x/e", "p/data/e"},
			links: []string{"p/data/d=x/y", src + "=../../data/d/../e"},
		}, src},
		{"F the link with the .. is named, not one read after it", skelTree{
			dirs: []string{"p/x"}, files: []string{"e"},
			links: []string{"p/d=x", src + "=../../d/../../e"},
		}, src},
		{"G a middle segment leads out", skelTree{files: []string{"shared/.cocoon/skel/gh"}, links: []string{"p/.cocoon=../shared/.cocoon"}}, "p/.cocoon"},
		{"J trailing slash", skelTree{files: []string{"p/data/dir/f"}, links: []string{src + "=../../data/dir/"}}, ""},
		{"K a real directory with a link out inside", skelTree{
			files: []string{"out"}, dirs: []string{src},
			links: []string{src + "/o=@out"},
		}, ""},
		{"L chain ending absolute", skelTree{files: []string{"p/data/gh"}, links: []string{src + "=mid", "p/.cocoon/skel/mid=@p/data/gh"}}, "p/.cocoon/skel/mid"},
		{"M ./ target", skelTree{files: []string{"p/.cocoon/skel/real"}, links: []string{src + "=./real"}}, ""},
		{"O absolute out, nothing there", skelTree{links: []string{src + "=/nonexistent/xx"}}, src},
		{"P absolute, there only under the context", skelTree{files: []string{"p/data/gh"}, links: []string{src + "=/data/gh"}}, src},
		{"Q a middle segment stays inside", skelTree{files: []string{"p/skel2/gh"}, links: []string{"p/.cocoon/skel=../skel2"}}, ""},
		{"R relative out, nothing there", skelTree{links: []string{src + "=../../../nowhere"}}, src},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Helper()
			t.Parallel()
			root := t.TempDir()
			if err := os.MkdirAll(filepath.Join(root, "p", ".cocoon", "skel"), 0o755); err != nil {
				t.Fatal(err)
			}
			tc.tree.build(t, root)
			ws := overlapWS()
			ws.Container.Skel = []config.SkelEntry{{Source: ".cocoon/skel/gh", Target: ".gh"}}
			err := runOverlap(t, ws, filepath.Join(root, "p")).err
			if tc.link == "" {
				if err != nil {
					t.Fatalf("Generate() error = %v, want nil", err)
				}
				return
			}
			errs := fieldErrors(t, err)
			if len(errs) != 1 || !hasFieldError(errs, "err_skel_source_link", "container.skel.0.source") {
				t.Fatalf("errors = %+v, want err_skel_source_link at container.skel.0.source", errs)
			}
			if got, want := errs[0].Args[1], filepath.Join(root, tc.link); got != want {
				t.Errorf("names the link %v, want %s", got, want)
			}
		})
	}
}

// TestGenerate_SkelSourceThere pins the rest of what gen asks of a skel
// source, after its links: it is there and your user can read it and all in
// it, through a link to a directory too; a loop is named as one. Each is
// err_host_path at container.skel.0.source, naming where it fails.
func TestGenerate_SkelSourceThere(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root reads any file")
	}
	const src = "p/.cocoon/skel/gh"
	cases := []struct {
		name  string
		tree  skelTree
		setup func(t *testing.T, root string)
		kind  fsx.Kind
		at    string // relative to root
	}{
		{name: "S missing", kind: fsx.KindMissing, at: src},
		{name: "N loop", tree: skelTree{links: []string{src + "=gh"}}, kind: fsx.KindLinkLoop, at: src},
		{name: "W two-link loop", tree: skelTree{links: []string{src + "=gh2", "p/.cocoon/skel/gh2=gh"}}, kind: fsx.KindLinkLoop, at: src},
		{name: "named pipe", setup: func(t *testing.T, root string) {
			t.Helper()
			if err := syscall.Mkfifo(filepath.Join(root, src), 0o600); err != nil {
				t.Skipf("mkfifo: %v", err)
			}
		}, kind: fsx.KindNotRegular, at: src},
		{name: "unreadable file", tree: skelTree{files: []string{src}}, setup: func(t *testing.T, root string) {
			t.Helper()
			chmodRestore(t, filepath.Join(root, src), 0o200)
		}, kind: fsx.KindUnreadable, at: src},
		{name: "U a middle directory your user cannot enter", tree: skelTree{files: []string{src}}, setup: func(t *testing.T, root string) {
			t.Helper()
			chmodRestore(t, filepath.Join(root, "p/.cocoon/skel"), 0o600)
		}, kind: fsx.KindUnsearchable, at: "p/.cocoon/skel"},
		{name: "a directory your user cannot enter", tree: skelTree{dirs: []string{src}}, setup: func(t *testing.T, root string) {
			t.Helper()
			chmodRestore(t, filepath.Join(root, src), 0o600)
		}, kind: fsx.KindUnsearchable, at: src},
		{name: "a file inside your user cannot read", tree: skelTree{files: []string{src + "/hosts.yml"}}, setup: func(t *testing.T, root string) {
			t.Helper()
			chmodRestore(t, filepath.Join(root, src, "hosts.yml"), 0o200)
		}, kind: fsx.KindUnreadable, at: src + "/hosts.yml"},
		{name: "I a link to a directory with a file your user cannot read", tree: skelTree{
			files: []string{"p/data/dir/secret"},
			links: []string{src + "=../../data/dir"},
		}, setup: func(t *testing.T, root string) {
			t.Helper()
			chmodRestore(t, filepath.Join(root, "p/data/dir/secret"), 0o200)
		}, kind: fsx.KindUnreadable, at: "p/data/dir/secret"},
		{
			name: "V absolute out, unreadable: the link first", tree: skelTree{files: []string{"secret"}, links: []string{src + "=@secret"}},
			setup: func(t *testing.T, root string) {
				t.Helper()
				chmodRestore(t, filepath.Join(root, "secret"), 0o200)
			}, kind: 255,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Helper()
			t.Parallel()
			root := t.TempDir()
			if err := os.MkdirAll(filepath.Join(root, "p", ".cocoon", "skel"), 0o755); err != nil {
				t.Fatal(err)
			}
			tc.tree.build(t, root)
			if tc.setup != nil {
				tc.setup(t, root)
			}
			ws := overlapWS()
			ws.Container.Skel = []config.SkelEntry{{Source: ".cocoon/skel/gh", Target: ".gh"}}
			errs := fieldErrors(t, runOverlap(t, ws, filepath.Join(root, "p")).err)
			if tc.kind == 255 {
				if !hasFieldError(errs, "err_skel_source_link", "container.skel.0.source") {
					t.Fatalf("errors = %+v, want err_skel_source_link", errs)
				}
				return
			}
			if len(errs) != 1 || !hasFieldError(errs, "err_host_path", "container.skel.0.source") {
				t.Fatalf("errors = %+v, want err_host_path at container.skel.0.source", errs)
			}
			var pe *fsx.PathError
			why, isErr := errs[0].Args[0].(error)
			if !isErr || !errors.As(why, &pe) || pe.Kind != tc.kind || pe.At != filepath.Join(root, tc.at) {
				t.Fatalf("names %#v, want %v at %s", errs[0].Args[0], tc.kind, tc.at)
			}
		})
	}
}

// TestGenerate_SkelSourceBuildContext pins that gen judges the links below the
// build context alone: a context spelled through a link (H) passes, and a
// build context that is not a directory is left to the output directory's
// check, which names --output.
func TestGenerate_SkelSourceBuildContext(t *testing.T) {
	t.Parallel()
	ws := func() *config.Workspace {
		w := overlapWS()
		w.Container.Skel = []config.SkelEntry{{Source: ".cocoon/skel/gh", Target: ".gh"}}
		return w
	}
	t.Run("H a context spelled through a link", func(t *testing.T) {
		t.Helper()
		t.Parallel()
		root := t.TempDir()
		skelTree{files: []string{"real/p/data/gh"}, links: []string{"link=real", "real/p/.cocoon/skel/gh=../../data/gh"}}.build(t, root)
		if err := runOverlap(t, ws(), filepath.Join(root, "link", "p")).err; err != nil {
			t.Fatalf("Generate() error = %v, want nil", err)
		}
	})
	t.Run("a build context that is a file", func(t *testing.T) {
		t.Helper()
		t.Parallel()
		root := t.TempDir()
		skelTree{files: []string{"out"}}.build(t, root)
		if err := runOverlap(t, ws(), filepath.Join(root, "out")).err; err != nil {
			t.Fatalf("Generate() error = %v, want nil (left to --output)", err)
		}
	})
}

func chmodRestore(t *testing.T, p string, mode os.FileMode) {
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
