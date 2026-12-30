package generatecli_test

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	generatecli "github.com/sukekyo26/cocoon/internal/cli/generate"
	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/warn"
)

// The mount place cells: every kind of mount the config writes (V [volumes],
// M [[mounts]] target, H [home_files], P a plugin volume, W [workspace].dir)
// against every place cocoon knows, at the same path, inside it and above it,
// plus the rows the grid cannot spell (letter case, spellings, shells,
// refresh_volumes, sidecars, mounts inside a file, skel targets at and inside
// image files and reserved dirs) and configs with two errors or more, whose
// answer lists every error in order. mountPlaceWant pins today's answer of each: a
// cell built with no answer, or an answer no cell builds, fails the test, so
// a new kind or place cannot pass without one.

const cellHome = "/home/alice"

type cellConfig struct {
	wsDir     string
	sock      bool
	shell     string
	dnf       bool        // an amazonlinux image instead of an ubuntu one
	skel      [][2]string // source, target
	enable    []string
	plugins   map[string][]string // project plugins: id -> volumes
	volumes   map[string]string
	mounts    []string // targets; the source is ./src
	homeFiles []string
	sidecar   string      // TOML appended as is
	links     [][2]string // symlinks made in the project: path, link target
}

func newCellConfig() *cellConfig {
	return &cellConfig{plugins: map[string][]string{}, volumes: map[string]string{}}
}

func (c *cellConfig) plugin(id string, vols ...string) {
	c.enable = append(c.enable, id)
	if vols != nil {
		c.plugins[id] = vols
	}
}

func (c *cellConfig) toml() string {
	var b strings.Builder
	b.WriteString("[workspace]\nmount_root = \"..\"\ndevcontainer = true\n")
	if c.wsDir != "" {
		fmt.Fprintf(&b, "dir = '%s'\n", c.wsDir)
	}
	image, version, section := "ubuntu", "24.04", "apt"
	if c.dnf {
		image, version, section = "amazonlinux", "2023", "dnf"
	}
	fmt.Fprintf(&b, "\n[container]\nservice_name = \"demo\"\nusername = \"alice\"\nimage = %q\nimage_version = %q\n", image, version)
	if c.sock {
		b.WriteString("docker_socket = true\n")
	}
	if c.shell != "" {
		fmt.Fprintf(&b, "\n[container.shell]\ndefault = %q\n", c.shell)
	}
	for _, s := range c.skel {
		fmt.Fprintf(&b, "\n[[container.skel]]\nsource = '%s'\ntarget = '%s'\n", s[0], s[1])
	}
	quoted := make([]string, len(c.enable))
	for i, id := range c.enable {
		quoted[i] = fmt.Sprintf("%q", id)
	}
	fmt.Fprintf(&b, "\n[plugins]\nenable = [%s]\n\n[%s]\npackages = []\n", strings.Join(quoted, ", "), section)
	if len(c.volumes) > 0 {
		b.WriteString("\n[volumes]\n")
		for _, k := range slices.Sorted(maps.Keys(c.volumes)) {
			fmt.Fprintf(&b, "%s = '%s'\n", k, c.volumes[k])
		}
	}
	for _, m := range c.mounts {
		fmt.Fprintf(&b, "\n[[mounts]]\nsource = './src'\ntarget = '%s'\n", m)
	}
	if len(c.homeFiles) > 0 {
		fmt.Fprintf(&b, "\n[home_files]\nfiles = ['%s']\n", strings.Join(c.homeFiles, "', '"))
	}
	b.WriteString(c.sidecar)
	return b.String()
}

const cellPluginTOML = "[metadata]\nname = %q\ndescription = \"cell\"\nurl = \"https://example.com\"\n\n" +
	"[install]\nrequires_root = false\ndefault_method = \"installer\"\nvolumes = [%s]\n\n" +
	"[install.methods.installer]\ndescription = \"cell\"\n\n[version]\nversion_capable = false\n"

// write lays the cell out as a project: the config file, its project plugins
// and the skel sources the build context holds.
func (c *cellConfig) write(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"cocoon.toml": c.toml(), "skelsrc/f": "x\n", "skelsrc/g": "x\n", "skeldir/inner": "x\n", "skeldir2/inner2/g": "x\n",
	}
	for id, vols := range c.plugins {
		quoted := make([]string, len(vols))
		for i, v := range vols {
			quoted[i] = "'" + v + "'"
		}
		files[".cocoon/plugins/"+id+"/plugin.toml"] = fmt.Sprintf(cellPluginTOML, id, strings.Join(quoted, ", "))
		files[".cocoon/plugins/"+id+"/install.installer.sh"] = "#!/usr/bin/env bash\nset -euo pipefail\n"
	}
	for rel, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, l := range c.links {
		if err := os.Symlink(l[1], filepath.Join(dir, filepath.FromSlash(l[0]))); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(dir, "cocoon.toml")
}

// inHome writes a container path below the home with the placeholder.
func inHome(p string) string {
	if rest, ok := strings.CutPrefix(p, cellHome); ok {
		return "/home/${USERNAME}" + rest
	}
	return p
}

func relHome(p string) (string, bool) {
	return strings.CutPrefix(p, cellHome+"/")
}

type mountPlace struct {
	key   string
	p0    string
	in    string // the path inside, when not p0 + "/sub"
	setup func(*cellConfig)
	// one is the place at one depth below the home, for a plugin volume at
	// the same path (a plugin volume is one segment below the home).
	one  *mountPlace
	noUp bool
}

func mountPlaces() []mountPlace {
	none := func(*cellConfig) {}
	outside := func(p string) mountPlace {
		return mountPlace{key: "out" + strings.ReplaceAll(p, "/", "_"), p0: p, setup: none, noUp: p != "/var/lib/dpkg"}
	}
	return []mountPlace{
		{key: "local", p0: cellHome + "/.local", setup: none},
		{key: "cocoon", p0: cellHome + "/.cocoon", setup: none},
		{key: "imgsync", p0: cellHome + "/.image-sync", setup: none},
		{key: "rc", p0: cellHome + "/.bashrc", setup: none},
		{key: "imgfile", p0: cellHome + "/.profile", setup: none},
		{key: "rczsh", p0: cellHome + "/.zshrc", setup: func(c *cellConfig) { c.shell = "zsh" }},
		// .bashrc as a file /etc/skel gives, with a shell whose rc it is not
		{key: "skeldefbashrc", p0: cellHome + "/.bashrc", setup: func(c *cellConfig) { c.shell = "zsh" }},
		{key: "logout", p0: cellHome + "/.bash_logout", setup: none},
		{key: "bashprofile", p0: cellHome + "/.bash_profile", setup: func(c *cellConfig) { c.dnf = true }},
		{key: "zprofile", p0: cellHome + "/.zprofile", setup: func(c *cellConfig) { c.dnf = true; c.shell = "zsh" }},
		{key: "pvol", p0: cellHome + "/.pv", setup: func(c *cellConfig) { c.plugin("pv", "/home/${USERNAME}/.pv") }},
		{
			key: "hf", p0: cellHome + "/.hd/hf", setup: func(c *cellConfig) { c.homeFiles = append(c.homeFiles, ".hd/hf") },
			one: &mountPlace{p0: cellHome + "/.hf1", setup: func(c *cellConfig) { c.homeFiles = append(c.homeFiles, ".hf1") }},
		},
		{
			key: "mnt", p0: cellHome + "/.md/mnt", setup: func(c *cellConfig) { c.mounts = append(c.mounts, "/home/${USERNAME}/.md/mnt") },
			one: &mountPlace{p0: cellHome + "/.mnt1", setup: func(c *cellConfig) { c.mounts = append(c.mounts, "/home/${USERNAME}/.mnt1") }},
		},
		{
			key: "vol", p0: cellHome + "/.vd/vol", setup: func(c *cellConfig) { c.volumes["placevol"] = "/home/${USERNAME}/.vd/vol" },
			one: &mountPlace{p0: cellHome + "/.vol1", setup: func(c *cellConfig) { c.volumes["placevol"] = "/home/${USERNAME}/.vol1" }},
		},
		{
			key: "ws", p0: cellHome + "/wd/ws", setup: func(c *cellConfig) { c.wsDir = "wd/ws" },
			one: &mountPlace{p0: cellHome + "/ws1", setup: func(c *cellConfig) { c.wsDir = "ws1" }},
		},
		{key: "home", p0: cellHome, in: cellHome + "/.x", setup: none},
		{
			key: "skelf", p0: cellHome + "/.sd/skf", setup: func(c *cellConfig) { c.skel = append(c.skel, [2]string{"skelsrc/f", ".sd/skf"}) },
			one: &mountPlace{p0: cellHome + "/.skf1", setup: func(c *cellConfig) { c.skel = append(c.skel, [2]string{"skelsrc/f", ".skf1"}) }},
		},
		{key: "skeld", p0: cellHome + "/.sdd", in: cellHome + "/.sdd/inner", setup: func(c *cellConfig) { c.skel = append(c.skel, [2]string{"skeldir", ".sdd"}) }},
		{key: "skdf", p0: cellHome + "/.sdd/inner", setup: func(c *cellConfig) { c.skel = append(c.skel, [2]string{"skeldir", ".sdd"}) }},
		{key: "sock", p0: "/var/run/docker.sock", setup: func(c *cellConfig) { c.sock = true }},
		outside("/etc"), outside("/usr"), outside("/var/lib/dpkg"), outside("/tmp"), outside("/opt/data"), outside("/"),
	}
}

