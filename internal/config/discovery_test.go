package config_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/i18n"
)

func TestDiscover_FindsRootWorkspaceToml(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "workspace.toml"), "")

	got, err := config.Discover(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != filepath.Join(dir, "workspace.toml") {
		t.Fatalf("got %q, want %q", got, filepath.Join(dir, "workspace.toml"))
	}
}

func TestDiscover_FallsBackToDotCocoon(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".cocoon"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	mustWrite(t, filepath.Join(dir, ".cocoon", "workspace.toml"), "")

	got, err := config.Discover(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := filepath.Join(dir, ".cocoon", "workspace.toml")
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// TestDiscover_DotCocoonLayouts pins the .cocoon rules: a directory with a
// config file both directly and under .cocoon/ is ErrTwoConfigs wherever the
// walk starts (a directory named .cocoon is skipped, so cwd inside it sees the
// same files); one alone is returned; a closer directory still wins.
func TestDiscover_DotCocoonLayouts(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		files   []string // relative to root; a trailing "/" makes a directory
		cwd     string
		want    string // relative to root; "" = not found
		wantErr bool
	}{
		{name: ".cocoon only, cwd root", files: []string{".cocoon/cocoon.toml"}, cwd: ".", want: ".cocoon/cocoon.toml"},
		{name: ".cocoon only, cwd .cocoon", files: []string{".cocoon/cocoon.toml"}, cwd: ".cocoon", want: ".cocoon/cocoon.toml"},
		{name: ".cocoon workspace.toml only, cwd .cocoon", files: []string{".cocoon/workspace.toml"}, cwd: ".cocoon", want: ".cocoon/workspace.toml"},
		{name: "both, cwd root", files: []string{"cocoon.toml", ".cocoon/cocoon.toml"}, cwd: ".", wantErr: true},
		{name: "both, cwd sub", files: []string{"cocoon.toml", ".cocoon/cocoon.toml", "sub/"}, cwd: "sub", wantErr: true},
		{name: "both, cwd .cocoon", files: []string{"cocoon.toml", ".cocoon/cocoon.toml"}, cwd: ".cocoon", wantErr: true},
		{name: "both, cwd .cocoon/plugins", files: []string{"cocoon.toml", ".cocoon/cocoon.toml", ".cocoon/plugins/"}, cwd: ".cocoon/plugins", wantErr: true},
		{name: "root cocoon.toml and .cocoon workspace.toml", files: []string{"cocoon.toml", ".cocoon/workspace.toml"}, cwd: ".", wantErr: true},
		{name: "root workspace.toml and .cocoon cocoon.toml", files: []string{"workspace.toml", ".cocoon/cocoon.toml"}, cwd: ".", wantErr: true},
		{name: "closer directory wins over both in parent", files: []string{"cocoon.toml", ".cocoon/cocoon.toml", "sub/cocoon.toml"}, cwd: "sub", want: "sub/cocoon.toml"},
		{name: "git marker inside .cocoon", files: []string{"cocoon.toml", ".cocoon/.git/"}, cwd: ".cocoon", want: "cocoon.toml"},
		{name: "nested .cocoon/.cocoon is never a candidate", files: []string{".git/", ".cocoon/.cocoon/cocoon.toml"}, cwd: ".cocoon/.cocoon", want: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			for _, f := range tc.files {
				p := filepath.Join(root, filepath.FromSlash(f))
				if strings.HasSuffix(f, "/") {
					if err := os.MkdirAll(p, 0o755); err != nil {
						t.Fatal(err)
					}
					continue
				}
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				mustWrite(t, p, "")
			}
			got, err := config.Discover(filepath.Join(root, filepath.FromSlash(tc.cwd)))
			if tc.wantErr {
				if !errors.Is(err, config.ErrTwoConfigs) {
					t.Fatalf("err = %v (got %q), want ErrTwoConfigs", err, got)
				}
				for _, f := range tc.files[:2] {
					if !strings.Contains(err.Error(), filepath.Join(root, filepath.FromSlash(f))) {
						t.Errorf("err = %q, want it to name %s", err.Error(), f)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			want := ""
			if tc.want != "" {
				want = filepath.Join(root, filepath.FromSlash(tc.want))
			}
			if got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
		})
	}
}

// TestProjectRoot pins the root rule: the parent of a directory named exactly
// .cocoon, else the config file's directory.
func TestProjectRoot(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"/r/cocoon.toml":             "/r",
		"/r/workspace.toml":          "/r",
		"/r/.cocoon/cocoon.toml":     "/r",
		"/r/.cocoon/workspace.toml":  "/r",
		"/r/.cocoon/sub/cocoon.toml": "/r/.cocoon/sub",
		"/r/.cocoonx/cocoon.toml":    "/r/.cocoonx",
		"/r/x.cocoon/cocoon.toml":    "/r/x.cocoon",
		"/x/.cocoon/.cocoon/c.toml":  "/x/.cocoon",
		"/.cocoon/cocoon.toml":       "/",
	}
	for slashIn, slashWant := range cases {
		in, want := filepath.FromSlash(slashIn), filepath.FromSlash(slashWant)
		if got := config.ProjectRoot(in); got != want {
			t.Errorf("ProjectRoot(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDiscover_FindsRootCocoonToml(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "cocoon.toml"), "")

	got, err := config.Discover(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != filepath.Join(dir, "cocoon.toml") {
		t.Fatalf("got %q, want %q", got, filepath.Join(dir, "cocoon.toml"))
	}
}

// TestDiscover_PrefersCocoonTomlOverWorkspaceToml pins that, within one
// directory, cocoon.toml wins over the legacy workspace.toml fallback.
func TestDiscover_PrefersCocoonTomlOverWorkspaceToml(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "cocoon.toml"), "preferred")
	mustWrite(t, filepath.Join(dir, "workspace.toml"), "fallback")

	got, err := config.Discover(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != filepath.Join(dir, "cocoon.toml") {
		t.Fatalf("got %q, want root cocoon.toml", got)
	}
}

// TestDiscover_PrefersDotCocoonCocoonTomlOverWorkspace pins the in-directory
// order: .cocoon/cocoon.toml outranks .cocoon/workspace.toml.
func TestDiscover_PrefersDotCocoonCocoonTomlOverWorkspace(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".cocoon"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	mustWrite(t, filepath.Join(dir, ".cocoon", "cocoon.toml"), "preferred")
	mustWrite(t, filepath.Join(dir, ".cocoon", "workspace.toml"), "fallback")

	got, err := config.Discover(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := filepath.Join(dir, ".cocoon", "cocoon.toml")
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// TestDiscover_ProximityBeatsPreferredName pins that a closer directory wins
// even when it only holds the legacy name: a child's workspace.toml outranks a
// parent's cocoon.toml.
func TestDiscover_ProximityBeatsPreferredName(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "cocoon.toml"), "parent")
	child := filepath.Join(root, "child")
	if err := os.MkdirAll(child, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	mustWrite(t, filepath.Join(child, "workspace.toml"), "child")

	got, err := config.Discover(child)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != filepath.Join(child, "workspace.toml") {
		t.Fatalf("got %q, want child workspace.toml (proximity wins)", got)
	}
}

func TestDiscover_AscendsToParent(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "workspace.toml"), "")
	child := filepath.Join(root, "subdir", "deep")
	if err := os.MkdirAll(child, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	got, err := config.Discover(child)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != filepath.Join(root, "workspace.toml") {
		t.Fatalf("got %q, want %q", got, filepath.Join(root, "workspace.toml"))
	}
}

func TestDiscover_StopsAtGitMarker(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "workspace.toml"), "outside")

	innerRepo := filepath.Join(root, "repo")
	if err := os.MkdirAll(filepath.Join(innerRepo, ".git"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	leaf := filepath.Join(innerRepo, "src")
	if err := os.MkdirAll(leaf, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	got, err := config.Discover(leaf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "" {
		t.Fatalf("expected '' (stopped at .git boundary), got %q", got)
	}
}

func TestDiscover_NoWorkspaceFound(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	got, err := config.Discover(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "" {
		t.Fatalf("expected empty, got %q", got)
	}
}

// TestDiscover_PropagatesStatError pins that a stat failure other than
// "not found" (here, a permission-denied directory) surfaces as an error
// instead of being silently treated as "no workspace here".
func TestDiscover_PropagatesStatError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("running as root bypasses directory permission bits")
	}
	t.Parallel()
	locked := filepath.Join(t.TempDir(), "locked")
	if err := os.MkdirAll(locked, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	// Drop all permissions so os.Stat on an entry inside locked fails with a
	// permission error (not fs.ErrNotExist), exercising the propagation path.
	if err := os.Chmod(locked, 0o000); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) }) //nolint:errcheck // best-effort cleanup

	if _, err := config.Discover(locked); err == nil {
		t.Fatal("expected a non-nil error for a permission-denied stat, got nil")
	}
}

func mustWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// TestDiscover_UnreadableDotCocoonSaysWhatToFix pins the error when .cocoon/
// cannot be searched: it names the probed path once and .cocoon as the
// directory your user cannot enter, instead of a doubled "stat X: stat X: ...".
func TestDiscover_UnreadableDotCocoonSaysWhatToFix(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("running as root bypasses directory permission bits")
	}
	t.Parallel()
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "cocoon.toml"), "")
	dot := filepath.Join(root, ".cocoon")
	if err := os.MkdirAll(dot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dot, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dot, 0o755) }) //nolint:errcheck // best-effort cleanup
	_, err := config.Discover(root)
	if err == nil {
		t.Fatal("want an error for an unreadable .cocoon")
	}
	probed := filepath.Join(dot, "cocoon.toml")
	msg := err.Error()
	if strings.Count(msg, probed) != 1 || !strings.HasPrefix(msg, "Your user cannot enter the directory "+dot+" ") {
		t.Errorf("err = %q, want %s named once and %s as the directory not entered", msg, probed, dot)
	}
}

