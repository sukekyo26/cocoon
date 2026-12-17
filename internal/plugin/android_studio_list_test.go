package plugin_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pelletier/go-toml/v2"
	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/generate/stubtest"
	"github.com/sukekyo26/cocoon/internal/plugin"
	"github.com/sukekyo26/cocoon/internal/plugin/resolve"
)

const studioListURL = "https://jb.gg/android-studio-releases-list.json"

var (
	studioSumOld = strings.Repeat("a", 64)
	studioSumNew = strings.Repeat("b", 64)
)

// studioList is cut from the real list: a preview comes first, the highest
// version is not the first stable one, 11 sorts before 9 as text, and the list
// has a version of its own.
var studioList = `{"content": {"version": "427", "item": [
	{"version": "2026.3.1.7", "channel": "RC", "download": [
		{"link": "https://edgedl.me.gvt1.com/android/studio/ide-zips/2026.3.1.7/android-studio-stingray1-rc1-linux.tar.gz", "checksum": "c"}]},
	{"version": "2026.2.2.9", "channel": "Patch", "download": [
		{"link": "https://edgedl.me.gvt1.com/android/studio/ide-zips/2026.2.2.9/android-studio-rabbit2-patch1-linux.tar.gz", "checksum": "` + studioSumOld + `"}]},
	{"version": "2026.2.2.11", "channel": "Patch", "download": [
		{"link": "https://edgedl.me.gvt1.com/android/studio/install/2026.2.2.11/android-studio-rabbit2-patch3-mac.dmg", "checksum": "d"},
		{"link": "https://edgedl.me.gvt1.com/android/studio/ide-zips/2026.2.2.11/android-studio-rabbit2-patch3-linux.tar.gz", "checksum": "` + studioSumNew + `"}]},
	{"version": "2025.2.3.9", "channel": "Release", "download": [
		{"link": "https://edgedl.me.gvt1.com/android/studio/ide-zips/2025.2.3.9/android-studio-2025.2.3.9-linux.tar.gz", "checksum": "e"}]}]}}`

// studioSquid is a release newer than those of studioList.
var studioSquid = `{"version": "2027.1.1.1", "channel": "Release", "download": [
	{"link": "https://edgedl.me.gvt1.com/android/studio/ide-zips/2027.1.1.1/android-studio-squid1-linux.tar.gz", "checksum": "` + studioSumNew + `"}]}`

// studioListWith is studioList with another member beside its releases.
func studioListWith(member string) string {
	return strings.Replace(studioList, `"version": "427"`, `"version": "427", `+member, 1)
}

var errUnreachable = errors.New("unreachable")

// listFetcher serves one body, "" being a list that cannot be fetched.
type listFetcher string

func (f listFetcher) Get(_ context.Context, url string) ([]byte, error) {
	if f == "" || url != studioListURL {
		return nil, errUnreachable
	}
	return []byte(f), nil
}
func (listFetcher) SHA256(context.Context, string) (string, error) { return "", errUnreachable }
func (listFetcher) Size(context.Context, string) (int64, error)    { return 0, errUnreachable }
func (listFetcher) Modified(context.Context, string) (time.Time, error) {
	return time.Time{}, errUnreachable
}