// mountKinds put a mount of their kind at container path p; false when the
// kind cannot be written there ([home_files] and the workspace are relative
// to the home).
var mountKinds = []struct {
	key string
	put func(c *cellConfig, p string) bool
}{
	{"V", func(c *cellConfig, p string) bool { c.volumes["subj"] = inHome(p); return true }},
	{"M", func(c *cellConfig, p string) bool { c.mounts = append(c.mounts, inHome(p)); return true }},
	{"H", func(c *cellConfig, p string) bool {
		rel, ok := relHome(p)
		c.homeFiles = append(c.homeFiles, rel)
		return ok
	}},
	{"P", func(c *cellConfig, p string) bool { c.plugin("px", inHome(p)); return true }},
	{"W", func(c *cellConfig, p string) bool {
		rel, ok := relHome(p)
		c.wsDir = rel
		return ok
	}},
}

type mountCell struct {
	name string
	cfg  *cellConfig // nil: the kind cannot be written there
}

func gridCells() []mountCell {
	var cells []mountCell
	for _, pl := range mountPlaces() {
		for _, pos := range []string{"same", "in", "up"} {
			for _, k := range mountKinds {
				p := map[string]string{"same": pl.p0, "in": pl.p0 + "/sub", "up": path.Dir(pl.p0)}[pos]
				switch {
				case pos == "in" && pl.in != "":
					p = pl.in
				case pos == "in" && pl.p0 == "/":
					p = "/x"
				case pos == "up" && pl.key == "home":
					p = "/home"
				}
				if pos == "up" && (pl.noUp || p == cellHome || p == "/") || k.key == "W" && pl.key == "ws" {
					continue
				}
				c := newCellConfig()
				if k.key == "P" && pos == "same" && pl.one != nil {
					pl.one.setup(c)
					p = pl.one.p0
				} else {
					pl.setup(c)
				}
				cell := mountCell{name: k.key + "-" + pl.key + "-" + pos, cfg: c}
				if !k.put(c, p) {
					cell.cfg = nil
				}
				cells = append(cells, cell)
			}
		}
	}
	return cells
}

