package config_test

import (
	"archive/zip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/i18n"
)

func TestValidate_LocaleTimezone(t *testing.T) {
	t.Parallel()
	const (
		unknown = "err_field_timezone_unknown"
		old     = "err_field_timezone_old"
	)
	for _, tc := range []struct{ value, code, current string }{
		{"Asia/Tokyo", "", ""},
		{"America/Argentina/Buenos_Aires", "", ""},
		{"UTC", "", ""},
		{"Etc/GMT-9", "", ""},
		{"", "", ""},
		{"$TZ", "", ""},
		{"${TZ:-Asia/Tokyo}", "", ""},
		{"Asia/Tokio", unknown, ""},
		{"asia/tokyo", unknown, ""},
		{" Asia/Tokyo", unknown, ""},
		{"Asia/Tokyo ", unknown, ""},
		{"Asia", unknown, ""},
		{"JST-9", unknown, ""},
		{":Asia/Tokyo", unknown, ""},
		{"/usr/share/zoneinfo/Asia/Tokyo", unknown, ""},
		// time.LoadLocation accepts these two.
		{"localtime", unknown, ""},
		{"Local", unknown, ""},
		// A whole line of the list is not a name.
		{"Japan Asia/Tokyo", unknown, ""},
		{"Japan", old, "Asia/Tokyo"},
		{"EST", old, "America/Panama"},
	} {
		t.Run(tc.value, func(t *testing.T) {
			t.Parallel()
			err := loadWS(t, minimalWorkspace()+"\n[locale]\ntimezone = "+tomlQuote(tc.value)+"\n")
			if tc.code == "" {
				require.NoError(t, err)
				return
			}
			var verr *config.ValidationError
			require.ErrorAs(t, err, &verr)
			require.Len(t, verr.Errors, 1)
			require.Equal(t, tc.code, verr.Errors[0].Code)
			require.Equal(t, []string{"locale", "timezone"}, verr.Errors[0].Loc)
			for _, lang := range []i18n.Lang{i18n.LangEN, i18n.LangJA} {
				msg := verr.Errors[0].Localize(i18n.New(lang))
				require.Contains(t, msg, tomlQuote(tc.value), "%s", lang)
				require.Contains(t, msg, tc.current, "%s", lang)
			}
		})
	}
}

// TestTimezonesFile_MatchesGo pins that the list has the names of the Go
// toolchain's zoneinfo.zip, so a Go update that adds a name fails here until
// it is added, and that every old name points to a current one.
func TestTimezonesFile_MatchesGo(t *testing.T) {
	t.Parallel()
	body, err := os.ReadFile("timezones.txt")
	require.NoError(t, err)
	var names, replacements []string
	current := map[string]bool{}
	for line := range strings.Lines(string(body)) {
		name, replacement, old := strings.Cut(strings.TrimSuffix(line, "\n"), " ")
		names = append(names, name)
		current[name] = !old
		if old {
			replacements = append(replacements, replacement)
		}
	}
	for _, r := range replacements {
		require.True(t, current[r], "replacement %q is not a current name", r)
	}

	goroot, err := exec.CommandContext(t.Context(), "go", "env", "GOROOT").Output()
	require.NoError(t, err)
	zr, err := zip.OpenReader(filepath.Join(strings.TrimSpace(string(goroot)), "lib", "time", "zoneinfo.zip"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = zr.Close() })
	var goNames []string
	for _, f := range zr.File {
		if !strings.HasSuffix(f.Name, "/") {
			goNames = append(goNames, f.Name)
		}
	}
	slices.Sort(names)
	slices.Sort(goNames)
	require.Equal(t, goNames, names)
}