// runStudioInstall runs the install script up to the checksum check of the
// download. got is the URL downloaded and the checksum expected of it, "" when
// the script stopped before; asked reports whether it read the list.
func runStudioInstall(t *testing.T, list, pin, checksum string) (got, out string, asked bool) {
	t.Helper()
	bin, home := t.TempDir(), t.TempDir()
	stubtest.Write(t, bin, map[string]string{
		"dpkg": "#!/bin/sh\necho amd64\n",
		"curl": "#!/bin/sh\nurl= out=\nfor a; do case \"$a\" in https://*) url=$a ;; -o) out=1 ;; esac; done\n" +
			"if [ -n \"$out\" ]; then echo \"$url\" >\"$HOME/url\"; exit 0; fi\n" +
			"[ \"$url\" = " + studioListURL + " ] || exit 22\n: >\"$HOME/asked\"\n[ -n \"$LIST\" ] || exit 22\nprintf '%s' \"$LIST\"\n",
		"sha256sum": "#!/bin/sh\nread -r sum file\necho \"$sum\" >\"$HOME/sum\"\nexit 1\n",
	})
	//nolint:gosec // repo-internal script
	cmd := exec.CommandContext(t.Context(), "bash",
		filepath.Join(repoRoot(t), "internal", "plugin", "catalog", "android-studio", "install.archive.sh"))
	cmd.Dir = home
	cmd.Env = []string{
		"PATH=" + bin + ":" + os.Getenv("PATH"), "HOME=" + home, "LIST=" + list, "PIN=" + pin, "CHECKSUM_AMD64=" + checksum, "CHECKSUM_ARM64=",
	}
	raw, err := cmd.CombinedOutput()
	require.Error(t, err, "the stubs must stop the script; output:\n%s", raw)
	_, statErr := os.Stat(filepath.Join(home, "asked"))
	fileURL, err := os.ReadFile(filepath.Join(home, "url"))
	if errors.Is(err, os.ErrNotExist) {
		return "", string(raw), statErr == nil
	}
	require.NoError(t, err)
	sum, err := os.ReadFile(filepath.Join(home, "sum"))
	require.NoError(t, err)
	return strings.TrimSpace(string(fileURL)) + " " + strings.TrimSpace(string(sum)), string(raw), statErr == nil
}

func studioDownload(version, codename, sum string) string {
	return "https://dl.google.com/android/studio/ide-zips/" + version + "/android-studio-" + codename + "-linux.tar.gz " + sum
}

// TestAndroidStudioLatestMatchesLock pins that a build without a lock installs
// what cocoon lock records from the same list, and stops where it stops. The
// choice is written twice, in Go and in the script, which cannot run cocoon.
// LIMIT: only the script stops on an older release whose version is not dotted
// numbers, such as "v1.2+hotfix.3". The list has none; if it gets one, let the
// script ignore it too.
//
//nolint:paralleltest // stubtest.Write refuses parallel tests
func TestAndroidStudioLatestMatchesLock(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoRoot(t), "internal", "plugin", "catalog", "android-studio", "plugin.toml"))
	require.NoError(t, err)
	var p plugin.Plugin
	require.NoError(t, toml.Unmarshal(data, &p))
	newest := "android-studio-rabbit2-patch3-linux.tar.gz"
	for _, tc := range []struct{ name, list, want string }{
		{"newest_stable", studioList, "2026.2.2.11-rabbit2-patch3"},
		{"preview_with_an_odd_version", strings.Replace(studioList, `"version": "2026.3.1.7"`, `"version": "next"`, 1), "2026.2.2.11-rabbit2-patch3"},
		{"release_elsewhere", studioListWith(`"extra": {"deeper": [` + studioSquid + `]}`), "2027.1.1.1-squid1"},
		{"release_inside_a_release", strings.Replace(studioList, `"channel": "RC",`, `"channel": "RC", "next": `+studioSquid+`,`, 1), "2027.1.1.1-squid1"},
		{"item_without_a_version", strings.Replace(studioList, `"version": "2025.2.3.9", `, "", 1), "2026.2.2.11-rabbit2-patch3"},
		{"old_release_without_files", studioListWith(`"old": {"version": "1.0", "channel": "Release", "download": null}`), "2026.2.2.11-rabbit2-patch3"},
		{"null_links", strings.ReplaceAll(studioListWith(`"old": {"version": "1.0", "channel": "Release", "download": [{"link": null}]}`),
			`"download": [`, `"download": [{"link": null}, {"link": 1}, null, `), "2026.2.2.11-rabbit2-patch3"},
		{"unreachable", "", ""},
		{"not_json", "<html></html>", ""},
		{"no_releases", `{"content": {"version": "427", "item": []}}`, ""},
		{"another_shape", `{"releases": []}`, ""},
		{"channel_renamed", strings.ReplaceAll(studioList, `"channel"`, `"track"`), ""},
		{"version_renamed", strings.ReplaceAll(studioList, `"version"`, `"number"`), ""},
		{"previews_only", strings.NewReplacer(`"Patch"`, `"Beta"`, `"Release"`, `"Canary"`).Replace(studioList), ""},
		{"odd_version", strings.Replace(studioList, `"version": "2025.2.3.9"`, `"version": "2025.2.x"`, 1), ""},
		{"newest_twice", strings.NewReplacer("2026.2.2.9", "2026.2.2.11", "rabbit2-patch1", "rabbit2-patch3").Replace(studioList), ""},
		{"newest_without_a_linux_file", strings.Replace(studioList, newest, "android-studio-rabbit2-patch3-windows.zip", 1), ""},
		{"newest_without_a_codename", strings.Replace(studioList, newest, "android-studio-2026.2.2.11-linux.tar.gz", 1), ""},
		{"file_of_another_version", strings.Replace(studioList, "ide-zips/2026.2.2.11/", "ide-zips/2026.2.2.12/", 1), ""},
		{"newest_without_a_checksum", strings.Replace(studioList, studioSumNew, "", 1), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := resolve.New(listFetcher(tc.list)).Resolve(t.Context(), resolve.Request{
				ID: "android-studio", Source: p.Version.Source, IsLatest: true, Arches: p.ChecksumArches(),
			})
			got, out, _ := runStudioInstall(t, tc.list, "", "")
			if tc.want == "" {
				require.Error(t, err)
				require.Empty(t, got)
				require.Contains(t, out, "ERROR: ")
				require.Contains(t, out, studioListURL)
				require.Contains(t, out, "checksum_amd64")
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, res.Version)
			require.NotNil(t, res.ChecksumAMD64)
			version, codename, _ := strings.Cut(res.Version, "-")
			require.Equal(t, studioDownload(version, codename, *res.ChecksumAMD64), got)
		})
	}
}

