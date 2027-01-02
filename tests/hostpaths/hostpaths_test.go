// Package hostpaths_test runs the cocoon binary on a project whose host paths
// take unexpected shapes (a directory where a file goes, a broken or looping
// symbolic link, a FIFO, a path the user cannot read, ...) and keeps what each
// cell does in testdata/hostpaths.golden: the exit code, what it wrote, the
// leak mark the cell still carries, and the last line of stderr.
//
// Run with -update to rewrite the golden after a change meant to alter it.
package hostpaths_test

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

var update = flag.Bool("update", false, "rewrite testdata/hostpaths.golden")

// cellTimeout ends a cell that waits forever, as cocoon does today on a FIFO.
// A cell takes about 15 ms, so the margin is wide; the cap only matters for
// the cells that hang, and they run side by side.
const cellTimeout = 2 * time.Second

var (
	bin    string // the cocoon binary under test
	tplDir string // the cell template: tplDir/home is HOME, tplDir/home/p the project
	genAll []string
)

func TestMain(m *testing.M) {
	flag.Parse()
	code, err := setup(m)
	if err != nil {
		fmt.Fprintln(os.Stderr, "hostpaths:", err)
		os.Exit(1)
	}
	os.Exit(code)
}

func setup(m *testing.M) (int, error) {
	dir, err := os.MkdirTemp("", "cocoon-hostpaths-")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(dir)
	bin = filepath.Join(dir, "cocoon")
	// The test may run in a container itself, where gen leaves the password file alone.
	noSentinel := "-X github.com/sukekyo26/cocoon/internal/generate.ContainerSentinelPath=/nonexistent"
	build := exec.CommandContext(context.Background(), "go", "build", "-ldflags", noSentinel, "-o", bin, "./cmd/cocoon")
	build.Dir = filepath.Join("..", "..")
	if out, err := build.CombinedOutput(); err != nil {
		return 0, fmt.Errorf("go build: %w\n%s", err, out)
	}
	tplDir = filepath.Join(dir, "tpl")
	if err := makeTemplate(tplDir); err != nil {
		return 0, err
	}
	return m.Run(), nil
}

// makeTemplate copies testdata/project and runs cocoon lock and cocoon gen in
// it, so the generated files always come from the code under test.
func makeTemplate(dst string) error {
	if err := copyTree(filepath.Join("testdata", "project"), dst); err != nil {
		return err
	}
	home := filepath.Join(dst, "home")
	for _, c := range []struct {
		rel  string
		mode fs.FileMode
	}{{".cocoon/certs", 0o700}, {".cfg", 0o700}} {
		if err := os.Chmod(filepath.Join(home, c.rel), c.mode); err != nil {
			return err
		}
	}
	if err := os.Chmod(filepath.Join(home, ".cfg", "foo"), 0o600); err != nil {
		return err
	}
	proj := filepath.Join(home, "p")
	for _, args := range [][]string{{"lock"}, {"gen"}} {
		res := run(context.Background(), proj, home, args)
		if res.exit != 0 {
			return fmt.Errorf("template: cocoon %s: exit %d\n%s", strings.Join(args, " "), res.exit, res.stderr)
		}
	}
	hash := "$2a$12$abcdefghijklmnopqrstuvABCDEFGHIJKLMNOPQRSTUVWXYZ01234\n"
	if err := os.WriteFile(filepath.Join(home, ".cocoon", "sudo-password"), []byte(hash), 0o600); err != nil {
		return err
	}
	// genAll is what a plain cocoon gen rewrites, relative to the project.
	cp := filepath.Join(filepath.Dir(dst), "gen-all")
	if err := copyTree(dst, cp); err != nil {
		return err
	}
	cpProj := filepath.Join(cp, "home", "p")
	before, err := snapshot(cp)
	if err != nil {
		return err
	}
	if res := run(context.Background(), cpProj, filepath.Join(cp, "home"), []string{"gen"}); res.exit != 0 {
		return fmt.Errorf("template: second cocoon gen: exit %d\n%s", res.exit, res.stderr)
	}
	after, err := snapshot(cp)
	if err != nil {
		return err
	}
	for _, p := range changed(before, after) {
		genAll = append(genAll, strings.TrimPrefix(p, "home/p/"))
	}
	if len(genAll) == 0 {
		return errors.New("template: cocoon gen wrote nothing")
	}
	return nil
}

