package hostpaths_test

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
)

// long is a name one byte past NAME_MAX.
var long = strings.Repeat("a", 256)

var commands = map[string][]string{
	"init":           {"init", "--yes", "--service-name", "dev", "--username", "dev", "--image", "node"},
	"gen":            {"gen"},
	"gen-check":      {"gen", "--check"},
	"gen-ws":         {"gen", "workspace"},
	"lock":           {"lock"},
	"lock-check":     {"lock", "--check"},
	"list":           {"plugin", "list"},
	"show":           {"plugin", "show", "myp"},
	"pin":            {"plugin", "pin", "go", "1.23.4"},
	"pin-write":      {"plugin", "pin", "go", "1.23.4", "--write"},
	"scaffold":       {"plugin", "scaffold", "newp", "--non-interactive", "--name", "N", "--description", "D", "--url", "https://example.com"},
	"scaffold-force": {"plugin", "scaffold", "newp", "--non-interactive", "--name", "N", "--description", "D", "--url", "https://example.com", "--force"},
}

// discovering are the commands that look for the config file.
var discovering = []string{"gen", "gen-check", "gen-ws", "lock", "lock-check", "list", "show", "pin", "pin-write", "scaffold"}

var everyCommand = append([]string{"init"}, discovering...)

// row is one host path, relative to the cell root (root/home is HOME and
// root/home/p the project), and the commands that touch it.
type row struct {
	id       string
	rel      string
	dir      bool
	cmds     []string
	shapes   []string // nil: every shape
	cwd      string   // relative to the cell root; "" is home/p
	flag     string   // pass the path with --<flag>
	variant  string   // how the template changes before the shape
	special  string   // cwd_gone or long_cwd
	homeFile bool     // the row is the [home_files] entry
}

var rows = []row{
	{id: "A1", rel: "home/p/gone", dir: true, cmds: everyCommand, shapes: []string{"missing"}, cwd: "home/p/gone", special: "cwd_gone"},
	{id: "A2", rel: "home/p/cocoon.toml", cmds: everyCommand},
	{id: "A3", rel: "home/p/workspace.toml", cmds: everyCommand},
	{id: "A4", rel: "home/p/.cocoon", dir: true, cmds: everyCommand},
	{id: "A5", rel: "home/p/.cocoon/cocoon.toml", cmds: everyCommand, variant: "dotcocoon"},
	{id: "A6", rel: "home/p/sub/.git", dir: true, cmds: discovering, cwd: "home/p/sub", variant: "subdir"},
	{id: "A7", rel: "home", dir: true, cmds: everyCommand, cwd: "p", variant: "outside"},
	{id: "A7b", rel: "home", dir: true, cmds: []string{"gen"}, cwd: "p", variant: "outside_nomyu"},
	{id: "A8", rel: "home/p/cocoon.toml", cmds: []string{"gen", "gen-check", "gen-ws", "lock", "lock-check"}, flag: "workspace", variant: "freshhost"},
	{id: "A9", rel: "home/p", dir: true, cmds: everyCommand, shapes: []string{"toolong"}, special: "long_cwd"},
	{id: "A10", rel: "home/p/sub/cocoon.toml", cmds: discovering, cwd: "home/p/sub", variant: "sub"},
	{id: "A11", rel: "home/p/.cocoon/workspace.toml", cmds: everyCommand},
	{id: "A12", rel: "home/p/.cocoon/cocoon.toml", cmds: everyCommand},
	{id: "A13", rel: "home/p/workspace.toml", cmds: everyCommand, variant: "dotcocoon"},
	{id: "B1", rel: "out", dir: true, cmds: []string{"gen", "gen-check", "gen-ws"}, flag: "output", variant: "freshhost"},
	{id: "B2", rel: "home/p/.devcontainer", dir: true, cmds: []string{"gen", "gen-check", "init"}, variant: "freshhost"},
	{id: "B3", rel: "home/p/.devcontainer/Dockerfile", cmds: []string{"gen", "gen-check"}, variant: "freshhost"},
	{id: "B4", rel: "home/p/.devcontainer/plugins", dir: true, cmds: []string{"gen", "gen-check"}, variant: "freshhost"},
	{id: "B5", rel: "home/p/.devcontainer/plugins/myp/install.installer.sh", cmds: []string{"gen", "gen-check"}, variant: "freshhost"},
	{id: "B6", rel: "home/p/.devcontainer/.gitignore", cmds: []string{"gen", "gen-check"}, variant: "freshhost"},
	{id: "B7", rel: "home/p/.devcontainer/.env.local", cmds: []string{"gen", "gen-check"}, variant: "freshhost"},
	{id: "B8", rel: "home/p/p.code-workspace", cmds: []string{"gen-ws"}},
	{id: "C1", rel: "home/p/cocoon.lock", cmds: []string{"gen", "gen-check", "lock", "lock-check", "pin-write"}},
	{id: "D1", rel: "home/p/.cocoon/plugins", dir: true, cmds: discovering},
	{id: "D2", rel: "home/p/.cocoon/plugins/myp", dir: true, cmds: discovering},
	{id: "D3", rel: "home/p/.cocoon/plugins/myp/plugin.toml", cmds: discovering},
	{id: "D4", rel: "home/p/.cocoon/plugins/myp/install.installer.sh", cmds: discovering},
	{id: "D5", rel: "home/.cocoon", dir: true, cmds: discovering},
	{id: "D6", rel: "home/.cocoon/plugins", dir: true, cmds: discovering},
	{id: "D7", rel: "home/.cocoon/plugins/myu", dir: true, cmds: discovering},
	{id: "D8", rel: "home/.cocoon/plugins/myu/plugin.toml", cmds: discovering},
	{id: "E1", rel: "home/.cocoon/certs", dir: true, cmds: []string{"gen", "gen-check"}},
	{id: "E2", rel: "home/.cfg/foo", cmds: []string{"gen", "gen-check"}, homeFile: true},
	{id: "E3", rel: "home/p/.cocoon/skel/npmrc", cmds: []string{"gen", "gen-check", "init"}},
	{id: "F1", rel: "pd", dir: true, cmds: []string{"scaffold"}, flag: "plugins-dir"},
	{id: "F2", rel: "home/p/.cocoon/plugins/newp", dir: true, cmds: []string{"scaffold", "scaffold-force"}},
	{id: "F3", rel: "home/p/.cocoon/plugins/newp/plugin.toml", cmds: []string{"scaffold-force"}, variant: "newp"},
}

