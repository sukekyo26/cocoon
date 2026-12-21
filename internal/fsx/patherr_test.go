package fsx_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"testing/fstest"

	"github.com/sukekyo26/cocoon/internal/fsx"
)

// fx makes paths of a shape under root.
type fx struct {
	t    *testing.T
	root string
}

func (f *fx) p(rel ...string) string { return filepath.Join(append([]string{f.root}, rel...)...) }

func (f *fx) file(rel string) string {
	f.t.Helper()
	p := f.p(rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
		f.t.Fatal(err)
	}
	return p
}

func (f *fx) dir(rel string) string {
	f.t.Helper()
	p := f.p(rel)
	if err := os.MkdirAll(p, 0o750); err != nil {
		f.t.Fatal(err)
	}
	return p
}

func (f *fx) link(target, rel string) string {
	f.t.Helper()
	p := f.p(rel)
	if err := os.Symlink(target, p); err != nil {
		f.t.Fatal(err)
	}
	return p
}

// closed makes the directory rel with mode and opens it again when the test
// ends, so the TempDir can be removed.
func (f *fx) closed(rel string, mode fs.FileMode) {
	f.t.Helper()
	p := f.dir(rel)
	if err := os.Chmod(p, mode); err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() {
		if err := os.Chmod(p, 0o750); err != nil {
			f.t.Error(err)
		}
	})
}

func (f *fx) chmod(p string, mode fs.FileMode) {
	f.t.Helper()
	if err := os.Chmod(p, mode); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fx) fifo(rel string) string {
	f.t.Helper()
	p := f.p(rel)
	if err := syscall.Mkfifo(p, 0o600); err != nil {
		f.t.Skipf("mkfifo: %v", err)
	}
	return p
}

func skipRoot(t *testing.T) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root reads, writes and enters any directory")
	}
}

func asPathError(t *testing.T, err error) *fsx.PathError {
	t.Helper()
	var pe *fsx.PathError
	if !errors.As(err, &pe) {
		t.Fatalf("err = %v (%T), want a *fsx.PathError", err, err)
	}
	return pe
}