// copyTree copies src to dst, keeping modes and symbolic links. src is the
// test's own template, so the walk has no outside path to guard against.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		to := filepath.Join(dst, rel)
		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		switch {
		case info.Mode()&fs.ModeSymlink != 0:
			l, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(l, to) //nolint:gosec // the test's own template
		case info.IsDir():
			return os.MkdirAll(to, info.Mode().Perm()|0o700)
		default:
			body, err := os.ReadFile(p) //nolint:gosec // the test's own template
			if err != nil {
				return err
			}
			return os.WriteFile(to, body, info.Mode().Perm()) //nolint:gosec // the test's own template
		}
	})
}

type result struct {
	exit    int // -1: ended by cellTimeout
	stderr  string
	timeout bool
}

func run(ctx context.Context, dir, home string, args []string) result {
	return runCmd(ctx, exec.CommandContext(ctx, bin, args...), dir, home)
}

func runCmd(ctx context.Context, cmd *exec.Cmd, dir, home string) result {
	cmd.Dir = dir
	cmd.Env = []string{
		"HOME=" + home, "PATH=/usr/bin:/bin", "COCOON_LANG=en", "LANG=C.UTF-8", "LC_ALL=C.UTF-8",
		"COCOON_NO_UPDATE_CHECK=1", "HTTPS_PROXY=http://127.0.0.1:1", "HTTP_PROXY=http://127.0.0.1:1", "NO_PROXY=",
	}
	cmd.Stdin = strings.NewReader("")
	var stderr bytes.Buffer
	cmd.Stdout = io.Discard
	cmd.Stderr = &stderr
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	if ctx.Err() != nil {
		return result{exit: -1, stderr: stderr.String(), timeout: true}
	}
	var ee *exec.ExitError
	switch {
	case err == nil:
		return result{exit: 0, stderr: stderr.String()}
	case errors.As(err, &ee):
		return result{exit: ee.ExitCode(), stderr: stderr.String()}
	default:
		return result{exit: -2, stderr: err.Error()}
	}
}