func extraCells() []mountCell {
	cell := func(name string, f func(c *cellConfig)) mountCell {
		c := newCellConfig()
		f(c)
		return mountCell{name: name, cfg: c}
	}
	hf := func(files ...string) func(*cellConfig) {
		return func(c *cellConfig) { c.homeFiles = files }
	}
	vol := func(v string) func(*cellConfig) {
		return func(c *cellConfig) { c.volumes["subj"] = v }
	}
	mnt := func(targets ...string) func(*cellConfig) {
		return func(c *cellConfig) { c.mounts = targets }
	}
	return slices.Concat([]mountCell{
		// letter case
		cell("case-H-foo-FOObar", hf(".foo", ".FOO/bar")),
		cell("case-H-FOO-foo", hf(".FOO", ".foo")),
		cell("case-H-COCOON", hf(".COCOON")),
		cell("case-H-Cocoon-certs", hf(".Cocoon/certs")),
		cell("case-H-Local-x", hf(".Local/x")),
		cell("case-H-ImageSync-x", hf(".Image-Sync/x")),
		cell("case-H-BASHRC", hf(".BASHRC")),
		cell("case-V-Local", vol("/home/${USERNAME}/.Local")),
		cell("case-M-COCOON", mnt("/home/${USERNAME}/.COCOON")),
		cell("case-M-ImageSync-x", mnt("/home/${USERNAME}/.Image-Sync/x")),
		cell("case-H-hf-M-upper", func(c *cellConfig) { c.homeFiles = []string{".foo"}; c.mounts = []string{"/home/${USERNAME}/.FOO/bar"} }),
		cell("case-W-COCOON", func(c *cellConfig) { c.wsDir = ".COCOON" }),
		// spellings
		cell("sp-V-local-slash", vol("/home/${USERNAME}/.local/")),
		cell("sp-V-local-literal", vol("/home/alice/.local")),
		cell("sp-V-local-dotdot", vol("/home/${USERNAME}/x/../.local")),
		cell("sp-V-local-dslash", vol("/home/${USERNAME}//.local")),
		cell("sp-V-dollar", vol("/home/$$USERNAME/.local")),
		cell("sp-M-cocoon-slash", mnt("/home/${USERNAME}/.cocoon/")),
		cell("sp-M-cocoon-literal", mnt("/home/alice/.cocoon")),
		cell("sp-M-imgsync-in-literal", mnt("/home/alice/.image-sync/x")),
		cell("sp-M-vol-same-slash", func(c *cellConfig) {
			c.volumes["placevol"] = "/home/${USERNAME}/.vd/vol"
			c.mounts = []string{"/home/${USERNAME}/.vd/vol/"}
		}),
		cell("sp-M-hf-same-literal", func(c *cellConfig) { c.homeFiles = []string{".hd/hf"}; c.mounts = []string{"/home/alice/.hd/hf"} }),
		cell("sp-V-V-same-mixed", func(c *cellConfig) {
			c.volumes["placevol"] = "/home/${USERNAME}/.vd/vol"
			c.volumes["subj"] = "/home/alice/.vd/vol/"
		}),
		cell("sp-M-ws-literal", mnt("/home/alice/workspace")),
		cell("sp-H-local-slash", hf(".local/x/")),
		cell("sp-H-dot", hf("./.bashrc")),
		cell("sp-P-local-slash", func(c *cellConfig) { c.plugin("px", "/home/${USERNAME}/.local/") }),
		cell("sp-P-literal", func(c *cellConfig) { c.plugin("px", "/home/alice/.pv") }),
		cell("sp-W-slash", func(c *cellConfig) { c.wsDir = "workspace/" }),
		cell("sp-W-dot", func(c *cellConfig) { c.wsDir = "./ws" }),
		// shells and the image's other home files
		cell("rc-zsh-V", func(c *cellConfig) { c.shell = "zsh"; c.volumes["subj"] = "/home/${USERNAME}/.zshrc" }),
		cell("rc-zsh-V-bashrc", func(c *cellConfig) { c.shell = "zsh"; c.volumes["subj"] = "/home/${USERNAME}/.bashrc" }),
		cell("rc-profile-V", vol("/home/${USERNAME}/.profile")),
		cell("rc-zsh-P", func(c *cellConfig) { c.shell = "zsh"; c.plugin("px", "/home/${USERNAME}/.zshrc") }),
		cell("rc-bash-logout-V", vol("/home/${USERNAME}/.bash_logout")),
		cell("rc-bash-logout-H-in", hf(".bash_logout/x")),
		// a file only the other package manager's images put, or only with zsh
		cell("skeldef-profile-dnf-V", func(c *cellConfig) { c.dnf = true; c.volumes["subj"] = "/home/${USERNAME}/.profile" }),
		cell("skeldef-bashprofile-apt-V", vol("/home/${USERNAME}/.bash_profile")),
		cell("skeldef-zprofile-dnf-bash-V", func(c *cellConfig) { c.dnf = true; c.volumes["subj"] = "/home/${USERNAME}/.zprofile" }),
		// refresh_volumes (bun)
		cell("refresh-M-same", func(c *cellConfig) { c.plugin("bun"); c.mounts = []string{"/home/${USERNAME}/.bun"} }),
		cell("refresh-V-in", func(c *cellConfig) { c.plugin("bun"); c.volumes["subj"] = "/home/${USERNAME}/.bun/x" }),
		// sidecars: another container, without cocoon's places
		cell("side-mount-local", func(c *cellConfig) {
			c.sidecar = "\n[services.db]\nimage = \"postgres:16\"\n\n[[services.db.mounts]]\nsource = './src'\ntarget = '/home/alice/.local'\n"
		}),
		cell("side-vol-cocoon", func(c *cellConfig) {
			c.sidecar = "\n[services.db]\nimage = \"postgres:16\"\nvolumes = { data = '/home/alice/.cocoon' }\n"
		}),
		// a mount inside a file another mount or an image file puts there
		cell("rc-H-M-in", func(c *cellConfig) {
			c.homeFiles = []string{".bashrc"}
			c.mounts = []string{"/home/${USERNAME}/.bashrc/x"}
		}),
		cell("rc-M-V-in", func(c *cellConfig) {
			c.mounts = []string{"/home/${USERNAME}/.bashrc"}
			c.volumes["subj"] = "/home/${USERNAME}/.bashrc/x"
		}),
		cell("imgfile-M-M-in", mnt("/home/${USERNAME}/.profile", "/home/${USERNAME}/.profile/x")),
		cell("case-H-foo-Foo-FOO", hf(".foo", ".Foo", ".FOO")),
		cell("case-H-FOObar-fooBAR", hf(".FOO/bar", ".foo/BAR")),
		cell("case-H-Cocoon-cocoonx", hf(".Cocoon", ".cocoon/x")),
		cell("skeld-M-other", func(c *cellConfig) {
			c.skel = [][2]string{{"skeldir", ".sdd"}}
			c.mounts = []string{"/home/${USERNAME}/.sdd/other"}
		}),
		// inside a file a skel directory puts (.sdd/inner), and skel sources that are symlinks
		cell("skeldfile-V-in", func(c *cellConfig) {
			c.skel = [][2]string{{"skeldir", ".sdd"}}
			c.volumes["subj"] = "/home/${USERNAME}/.sdd/inner/x"
		}),
		cell("skeldfile-M-in", func(c *cellConfig) {
			c.skel = [][2]string{{"skeldir", ".sdd"}}
			c.mounts = []string{"/home/${USERNAME}/.sdd/inner/x"}
		}),
		cell("skeldfile-H-in", func(c *cellConfig) { c.skel = [][2]string{{"skeldir", ".sdd"}}; c.homeFiles = []string{".sdd/inner/x"} }),
		cell("skeldfile-W-in", func(c *cellConfig) { c.skel = [][2]string{{"skeldir", ".sdd"}}; c.wsDir = ".sdd/inner/x" }),
		cell("skellink-dir-M-in", func(c *cellConfig) {
			c.links = [][2]string{{"skellink", "skeldir"}}
			c.skel = [][2]string{{"skellink", ".sdl"}}
			c.mounts = []string{"/home/${USERNAME}/.sdl/inner/x"}
		}),
		cell("skellink-file-M-in", func(c *cellConfig) {
			c.links = [][2]string{{"skelsrc/lf", "f"}}
			c.skel = [][2]string{{"skelsrc/lf", ".lf"}}
			c.mounts = []string{"/home/${USERNAME}/.lf/x"}
		}),
		// configs with two errors or more: every error, in order
		cell("form-V-cocoonx-W-local", func(c *cellConfig) { c.volumes["subj"] = "/home/${USERNAME}/.cocoon/x"; c.wsDir = ".local" }),
		cell("form-skeld-M-in-M-same", func(c *cellConfig) {
			c.skel = [][2]string{{"skeldir", ".sdd"}}
			c.mounts = []string{"/home/${USERNAME}/.sdd/inner", "/home/${USERNAME}/.sdd"}
		}),
		cell("form-skeld-M-same-M-in", func(c *cellConfig) {
			c.skel = [][2]string{{"skeldir", ".sdd"}}
			c.mounts = []string{"/home/${USERNAME}/.sdd", "/home/${USERNAME}/.sdd/inner"}
		}),
		cell("form-skelf-skeld-M-in-M-same", func(c *cellConfig) {
			c.skel = [][2]string{{"skelsrc/f", ".zz"}, {"skeldir", ".sdd"}}
			c.mounts = []string{"/home/${USERNAME}/.sdd/inner", "/home/${USERNAME}/.sdd"}
		}),
		cell("form-skelf-skeld-M-f-M-in", func(c *cellConfig) {
			c.skel = [][2]string{{"skelsrc/f", ".zz"}, {"skeldir", ".sdd"}}
			c.mounts = []string{"/home/${USERNAME}/.zz", "/home/${USERNAME}/.sdd/inner"}
		}),
		cell("form-H-M-V-W-under", func(c *cellConfig) {
			c.homeFiles = []string{".foo"}
			c.mounts = []string{"/home/${USERNAME}/.foo/x"}
			c.volumes["subj"] = "/home/${USERNAME}/.foo/y"
			c.wsDir = ".foo/w"
		}),
		cell("form-V-rc-imgsync-local", func(c *cellConfig) {
			c.volumes["a"] = "/home/${USERNAME}/.bashrc"
			c.volumes["b"] = "/home/${USERNAME}/.image-sync/x"
			c.volumes["c"] = "/home/${USERNAME}/.local/x"
		}),
		cell("form-M-local-H-cocoon-W-imgsync", func(c *cellConfig) {
			c.mounts = []string{"/home/${USERNAME}/.local"}
			c.homeFiles = []string{".cocoon"}
			c.wsDir = ".image-sync"
		}),
		cell("form-H-cocoon-case-M-under", func(c *cellConfig) {
			c.homeFiles = []string{".cocoon/x", ".Cocoon/y", ".hd/a"}
			c.mounts = []string{"/home/${USERNAME}/.hd/a/b"}
		}),
		cell("form-M-M-H-same", func(c *cellConfig) {
			c.mounts = []string{"/home/${USERNAME}/.x", "/home/${USERNAME}/.x"}
			c.homeFiles = []string{".x"}
		}),
		cell("form-H-M-under-M-M-same", func(c *cellConfig) {
			c.homeFiles = []string{".foo"}
			c.mounts = []string{"/home/${USERNAME}/.foo/x", "/home/${USERNAME}/.y", "/home/${USERNAME}/.y"}
		}),
		cell("form-H-cocoon-case-P-local", func(c *cellConfig) {
			c.homeFiles = []string{".Cocoon/x"}
			c.plugin("px", "/home/${USERNAME}/.local")
		}),
		cell("form-skelf-rcx-M-rc-P-local", func(c *cellConfig) {
			c.skel = [][2]string{{"skelsrc/f", ".bashrc/x"}}
			c.mounts = []string{"/home/${USERNAME}/.bashrc"}
			c.plugin("px", "/home/${USERNAME}/.local")
		}),
		cell("form-H-case-skelf-H", func(c *cellConfig) {
			c.homeFiles = []string{".Foo", ".foo"}
			c.skel = [][2]string{{"skelsrc/f", ".Foo"}}
		}),
		cell("form-skelf-skelf-in-V-same", func(c *cellConfig) {
			c.skel = [][2]string{{"skelsrc/f", ".a"}, {"skelsrc/g", ".a/b"}}
			c.volumes["subj"] = "/home/${USERNAME}/.a/b"
		}),
		cell("form-M-rc-V-V-same", func(c *cellConfig) {
			c.mounts = []string{"/home/${USERNAME}/.bashrc"}
			c.volumes["va"] = "/home/${USERNAME}/.vv"
			c.volumes["vb"] = "/home/${USERNAME}/.vv"
		}),
		cell("form-skelf-cocoon-M-rc", func(c *cellConfig) {
			c.skel = append(c.skel, [2]string{"skelsrc/f", ".cocoon/f"})
			c.mounts = []string{"/home/${USERNAME}/.bashrc"}
		}),
		cell("form-skel-npmrc-M", func(c *cellConfig) {
			c.skel = [][2]string{{"skelsrc/f", ".npmrc"}}
			c.mounts = []string{"/home/${USERNAME}/.npmrc"}
		}),
		// skel targets off the grid: a symlink inside a skel source, a file at a
		// directory another skel source puts, a dir the generated Dockerfile makes,
		// another shell's rc file, and a /etc/skel file pre_user_setup removes
		cell("skellink-inner2-M-in", func(c *cellConfig) {
			c.links = [][2]string{{"skeldir/link", "../skeldir2/inner2"}}
			c.skel = [][2]string{{"skeldir", ".sdd"}}
			c.mounts = []string{"/home/${USERNAME}/.sdd/link/g"}
		}),
		cell("skelf-skeldir2-inner2-first", func(c *cellConfig) {
			c.skel = [][2]string{{"skelsrc/f", ".sdd/inner2"}, {"skeldir2", ".sdd"}}
		}),
		cell("skelf-skeldir2-inner2-after", func(c *cellConfig) {
			c.skel = [][2]string{{"skeldir2", ".sdd"}, {"skelsrc/f", ".sdd/inner2"}}
		}),
		cell("skelf-local-state", func(c *cellConfig) { c.skel = [][2]string{{"skelsrc/f", ".local/state"}} }),
		cell("skeld-zshrc-bash", func(c *cellConfig) { c.skel = [][2]string{{"skeldir2", ".zshrc"}} }),
		cell("skelf-zshrc-in-bash", func(c *cellConfig) { c.skel = [][2]string{{"skelsrc/f", ".zshrc/x"}} }),
		cell("skeld-profile-preuser", func(c *cellConfig) {
			c.skel = [][2]string{{"skeldir2", ".profile"}}
			c.sidecar = "\n[dockerfile]\npre_user_setup = 'rm /etc/skel/.profile'\n"
		}),
	}, skelTargetCells())
}