func TestCheck(t *testing.T) {
	t.Parallel()
	readFile := fsx.Target{Want: fsx.WantFile, There: fsx.ThereRead, Missing: fsx.MissingSkip}
	makeDir := fsx.Target{Want: fsx.WantDir, There: fsx.ThereRead, Missing: fsx.MissingCreate}
	replaceFile := fsx.Target{Want: fsx.WantFile, There: fsx.ThereReplace, Missing: fsx.MissingCreate}
	overwrite := fsx.Target{Want: fsx.WantFile, There: fsx.ThereOverwrite, Missing: fsx.MissingCreate}
	cases := []struct {
		name   string
		shape  func(f *fx) string
		target fsx.Target
		perm   bool
		ok     bool
		kind   fsx.Kind
		at     string // relative to root; "" is the path
		link   string
		op     fsx.Op
	}{
		{name: "file", shape: func(f *fx) string { return f.file("f") }, target: readFile, ok: true},
		{name: "missing skip", shape: func(f *fx) string { return f.p("none") }, target: readFile, ok: true},
		{name: "missing under missing", shape: func(f *fx) string { return f.p("a", "b", "c") }, target: makeDir, ok: true},
		{
			name: "missing fail", shape: func(f *fx) string { return f.p("none") },
			target: fsx.Target{Want: fsx.WantEither, There: fsx.ThereRead, Missing: fsx.MissingFail}, kind: fsx.KindMissing,
		},
		{name: "dir for a file", shape: func(f *fx) string { return f.dir("d") }, target: readFile, kind: fsx.KindIsDir},
		{
			name: "dir for a file replaced", shape: func(f *fx) string { return f.dir("d") },
			target: replaceFile, kind: fsx.KindIsDir, op: fsx.OpCreate,
		},
		{name: "file for a dir", shape: func(f *fx) string { return f.file("f") }, target: makeDir, kind: fsx.KindNotDir},
		{
			name: "link to a file for a dir", shape: func(f *fx) string { f.file("f"); return f.link("f", "l") },
			target: makeDir, kind: fsx.KindLinkThroughFile, link: "f",
		},
		{
			name: "file on the way", shape: func(f *fx) string { f.file("g"); return f.p("g", "x", "y") },
			target: replaceFile, kind: fsx.KindNotDir, at: "g", op: fsx.OpCreate,
		},
		{
			name:   "link through a file on the way",
			shape:  func(f *fx) string { f.link(f.file("f"), "l"); return f.p("l", "x") },
			target: readFile, kind: fsx.KindLinkThroughFile, at: "l", link: "<r>/f",
		},
		{
			name:   "link through a file",
			shape:  func(f *fx) string { f.file("f"); return f.link("f/x", "l") },
			target: readFile, kind: fsx.KindLinkThroughFile, link: "f/x",
		},
		{
			name: "broken link for a dir", shape: func(f *fx) string { return f.link("none", "l") },
			target: makeDir, kind: fsx.KindBrokenLink, link: "none", op: fsx.OpMkdir,
		},
		{name: "broken link written through", shape: func(f *fx) string { return f.link("none", "l") }, target: overwrite, ok: true},
		{name: "broken link replaced", shape: func(f *fx) string { return f.link("none", "l") }, target: replaceFile, ok: true},
		{
			name: "broken link on the way", shape: func(f *fx) string { f.link("none", "l"); return f.p("l", "x") },
			target: replaceFile, kind: fsx.KindBrokenLink, at: "l", link: "none", op: fsx.OpCreate,
		},
		{name: "loop", shape: func(f *fx) string { return f.link("l", "l") }, target: readFile, kind: fsx.KindLinkLoop, link: "l"},
		{
			name: "loop on the way", shape: func(f *fx) string { f.link("m", "m"); return f.p("m", "x") },
			target: makeDir, kind: fsx.KindLinkLoop, at: "m", link: "m", op: fsx.OpMkdir,
		},
		{
			name: "directory not entered", perm: true, shape: func(f *fx) string { f.closed("d", 0o600); return f.p("d", "x") },
			target: readFile, kind: fsx.KindUnsearchable, at: "d",
		},
		{
			name: "directory not entered past a link", perm: true,
			shape:  func(f *fx) string { f.dir("c/d"); f.closed("c", 0o600); return f.link("c/d", "l") },
			target: makeDir, kind: fsx.KindUnsearchable, at: "c",
		},
		{
			name: "too long", shape: func(f *fx) string { return f.p(strings.Repeat("a", 256)) },
			target: readFile, kind: fsx.KindTooLong,
		},
		{name: "named pipe read", shape: func(f *fx) string { return f.fifo("p") }, target: readFile, kind: fsx.KindNotRegular},
		{name: "link to a device", shape: func(f *fx) string { return f.link("/dev/null", "l") }, target: readFile, kind: fsx.KindNotRegular},
		{name: "named pipe overwritten", shape: func(f *fx) string { return f.fifo("p") }, target: overwrite, kind: fsx.KindNotRegular},
		{
			name: "file not read", perm: true, shape: func(f *fx) string { p := f.file("f"); f.chmod(p, 0o000); return p },
			target: readFile, kind: fsx.KindUnreadable,
		},
		{
			name: "file not read and overwritten", perm: true, shape: func(f *fx) string { p := f.file("f"); f.chmod(p, 0o000); return p },
			target: overwrite, kind: fsx.KindUnreadable,
		},
		{
			name: "link through a file overwritten", shape: func(f *fx) string { f.file("f"); return f.link("f/x", "l") },
			target: overwrite, kind: fsx.KindLinkThroughFile, link: "f/x", op: fsx.OpCreate,
		},
		{
			name: "kept file past a directory not entered", perm: true,
			shape:  func(f *fx) string { f.closed("d", 0o600); return f.p("d", "x") },
			target: fsx.Target{Want: fsx.WantFile, There: fsx.ThereKeep, Missing: fsx.MissingCreate},
			kind:   fsx.KindUnsearchable, at: "d", op: fsx.OpCreate,
		},
		{
			name: "kept link to a directory", shape: func(f *fx) string { f.dir("d"); return f.link("d", "l") },
			target: fsx.Target{Want: fsx.WantFile, There: fsx.ThereKeep, Missing: fsx.MissingCreate}, ok: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if tc.perm {
				skipRoot(t)
			}
			root := t.TempDir()
			p := tc.shape(&fx{t: t, root: root})
			err := fsx.Check(p, tc.target)
			if tc.ok {
				if err != nil {
					t.Fatalf("Check = %v, want nil", err)
				}
				return
			}
			pe := asPathError(t, err)
			at := p
			if tc.at != "" {
				at = filepath.Join(root, tc.at)
			}
			link := strings.ReplaceAll(tc.link, "<r>", root)
			if pe.Kind != tc.kind || pe.At != at || pe.Link != link || pe.Path != p || pe.Op != tc.op {
				t.Fatalf("got kind %v at %s link %q path %s op %v, want %v at %s link %q path %s op %v",
					pe.Kind, pe.At, pe.Link, pe.Path, pe.Op, tc.kind, at, link, p, tc.op)
			}
		})
	}
}