// shape turns the path into one unexpected form. apply returns the path the
// cell passes on (it differs for a too long name) or "" when the shape does
// not apply to the row.
type shape struct {
	name  string
	perm  bool             // permission bits: root ignores them, so the cell is skipped
	skip  func(r row) bool // the shape has no form for the row
	apply func(c *cellRun) string
}

// protectedRel are the parents a cell cannot turn into a file or close: the
// cell root, HOME and the project.
var protectedRel = []string{".", "home", "home/p", "p", "home/p/sub"}

// target is the row's path in the cell, relative to the root.
func (r row) target() string {
	if strings.HasPrefix(r.variant, "outside") {
		return "home"
	}
	return r.rel
}

func parentProtected(r row) bool { return slices.Contains(protectedRel, filepath.Dir(r.target())) }

func notHomeFile(r row) bool { return !r.homeFile }

var shapes = []shape{
	{name: "normal", apply: func(c *cellRun) string { return c.x }},
	{name: "missing", apply: func(c *cellRun) string { c.rm(c.x); return c.x }},
	{name: "other", apply: func(c *cellRun) string {
		c.rm(c.x)
		if c.r.dir {
			c.write(c.x, "")
		} else {
			c.mkdir(c.x)
		}
		return c.x
	}},
	{name: "parent_file", skip: parentProtected, apply: func(c *cellRun) string {
		par := filepath.Dir(c.x)
		c.rm(par)
		c.write(par, "")
		return c.x
	}},
	{name: "broken_link", apply: func(c *cellRun) string {
		c.rm(c.x)
		c.mkdir(filepath.Dir(c.x))
		c.symlink(filepath.Base(c.x)+".nowhere", c.x)
		return c.x
	}},
	{name: "loop", apply: func(c *cellRun) string {
		c.rm(c.x)
		c.mkdir(filepath.Dir(c.x))
		c.symlink(filepath.Base(c.x), c.x)
		return c.x
	}},
	{name: "good_link", apply: func(c *cellRun) string {
		c.ensure()
		c.must(os.Rename(c.x, c.x+".real"))
		c.symlink(filepath.Base(c.x)+".real", c.x)
		return c.x
	}},
	{name: "through_file", apply: func(c *cellRun) string {
		c.rm(c.x)
		c.mkdir(filepath.Dir(c.x))
		c.write(filepath.Join(c.root, "f"), "")
		c.symlink(filepath.Join(c.root, "f", "x"), c.x)
		return c.x
	}},
	{name: "fifo", skip: func(r row) bool { return r.dir }, apply: func(c *cellRun) string {
		c.rm(c.x)
		c.mkdir(filepath.Dir(c.x))
		c.must(syscall.Mkfifo(c.x, 0o644))
		return c.x
	}},
	{name: "unreadable", perm: true, apply: func(c *cellRun) string {
		c.ensure()
		if c.r.dir {
			c.chmod(c.x, 0o300)
		} else {
			c.chmod(c.x, 0o000)
		}
		return c.x
	}},
	{name: "unsearchable", perm: true, skip: func(r row) bool { return !r.dir && parentProtected(r) }, apply: func(c *cellRun) string {
		c.ensure()
		if c.r.dir {
			c.chmod(c.x, 0o600)
			return c.x
		}
		c.chmod(filepath.Dir(c.x), 0o600)
		return c.x
	}},
	{name: "unwritable", perm: true, apply: func(c *cellRun) string {
		c.ensure()
		if c.r.dir {
			c.chmod(c.x, 0o555)
		} else {
			c.chmod(c.x, 0o444)
		}
		return c.x
	}},
	{name: "toolong", skip: func(r row) bool {
		return r.flag == "" && !r.homeFile && r.id != "C1" && r.id != "B8" && r.special != "long_cwd"
	}, apply: func(c *cellRun) string {
		switch {
		case c.r.flag == "output" || c.r.flag == "plugins-dir":
			return filepath.Join(c.root, long)
		case c.r.flag == "workspace":
			return filepath.Join(c.root, "home", "p", long)
		case c.r.homeFile:
			c.editConfig("files = [\".cfg/foo\"]", "files = [\".cfg/"+long+"\"]")
			return c.x
		case c.r.id == "C1":
			c.editConfig("[plugins]", "[lockfile]\nname = \""+long[:251]+"x.lock\"\n\n[plugins]")
			return c.x
		case c.r.id == "B8":
			c.args = append(c.args, "--name", long)
			return c.x
		}
		return ""
	}},
	// The directory above the path is a link to a directory your user cannot
	// enter: the lookup goes on into the link's target.
	{name: "parent_link_closed", perm: true, skip: func(r row) bool { return r.id != "A5" && r.id != "E2" }, apply: func(c *cellRun) string {
		c.ensure()
		parent := filepath.Dir(c.x)
		c.must(os.Rename(parent, parent+".real"))
		c.symlink(filepath.Base(parent)+".real", parent)
		c.chmod(parent+".real", 0o000)
		return c.x
	}},
	// The [home_files] forms that docker mounts today: they must keep passing.
	{name: "devnull", skip: notHomeFile, apply: func(c *cellRun) string {
		c.rm(c.x)
		c.symlink("/dev/null", c.x)
		return c.x
	}},
	{name: "link_into_closed", perm: true, skip: notHomeFile, apply: func(c *cellRun) string {
		closed := filepath.Join(c.root, "home", "closed")
		c.mkdir(closed)
		c.write(filepath.Join(closed, "f"), "")
		c.rm(c.x)
		c.symlink(filepath.Join(closed, "f"), c.x)
		c.chmod(closed, 0o000)
		return c.x
	}},
}

