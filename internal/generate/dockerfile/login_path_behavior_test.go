package dockerfile_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/generate/stubtest"
	"github.com/sukekyo26/cocoon/internal/warn"
)

const (
	loginPathRun    = "RUN <<'COCOON_PATH_BLOCK'\n"
	loginPathEnd    = "\nCOCOON_PATH_BLOCK\n"
	loginPathTarget = "f=/etc/profile.d/cocoon-path.sh"
	loginPathUID    = "command -p id -u"
	loginEnvTarget  = "cat >/etc/profile.d/cocoon-env.sh"
	loginEnvSaved   = "/run/cocoon/login-env.sh"
)

// loginPathScript returns the body of the RUN that writes
// /etc/profile.d/cocoon-path.sh, after checking it sits after every ENV PATH
// so the file records the image's final PATH.
func loginPathScript(t *testing.T, df string) string {
	t.Helper()
	start := strings.Index(df, loginPathRun)
	if start < 0 {
		t.Fatal("Dockerfile has no cocoon-path RUN")
	}
	if last := strings.LastIndex(df, "ENV PATH"); last > start {
		t.Fatal("an ENV PATH comes after the cocoon-path RUN")
	}
	body, _, ok := strings.Cut(df[start+len(loginPathRun):], loginPathEnd)
	if !ok {
		t.Fatal("cocoon-path RUN has no end marker")
	}
	return body + "\n"
}

//nolint:paralleltest // generateFixture loads the shared snapshot fixture
func TestGenerate_LoginPathRunAfterEveryEnvPath(t *testing.T) {
	for _, shell := range []string{"bash", "zsh", "fish"} {
		t.Run(shell, func(t *testing.T) {
			df := generateForDedup(t, shell, nil, warn.New())
			if !strings.Contains(df, "ENV PATH") {
				t.Fatal("fixture has no ENV PATH; the order check would prove nothing")
			}
			loginPathScript(t, df)
		})
	}
}

// writeLoginPathFile runs the generated RUN with the image PATH imagePath and
// the uid checks answering uid, writing the profile files under a temp dir.
// It returns cocoon-path.sh; cocoon-env.sh sits next to it and reads the
// saved environment from login-env.sh in the same dir.
func writeLoginPathFile(t *testing.T, script, imagePath, uid string) string {
	t.Helper()
	for s, want := range map[string]int{loginPathTarget: 1, loginPathUID: 2, loginEnvTarget: 1, loginEnvSaved: 2} {
		if n := strings.Count(script, s); n != want {
			t.Fatalf("%q appears %d times in the RUN, want %d; refusing to run it", s, n, want)
		}
	}
	dir := t.TempDir()
	f := filepath.Join(dir, "cocoon-path.sh")
	// The RUN needs sed and cat; a dir of links to them goes last on PATH
	// and is cut from the file again, leaving what the image had.
	tools := filepath.Join(dir, "tools")
	if err := os.Mkdir(tools, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"sed", "cat"} {
		p, err := exec.LookPath(name)
		if err != nil {
			t.Fatal(err)
		}
		body := "#!/bin/sh\n" + stubtest.Exec(p) + " \"$@\"\n"
		if err := os.WriteFile(filepath.Join(tools, name), []byte(body), 0o700); err != nil { //nolint:gosec // test stub must be executable
			t.Fatal(err)
		}
	}
	script = strings.Replace(script, loginPathTarget, "f='"+f+"'", 1)
	script = strings.ReplaceAll(script, loginPathUID, "echo "+uid)
	script = strings.Replace(script, loginEnvTarget, "cat >'"+filepath.Join(dir, "cocoon-env.sh")+"'", 1)
	script = strings.ReplaceAll(script, loginEnvSaved, filepath.Join(dir, "login-env.sh"))
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Fatal(err)
	}
	c := exec.CommandContext(t.Context(), sh, "-c", script)
	c.Env = []string{"PATH=" + imagePath + ":" + tools}
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("run: %v\n%s", err, out)
	}
	b, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	got := string(b)
	if n := strings.Count(got, ":"+tools+"'"); n != 1 {
		t.Fatalf("tools dir found %d times in the file, want 1:\n%s", n, got)
	}
	got = strings.Replace(got, ":"+tools+"'", "'", 1)
	if err = os.WriteFile(f, []byte(got), 0o600); err != nil { //nolint:gosec // f is under t.TempDir
		t.Fatal(err)
	}
	return f
}