// TestDiscover_DotCocoonNotADirectory pins the error when .cocoon is not a
// directory: it names .cocoon, says what it is and to remove or fix it, not to
// fix permissions, and discovery still stops even with a cocoon.toml beside
// it. A candidate that is a symlink through a file is named as such.
func TestDiscover_DotCocoonNotADirectory(t *testing.T) {
	t.Parallel()
	// %[1]s is the root.
	const (
		notDirEN = "%[1]s/.cocoon is not a directory. So cocoon cannot read the config file %[1]s/.cocoon/cocoon.toml. " +
			"Remove or rename %[1]s/.cocoon, or make it a directory. Then run the command again."
		notDirJA = "%[1]s/.cocoon はディレクトリではありません。そのため、cocoon は %[1]s/.cocoon/cocoon.toml（設定ファイル）を読めません。" +
			"%[1]s/.cocoon を消すか名前を変えるか、ディレクトリにしてください。その後、もう一度実行してください。"
	)
	cases := []struct {
		name           string
		make           func(t *testing.T, root string)
		wantEN, wantJA string
		withTop        bool
	}{
		{name: "file", wantEN: notDirEN, wantJA: notDirJA, make: func(t *testing.T, root string) {
			t.Helper()
			mustWrite(t, filepath.Join(root, ".cocoon"), "")
		}},
		{name: "file beside cocoon.toml", wantEN: notDirEN, wantJA: notDirJA, withTop: true, make: func(t *testing.T, root string) {
			t.Helper()
			mustWrite(t, filepath.Join(root, ".cocoon"), "")
		}},
		{
			name: "symlink to a file",
			wantEN: "%[1]s/.cocoon is a symbolic link to f, which is a file, not a directory. " +
				"So cocoon cannot read the config file %[1]s/.cocoon/cocoon.toml. Fix the link, or remove it. Then run the command again.",
			wantJA: "%[1]s/.cocoon は f へのシンボリックリンクですが、リンク先はディレクトリでなくファイルです。" +
				"そのため、cocoon は %[1]s/.cocoon/cocoon.toml（設定ファイル）を読めません。リンクを直すか、消してください。その後、もう一度実行してください。",
			make: func(t *testing.T, root string) {
				t.Helper()
				mustWrite(t, filepath.Join(root, "f"), "")
				mustSymlink(t, "f", filepath.Join(root, ".cocoon"))
			},
		},
		{
			name: "candidate links through a file",
			wantEN: "%[1]s/.cocoon/cocoon.toml is a symbolic link to ../f/x, which is a file, not a directory. " +
				"So cocoon cannot read it as the config file. Fix the link, or remove it. Then run the command again.",
			wantJA: "%[1]s/.cocoon/cocoon.toml は ../f/x へのシンボリックリンクですが、リンク先はディレクトリでなくファイルです。" +
				"そのため、cocoon はこれ（設定ファイル）を読めません。リンクを直すか、消してください。その後、もう一度実行してください。",
			make: func(t *testing.T, root string) {
				t.Helper()
				mustWrite(t, filepath.Join(root, "f"), "")
				if err := os.Mkdir(filepath.Join(root, ".cocoon"), 0o755); err != nil {
					t.Fatal(err)
				}
				mustSymlink(t, filepath.Join("..", "f", "x"), filepath.Join(root, ".cocoon", "cocoon.toml"))
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			if tc.withTop {
				mustWrite(t, filepath.Join(root, "cocoon.toml"), "")
			}
			tc.make(t, root)
			_, err := config.Discover(root)
			if err == nil {
				t.Fatal("want an error")
			}
			if got, want := err.Error(), fmt.Sprintf(tc.wantEN, root); got != want {
				t.Errorf("err = %q, want %q", got, want)
			}
			var loc i18n.Localizer
			if !errors.As(err, &loc) {
				t.Fatalf("err %T does not localize", err)
			}
			if got, want := loc.Localize(i18n.New(i18n.LangJA)), fmt.Sprintf(tc.wantJA, root); got != want {
				t.Errorf("ja = %q, want %q", got, want)
			}
			if _, cerr := config.CheckSingleConfig(root); cerr == nil || cerr.Error() != err.Error() {
				t.Errorf("CheckSingleConfig err = %v, want %q", cerr, err)
			}
		})
	}
}

func mustSymlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Fatalf("symlink %s: %v", link, err)
	}
}
