package plugin_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// androidSDKFakeCurl prints FAKE_XML for the repository XML (fetched to
// stdout) and fails every other download, so a run stops right after the
// BUILD_NUMBER is chosen. Each URL is logged.
const androidSDKFakeCurl = `#!/usr/bin/env bash
url=""
for a in "$@"; do
  case "$a" in https://*) url="$a" ;; esac
done
echo "$url" >>"$CURL_LOG"
case "$url" in
  *.xml) [ -n "${FAKE_XML:-}" ] && exec cat "$FAKE_XML" ;;
esac
exit 22
`

type androidSDKRun struct {
	exit   int
	stderr string
	urls   []string
}

func runAndroidSDKScript(t *testing.T, arch, pin, xml string) androidSDKRun {
	t.Helper()
	bin, home := t.TempDir(), t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(bin, "dpkg"), []byte("#!/bin/sh\necho "+arch+"\n"), 0o700)) //nolint:gosec // test fake must be executable
	require.NoError(t, os.WriteFile(filepath.Join(bin, "curl"), []byte(androidSDKFakeCurl), 0o700))           //nolint:gosec // test fake must be executable
	curlLog := filepath.Join(home, "curl.log")
	env := []string{
		"PATH=" + bin + ":" + os.Getenv("PATH"), "HOME=" + home, "CURL_LOG=" + curlLog,
		"COCOON_INSTALL_METHOD=archive", "PIN=" + pin, "CHECKSUM_AMD64=", "CHECKSUM_ARM64=",
		"ANDROID_SDK_API_LEVEL=35", "ANDROID_SDK_BUILD_TOOLS=35.0.0", "ANDROID_SDK_EXTRA_PACKAGES=",
	}
	if xml != "" {
		xmlPath := filepath.Join(home, "repository2-3.xml")
		require.NoError(t, os.WriteFile(xmlPath, []byte(xml), 0o600))
		env = append(env, "FAKE_XML="+xmlPath)
	}
	script := filepath.Join(repoRoot(t), "internal", "plugin", "catalog", "android-sdk", "install.archive.sh")
	cmd := exec.CommandContext(t.Context(), "bash", script) //nolint:gosec // repo-internal script
	cmd.Env = env
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	r := androidSDKRun{stderr: stderr.String()}
	var exit *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exit):
		r.exit = exit.ExitCode()
	default:
		t.Fatalf("run %s: %v", script, err)
	}
	if body, rerr := os.ReadFile(curlLog); rerr == nil { //nolint:gosec // test temp file
		r.urls = strings.Fields(string(body))
	}
	return r
}

const (
	androidSDKRepoXML    = "https://dl.google.com/android/repository/repository2-3.xml"
	androidSDKResolveErr = "ERROR: failed to resolve latest commandline-tools BUILD_NUMBER from " + androidSDKRepoXML + "."
)

func androidSDKZipURL(build string) string {
	return "https://dl.google.com/android/repository/commandlinetools-linux-" + build + "_latest.zip"
}

// cmdlineToolsPkg renders one remotePackage the way repository2-3.xml lays it
// out, with the linux archive named after build.
func cmdlineToolsPkg(path, channel, build string) string {
	return fmt.Sprintf(`  <remotePackage path="%s">
    <channelRef ref="%s"/>
    <archives>
      <archive>
        <complete>
          <url>commandlinetools-linux-%s_latest.zip</url>
        </complete>
        <host-os>linux</host-os>
      </archive>
    </archives>
  </remotePackage>
`, path, channel, build)
}

// repoXML wraps packages in the repository root and pads it with enough other
// packages after them that a reader stopping early leaves its writer blocked
// on a full pipe.
func repoXML(pkgs ...string) string {
	filler := strings.Repeat(cmdlineToolsPkg("cmdline-tools;1.0", "channel-0", "1"), 400)
	return "<sdk:sdk-repository>\n" + strings.Join(pkgs, "") + filler + "</sdk:sdk-repository>\n"
}

// TestAndroidSDKArm64LatestStopsBeforeDownload pins that an unpinned arm64
// build stops with the pin hint before fetching anything, while a pin on
// arm64 and latest on amd64 go on to download.
func TestAndroidSDKArm64LatestStopsBeforeDownload(t *testing.T) {
	t.Parallel()
	latest := repoXML(cmdlineToolsPkg("cmdline-tools;latest", "channel-0", "17093898"))
	t.Run("arm64/latest", func(t *testing.T) {
		t.Parallel()
		r := runAndroidSDKScript(t, "arm64", "", latest)
		require.Equal(t, 1, r.exit)
		require.Equal(t, "ERROR: android-sdk cannot install the latest command-line tools on arm64.\n"+
			"       Their sdkmanager runs bin/android, an x86-64 binary that does not run on arm64.\n"+
			"       Pin a release whose sdkmanager is Java-only in the enable array:\n"+
			"       \"android-sdk=14742923\" (command-line tools 20.0).\n", r.stderr)
		require.Empty(t, r.urls, "stopped before any download")
	})
	t.Run("arm64/pinned", func(t *testing.T) {
		t.Parallel()
		r := runAndroidSDKScript(t, "arm64", "14742923", "")
		require.Equal(t, []string{androidSDKZipURL("14742923")}, r.urls)
	})
	t.Run("amd64/latest", func(t *testing.T) {
		t.Parallel()
		r := runAndroidSDKScript(t, "amd64", "", latest)
		require.Equal(t, []string{androidSDKRepoXML, androidSDKZipURL("17093898")}, r.urls)
	})
}

// TestAndroidSDKLatestFromRepoXML pins how latest is read from the repository
// XML: the stable cmdline-tools;latest package only, whatever the XML's line
// breaks or package order, and a resolve error (never a bare exit) otherwise.
func TestAndroidSDKLatestFromRepoXML(t *testing.T) {
	t.Parallel()
	stable := cmdlineToolsPkg("cmdline-tools;latest", "channel-0", "17093898")
	preview := cmdlineToolsPkg("cmdline-tools;latest", "channel-2", "99999999")
	cases := []struct {
		name, xml, build string
	}{
		{name: "stable", xml: repoXML(stable), build: "17093898"},
		{name: "one-line", xml: strings.ReplaceAll(repoXML(preview, stable), "\n", ""), build: "17093898"},
		{name: "preview-first", xml: repoXML(preview, stable), build: "17093898"},
		{name: "after-other-versions", xml: repoXML(cmdlineToolsPkg("cmdline-tools;24.0", "channel-0", "17093898"), stable), build: "17093898"},
		{name: "preview-only", xml: repoXML(preview)},
		{name: "no-latest", xml: repoXML()},
		{name: "fetch-fails"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := runAndroidSDKScript(t, "amd64", "", tc.xml)
			require.NotZero(t, r.exit)
			require.NotEmpty(t, r.urls)
			require.Equal(t, androidSDKRepoXML, r.urls[0])
			if tc.build == "" {
				require.Equal(t, 1, r.exit)
				require.Contains(t, r.stderr, androidSDKResolveErr)
				require.Len(t, r.urls, 1, "stopped before the zip download")
				return
			}
			require.Equal(t, []string{androidSDKRepoXML, androidSDKZipURL(tc.build)}, r.urls, "stderr: %s", r.stderr)
		})
	}
}