// TestClassify feeds the errors of real os calls, and errnos the tests cannot
// make (a read-only mount, an I/O error), to Classify.
func TestClassify(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		perm bool
		run  func(f *fx) (path string, op fsx.Op, err error)
		kind fsx.Kind
		at   string
	}{
		{name: "unreadable file", perm: true, run: func(f *fx) (string, fsx.Op, error) {
			p := f.file("f")
			f.chmod(p, 0)
			_, err := os.ReadFile(p)
			return p, fsx.OpRead, err
		}, kind: fsx.KindUnreadable},
		{name: "unwritable directory", perm: true, run: func(f *fx) (string, fsx.Op, error) {
			f.closed("d", 0o555)
			p := f.p("d", "x")
			return p, fsx.OpMkdir, os.Mkdir(p, 0o750)
		}, kind: fsx.KindUnwritable, at: "d"},
		{name: "unwritable file", perm: true, run: func(f *fx) (string, fsx.Op, error) {
			p := f.file("f")
			f.chmod(p, 0o400)
			_, err := os.OpenFile(p, os.O_WRONLY, 0)
			return p, fsx.OpOverwrite, err
		}, kind: fsx.KindUnwritable},
		{name: "link on the way to a closed directory, read", perm: true, run: func(f *fx) (string, fsx.Op, error) {
			p := closedThroughLink(f)
			_, err := os.ReadFile(p)
			return p, fsx.OpRead, err
		}, kind: fsx.KindUnsearchable, at: "c"},
		{name: "link on the way to a closed directory, create", perm: true, run: func(f *fx) (string, fsx.Op, error) {
			p := closedThroughLink(f)
			return p, fsx.OpCreate, os.WriteFile(p, []byte("x"), 0o600)
		}, kind: fsx.KindUnsearchable, at: "c"},
		{name: "link on the way to a closed directory, overwrite", perm: true, run: func(f *fx) (string, fsx.Op, error) {
			p := closedThroughLink(f)
			_, err := os.OpenFile(p, os.O_WRONLY, 0)
			return p, fsx.OpOverwrite, err
		}, kind: fsx.KindUnsearchable, at: "c"},
		{name: "directory read as a file", run: func(f *fx) (string, fsx.Op, error) {
			p := f.dir("d")
			_, err := os.ReadFile(p)
			return p, fsx.OpRead, err
		}, kind: fsx.KindIsDir},
		{name: "file listed as a directory", run: func(f *fx) (string, fsx.Op, error) {
			p := f.file("f")
			_, err := os.ReadDir(p)
			return p, fsx.OpRead, err
		}, kind: fsx.KindNotDir},
		{name: "missing", run: func(f *fx) (string, fsx.Op, error) {
			p := f.p("none")
			_, err := os.ReadFile(p)
			return p, fsx.OpRead, err
		}, kind: fsx.KindMissing},
		{name: "read-only file system", run: func(f *fx) (string, fsx.Op, error) {
			p := f.p("x")
			return p, fsx.OpCreate, &fs.PathError{Op: "open", Path: p, Err: syscall.EROFS}
		}, kind: fsx.KindReadOnly, at: "."},
		{name: "other", run: func(f *fx) (string, fsx.Op, error) {
			p := f.p("x")
			return p, fsx.OpRead, &fs.PathError{Op: "read", Path: p, Err: syscall.EIO}
		}, kind: fsx.KindOther},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if tc.perm {
				skipRoot(t)
			}
			root := t.TempDir()
			p, op, err := tc.run(&fx{t: t, root: root})
			if err == nil {
				t.Fatal("the os call did not fail")
			}
			pe := asPathError(t, fsx.Classify(p, op, err))
			at := p
			if tc.at != "" {
				at = filepath.Join(root, tc.at)
			}
			if pe.Kind != tc.kind || pe.At != at || pe.Op != op {
				t.Fatalf("got %v at %s op %v, want %v at %s op %v", pe.Kind, pe.At, pe.Op, tc.kind, at, op)
			}
		})
	}
}