// skelTargetCells put a [[container.skel]] target, a file or a directory,
// at and inside each place an image file or a reserved dir is.
func skelTargetCells() []mountCell {
	places := []struct {
		key, p, shell string
		other         [2]string // another skel entry the place needs
	}{
		{key: "zshrc", p: ".zshrc", shell: "zsh"},
		{key: "bashrc", p: ".bashrc"},
		{key: "profile", p: ".profile"},
		{key: "skf", p: ".a", other: [2]string{"skelsrc/g", ".a"}},
		{key: "skdf", p: ".sdd/inner", other: [2]string{"skeldir", ".sdd"}},
		{key: "local", p: ".local"},
		{key: "cocoon", p: ".cocoon"},
		{key: "imgsync", p: ".image-sync"},
	}
	cells := make([]mountCell, 0, 4*len(places))
	for _, pl := range places {
		for _, src := range []struct{ key, path string }{{"f", "skelsrc/f"}, {"d", "skeldir2"}} {
			for _, pos := range []string{"same", "in"} {
				c := newCellConfig()
				c.shell = pl.shell
				if pl.other[0] != "" {
					c.skel = append(c.skel, pl.other)
				}
				target := pl.p
				if pos == "in" {
					target += "/x"
				}
				c.skel = append(c.skel, [2]string{src.path, target})
				cells = append(cells, mountCell{name: "skel" + src.key + "-" + pl.key + "-" + pos, cfg: c})
			}
		}
	}
	return cells
}

// runMountCell loads the cell the way every command loads a workspace, then
// generates as cocoon gen does. It returns "<stage> <code@loc>... <warning>...",
// the stage being config (the config file's own checks), load (the plugins
// and CheckMounts), generate, or pass.
func runMountCell(t *testing.T, c *cellConfig) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	cfgPath := c.write(t)
	if _, err := config.LoadWorkspace(cfgPath); err != nil {
		return "config" + fieldErrs(t, err)
	}
	ctx, err := generatecli.LoadWorkspaceContext(cfgPath)
	if err != nil {
		return "load" + fieldErrs(t, err)
	}
	got := []string{"pass"}
	if _, err := generatecli.BuildArtifacts(ctx); err != nil {
		got[0] = "generate" + fieldErrs(t, err)
	}
	for _, w := range ctx.Warnings.All() {
		if w.Code != warn.PluginOverridden {
			got = append(got, w.Code)
		}
	}
	return strings.Join(got, " ")
}

func fieldErrs(t *testing.T, err error) string {
	t.Helper()
	var ve *config.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("err = %v, want a *config.ValidationError", err)
	}
	var b strings.Builder
	for _, e := range ve.Errors {
		fmt.Fprintf(&b, " %s@%s", e.Code, strings.Join(e.Loc, "."))
	}
	return b.String()
}

// TestMountPlaceCells pins today's answer of every mount place cell
// (mountPlaceWant). "unwritable" marks a kind that cannot be written there.
//
//nolint:paralleltest // t.Setenv.
func TestMountPlaceCells(t *testing.T) {
	built := map[string]bool{}
	for _, cell := range append(gridCells(), extraCells()...) {
		if built[cell.name] {
			t.Fatalf("two cells are named %s", cell.name)
		}
		built[cell.name] = true
		want, ok := mountPlaceWant[cell.name]
		if !ok {
			t.Errorf("cell %s has no answer in mountPlaceWant: add the one it should have", cell.name)
			continue
		}
		t.Run(cell.name, func(t *testing.T) {
			got := "unwritable"
			if cell.cfg != nil {
				got = runMountCell(t, cell.cfg)
			}
			if got != want {
				t.Errorf("got  %q\nwant %q", got, want)
			}
		})
	}
	for _, name := range slices.Sorted(maps.Keys(mountPlaceWant)) {
		if !built[name] {
			t.Errorf("mountPlaceWant has %s, which no cell builds", name)
		}
	}
}

