package plugin_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/generate/stubtest"
	"github.com/sukekyo26/cocoon/internal/plugin"
	"github.com/sukekyo26/cocoon/internal/plugin/resolve"
)

// androidSDKFakeCurl writes FAKE_XML to the -o file for the repository XML and
// fails every other download, so a run stops right after the BUILD_NUMBER is
// chosen. Each URL is logged.
const androidSDKFakeCurl = `#!/usr/bin/env bash
out="" url=""
while [ $# -gt 0 ]; do
  case "$1" in
    -o) out="$2"; shift ;;
    https://*) url="$1" ;;
  esac
  shift
done
echo "$url" >>"$CURL_LOG"
case "$url" in
  *.xml) [ -n "${FAKE_XML:-}" ] && exec cp "$FAKE_XML" "$out" ;;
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
	stubtest.Write(t, bin, map[string]string{"uname": fakeUname(arch), "curl": androidSDKFakeCurl})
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
	script := scriptWithTmp(t, "android-sdk", "archive", t.TempDir())
	cmd := exec.CommandContext(t.Context(), "bash", script)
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
	if body, rerr := os.ReadFile(curlLog); rerr == nil {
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

// androidSDKFakeUnzip puts an sdkmanager in place of the one of the zip. It
// accepts the licenses and fails any install with $SDKMANAGER_EXIT. With
// $WITH_ANDROID there is a bin/android next to it, as from 22.0 on.
const androidSDKFakeUnzip = `#!/bin/sh
for out; do :; done
bin="$out/cmdline-tools/bin"
mkdir -p "$bin"
printf '#!/bin/sh\ncase "$*" in *--licenses*) exit 0 ;; esac\nexit %s\n' "$SDKMANAGER_EXIT" >"$bin/sdkmanager"
chmod +x "$bin/sdkmanager"
[ -z "$WITH_ANDROID" ] || : >"$bin/android"
`

// androidSDKScriptIn returns a copy of the install script that writes below dir
// where the script writes to /usr/local and /tmp, so that running it cannot
// touch an SDK of the machine. It fails when a path is left.
func androidSDKScriptIn(t *testing.T, dir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repoRoot(t), "internal", "plugin", "catalog", "android-sdk", "install.archive.sh"))
	require.NoError(t, err)
	var code strings.Builder
	for line := range strings.Lines(string(data)) {
		if !strings.HasPrefix(strings.TrimSpace(line), "#") {
			code.WriteString(line)
		}
	}
	const mark = "@DIR@"
	body := strings.NewReplacer("/usr/local/android-sdk", mark+"/sdk", "/tmp/android-", mark+"/tmp-").Replace(code.String())
	require.Contains(t, body, mark+"/sdk")
	require.NotRegexp(t, `/usr/|/tmp/|/opt/|/root|/home`, body, "the test would write there")
	script := filepath.Join(dir, "install.sh")
	require.NoError(t, os.WriteFile(script, []byte(strings.ReplaceAll(body, mark, dir)), 0o600))
	return script
}

// TestAndroidSDKSdkmanagerFails pins what a failed sdkmanager is blamed on: on
// arm64, a bin/android that cannot run (126 and up) asks for a Java-only release;
// anything else points at the package ids.
//
//nolint:paralleltest // stubtest.Write refuses parallel tests
func TestAndroidSDKSdkmanagerFails(t *testing.T) {
	const (
		arm64 = "ERROR: android-sdk: command-line tools 17093898 cannot install on arm64.\n" +
			"       Their sdkmanager runs bin/android, an x86-64 binary that does not run on arm64.\n" +
			"       Pin a release whose sdkmanager is Java-only in the enable array:\n" +
			"       \"android-sdk=14742923\" (command-line tools 20.0),\n" +
			"       then run cocoon gen (after cocoon lock, if the project has a cocoon.lock).\n"
		ids = "ERROR: sdkmanager failed to install the requested packages.\n"
	)
	latest := repoXML(cmdlineToolsPkg("cmdline-tools;latest", "channel-0", "17093898"))
	cases := []struct {
		name, arch, pin, exit, withAndroid, want string
	}{
		{"arm64/cannot-execute", "arm64", "17093898", "126", "1", arm64},
		{"arm64/unpinned", "arm64", "", "126", "1", arm64},
		{"arm64/no-loader", "arm64", "17093898", "127", "1", arm64},
		{"arm64/mistyped-id", "arm64", "15859902", "1", "1", ids},
		{"arm64/java-only-killed", "arm64", "14742923", "137", "", ids},
		{"amd64/cannot-execute", "amd64", "17093898", "126", "1", ids},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bin, dir := t.TempDir(), t.TempDir()
			xmlPath := filepath.Join(dir, "repository2-3.xml")
			require.NoError(t, os.WriteFile(xmlPath, []byte(latest), 0o600))
			stubtest.Write(t, bin, map[string]string{
				"uname": fakeUname(tc.arch),
				"curl":  "#!/bin/sh\nfor out; do :; done\ncase \"$out\" in *.xml) cp \"$FAKE_XML\" \"$out\" ;; esac\n",
				"unzip": androidSDKFakeUnzip,
				"chown": "#!/bin/sh\nexit 0\n",
			})
			script := androidSDKScriptIn(t, dir)
			cmd := exec.CommandContext(t.Context(), "bash", script)
			cmd.Env = []string{
				"PATH=" + bin + ":" + os.Getenv("PATH"), "HOME=" + dir, "TMPDIR=" + dir, "USERNAME=dev", "FAKE_XML=" + xmlPath,
				"COCOON_INSTALL_METHOD=archive", "PIN=" + tc.pin, "CHECKSUM_AMD64=", "CHECKSUM_ARM64=",
				"ANDROID_SDK_API_LEVEL=35", "ANDROID_SDK_BUILD_TOOLS=35.0.0", "ANDROID_SDK_EXTRA_PACKAGES=",
				"SDKMANAGER_EXIT=" + tc.exit, "WITH_ANDROID=" + tc.withAndroid,
			}
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			var exit *exec.ExitError
			require.ErrorAs(t, cmd.Run(), &exit, stderr.String())
			require.Equal(t, 1, exit.ExitCode(), stderr.String())
			_, got, _ := strings.Cut(stderr.String(), "ERROR: ")
			got = "ERROR: " + got
			if tc.want == arm64 {
				require.Equal(t, arm64, got)
				return
			}
			require.Contains(t, got, ids)
			require.NotContains(t, got, "bin/android")
		})
	}
}

// androidSDKFakeUnzipOK puts an sdkmanager in place that installs each package
// id as a directory, and the emulator along with a system image. Its emulator
// exits with $EMULATOR_EXIT.
const androidSDKFakeUnzipOK = `#!/bin/sh
for out; do :; done
bin="$out/cmdline-tools/bin"
mkdir -p "$bin"
cat >"$bin/sdkmanager" <<'EOF'
#!/bin/sh
root=${1#--sdk_root=}
shift
for id; do
  case "$id" in
    -*) continue ;;
    system-images*) mkdir -p "$root/emulator" ;;
  esac
  mkdir -p "$root/$(echo "$id" | tr ';' '/')"