// closedThroughLink makes l, a link to the directory c your user cannot enter,
// and returns l/x: the lookup goes into c past the link.
func closedThroughLink(f *fx) string {
	f.t.Helper()
	f.closed("c", 0)
	f.link("c", "l")
	return f.p("l", "x")
}

func TestClassifyKeepsErrnoForOther(t *testing.T) {
	t.Parallel()
	pe := asPathError(t, fsx.Classify("/x", fsx.OpRead, &fs.PathError{Op: "read", Path: "/x", Err: syscall.EIO}))
	if !errors.Is(pe.Err, syscall.EIO) {
		t.Fatalf("Err = %v, want EIO", pe.Err)
	}
}

func TestClassifyPassesNilAndPathError(t *testing.T) {
	t.Parallel()
	if err := fsx.Classify("/x", fsx.OpRead, nil); err != nil {
		t.Fatalf("Classify(nil) = %v", err)
	}
	in := &fsx.PathError{Path: "/x", At: "/", Kind: fsx.KindUnsearchable}
	if got := fsx.Classify("/y", fsx.OpCreate, in); !errors.Is(got, in) {
		t.Fatalf("Classify(*PathError) = %v, want it as it is", got)
	}
}

func TestPathErrorIs(t *testing.T) {
	t.Parallel()
	for _, k := range []fsx.Kind{
		fsx.KindMissing, fsx.KindBrokenLink, fsx.KindUnreadable, fsx.KindUnsearchable,
		fsx.KindUnwritable, fsx.KindIsDir,
	} {
		pe := &fsx.PathError{Kind: k}
		if got, want := errors.Is(pe, fs.ErrNotExist), k == fsx.KindMissing; got != want {
			t.Errorf("%v: errors.Is(fs.ErrNotExist) = %v, want %v", k, got, want)
		}
		perm := k == fsx.KindUnreadable || k == fsx.KindUnsearchable || k == fsx.KindUnwritable
		if got := errors.Is(pe, fs.ErrPermission); got != perm {
			t.Errorf("%v: errors.Is(fs.ErrPermission) = %v, want %v", k, got, perm)
		}
		if !fsx.Is(pe, k) || fsx.Is(pe, fsx.KindOther) {
			t.Errorf("%v: fsx.Is does not answer by Kind", k)
		}
	}
}