type cell struct {
	r     row
	shape shape
	cmd   string
}

func (c cell) name() string { return c.r.id + "/" + c.shape.name + "/" + c.cmd }

func cells() []cell {
	var out []cell
	for _, r := range rows {
		for _, s := range shapes {
			if r.shapes != nil && !slices.Contains(r.shapes, s.name) {
				continue
			}
			if r.shapes == nil && s.skip != nil && s.skip(r) {
				continue
			}
			for _, cmd := range r.cmds {
				out = append(out, cell{r: r, shape: s, cmd: cmd})
			}
		}
	}
	return out
}

// cellRun is one cell's working state. Setup errors panic with setupError,
// which runCell turns into an error.
type cellRun struct {
	r    row
	root string
	x    string
	args []string
}

type setupError struct{ err error }

func (c *cellRun) must(err error) {
	if err != nil {
		panic(setupError{err})
	}
}

func (c *cellRun) rm(p string)                   { c.must(os.RemoveAll(p)) }
func (c *cellRun) mkdir(p string)                { c.must(os.MkdirAll(p, 0o755)) }
func (c *cellRun) symlink(target, p string)      { c.must(os.Symlink(target, p)) }
func (c *cellRun) chmod(p string, m os.FileMode) { c.must(os.Chmod(p, m)) }

