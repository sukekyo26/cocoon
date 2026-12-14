package compose

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// absPath picks an absolute path that starts a word in a Dockerfile line.
// LIMIT: it reads literal paths that follow a space, quote, =, >, ( or :; one
// built from variables ("$dir/x") or right after a ' is not picked. Write such
// a path out plainly if it leaves the home.
var absPath = regexp.MustCompile(`(?:^|[\s"=>(:])(/[A-Za-z0-9_.${}-][A-Za-z0-9_.${}/-]*)`)

// buildScratch are the places checked elsewhere or that do not stay in the
// image: temp dirs, apt's cache mounts, the runtime tmpfs and kernel dirs, and
// the home (checkVolumesCoverImage refuses a volume at or above it).
var buildScratch = []string{"/tmp", "/var/tmp", "/var/cache/apt", "/var/lib/apt", "/run", "/proc", "/dev", "/home"}

// TestImageSystemDirsCoverDockerfileWrites keeps imageSystemDirs in step with
// the generated Dockerfile: every absolute path the snapshots name outside a
// comment is in a system dir, a build scratch place or the home, so a new
// place the build writes fails here until checkVolumesCoverImage knows it.
func TestImageSystemDirsCoverDockerfileWrites(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob(filepath.Join("..", "dockerfile", "testdata", "*.expected"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no Dockerfile snapshots found (err %v)", err)
	}
	picked := 0
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for n, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "#") {
				continue
			}
			for _, m := range absPath.FindAllStringSubmatch(line, -1) {
				p := filepath.Clean(m[1])
				if p == "/" {
					continue
				}
				picked++
				if !underAny(p, imageSystemDirs) && !underAny(p, buildScratch) {
					t.Errorf("%s:%d: %s is outside imageSystemDirs; add its dir there", filepath.Base(f), n+1, p)
				}
			}
		}
	}
	if picked == 0 {
		t.Fatal("picked no absolute path from the snapshots")
	}
}

func underAny(p string, dirs []string) bool {
	for _, d := range dirs {
		if under(p, d) {
			return true
		}
	}
	return false
}