// TestIsRaw: an error no one classified answers by its errno or sentinel.
func TestIsRaw(t *testing.T) {
	t.Parallel()
	_, err := fs.Stat(fstest.MapFS{}, "x/install_user.sh")
	if !fsx.Is(err, fsx.KindMissing) {
		t.Errorf("MapFS missing: %v", err)
	}
	if !errors.Is(fsx.NotExist("open", "x"), fs.ErrNotExist) || !fsx.Is(fsx.NotExist("open", "x"), fsx.KindMissing) {
		t.Error("NotExist is not fs.ErrNotExist")
	}
	raw := map[syscall.Errno][]fsx.Kind{
		syscall.ENOENT:       {fsx.KindMissing},
		syscall.ENOTDIR:      {fsx.KindNotDir},
		syscall.ELOOP:        {fsx.KindLinkLoop},
		syscall.EISDIR:       {fsx.KindIsDir},
		syscall.ENAMETOOLONG: {fsx.KindTooLong},
		syscall.EROFS:        {fsx.KindReadOnly},
		syscall.EACCES:       {fsx.KindUnreadable, fsx.KindUnsearchable, fsx.KindUnwritable},
		syscall.EPERM:        {fsx.KindUnreadable, fsx.KindUnsearchable, fsx.KindUnwritable},
		syscall.EIO:          {fsx.KindOther},
	}
	for errno, kinds := range raw {
		err := &fs.PathError{Op: "rename", Path: "x", Err: errno}
		for _, k := range kinds {
			if !fsx.Is(err, k) {
				t.Errorf("%v: fsx.Is(%v) = false", errno, k)
			}
		}
		if fsx.Is(err, fsx.KindBrokenLink) {
			t.Errorf("%v reads as a broken link", errno)
		}
	}
	if fsx.Is(nil, fsx.KindMissing) {
		t.Error("nil is missing")
	}
}

func TestDescribe(t *testing.T) {
	t.Parallel()
	in := &fsx.PathError{Path: "/x", At: "/x", Kind: fsx.KindMissing}
	d := fsx.Description{Role: fsx.RoleLock, Flag: "--output", Entry: true, Command: "cocoon lock", NoRerun: true}
	pe := asPathError(t, fsx.Describe(fmtWrap(in), d))
	if pe.Role != d.Role || pe.Flag != d.Flag || !pe.Entry || pe.Command != d.Command || !pe.NoRerun || pe.Path != "/x" {
		t.Fatalf("Describe = %+v", pe)
	}
	if in.Role != "" {
		t.Fatal("Describe changed the error it was given")
	}
	other := errors.New("x")
	if !errors.Is(fsx.Describe(other, d), other) || fsx.Describe(nil, d) != nil {
		t.Fatal("Describe changed an error that is not a *PathError")
	}
}

func fmtWrap(err error) error { return &wrapped{err} }

type wrapped struct{ err error }

func (w *wrapped) Error() string { return "w: " + w.err.Error() }
func (w *wrapped) Unwrap() error { return w.err }

func TestReadFile(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	p := (&fx{t: t, root: root}).file("f")
	if b, err := fsx.ReadFile(p); err != nil || string(b) != "x" {
		t.Fatalf("ReadFile = %q, %v", b, err)
	}
	if _, err := fsx.ReadFile(root); asPathError(t, err).Kind != fsx.KindIsDir {
		t.Fatalf("ReadFile(dir) = %v", err)
	}
	f, err := fsx.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	if _, err := fsx.Open(filepath.Join(root, "none")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("Open(missing) = %v", err)
	}
}

func TestKindNames(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for k := fsx.KindMissing; k <= fsx.KindOther; k++ {
		n := k.String()
		if n == "" || seen[n] {
			t.Fatalf("kind %d: name %q empty or taken", k, n)
		}
		seen[n] = true
	}
}
