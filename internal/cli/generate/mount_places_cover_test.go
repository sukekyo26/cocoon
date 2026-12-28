package generatecli_test

import (
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/generate/compose"
)

// placeRows pairs each place compose.Places lists ("<kind> <path> [<shell>]")
// with the mountPlaces row that tries it.
var placeRows = map[string]string{
	"reserved /home/${USERNAME}/.cocoon":           "cocoon",
	"reserved /home/${USERNAME}/.image-sync":       "imgsync",
	"reserved /home/${USERNAME}/.local":            "local",
	"rc /home/${USERNAME}/.bashrc bash":            "rc",
	"rc /home/${USERNAME}/.zshrc zsh":              "rczsh",
	"skel_default /home/${USERNAME}/.bash_logout":  "logout",
	"skel_default /home/${USERNAME}/.bash_profile": "bashprofile",
	"skel_default /home/${USERNAME}/.zprofile":     "zprofile",
	"skel_default /home/${USERNAME}/.bashrc":       "skeldefbashrc",
	"skel_default /home/${USERNAME}/.profile":      "imgfile",
	"docker_socket /var/run/docker.sock":           "sock",
}

// kindRows pairs each kind compose.PlaceKinds names with the mountPlaces rows
// of its places.
var kindRows = map[string][]string{
	"workspace":     {"ws"},
	"reserved":      {"local", "cocoon", "imgsync"},
	"docker_socket": {"sock"},
	"plugin_volume": {"pvol"},
	"volume":        {"vol"},
	"mount":         {"mnt"},
	"home_file":     {"hf"},
	"rc":            {"rc", "rczsh"},
	"skel_default":  {"skeldefbashrc", "imgfile", "logout", "bashprofile", "zprofile"},
	"skel_target":   {"skelf", "skeld"},
	"skel_file":     {"skdf"},
}

// TestMountPlacesCoverBody ties the mount place cells to the places and kinds
// the rules know: a place or kind added to compose without a mountPlaces row
// fails here, and the row then needs every cell's answer (TestMountPlaceCells).
func TestMountPlacesCoverBody(t *testing.T) {
	t.Parallel()
	rows := map[string]mountPlace{}
	for _, pl := range mountPlaces() {
		rows[pl.key] = pl
	}
	listed := map[string]bool{}
	for _, p := range compose.Places() {
		id := strings.TrimSpace(p.Kind + " " + p.Path + " " + p.Shell)
		listed[id] = true
		key, ok := placeRows[id]
		if !ok {
			t.Errorf("place %q has no row in placeRows: add a mountPlaces row that tries it", id)
			continue
		}
		row, ok := rows[key]
		if !ok {
			t.Errorf("placeRows[%q] = %q, which is no mountPlaces row", id, key)
			continue
		}
		if got := inHome(row.p0); got != p.Path {
			t.Errorf("row %s is at %s, want %s", key, got, p.Path)
		}
		c := newCellConfig()
		row.setup(c)
		shell := c.shell
		if shell == "" {
			shell = "bash"
		}
		rc := generate.RCFileFor(shell)
		switch p.Kind {
		case "rc":
			if shell != p.Shell {
				t.Errorf("row %s uses shell %s, want %s", key, shell, p.Shell)
			}
		case "skel_default":
			if rc == path.Base(p.Path) {
				t.Errorf("row %s uses shell %s, whose rc file it is: pick another shell, so the row tries the /etc/skel file alone", key, shell)
			}
		}
	}
	for _, id := range slices.Sorted(maps.Keys(placeRows)) {
		if !listed[id] {
			t.Errorf("placeRows has %q, which compose.Places does not list", id)
		}
	}
	kinds := compose.PlaceKinds()
	for _, k := range kinds {
		keys, ok := kindRows[k]
		if !ok {
			t.Errorf("kind %q has no rows in kindRows: add mountPlaces rows for its places", k)
		}
		for _, key := range keys {
			if _, ok := rows[key]; !ok {
				t.Errorf("kindRows[%q] has %q, which is no mountPlaces row", k, key)
			}
		}
	}
	for _, k := range slices.Sorted(maps.Keys(kindRows)) {
		if !slices.Contains(kinds, k) {
			t.Errorf("kindRows has %q, which compose.PlaceKinds does not name", k)
		}
	}
	for _, k := range []string{"skel_target", "skel_file"} {
		for _, key := range kindRows[k] {
			if row, ok := rows[key]; ok && !skelRowBuilds(t, row, k == "skel_file") {
				t.Errorf("row %s does not put a %s at %s: fix its setup", key, k, row.p0)
			}
		}
	}
}

// skelRowBuilds reports whether row's setup puts a [[container.skel]] target at
// row.p0, or with inner a file a skel directory puts there.
func skelRowBuilds(t *testing.T, row mountPlace, inner bool) bool {
	t.Helper()
	c := newCellConfig()
	row.setup(c)
	dir := filepath.Dir(c.write(t))
	for _, s := range c.skel {
		target := cellHome + "/" + s[1]
		if !inner {
			if target == row.p0 {
				return true
			}
			continue
		}
		rel, ok := strings.CutPrefix(row.p0, target+"/")
		if !ok {
			continue
		}
		if fi, err := os.Stat(filepath.Join(dir, filepath.FromSlash(s[0]), filepath.FromSlash(rel))); err == nil && fi.Mode().IsRegular() {
			return true
		}
	}
	return false
}