func (c *cellRun) write(p, body string) {
	c.mkdir(filepath.Dir(p))
	c.must(os.WriteFile(p, []byte(body), 0o600))
}

// ensure makes the row's path when the template has none.
func (c *cellRun) ensure() {
	if _, err := os.Lstat(c.x); err == nil {
		return
	}
	if c.r.dir {
		c.mkdir(c.x)
		return
	}
	c.write(c.x, "")
}

func (c *cellRun) config() string {
	for _, rel := range []string{"home/p/cocoon.toml", "home/p/.cocoon/cocoon.toml", "p/cocoon.toml"} {
		if p := filepath.Join(c.root, rel); isFile(p) {
			return p
		}
	}
	panic(setupError{fmt.Errorf("no config file in %s", c.root)})
}

func (c *cellRun) editConfig(old, repl string) {
	p := c.config()
	body, err := os.ReadFile(p)
	c.must(err)
	if !strings.Contains(string(body), old) {
		c.must(fmt.Errorf("%s has no %q", p, old))
	}
	c.must(os.WriteFile(p, []byte(strings.Replace(string(body), old, repl, 1)), 0o600)) //nolint:gosec // the cell's own config file
}

func isFile(p string) bool {
	info, err := os.Lstat(p)
	return err == nil && info.Mode().IsRegular()
}

func (c *cellRun) variant() {
	home, proj := filepath.Join(c.root, "home"), filepath.Join(c.root, "home", "p")
	switch c.r.variant {
	case "":
	case "dotcocoon":
		c.must(os.Rename(filepath.Join(proj, "cocoon.toml"), filepath.Join(proj, ".cocoon", "cocoon.toml")))
		c.must(os.Rename(filepath.Join(proj, "cocoon.lock"), filepath.Join(proj, ".cocoon", "cocoon.lock")))
	case "subdir":
		c.mkdir(filepath.Join(proj, "sub", ".git"))
	case "sub":
		c.mkdir(filepath.Join(proj, "sub"))
	case "outside":
		c.must(os.Rename(proj, filepath.Join(c.root, "p")))
	case "freshhost":
		c.rm(filepath.Join(home, ".cocoon", "certs"))
		c.rm(filepath.Join(home, ".cfg"))
	case "outside_nomyu":
		c.must(os.Rename(proj, filepath.Join(c.root, "p")))
		c.editConfig("enable = [\"myp\", \"myu\"]", "enable = [\"myp\"]")
		c.rm(filepath.Join(home, ".cocoon", "certs"))
		c.rm(filepath.Join(home, ".cfg"))
	case "newp":
		c.write(filepath.Join(proj, ".cocoon", "plugins", "newp", "plugin.toml"), "x")
	default:
		c.must(fmt.Errorf("unknown variant %q", c.r.variant))
	}
}