done
[ -d "$root/emulator" ] || exit 0
cat >"$root/emulator/emulator" <<'EMU'
#!/bin/sh
echo "$*" >>"$EMULATOR_LOG"
: >"${ANDROID_TMP:?}/crash-db"
exit "$EMULATOR_EXIT"
EMU
chmod +x "$root/emulator/emulator"
EOF
chmod +x "$bin/sdkmanager"
`

// TestAndroidSDKEmulatorStarts pins that a build in which the emulator landed,
// asked for or not, installs its libraries and stops when it does not start,
// and that the check leaves no files behind. Where there is no apt-get, dnf
// installs them and the error names [dnf].
//
//nolint:paralleltest // stubtest.Write refuses parallel tests
func TestAndroidSDKEmulatorStarts(t *testing.T) {
	const (
		failed = "ERROR: android-sdk: the installed emulator does not start (its output is above)."
		apt    = "update\ninstall -y --no-install-recommends libdrm2 libexpat1 libnss3 libpng16-16" +
			" libpulse0 libsm6 libxext6 libxi6 libxkbfile1\n"
		dnf = "install -y --setopt=install_weak_deps=False --allowerasing expat libdrm libpng libSM" +
			" libXext libXi libxkbfile nspr nss nss-util pulseaudio-libs\n"
	)
	cases := []struct {
		name, extra, emulatorExit string
		wantExit                  int
		wantInstall, wantRun      string
		managers                  string
	}{
		{"starts", "emulator", "0", 0, apt, "-version\n", "apt-get"},
		{"starts-apt-with-dnf-installed", "emulator", "0", 0, apt, "-version\n", "apt-get dnf"},
		{"starts-dnf", "emulator", "0", 0, dnf, "-version\n", "dnf"},
		{"missing-library-dnf", "emulator", "127", 1, dnf, "-version\n", "dnf"},
		{"no-emulator-dnf", "", "127", 0, "", "", "dnf"},
		{"system-image-only", "system-images;android-30;aosp_atd;x86", "0", 0, apt, "-version\n", "apt-get"},
		{"missing-library", "emulator", "127", 1, apt, "-version\n", "apt-get"},
		{"no-emulator", "", "127", 0, "", "", "apt-get"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bin, dir, tmp := t.TempDir(), t.TempDir(), t.TempDir()
			emulatorLog, installLog := filepath.Join(dir, "emulator.log"), filepath.Join(dir, "install.log")
			require.NoError(t, os.WriteFile(emulatorLog, nil, 0o600))
			require.NoError(t, os.WriteFile(installLog, nil, 0o600))
			section := "[apt].packages"
			if tc.managers == "dnf" {
				section = "[dnf].packages"
			}
			stubs := map[string]string{
				"uname": fakeUname("amd64"),
				"curl":  "#!/bin/sh\nfor out; do :; done\n: >\"$out\"\n",
				"unzip": androidSDKFakeUnzipOK,
				"chown": "#!/bin/sh\nexit 0\n",
			}
			for m := range strings.FieldsSeq(tc.managers) {
				stubs[m] = "#!/bin/sh\necho \"$*\" >>\"$INSTALL_LOG\"\n"
			}
			stubtest.Write(t, bin, stubs)
			script := androidSDKScriptIn(t, dir)
			cmd := exec.CommandContext(t.Context(), "bash", script)
			cmd.Env = []string{
				"PATH=" + bin + ":" + pathWithoutPackageManagers(t), "HOME=" + dir, "TMPDIR=" + tmp, "USERNAME=dev",
				"COCOON_INSTALL_METHOD=archive", "PIN=14742923", "CHECKSUM_AMD64=", "CHECKSUM_ARM64=",
				"ANDROID_SDK_API_LEVEL=35", "ANDROID_SDK_BUILD_TOOLS=35.0.0", "ANDROID_SDK_EXTRA_PACKAGES=" + tc.extra,
				"INSTALL_LOG=" + installLog, "EMULATOR_LOG=" + emulatorLog, "EMULATOR_EXIT=" + tc.emulatorExit,
			}
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			err := cmd.Run()
			require.Equal(t, tc.wantExit, cmd.ProcessState.ExitCode(), "%v: %s", err, stderr.String())
			if tc.wantExit == 0 {
				require.NotContains(t, stderr.String(), "ERROR")
			} else {
				require.Contains(t, stderr.String(), failed)
				require.Contains(t, stderr.String(), "add the package that has it to "+section)
			}
			installed, err := os.ReadFile(installLog)
			require.NoError(t, err)
			require.Equal(t, tc.wantInstall, string(installed))
			ran, err := os.ReadFile(emulatorLog)
			require.NoError(t, err)
			require.Equal(t, tc.wantRun, string(ran))
			left, err := os.ReadDir(tmp)
			require.NoError(t, err)
			require.Empty(t, left)
		})
	}
}

// pathWithoutPackageManagers returns a dir with a link to every command on PATH
// but apt-get and dnf, so a script finds only the ones a test puts in front.
func pathWithoutPackageManagers(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, d := range filepath.SplitList(os.Getenv("PATH")) {
		entries, err := os.ReadDir(d)
		if err != nil {
			continue // PATH may name a dir that does not exist
		}
		for _, e := range entries {
			if e.Name() == "apt-get" || e.Name() == "dnf" {
				continue
			}
			if err := os.Symlink(filepath.Join(d, e.Name()), filepath.Join(dir, e.Name())); err != nil && !errors.Is(err, os.ErrExist) {
				t.Fatal(err)
			}
		}
	}
	return dir
}

// sdkListFetcher serves the SDK repository XML to cocoon lock; "" fails.
type sdkListFetcher struct {
	resolve.Fetcher

	xml string
}

func (f sdkListFetcher) Get(_ context.Context, url string) ([]byte, error) {
	if f.xml == "" || url != androidSDKRepoXML {
		return nil, resolve.ErrNotFound
	}
	return []byte(f.xml), nil
}

func (sdkListFetcher) Size(context.Context, string) (int64, error) { return 1, nil }

// TestAndroidSDKLatestFromRepoXML pins how latest is read from the repository
// XML: the stable cmdline-tools;latest package only, whatever the XML's line
// breaks or package order, and a resolve error (never a bare exit) otherwise.
// cocoon lock has to choose the same from the same XML.
//
//nolint:paralleltest // stubtest.Write refuses parallel tests
func TestAndroidSDKLatestFromRepoXML(t *testing.T) {
	stable := cmdlineToolsPkg("cmdline-tools;latest", "channel-0", "17093898")
	preview := cmdlineToolsPkg("cmdline-tools;latest", "channel-2", "99999999")
	stablePreview := strings.Replace(cmdlineToolsPkg("cmdline-tools;latest", "channel-0", "99999999"),
		"    <channelRef", "    <revision><major>25</major><minor>0</minor><preview>1</preview></revision>\n    <channelRef", 1)
	obsolete := strings.Replace(cmdlineToolsPkg("cmdline-tools;latest", "channel-0", "99999999"),
		"<remotePackage ", "<remotePackage obsolete=\"true\" ", 1)
	macFirst := strings.Replace(stable, "      <archive>", "      <archive><complete>"+
		"<url>commandlinetools-mac_arm64-99999999_latest.zip</url></complete></archive>\n      <archive>", 1)
	sdk, err := plugin.Load(filepath.Join(repoRoot(t), "internal", "plugin", "catalog", "android-sdk", "plugin.toml"))
	require.NoError(t, err)
	cases := []struct {
		name, xml, build string
	}{
		{name: "stable", xml: repoXML(stable), build: "17093898"},
		{name: "one-line", xml: strings.ReplaceAll(repoXML(preview, stable), "\n", ""), build: "17093898"},
		{name: "preview-first", xml: repoXML(preview, stable), build: "17093898"},
		{name: "after-other-versions", xml: repoXML(cmdlineToolsPkg("cmdline-tools;24.0", "channel-0", "17093898"), stable), build: "17093898"},
		{name: "preview-in-stable-channel", xml: repoXML(stablePreview, stable), build: "17093898"},
		{name: "obsolete", xml: repoXML(obsolete, stable), build: "17093898"},
		{name: "mac-archive-first", xml: repoXML(macFirst), build: "17093898"},
		{name: "first-of-two", xml: repoXML(stable, cmdlineToolsPkg("cmdline-tools;latest", "channel-0", "18000000")), build: "17093898"},
		{name: "preview-only", xml: repoXML(preview)},
		{name: "preview-in-stable-channel-only", xml: repoXML(stablePreview)},
		{name: "obsolete-only", xml: repoXML(obsolete)},
		{name: "no-latest", xml: repoXML()},
		{name: "fetch-fails"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			locked, err := resolve.New(sdkListFetcher{xml: tc.xml}).Resolve(t.Context(), resolve.Request{
				ID: "android-sdk", Source: sdk.Version.Source, IsLatest: true, Arches: plugin.AllArches(),
			})
			require.Equal(t, tc.build, locked.Version, "cocoon lock: %v", err)
			require.Equal(t, tc.build == "", err != nil, "cocoon lock: %v", err)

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