// TestAndroidStudioPinnedInstall pins when the script reads the list for a pinned
// version, and that it downloads nothing it cannot verify.
//
//nolint:paralleltest // stubtest.Write refuses parallel tests
func TestAndroidStudioPinnedInstall(t *testing.T) {
	const pin = "2026.2.2.9-rabbit2-patch1"
	sum := strings.Repeat("f", 64)
	for _, tc := range []struct {
		name, list, pin, checksum, want, wantOut string
		asks                                     bool
	}{
		{"locked", "", pin, sum, studioDownload("2026.2.2.9", "rabbit2-patch1", sum), "", false},
		{"older_release", studioList, pin, "", studioDownload("2026.2.2.9", "rabbit2-patch1", studioSumOld), "", true},
		{"another_release_without_files", studioListWith(`"old": [{"download": null}, {"download": [{"link": null}]}]`), pin, "", studioDownload("2026.2.2.9", "rabbit2-patch1", studioSumOld), "", true},
		{"checksum_without_a_pin", studioList, "", sum, studioDownload("2026.2.2.11", "rabbit2-patch3", sum), "", true},
		{"not_listed", studioList, "2026.2.2.9-rabbit9", "", "", "lists no SHA-256 for android-studio-rabbit9", true},
		{"unreachable", "", pin, "", "", "the download failed", true},
		{"not_json", "<html></html>", pin, "", "", "its format may have changed", true},
		{"pin_without_codename", studioList, "2026.2.2.9", sum, "", "is not <version>-<codename>", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, out, asked := runStudioInstall(t, tc.list, tc.pin, tc.checksum)
			require.Equal(t, tc.want, got, out)
			require.Contains(t, out, tc.wantOut)
			require.Equal(t, tc.asks, asked)
		})
	}
}
