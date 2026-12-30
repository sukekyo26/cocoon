package packagecategories_test

import (
	"os"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/packagecategories"
)

// e2ePackageCategoriesPath is the shared data file docker-roundtrip.sh reads to
// build its --package-categories set. Relative to this package dir (the go test
// cwd) the repo root is two levels up.
const e2ePackageCategoriesPath = "../../e2e/package-categories.txt"

// readE2EPackageCategories parses the shared file the same way
// docker-roundtrip.sh does: one category id per line, skipping blanks and
// #-comments, trimming surrounding space — keep them in lockstep so a stray
// space can't pass this guard yet expand differently at runtime.
func readE2EPackageCategories(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(e2ePackageCategoriesPath)
	if err != nil {
		t.Fatalf("read %s: %v", e2ePackageCategoriesPath, err)
	}
	var ids []string
	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		ids = append(ids, line)
	}
	return ids
}

// TestE2EPackageCategoriesCoversAll guards that e2e/package-categories.txt
// lists every category — so the round-trip build actually installs every
// catalog package, with apt-get or dnf — and lists nothing stale, since a
// renamed/removed category would otherwise fail the build with an
// unknown-category usage error.
func TestE2EPackageCategoriesCoversAll(t *testing.T) {
	t.Parallel()

	fileIDs := readE2EPackageCategories(t)
	if len(fileIDs) == 0 {
		t.Fatal("e2e/package-categories.txt parsed empty — path or format drift")
	}

	inFile := make(map[string]bool, len(fileIDs))
	for _, id := range fileIDs {
		if inFile[id] {
			t.Errorf("duplicate id %q in e2e/package-categories.txt", id)
		}
		inFile[id] = true
	}

	// Every category must be exercised by the e2e build.
	for _, c := range packagecategories.All {
		if !inFile[c.ID] {
			t.Errorf("category %q missing from e2e/package-categories.txt — add it so the round-trip installs its packages", c.ID)
		}
	}

	// No stale entries: every file id must be a real category.
	for _, id := range fileIDs {
		if packagecategories.ByID(id) == nil {
			t.Errorf("e2e/package-categories.txt id %q is not a known package category", id)
		}
	}
}