// longCwd moves the project under a chain of directories so its path is about
// 4080 bytes, and returns the new project path and the chain to hide.
func (c *cellRun) longCwd() (string, string) {
	base := filepath.Join(c.root, "home")
	seg := strings.Repeat("d", 200)
	depth := (4080 - len(base) - 2) / 201
	pad := strings.Repeat("e", 4080-len(base)-2-depth*201-1)
	chain := base
	for range depth {
		chain = filepath.Join(chain, seg)
	}
	chain = filepath.Join(chain, pad)
	c.mkdir(chain)
	proj := filepath.Join(chain, "p")
	c.must(os.Rename(filepath.Join(base, "p"), proj))
	return proj, strings.TrimPrefix(chain, base+"/")
}

// runCell makes the cell's tree, runs the command and returns
// "<exit>\t<wrote>\t<last stderr line>".
func runCell(cl cell) (line string, err error) {
	root, err := os.MkdirTemp("", "hostpaths-")
	if err != nil {
		return "", err
	}
	defer func() {
		openAll(root)
		if rerr := os.RemoveAll(root); rerr != nil && err == nil {
			err = rerr
		}
	}()
	defer func() {
		if p := recover(); p != nil {
			se, ok := p.(setupError)
			if !ok {
				panic(p)
			}
			err = fmt.Errorf("setup: %w", se.err)
		}
	}()
	if cerr := copyTree(tplDir, root); cerr != nil {
		return "", cerr
	}
	// The root's own name varies; resolve it so <r> also replaces a resolved path.
	if resolved, rerr := filepath.EvalSymlinks(root); rerr == nil {
		root = resolved
	}
	c := &cellRun{r: cl.r, root: root, x: filepath.Join(root, cl.r.rel), args: slices.Clone(commands[cl.cmd])}
	c.variant()
	if strings.HasPrefix(cl.r.variant, "outside") {
		c.x = filepath.Join(root, "home")
	}
	if cl.cmd == "init" {
		for _, rel := range []string{"home/p/cocoon.toml", "home/p/.cocoon/cocoon.toml", "p/cocoon.toml"} {
			if p := filepath.Join(root, rel); isFile(p) {
				c.rm(p)
			}
		}
	}
	cwd := filepath.Join(root, cmpOr(cl.r.cwd, "home/p"))
	chain := ""
	x := c.x
	switch cl.r.special {
	case "long_cwd":
		cwd, chain = c.longCwd()
	case "cwd_gone":
		c.mkdir(cwd)
	default:
		x = cl.shape.apply(c)
		if x == "" {
			return "", fmt.Errorf("shape %s does not apply to row %s", cl.shape.name, cl.r.id)
		}
	}
	if cl.r.flag != "" {
		if cl.r.flag == "workspace" && cl.shape.name == "parent_file" {
			c.write(filepath.Join(root, "f"), "")
			x = filepath.Join(root, "f", "cocoon.toml")
		}
		c.args = append(c.args, "--"+cl.r.flag, x)
	}
	home := filepath.Join(root, "home")
	before, err := snapshot(root)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), cellTimeout)
	defer cancel()
	var res result
	if cl.r.special == "cwd_gone" {
		sh := exec.CommandContext(ctx, "/bin/sh", append([]string{"-c", "cd \"$1\" && rmdir \"$1\" && shift && exec \"$@\"", "sh", cwd, bin}, c.args...)...) //nolint:gosec // the cell's own temp dir and the built cocoon
		res = runCmd(ctx, sh, root, home)
	} else {
		res = run(ctx, cwd, home, c.args)
	}
	after, err := snapshot(root)
	if err != nil {
		return "", err
	}
	var wrote []string
	for _, p := range changed(before, after) {
		if p != "f" {
			wrote = append(wrote, p)
		}
	}
	exit := fmt.Sprint(res.exit)
	if res.timeout {
		exit = "timeout"
	}
	norm := func(s string) string {
		if chain != "" {
			s = strings.ReplaceAll(s, chain+"/", "<long>/")
			s = strings.ReplaceAll(s, chain, "<long>")
		}
		s = strings.ReplaceAll(s, root, "<r>")
		s = tmpNameRe.ReplaceAllString(s, ".cocoon-tmp-*")
		return strings.ReplaceAll(s, long, "<256>")
	}
	projRel, err := filepath.Rel(root, cwdProject(cwd, cl))
	if err != nil {
		return "", err
	}
	return norm(exit + "\t" + wroteField(wrote, projRel) + "\t" + lastLine(res.stderr)), nil
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// cwdProject is the project directory of the cell, for genAll.
func cwdProject(cwd string, cl cell) string {
	switch cl.r.cwd {
	case "home/p/sub", "home/p/gone":
		return filepath.Dir(cwd)
	}
	return cwd
}