func TestHostPaths(t *testing.T) {
	t.Parallel()
	marks, err := readMarks()
	if err != nil {
		t.Fatal(err)
	}
	all := cells()
	root := os.Geteuid() == 0
	type out struct {
		name, line string
		skipped    bool
	}
	got := make([]out, len(all))
	var wg sync.WaitGroup
	sem := make(chan struct{}, max(8, 4*runtime.GOMAXPROCS(0)))
	for i, c := range all {
		if root && c.shape.perm {
			got[i] = out{name: c.name(), skipped: true}
			continue
		}
		// A FIFO cell may wait for cellTimeout without using a CPU, so the
		// FIFO cells run outside the pool, all at once.
		pooled := c.shape.name != "fifo"
		wg.Add(1)
		if pooled {
			sem <- struct{}{}
		}
		go func() {
			defer wg.Done()
			if pooled {
				defer func() { <-sem }()
			}
			line, err := runCell(c)
			if err != nil {
				t.Errorf("%s: %v", c.name(), err)
			}
			got[i] = out{name: c.name(), line: line}
		}()
	}
	wg.Wait()
	if t.Failed() {
		return
	}
	var b strings.Builder
	ran := map[string]bool{}
	for _, o := range got {
		if o.skipped {
			continue
		}
		ran[o.name] = true
		fields := strings.SplitN(o.line, "\t", 3)
		mark := marks[o.name]
		if mark == "" {
			mark = "-"
		}
		if msg := checkMark(o.name, mark, fields[0], fields[1], fields[2]); msg != "" {
			t.Errorf("%s: %s", o.name, msg)
		}
		fmt.Fprintf(&b, "%s\t%s\t%s\t%s\t%s\n", o.name, fields[0], fields[1], mark, fields[2])
	}
	for name := range marks {
		if !ran[name] && !(root && slices.ContainsFunc(all, func(c cell) bool { return c.name() == name && c.shape.perm })) {
			t.Errorf("testdata/marks.txt names %s, which is not a cell", name)
		}
	}
	gold := filepath.Join("testdata", "hostpaths.golden")
	if *update {
		if root {
			t.Fatal("-update as root would drop the permission cells; run it as a regular user")
		}
		if err := os.WriteFile(gold, []byte(b.String()), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	compareGolden(t, gold, b.String(), root)
}

// compareGolden compares the cells that ran; as root the permission cells are
// skipped, so they are left out of the comparison instead of read as missing.
func compareGolden(t *testing.T, gold, got string, root bool) {
	t.Helper()
	wantBody, err := os.ReadFile(gold)
	if err != nil {
		t.Fatal(err)
	}
	want := lines(string(wantBody))
	have := lines(got)
	perm := map[string]bool{}
	for _, c := range cells() {
		if c.shape.perm {
			perm[c.name()] = true
		}
	}
	for name, w := range want {
		h, ok := have[name]
		switch {
		case !ok && root && perm[name]:
		case !ok:
			t.Errorf("%s: in the golden but not run", name)
		case h != w:
			t.Errorf("%s:\n got  %s\n want %s", name, h, w)
		}
	}
	for name, h := range have {
		if _, ok := want[name]; !ok {
			t.Errorf("%s: not in the golden: %s", name, h)
		}
	}
	if t.Failed() {
		t.Log("if the change is meant, rewrite it with: go test ./tests/hostpaths -update")
	}
}

func lines(s string) map[string]string {
	m := map[string]string{}
	for l := range strings.SplitSeq(strings.TrimRight(s, "\n"), "\n") {
		if l == "" {
			continue
		}
		name, rest, _ := strings.Cut(l, "\t")
		m[name] = rest
	}
	return m
}

// snapshot maps each path under root to its type and, for a file, its mode,
// size, mtime and inode, so a rename that writes the same bytes again counts.
// It never opens a file (a FIFO would block) and opens closed directories for
// the walk, putting their modes back.
func snapshot(root string) (map[string]string, error) {
	m := map[string]string{}
	var restoreErr error
	var walk func(dir string)
	walk = func(dir string) {
		info, err := os.Lstat(dir)
		if err != nil {
			return
		}
		mode := info.Mode().Perm()
		if mode&0o500 != 0o500 {
			if os.Chmod(dir, mode|0o500) == nil {
				defer func() {
					if cerr := os.Chmod(dir, mode); cerr != nil && restoreErr == nil {
						restoreErr = cerr
					}
				}()
			}
		}
		ents, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range ents {
			p := filepath.Join(dir, e.Name())
			rel, err := filepath.Rel(root, p)
			if err != nil {
				continue
			}
			fi, err := os.Lstat(p)
			if err != nil {
				continue
			}
			switch {
			case fi.Mode()&fs.ModeSymlink != 0:
				l, err := os.Readlink(p)
				if err != nil {
					l = "?" + err.Error()
				}
				m[rel] = "link:" + l
			case fi.IsDir():
				m[rel] = fmt.Sprintf("dir:%o", fi.Mode().Perm())
				walk(p)
			case fi.Mode().IsRegular():
				var ino uint64
				if st, ok := fi.Sys().(*syscall.Stat_t); ok {
					ino = st.Ino
				}
				m[rel] = fmt.Sprintf("file:%o:%d:%d:%d", fi.Mode().Perm(), fi.Size(), fi.ModTime().UnixNano(), ino)
			default:
				m[rel] = "other:" + fi.Mode().Type().String()
			}
		}
	}
	walk(root)
	return m, restoreErr
}

func changed(a, b map[string]string) []string {
	var out []string
	for k, v := range b {
		if a[k] != v {
			out = append(out, k)
		}
	}
	for k := range a {
		if _, ok := b[k]; !ok {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

// openAll opens the directories under root (not following links) that it
// can reach, so the cell's tree can be removed after the cell closed some.
// What it cannot reach (a path past PATH_MAX) os.RemoveAll still removes, and
// os.RemoveAll reports what stays.
func openAll(root string) {
	stack := []string{root}
	for len(stack) > 0 {
		dir := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if err := os.Chmod(dir, 0o755); err != nil {
			continue
		}
		ents, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range ents {
			if e.IsDir() {
				stack = append(stack, filepath.Join(dir, e.Name()))
			}
		}
	}
}
