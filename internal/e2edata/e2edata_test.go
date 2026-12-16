package e2edata_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/sukekyo26/cocoon/internal/e2edata"
)

func writeFile(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "data")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestIDsSkipsCommentsAndBlanksAndTrims(t *testing.T) {
	t.Parallel()
	got := e2edata.IDs(t, writeFile(t, "# why\n\nflutter \n  zig"))
	if want := []string{"flutter", "zig"}; !slices.Equal(got, want) {
		t.Errorf("IDs = %q, want %q", got, want)
	}
}

func TestPinEntriesReadsOnlyTheArray(t *testing.T) {
	t.Parallel()
	script := "other=(\n  no=1\n)\npin_entries=(\n  # why\n  go=1.23.4 # note\n\n  uv=0.5.7 bun=1.3.3\n)\nlate=2\n"
	got := e2edata.PinEntries(t, writeFile(t, script))
	if want := []string{"go=1.23.4", "uv=0.5.7", "bun=1.3.3"}; !slices.Equal(got, want) {
		t.Errorf("PinEntries = %q, want %q", got, want)
	}
}