// mountPlaceWant is today's answer of each cell (TestMountPlaceCells).
var mountPlaceWant = map[string]string{
	"V-local-same":            "load err_mount_reserved@volumes.subj",
	"M-local-same":            "load err_mount_reserved@mounts.0.target",
	"H-local-same":            "load err_mount_reserved@home_files.files.0",
	"P-local-same":            "load err_mount_reserved_plugin@plugins.enable",
	"W-local-same":            "load err_mount_reserved@workspace.dir",
	"V-local-in":              "load err_volume_inside_cocoon_volume@volumes.subj",
	"M-local-in":              "pass",
	"H-local-in":              "pass",
	"P-local-in":              "load err_pval_volume_pattern@install.volumes.0",
	"W-local-in":              "pass",
	"V-cocoon-same":           "load err_mount_reserved@volumes.subj",
	"M-cocoon-same":           "load err_mount_reserved@mounts.0.target",
	"H-cocoon-same":           "load err_mount_reserved@home_files.files.0",
	"P-cocoon-same":           "load err_mount_reserved_plugin@plugins.enable",
	"W-cocoon-same":           "load err_mount_reserved@workspace.dir",
	"V-cocoon-in":             "load err_volume_inside_cocoon_volume@volumes.subj",
	"M-cocoon-in":             "pass",
	"H-cocoon-in":             "load err_mount_home_file_in_cocoon_dir@home_files.files.0",
	"P-cocoon-in":             "load err_pval_volume_pattern@install.volumes.0",
	"W-cocoon-in":             "pass",
	"V-imgsync-same":          "load err_mount_reserved@volumes.subj",
	"M-imgsync-same":          "load err_mount_reserved@mounts.0.target",
	"H-imgsync-same":          "load err_mount_reserved@home_files.files.0",
	"P-imgsync-same":          "load err_mount_reserved_plugin@plugins.enable",
	"W-imgsync-same":          "load err_mount_reserved@workspace.dir",
	"V-imgsync-in":            "load err_mount_reserved@volumes.subj",
	"M-imgsync-in":            "load err_mount_reserved@mounts.0.target",
	"H-imgsync-in":            "load err_mount_reserved@home_files.files.0",
	"P-imgsync-in":            "load err_pval_volume_pattern@install.volumes.0",
	"W-imgsync-in":            "load err_mount_reserved@workspace.dir",
	"V-rc-same":               "load err_volume_on_image_file@volumes.subj",
	"M-rc-same":               "pass warn_rc_hidden",
	"H-rc-same":               "pass warn_rc_hidden",
	"P-rc-same":               "load err_mount_plugin_on_image_file@plugins.enable",
	"W-rc-same":               "load err_mount_workspace_on_image_file@workspace.dir",
	"V-rc-in":                 "load err_mount_inside_image_file@volumes.subj",
	"M-rc-in":                 "load err_mount_inside_image_file@mounts.0.target",
	"H-rc-in":                 "load err_mount_inside_image_file@home_files.files.0",
	"P-rc-in":                 "load err_pval_volume_pattern@install.volumes.0",
	"W-rc-in":                 "load err_mount_inside_image_file@workspace.dir",
	"V-imgfile-same":          "load err_volume_on_image_file@volumes.subj",
	"M-imgfile-same":          "pass",
	"H-imgfile-same":          "pass",
	"P-imgfile-same":          "load err_mount_plugin_on_image_file@plugins.enable",
	"W-imgfile-same":          "load err_mount_workspace_on_image_file@workspace.dir",
	"V-imgfile-in":            "load err_mount_inside_image_file@volumes.subj",
	"M-imgfile-in":            "load err_mount_inside_image_file@mounts.0.target",
	"H-imgfile-in":            "load err_mount_inside_image_file@home_files.files.0",
	"P-imgfile-in":            "load err_pval_volume_pattern@install.volumes.0",
	"W-imgfile-in":            "load err_mount_inside_image_file@workspace.dir",
	"V-pvol-same":             "pass warn_volume_dup_workspace",
	"M-pvol-same":             "pass",
	"H-pvol-same":             "load err_mount_home_file_plugin_volume@home_files.files.0",
	"P-pvol-same":             "pass",
	"W-pvol-same":             "load err_mount_workspace_plugin_volume@workspace.dir",
	"V-pvol-in":               "load err_volume_inside_plugin_volume@volumes.subj",
	"M-pvol-in":               "pass",
	"H-pvol-in":               "pass",
	"P-pvol-in":               "load err_pval_volume_pattern@install.volumes.0",
	"W-pvol-in":               "pass",
	"V-hf-same":               "load err_mount_same_target@home_files.files.0",
	"M-hf-same":               "load err_mount_same_target@home_files.files.0",
	"H-hf-same":               "config err_field_files_duplicate_entries@home_files.files",
	"P-hf-same":               "load err_mount_home_file_plugin_volume@home_files.files.0",
	"W-hf-same":               "load err_mount_same_target@home_files.files.0",
	"V-hf-in":                 "load err_mount_under_home_file@volumes.subj",
	"M-hf-in":                 "load err_mount_under_home_file@mounts.0.target",
	"H-hf-in":                 "load err_mount_under_home_file@home_files.files.1",
	"P-hf-in":                 "load err_pval_volume_pattern@install.volumes.0",
	"W-hf-in":                 "load err_mount_home_file_holds_workspace@home_files.files.0",
	"V-hf-up":                 "pass",
	"M-hf-up":                 "pass",
	"H-hf-up":                 "load err_mount_under_home_file@home_files.files.0",
	"P-hf-up":                 "pass",
	"W-hf-up":                 "pass",
	"V-mnt-same":              "load err_mount_same_target@mounts.0.target",
	"M-mnt-same":              "load err_mount_same_target@mounts.1.target",
	"H-mnt-same":              "load err_mount_same_target@home_files.files.0",
	"P-mnt-same":              "pass",
	"W-mnt-same":              "load err_mount_same_target@mounts.0.target",
	"V-mnt-in":                "pass",
	"M-mnt-in":                "pass",
	"H-mnt-in":                "pass",
	"P-mnt-in":                "load err_pval_volume_pattern@install.volumes.0",
	"W-mnt-in":                "pass",
	"V-mnt-up":                "pass",
	"M-mnt-up":                "pass",
	"H-mnt-up":                "load err_mount_under_home_file@mounts.0.target",
	"P-mnt-up":                "pass",
	"W-mnt-up":                "pass",
	"V-vol-same":              "pass warn_volume_dup_workspace",
	"M-vol-same":              "load err_mount_same_target@mounts.0.target",
	"H-vol-same":              "load err_mount_same_target@home_files.files.0",
	"P-vol-same":              "pass warn_volume_dup_workspace",
	"W-vol-same":              "load err_mount_same_target@volumes.placevol",
	"V-vol-in":                "pass",
	"M-vol-in":                "pass",
	"H-vol-in":                "pass",
	"P-vol-in":                "load err_pval_volume_pattern@install.volumes.0",
	"W-vol-in":                "pass",
	"V-vol-up":                "pass",
	"M-vol-up":                "pass",
	"H-vol-up":                "load err_mount_under_home_file@volumes.placevol",
	"P-vol-up":                "load err_volume_inside_plugin_volume@volumes.placevol",
	"W-vol-up":                "pass",
	"V-ws-same":               "load err_mount_same_target@volumes.subj",
	"M-ws-same":               "load err_mount_same_target@mounts.0.target",
	"H-ws-same":               "load err_mount_same_target@home_files.files.0",
	"P-ws-same":               "load err_mount_workspace_plugin_volume@workspace.dir",
	"V-ws-in":                 "pass",
	"M-ws-in":                 "pass",
	"H-ws-in":                 "pass",
	"P-ws-in":                 "load err_pval_volume_pattern@install.volumes.0",
	"V-ws-up":                 "pass",
	"M-ws-up":                 "pass",
	"H-ws-up":                 "load err_mount_home_file_holds_workspace@home_files.files.0",
	"P-ws-up":                 "pass",
	"V-home-same":             "config err_field_volume_outside_home@volumes.subj",
	"M-home-same":             "pass warn_rc_hidden",
	"H-home-same":             "unwritable",
	"P-home-same":             "load err_pval_volume_pattern@install.volumes.0",
	"W-home-same":             "unwritable",
	"V-home-in":               "pass",
	"M-home-in":               "pass",
	"H-home-in":               "pass",
	"P-home-in":               "pass",
	"W-home-in":               "pass",
	"V-home-up":               "config err_field_volume_outside_home@volumes.subj",
	"M-home-up":               "pass warn_rc_hidden",
	"H-home-up":               "unwritable",
	"P-home-up":               "load err_pval_volume_pattern@install.volumes.0",
	"W-home-up":               "unwritable",
	"V-skelf-same":            "generate err_volume_on_image_file@volumes.subj",
	"M-skelf-same":            "load err_mount_skel_hidden@container.skel.0.target",
	"H-skelf-same":            "load err_mount_skel_hidden@container.skel.0.target",
	"P-skelf-same":            "generate err_mount_plugin_on_skel_file@plugins.enable",
	"W-skelf-same":            "load err_mount_skel_hidden@container.skel.0.target",
	"V-skelf-in":              "generate err_mount_inside_image_file@volumes.subj",
	"M-skelf-in":              "generate err_mount_inside_image_file@mounts.0.target",
	"H-skelf-in":              "generate err_mount_inside_image_file@home_files.files.0",
	"P-skelf-in":              "load err_pval_volume_pattern@install.volumes.0",
	"W-skelf-in":              "generate err_mount_inside_image_file@workspace.dir",
	"V-skelf-up":              "pass warn_skel_in_volume",
	"M-skelf-up":              "load err_mount_skel_hidden@container.skel.0.target",
	"H-skelf-up":              "load err_mount_skel_hidden@container.skel.0.target",
	"P-skelf-up":              "pass warn_skel_in_volume",
	"W-skelf-up":              "load err_mount_skel_hidden@container.skel.0.target",
	"V-skeld-same":            "pass warn_skel_in_volume",
	"M-skeld-same":            "load err_mount_skel_hidden@container.skel.0.target",
	"H-skeld-same":            "load err_mount_skel_hidden@container.skel.0.target",
	"P-skeld-same":            "pass warn_skel_in_volume",
	"W-skeld-same":            "load err_mount_skel_hidden@container.skel.0.target",
	"V-skeld-in":              "generate err_volume_on_image_file@volumes.subj",
	"M-skeld-in":              "generate err_mount_skel_dir_overlap@mounts.0.target",
	"H-skeld-in":              "generate err_mount_skel_dir_overlap@home_files.files.0",
	"P-skeld-in":              "load err_pval_volume_pattern@install.volumes.0",
	"W-skeld-in":              "generate err_mount_skel_dir_overlap@workspace.dir",
	"V-sock-same":             "config err_field_volume_outside_home@volumes.subj",
	"M-sock-same":             "load err_mount_same_target@mounts.0.target",
	"H-sock-same":             "unwritable",
	"P-sock-same":             "load err_pval_volume_pattern@install.volumes.0",
	"W-sock-same":             "unwritable",
	"V-sock-in":               "config err_field_volume_outside_home@volumes.subj",
	"M-sock-in":               "load err_mount_inside_image_file@mounts.0.target",
	"H-sock-in":               "unwritable",
	"P-sock-in":               "load err_pval_volume_pattern@install.volumes.0",
	"W-sock-in":               "unwritable",
	"V-sock-up":               "config err_field_volume_outside_home@volumes.subj",
	"M-sock-up":               "pass",
	"H-sock-up":               "unwritable",
	"P-sock-up":               "load err_pval_volume_pattern@install.volumes.0",
	"W-sock-up":               "unwritable",
	"V-out_etc-same":          "config err_field_volume_outside_home@volumes.subj",
	"M-out_etc-same":          "pass",
	"H-out_etc-same":          "unwritable",
	"P-out_etc-same":          "load err_pval_volume_pattern@install.volumes.0",
	"W-out_etc-same":          "unwritable",
	"V-out_etc-in":            "config err_field_volume_outside_home@volumes.subj",
	"M-out_etc-in":            "pass",
	"H-out_etc-in":            "unwritable",
	"P-out_etc-in":            "load err_pval_volume_pattern@install.volumes.0",
	"W-out_etc-in":            "unwritable",
	"V-out_usr-same":          "config err_field_volume_outside_home@volumes.subj",
	"M-out_usr-same":          "pass",
	"H-out_usr-same":          "unwritable",
	"P-out_usr-same":          "load err_pval_volume_pattern@install.volumes.0",
	"W-out_usr-same":          "unwritable",
	"V-out_usr-in":            "config err_field_volume_outside_home@volumes.subj",
	"M-out_usr-in":            "pass",
	"H-out_usr-in":            "unwritable",
	"P-out_usr-in":            "load err_pval_volume_pattern@install.volumes.0",
	"W-out_usr-in":            "unwritable",
	"V-out_var_lib_dpkg-same": "config err_field_volume_outside_home@volumes.subj",
	"M-out_var_lib_dpkg-same": "pass",
	"H-out_var_lib_dpkg-same": "unwritable",
	"P-out_var_lib_dpkg-same": "load err_pval_volume_pattern@install.volumes.0",
	"W-out_var_lib_dpkg-same": "unwritable",
	"V-out_var_lib_dpkg-in":   "config err_field_volume_outside_home@volumes.subj",
	"M-out_var_lib_dpkg-in":   "pass",
	"H-out_var_lib_dpkg-in":   "unwritable",
	"P-out_var_lib_dpkg-in":   "load err_pval_volume_pattern@install.volumes.0",
	"W-out_var_lib_dpkg-in":   "unwritable",
	"V-out_var_lib_dpkg-up":   "config err_field_volume_outside_home@volumes.subj",
	"M-out_var_lib_dpkg-up":   "pass",
	"H-out_var_lib_dpkg-up":   "unwritable",
	"P-out_var_lib_dpkg-up":   "load err_pval_volume_pattern@install.volumes.0",
	"W-out_var_lib_dpkg-up":   "unwritable",
	"V-out_tmp-same":          "config err_field_volume_outside_home@volumes.subj",
	"M-out_tmp-same":          "pass",
	"H-out_tmp-same":          "unwritable",
	"P-out_tmp-same":          "load err_pval_volume_pattern@install.volumes.0",
	"W-out_tmp-same":          "unwritable",
	"V-out_tmp-in":            "config err_field_volume_outside_home@volumes.subj",
	"M-out_tmp-in":            "pass",
	"H-out_tmp-in":            "unwritable",
	"P-out_tmp-in":            "load err_pval_volume_pattern@install.volumes.0",
	"W-out_tmp-in":            "unwritable",
	"V-out_opt_data-same":     "config err_field_volume_outside_home@volumes.subj",
	"M-out_opt_data-same":     "pass",
	"H-out_opt_data-same":     "unwritable",
	"P-out_opt_data-same":     "load err_pval_volume_pattern@install.volumes.0",
	"W-out_opt_data-same":     "unwritable",
	"V-out_opt_data-in":       "config err_field_volume_outside_home@volumes.subj",
	"M-out_opt_data-in":       "pass",
	"H-out_opt_data-in":       "unwritable",
	"P-out_opt_data-in":       "load err_pval_volume_pattern@install.volumes.0",
	"W-out_opt_data-in":       "unwritable",
	"V-out_-same":             "config err_field_container_path_empty_segment@volumes.subj",
	"M-out_-same":             "config err_field_container_path_empty_segment@mounts.0.target",
	"H-out_-same":             "unwritable",
	"P-out_-same":             "load err_pval_volume_pattern@install.volumes.0",
	"W-out_-same":             "unwritable",
	"V-out_-in":               "config err_field_volume_outside_home@volumes.subj",
	"M-out_-in":               "pass",
	"H-out_-in":               "unwritable",
	"P-out_-in":               "load err_pval_volume_pattern@install.volumes.0",
	"W-out_-in":               "unwritable",
	"case-H-foo-FOObar":       "load err_mount_home_file_case_under@home_files.files.1",
	"case-H-FOO-foo":          "load err_mount_home_file_case_same@home_files.files.1",
	"case-H-COCOON":           "load err_mount_home_file_in_cocoon_dir_case@home_files.files.0",
	"case-H-Cocoon-certs":     "load err_mount_home_file_in_cocoon_dir_case@home_files.files.0",
	"case-H-Local-x":          "pass",
	"case-H-ImageSync-x":      "pass",
	"case-H-BASHRC":           "pass",
	"case-V-Local":            "pass",
	"case-M-COCOON":           "pass",
	"case-M-ImageSync-x":      "pass",
	"case-H-hf-M-upper":       "pass",
	"case-W-COCOON":           "pass",
	"sp-V-local-slash":        "load err_mount_reserved@volumes.subj",
	"sp-V-local-literal":      "load err_mount_reserved@volumes.subj",
	"sp-V-local-dotdot":       "config err_field_container_path_dot_segment@volumes.subj",
	"sp-V-local-dslash":       "config err_field_container_path_empty_segment@volumes.subj",
	"sp-V-dollar":             "config err_field_container_path_charset@volumes.subj",
	"sp-M-cocoon-slash":       "load err_mount_reserved@mounts.0.target",
	"sp-M-cocoon-literal":     "load err_mount_reserved@mounts.0.target",
	"sp-M-imgsync-in-literal": "load err_mount_reserved@mounts.0.target",
	"sp-M-vol-same-slash":     "load err_mount_same_target@mounts.0.target",
	"sp-M-hf-same-literal":    "load err_mount_same_target@home_files.files.0",
	"sp-V-V-same-mixed":       "pass warn_volume_dup_workspace",
	"sp-M-ws-literal":         "load err_mount_same_target@mounts.0.target",
	"sp-H-local-slash":        "config err_field_home_files_entry_trailing_slash@home_files.files.0",
	"sp-H-dot":                "config err_field_rel_path_dot_segment@home_files.files.0",
	"sp-P-local-slash":        "load err_pval_volume_pattern@install.volumes.0",
	"sp-P-literal":            "load err_pval_volume_pattern@install.volumes.0",
	"sp-W-slash":              "config err_field_rel_path_empty_segment@workspace.dir",
	"sp-W-dot":                "config err_field_rel_path_dot_segment@workspace.dir",
	"rc-zsh-V":                "load err_volume_on_image_file@volumes.subj",
	"rc-zsh-V-bashrc":         "load err_volume_on_image_file@volumes.subj",
	"rc-profile-V":            "load err_volume_on_image_file@volumes.subj",
	"refresh-M-same":          "pass warn_refresh_volume_mounted",
	"refresh-V-in":            "load err_volume_inside_plugin_volume@volumes.subj",
	"side-mount-local":        "pass",
	"side-vol-cocoon":         "pass",
	"rc-zsh-P":                "load err_mount_plugin_on_image_file@plugins.enable",
	"rc-bash-logout-V":        "load err_volume_on_image_file@volumes.subj",
	"rc-bash-logout-H-in":     "load err_mount_inside_image_file@home_files.files.0",

	// rows the grid and the cells above it grew later
	"V-rczsh-same":                    "load err_volume_on_image_file@volumes.subj",
	"M-rczsh-same":                    "pass warn_rc_hidden",
	"H-rczsh-same":                    "pass warn_rc_hidden",
	"P-rczsh-same":                    "load err_mount_plugin_on_image_file@plugins.enable",
	"W-rczsh-same":                    "load err_mount_workspace_on_image_file@workspace.dir",
	"V-rczsh-in":                      "load err_mount_inside_image_file@volumes.subj",
	"M-rczsh-in":                      "load err_mount_inside_image_file@mounts.0.target",
	"H-rczsh-in":                      "load err_mount_inside_image_file@home_files.files.0",
	"P-rczsh-in":                      "load err_pval_volume_pattern@install.volumes.0",
	"W-rczsh-in":                      "load err_mount_inside_image_file@workspace.dir",
	"V-skeldefbashrc-same":            "load err_volume_on_image_file@volumes.subj",
	"M-skeldefbashrc-same":            "pass",
	"H-skeldefbashrc-same":            "pass",
	"P-skeldefbashrc-same":            "load err_mount_plugin_on_image_file@plugins.enable",
	"W-skeldefbashrc-same":            "load err_mount_workspace_on_image_file@workspace.dir",
	"V-skeldefbashrc-in":              "load err_mount_inside_image_file@volumes.subj",
	"M-skeldefbashrc-in":              "load err_mount_inside_image_file@mounts.0.target",
	"H-skeldefbashrc-in":              "load err_mount_inside_image_file@home_files.files.0",
	"P-skeldefbashrc-in":              "load err_pval_volume_pattern@install.volumes.0",
	"W-skeldefbashrc-in":              "load err_mount_inside_image_file@workspace.dir",
	"V-logout-same":                   "load err_volume_on_image_file@volumes.subj",
	"M-logout-same":                   "pass",
	"H-logout-same":                   "pass",
	"P-logout-same":                   "load err_mount_plugin_on_image_file@plugins.enable",
	"W-logout-same":                   "load err_mount_workspace_on_image_file@workspace.dir",
	"V-logout-in":                     "load err_mount_inside_image_file@volumes.subj",
	"M-logout-in":                     "load err_mount_inside_image_file@mounts.0.target",
	"H-logout-in":                     "load err_mount_inside_image_file@home_files.files.0",
	"P-logout-in":                     "load err_pval_volume_pattern@install.volumes.0",
	"W-logout-in":                     "load err_mount_inside_image_file@workspace.dir",
	"V-bashprofile-same":              "load err_volume_on_image_file@volumes.subj",
	"M-bashprofile-same":              "pass",
	"H-bashprofile-same":              "pass",
	"P-bashprofile-same":              "load err_mount_plugin_on_image_file@plugins.enable",
	"W-bashprofile-same":              "load err_mount_workspace_on_image_file@workspace.dir",
	"V-bashprofile-in":                "load err_mount_inside_image_file@volumes.subj",
	"M-bashprofile-in":                "load err_mount_inside_image_file@mounts.0.target",
	"H-bashprofile-in":                "load err_mount_inside_image_file@home_files.files.0",
	"P-bashprofile-in":                "load err_pval_volume_pattern@install.volumes.0",
	"W-bashprofile-in":                "load err_mount_inside_image_file@workspace.dir",
	"V-zprofile-same":                 "load err_volume_on_image_file@volumes.subj",
	"M-zprofile-same":                 "pass warn_shell_package_missing",
	"H-zprofile-same":                 "pass warn_shell_package_missing",
	"P-zprofile-same":                 "load err_mount_plugin_on_image_file@plugins.enable",
	"W-zprofile-same":                 "load err_mount_workspace_on_image_file@workspace.dir",
	"V-zprofile-in":                   "load err_mount_inside_image_file@volumes.subj",
	"M-zprofile-in":                   "load err_mount_inside_image_file@mounts.0.target",
	"H-zprofile-in":                   "load err_mount_inside_image_file@home_files.files.0",
	"P-zprofile-in":                   "load err_pval_volume_pattern@install.volumes.0",
	"W-zprofile-in":                   "load err_mount_inside_image_file@workspace.dir",
	"skeldef-profile-dnf-V":           "pass",
	"skeldef-bashprofile-apt-V":       "pass",
	"skeldef-zprofile-dnf-bash-V":     "pass",
	"rc-H-M-in":                       "load err_mount_under_home_file@mounts.0.target",
	"rc-M-V-in":                       "load err_mount_inside_image_file@volumes.subj",
	"imgfile-M-M-in":                  "load err_mount_inside_image_file@mounts.1.target",
	"case-H-foo-Foo-FOO":              "load err_mount_home_file_case_same@home_files.files.1 err_mount_home_file_case_same@home_files.files.2",
	"case-H-FOObar-fooBAR":            "load err_mount_home_file_case_same@home_files.files.1",
	"case-H-Cocoon-cocoonx":           "load err_mount_home_file_in_cocoon_dir_case@home_files.files.0 err_mount_home_file_in_cocoon_dir@home_files.files.1",
	"skeld-M-other":                   "pass",
	"skeldfile-V-in":                  "generate err_mount_inside_image_file@volumes.subj",
	"skeldfile-M-in":                  "generate err_mount_inside_image_file@mounts.0.target",
	"skeldfile-H-in":                  "generate err_mount_inside_image_file@home_files.files.0",
	"skeldfile-W-in":                  "generate err_mount_inside_image_file@workspace.dir",
	"skellink-dir-M-in":               "generate err_mount_inside_image_file@mounts.0.target",
	"skellink-file-M-in":              "generate err_mount_inside_image_file@mounts.0.target",
	"form-V-cocoonx-W-local":          "load err_volume_inside_cocoon_volume@volumes.subj err_mount_reserved@workspace.dir",
	"form-skeld-M-in-M-same":          "load err_mount_skel_hidden@container.skel.0.target",
	"form-skeld-M-same-M-in":          "load err_mount_skel_hidden@container.skel.0.target",
	"form-skelf-skeld-M-in-M-same":    "load err_mount_skel_hidden@container.skel.1.target",
	"form-skelf-skeld-M-f-M-in":       "load err_mount_skel_hidden@container.skel.0.target",
	"form-H-M-V-W-under":              "load err_mount_home_file_holds_workspace@home_files.files.0 err_mount_under_home_file@volumes.subj err_mount_under_home_file@mounts.0.target",
	"form-V-rc-imgsync-local":         "load err_volume_on_image_file@volumes.a err_mount_reserved@volumes.b err_volume_inside_cocoon_volume@volumes.c",
	"form-M-local-H-cocoon-W-imgsync": "load err_mount_reserved@workspace.dir err_mount_reserved@mounts.0.target err_mount_reserved@home_files.files.0",
	"form-H-cocoon-case-M-under":      "load err_mount_under_home_file@mounts.0.target err_mount_home_file_in_cocoon_dir@home_files.files.0 err_mount_home_file_in_cocoon_dir_case@home_files.files.1",
	"form-M-M-H-same":                 "load err_mount_same_target@mounts.1.target err_mount_same_target@home_files.files.0",
	"form-skel-npmrc-M":               "load err_mount_skel_hidden_npmrc@container.skel.0.target",
	"skelf-zshrc-same":                "pass",
	"skelf-zshrc-in":                  "load err_skel_inside_image_file@container.skel.0.target",
	"skeld-zshrc-same":                "generate err_skel_dir_on_image_file@container.skel.0.target",
	"skeld-zshrc-in":                  "load err_skel_inside_image_file@container.skel.0.target",
	"skelf-bashrc-same":               "pass",
	"skelf-bashrc-in":                 "load err_skel_inside_image_file@container.skel.0.target",
	"skeld-bashrc-same":               "generate err_skel_dir_on_image_file@container.skel.0.target",
	"skeld-bashrc-in":                 "load err_skel_inside_image_file@container.skel.0.target",
	"skelf-profile-same":              "pass",
	"skelf-profile-in":                "load err_skel_inside_image_file@container.skel.0.target",
	"skeld-profile-same":              "generate err_skel_dir_on_image_file@container.skel.0.target",
	"skeld-profile-in":                "load err_skel_inside_image_file@container.skel.0.target",
	"skelf-skf-same":                  "config err_field_skel_target_duplicates@container.skel.1.target",
	"skelf-skf-in":                    "generate err_skel_inside_image_file@container.skel.1.target",
	"skeld-skf-same":                  "config err_field_skel_target_duplicates@container.skel.1.target",
	"skeld-skf-in":                    "generate err_skel_inside_image_file@container.skel.1.target",
	"skelf-skdf-same":                 "pass",
	"skelf-skdf-in":                   "generate err_skel_inside_image_file@container.skel.1.target",
	"skeld-skdf-same":                 "generate err_skel_dir_on_image_file@container.skel.1.target",
	"skeld-skdf-in":                   "generate err_skel_inside_image_file@container.skel.1.target",
	"skelf-local-same":                "generate err_skel_file_on_dir@container.skel.0.target",
	"skelf-local-in":                  "pass",
	"skeld-local-same":                "pass",
	"skeld-local-in":                  "pass",
	"skelf-cocoon-same":               "generate err_skel_file_on_dir@container.skel.0.target",
	"skelf-cocoon-in":                 "pass warn_skel_in_volume",
	"skeld-cocoon-same":               "pass warn_skel_in_volume",
	"skeld-cocoon-in":                 "pass warn_skel_in_volume",
	"skelf-imgsync-same":              "load err_skel_in_image_sync@container.skel.0.target",
	"skelf-imgsync-in":                "load err_skel_in_image_sync@container.skel.0.target",
	"skeld-imgsync-same":              "load err_skel_in_image_sync@container.skel.0.target",
	"skeld-imgsync-in":                "load err_skel_in_image_sync@container.skel.0.target",
	"form-H-M-under-M-M-same":         "load err_mount_same_target@mounts.2.target err_mount_under_home_file@mounts.0.target",
	"form-H-cocoon-case-P-local":      "load err_mount_home_file_in_cocoon_dir_case@home_files.files.0 err_mount_reserved_plugin@plugins.enable",
	"form-skelf-rcx-M-rc-P-local": "load err_mount_skel_hidden@container.skel.0.target " +
		"err_skel_inside_image_file@container.skel.0.target err_mount_reserved_plugin@plugins.enable",
	"form-H-case-skelf-H": "load err_mount_home_file_case_same@home_files.files.1 err_mount_skel_hidden@container.skel.0.target",
	"form-skelf-skelf-in-V-same": "generate err_mount_inside_image_file@volumes.subj err_volume_on_image_file@volumes.subj " +
		"err_skel_inside_image_file@container.skel.1.target",
	"form-M-rc-V-V-same":          "pass warn_rc_hidden warn_volume_dup_workspace",
	"form-skelf-cocoon-M-rc":      "pass warn_skel_in_volume warn_rc_hidden",
	"V-skdf-same":                 "generate err_volume_on_image_file@volumes.subj",
	"M-skdf-same":                 "generate err_mount_skel_dir_overlap@mounts.0.target",
	"H-skdf-same":                 "generate err_mount_skel_dir_overlap@home_files.files.0",
	"P-skdf-same":                 "load err_pval_volume_pattern@install.volumes.0",
	"W-skdf-same":                 "generate err_mount_skel_dir_overlap@workspace.dir",
	"V-skdf-in":                   "generate err_mount_inside_image_file@volumes.subj",
	"M-skdf-in":                   "generate err_mount_inside_image_file@mounts.0.target",
	"H-skdf-in":                   "generate err_mount_inside_image_file@home_files.files.0",
	"P-skdf-in":                   "load err_pval_volume_pattern@install.volumes.0",
	"W-skdf-in":                   "generate err_mount_inside_image_file@workspace.dir",
	"V-skdf-up":                   "pass warn_skel_in_volume",
	"M-skdf-up":                   "load err_mount_skel_hidden@container.skel.0.target",
	"H-skdf-up":                   "load err_mount_skel_hidden@container.skel.0.target",
	"P-skdf-up":                   "pass warn_skel_in_volume",
	"W-skdf-up":                   "load err_mount_skel_hidden@container.skel.0.target",
	"skellink-inner2-M-in":        "generate err_mount_skel_dir_overlap@mounts.0.target",
	"skelf-skeldir2-inner2-first": "generate err_skel_file_on_dir@container.skel.0.target",
	"skelf-skeldir2-inner2-after": "generate err_skel_file_on_dir@container.skel.1.target",
	"skelf-local-state":           "pass",
	"skeld-zshrc-bash":            "pass",
	"skelf-zshrc-in-bash":         "pass",
	"skeld-profile-preuser":       "generate err_skel_dir_on_image_file@container.skel.0.target",
}