// wroteField lists what changed, with the plain cocoon gen set shortened to
// gen:all (and gen:all+<more> when it wrote more).
func wroteField(wrote []string, projRel string) string {
	if len(wrote) == 0 {
		return "-"
	}
	all := true
	for _, g := range genAll {
		if !slices.Contains(wrote, filepath.Join(projRel, g)) {
			all = false
			break
		}
	}
	if !all {
		return strings.Join(wrote, ",")
	}
	var rest []string
	for _, w := range wrote {
		rel, err := filepath.Rel(projRel, w)
		if err != nil || !slices.Contains(genAll, rel) {
			rest = append(rest, w)
		}
	}
	if len(rest) == 0 {
		return "gen:all"
	}
	return "gen:all+" + strings.Join(rest, ",")
}

// lastLine is the last stderr line, leaving out the warning a run inside a
// container prints, which CI does not.
func lastLine(s string) string {
	ls := strings.Split(strings.TrimSpace(s), "\n")
	for i := len(ls) - 1; i >= 0; i-- {
		l := strings.TrimSpace(ls[i])
		if l != "" && !strings.Contains(l, "/.dockerenv") {
			return l
		}
	}
	return "-"
}

// readMarks reads testdata/marks.txt: "<cell> <mark>" per line, the cells
// whose answer today is a known leak or an open decision. A fix removes the
// line in the same change as the golden.
func readMarks() (map[string]string, error) {
	f, err := os.Open(filepath.Join("testdata", "marks.txt"))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	m := map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		name, mark, ok := strings.Cut(l, " ")
		if !ok || !markRe.MatchString(mark) {
			return nil, fmt.Errorf("marks.txt: bad line %q", l)
		}
		if _, dup := m[name]; dup {
			return nil, fmt.Errorf("marks.txt: %s twice", name)
		}
		m[name] = mark
	}
	return m, sc.Err()
}

// tmpNameRe is the random part of fsx.AtomicWriteFile's temp file name.
var tmpNameRe = regexp.MustCompile(`\.cocoon-tmp-[0-9]+`)

var markRe = regexp.MustCompile(`^(R1|R2|R3|R4)$`)

var (
	// adviceRe: the error told the user to fix permissions for something
	// permissions cannot fix (R1).
	adviceRe = regexp.MustCompile(`\((too many levels of symbolic links|not a directory|file name too long|is a directory)\); fix (the|its) permissions|cannot search .*\(too many levels|\((too many levels of symbolic links|not a directory)\); make it a file you can read, and check the permissions`)
	// rawRe: a raw errno line with no advice (R2).
	rawRe = regexp.MustCompile(`fsx: |getwd|read the skel source|--workspace .* stat |cocoon: open |cocoon: lstat |mkdir .*permission denied|create temp|layered open|: permission denied$|: is a directory$`)
)

// checkMark keeps the marks honest where the output alone tells: a cell with
// an advice, raw or written-then-failed answer must carry that mark, and a
// cell carrying R1, R2 or R3 must still answer that way. R4 cells pass
// quietly, which only the mark tells; the golden diff shows them.
func checkMark(name, mark, exit, wrote, last string) string {
	failed := exit != "0"
	kind := "-"
	switch {
	case exit == "timeout":
		kind = "R2"
	case failed && wrote != "-" && !strings.HasPrefix(name, "A1/"):
		kind = "R3"
	case failed && adviceRe.MatchString(last):
		kind = "R1"
	case failed && rawRe.MatchString(last):
		kind = "R2"
	}
	switch {
	case kind != "-" && mark != kind:
		return fmt.Sprintf("answers like %s (%s) but is marked %s in testdata/marks.txt", kind, last, mark)
	case kind == "-" && (mark == "R1" || mark == "R2" || mark == "R3"):
		return fmt.Sprintf("is marked %s but no longer answers that way; remove its line from testdata/marks.txt", mark)
	}
	return ""
}