// sourceLoginPath sources f the way a login shell does, with PATH set to
// incoming (unset when nil), and reports PATH and what else the file left.
func sourceLoginPath(t *testing.T, f string, incoming *string) string {
	t.Helper()
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Fatal(err)
	}
	// sh sets a default PATH when none is passed in, so unset it here.
	const probe = `old_ifs=$IFS
[ "$2" = set ] || unset PATH
. "$1"
printf 'PATH=%s\n' "${PATH-<unset>}"
[ "$IFS" = "$old_ifs" ] || echo 'IFS changed'
case $- in *f*) echo 'noglob left on' ;; esac
for v in cocoon_image_path add dir; do
  eval "[ -z \"\${$v+x}\" ]" || echo "$v leaked"
done
`
	c := exec.CommandContext(t.Context(), sh, "-c", probe, "sh", f, "unset")
	c.Env = []string{}
	if incoming != nil {
		c.Args[len(c.Args)-1] = "set"
		c.Env = []string{"PATH=" + *incoming}
	}
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("source: %v\n%s", err, out)
	}
	return string(out)
}

//nolint:paralleltest // generateFixture loads the shared snapshot fixture
func TestGenerate_LoginPathRestoresImagePath(t *testing.T) {
	script := loginPathScript(t, generateForDedup(t, "bash", nil, warn.New()))
	glob := t.TempDir()
	if err := os.WriteFile(filepath.Join(glob, "match"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	str := func(s string) *string { return &s }
	const (
		debianImage = "/home/dev/.local/bin:/home/dev/.bun/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
		debianReset = "/usr/local/bin:/usr/bin:/bin:/usr/local/games:/usr/games"
	)
	cases := []struct {
		name     string
		image    string
		uid      string
		incoming *string
		want     string
	}{
		{
			"debian-reset", debianImage, "1000", str(debianReset),
			"/home/dev/.local/bin:/home/dev/.bun/bin:/usr/local/sbin:/usr/sbin:/sbin:" + debianReset,
		},
		{"caller-path-kept", debianImage, "1000", str("/extra/bin:" + debianImage), "/extra/bin:" + debianImage},
		{"duplicate-in-image", "/a:/b:/a", "1000", str("/usr/bin"), "/a:/b:/usr/bin"},
		{"empty-elements", "/a::/b:", "1000", str("/usr/bin"), "/a:/b:/usr/bin"},
		{
			"space-quote-glob", "/opt/x y:/opt/it's:" + glob + "/*", "1000", str("/usr/bin"),
			"/opt/x y:/opt/it's:" + glob + "/*:/usr/bin",
		},
		{"root-untouched", debianImage, "0", str(debianReset), debianReset},
		{"empty-incoming", "/a:/b", "1000", str(""), "/a:/b"},
		{"unset-incoming", "/a:/b", "1000", nil, "/a:/b"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := writeLoginPathFile(t, script, tc.image, tc.uid)
			if got, want := sourceLoginPath(t, f, tc.incoming), "PATH="+tc.want+"\n"; got != want {
				t.Errorf("got:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}

// TestGenerate_LoginEnvLoader pins cocoon-env.sh: a user's login shell sets
// the environment the entrypoint saved, over a value it already has; root's
// does not, and a missing file is no error.
//
//nolint:paralleltest // generateFixture loads the shared snapshot fixture
func TestGenerate_LoginEnvLoader(t *testing.T) {
	script := loginPathScript(t, generateForDedup(t, "bash", nil, warn.New()))
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Fatal(err)
	}
	const saved = `export A='saved a'
export B='saved b'
`
	cases := []struct {
		name  string
		uid   string
		saved bool
		want  string
	}{
		{name: "user", uid: "1000", saved: true, want: "A=saved a\nB=saved b\n"},
		{name: "root", uid: "0", saved: true, want: "B=mine\n"},
		{name: "no-saved-file", uid: "1000", saved: false, want: "B=mine\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Dir(writeLoginPathFile(t, script, "/usr/bin:/bin", tc.uid))
			if tc.saved {
				if err := os.WriteFile(filepath.Join(dir, "login-env.sh"), []byte(saved), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			c := exec.CommandContext(t.Context(), sh, "-c", `. "$1" && exec env`, "sh", filepath.Join(dir, "cocoon-env.sh")) //nolint:gosec // sources the generated file under t.TempDir
			c.Env = []string{"PATH=/usr/bin:/bin", "B=mine"}
			out, err := c.CombinedOutput()
			if err != nil {
				t.Fatalf("source: %v\n%s", err, out)
			}
			var lines []string
			for line := range strings.Lines(string(out)) {
				if strings.HasPrefix(line, "A=") || strings.HasPrefix(line, "B=") {
					lines = append(lines, line)
				}
			}
			slices.Sort(lines)
			if got := strings.Join(lines, ""); got != tc.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, tc.want)
			}
		})
	}
}
