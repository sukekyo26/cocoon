package gencli_test

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
)

// setupPermissionGen writes toml as workspace.toml in the parent of home,
// with HOME set to home, without running gen first, and returns that
// directory.
func setupPermissionGen(t *testing.T, toml, home string) string {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root ignores permission bits")
	}
	work := filepath.Dir(home)
	t.Setenv("HOME", home)
	pinEnglish(t)
	t.Chdir(work)
	mustDo(t, os.WriteFile(filepath.Join(work, "workspace.toml"), []byte(toml), 0o600))
	return work
}

// chmodRestored sets p's mode and puts it back to 0755 when the test ends, so
// that t.TempDir can remove what is under p.
func chmodRestored(t *testing.T, p string, mode os.FileMode) {
	t.Helper()
	mustDo(t, os.Chmod(p, mode))
	t.Cleanup(func() {
		if err := os.Chmod(p, 0o755); err != nil {
			t.Error(err)
		}
	})
}

// homeFilePermissionEN is the error on [home_files] entry i of cfg when your
// user cannot write to dir (or enter it) on the way to p.
func homeFilePermissionEN(cfg string, i int, dir, p string, enter bool) string {
	head, fix := "Your user cannot write to "+dir, "Let your user write to it (`chmod u+w`; "
	if enter {
		head, fix = "Your user cannot enter the directory "+dir, "Let your user enter it (`chmod u+x`; "
	}
	return cfg + ": home_files.files." + strconv.Itoa(i) + ": " + head +
		" (permission denied). So cocoon cannot write the [home_files] file " + p + ". " +
		fix + "if root owns it, change its owner with `sudo chown`). Or change this entry. Then run `cocoon gen`."
}

func homeFilePermissionJA(cfg string, i int, dir, p string, enter bool) string {
	head, fix := "あなたのユーザーは "+dir+" に書けません", "あなたのユーザーが書けるようにしてください（`chmod u+w`。"
	if enter {
		head, fix = "あなたのユーザーはディレクトリ "+dir+" に入れません", "あなたのユーザーが入れるようにしてください（`chmod u+x`。"
	}
	return cfg + ": home_files.files." + strconv.Itoa(i) + ": " + head +
		"（permission denied）。そのため、cocoon はホームに共有するファイル（[home_files]） " + p + " を書けません。" +
		fix + "root の持ち物なら `sudo chown` で持ち主を変える）。または、この項を直してください。その後 `cocoon gen` を実行してください。"
}

func assertNoDevcontainer(t *testing.T, work string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(work, ".devcontainer")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf(".devcontainer exists after a failed gen: %v", err)
	}
}

// TestGen_HomeFilePermission pins that a [home_files] file gen cannot create
// for lack of permission stops gen before it writes .devcontainer/, naming the
// entry and the directory that refuses it: the nearest one that gen can see,
// or HOME as written when HOME is a symbolic link.
func TestGen_HomeFilePermission(t *testing.T) {
	const hosts = ".config/gh/hosts.yml"
	for _, tc := range []struct {
		name, files, entry, lang string
		index                    int
		homeLink, enter          bool
		setup                    func(t *testing.T, home string)
		denied                   func(home string) string
	}{
		{
			name: "mkdir below a directory it cannot write", files: `".config/gh/hosts.yml"`, entry: hosts, lang: "en",
			setup: func(t *testing.T, home string) {
				t.Helper()
				mustDo(t, os.Mkdir(filepath.Join(home, ".config"), 0o755))
				chmodRestored(t, filepath.Join(home, ".config"), 0o500)
			},
			denied: func(home string) string { return filepath.Join(home, ".config") },
		},
		{
			name: "create in a directory it cannot write", files: `".config/gh/hosts.yml"`, entry: hosts, lang: "en",
			setup: func(t *testing.T, home string) {
				t.Helper()
				mustDo(t, os.MkdirAll(filepath.Join(home, ".config", "gh"), 0o755))
				chmodRestored(t, filepath.Join(home, ".config", "gh"), 0o500)
			},
			denied: func(home string) string { return filepath.Join(home, ".config", "gh") },
		},
		{
			name: "lstat below a directory it cannot enter", files: `".config/gh/hosts.yml"`, entry: hosts, lang: "en", enter: true,
			setup: func(t *testing.T, home string) {
				t.Helper()
				mustDo(t, os.MkdirAll(filepath.Join(home, ".config", "gh"), 0o755))
				chmodRestored(t, filepath.Join(home, ".config"), 0o000)
			},
			denied: func(home string) string { return filepath.Join(home, ".config") },
		},
		{
			name: "create in HOME it cannot write", files: `".gitconfig"`, entry: ".gitconfig", lang: "en",
			setup:  func(t *testing.T, home string) { t.Helper(); chmodRestored(t, home, 0o500) },
			denied: func(home string) string { return home },
		},
		{
			name: "second entry", files: `".a", ".config/gh/hosts.yml"`, entry: hosts, lang: "en", index: 1,
			setup: func(t *testing.T, home string) {
				t.Helper()
				mustDo(t, os.Mkdir(filepath.Join(home, ".config"), 0o755))
				chmodRestored(t, filepath.Join(home, ".config"), 0o500)
			},
			denied: func(home string) string { return filepath.Join(home, ".config") },
		},
		{
			name: "HOME is a symbolic link", files: `".gitconfig"`, entry: ".gitconfig", lang: "en", homeLink: true,
			setup:  func(t *testing.T, home string) { t.Helper(); chmodRestored(t, home, 0o500) },
			denied: func(home string) string { return home },
		},
		{
			name: "in Japanese", files: `".config/gh/hosts.yml"`, entry: hosts, lang: "ja",
			setup: func(t *testing.T, home string) {
				t.Helper()
				mustDo(t, os.Mkdir(filepath.Join(home, ".config"), 0o755))
				chmodRestored(t, filepath.Join(home, ".config"), 0o500)
			},
			denied: func(home string) string { return filepath.Join(home, ".config") },
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := filepath.Join(t.TempDir(), "home")
			mustDo(t, os.Mkdir(home, 0o755))
			work := setupPermissionGen(t, minimalWorkspaceTOML+"\n[home_files]\nfiles = ["+tc.files+"]\n", home)
			tc.setup(t, home)
			if tc.homeLink {
				link := filepath.Join(work, "homelink")
				mustDo(t, os.Symlink("home", link))
				t.Setenv("HOME", link)
				home = link
			}
			_, _, err := runGenArgs(t)
			if !errors.Is(err, clihelpers.ErrFailure) {
				t.Fatalf("gen: err = %v, want ErrFailure", err)
			}
			cfg := filepath.Join(work, "workspace.toml")
			want := homeFilePermissionEN(cfg, tc.index, tc.denied(home), filepath.Join(home, tc.entry), tc.enter)
			if tc.lang == "ja" {
				want = homeFilePermissionJA(cfg, tc.index, tc.denied(home), filepath.Join(home, tc.entry), tc.enter)
			}
			got := err.Error()
			if tc.lang == "ja" {
				got = localizeJA(t, err)
			}
			if got != want {
				t.Errorf("gen: err =\n%s\nwant\n%s", got, want)
			}
			assertNoDevcontainer(t, work)
		})
	}
}

// TestGen_HostPermissionOutsideHome pins that gen names the directory that
// refuses a [home_files] file also above HOME (HOME missing below a directory
// it cannot write, with or without a trailing slash) and through a symbolic
// link on the way, and still writes no .devcontainer/.
func TestGen_HostPermissionOutsideHome(t *testing.T) {
	const hosts = "\n[home_files]\nfiles = [\".config/gh/hosts.yml\"]\n"
	for _, tc := range []struct {
		name, toml string
		// setup makes the host under root and returns HOME and the error.
		setup func(t *testing.T, root string) (home, want string)
	}{
		{"HOME missing", "\n[home_files]\nfiles = [\".gitconfig\"]\n", func(t *testing.T, root string) (string, string) {
			t.Helper()
			ro := filepath.Join(root, "ro")
			mustDo(t, os.Mkdir(ro, 0o755))
			chmodRestored(t, ro, 0o500)
			home := filepath.Join(ro, "home")
			return home, homeFilePermissionEN(filepath.Join(root, "workspace.toml"), 0, ro, filepath.Join(home, ".gitconfig"), false)
		}},
		{"HOME missing, with a trailing slash", "\n[home_files]\nfiles = [\".gitconfig\"]\n", func(t *testing.T, root string) (string, string) {
			t.Helper()
			ro := filepath.Join(root, "ro")
			mustDo(t, os.Mkdir(ro, 0o755))
			chmodRestored(t, ro, 0o500)
			home := filepath.Join(ro, "home")
			return home + "/", homeFilePermissionEN(filepath.Join(root, "workspace.toml"), 0, ro, filepath.Join(home, ".gitconfig"), false)
		}},
		{"symbolic link on the way", hosts, func(t *testing.T, root string) (string, string) {
			t.Helper()
			home := filepath.Join(root, "home")
			ro := filepath.Join(root, "ro")
			mustDo(t, os.Mkdir(home, 0o755))
			mustDo(t, os.Mkdir(ro, 0o755))
			chmodRestored(t, ro, 0o500)
			mustDo(t, os.Symlink("../ro", filepath.Join(home, ".config")))
			link := filepath.Join(home, ".config")
			return home, homeFilePermissionEN(filepath.Join(root, "workspace.toml"), 0, link, filepath.Join(link, "gh", "hosts.yml"), false)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			work := setupPermissionGen(t, minimalWorkspaceTOML+tc.toml, filepath.Join(root, "x"))
			home, want := tc.setup(t, root)
			t.Setenv("HOME", home)
			_, _, err := runGenArgs(t)
			if !errors.Is(err, clihelpers.ErrFailure) {
				t.Fatalf("gen: err = %v, want ErrFailure", err)
			}
			if err.Error() != want {
				t.Errorf("gen: err = %q, want %q", err, want)
			}
			assertNoDevcontainer(t, work)
		})
	}
}

// TestGen_CertsLinkNamesTheDirectoryBehindIt pins that gen names the directory
// your user cannot enter on the way to the target of a symbolic link
// ~/.cocoon/certs, and writes no .devcontainer/.
func TestGen_CertsLinkNamesTheDirectoryBehindIt(t *testing.T) {
	root := t.TempDir()
	work := setupPermissionGen(t, minimalWorkspaceTOML+"\n[certificates]\nenable = true\n", filepath.Join(root, "x"))
	home := filepath.Join(root, "home")
	locked := filepath.Join(root, "locked")
	mustDo(t, os.MkdirAll(filepath.Join(home, ".cocoon"), 0o755))
	mustDo(t, os.MkdirAll(filepath.Join(locked, "certs"), 0o755))
	chmodRestored(t, locked, 0o000)
	mustDo(t, os.Symlink("../../locked/certs", filepath.Join(home, ".cocoon", "certs")))
	t.Setenv("HOME", home)
	_, _, err := runGenArgs(t)
	if !errors.Is(err, clihelpers.ErrFailure) {
		t.Fatalf("gen: err = %v, want ErrFailure", err)
	}
	want := "Your user cannot enter the directory " + locked + " (permission denied). " +
		"So cocoon cannot read the certificates directory ([certificates]) " + filepath.Join(home, ".cocoon", "certs") + ". " +
		"Let your user enter it (`chmod u+x`; if root owns it, change its owner with `sudo chown`). Then run `cocoon gen`."
	if err.Error() != want {
		t.Errorf("gen: err = %q, want %q", err.Error(), want)
	}
	assertNoDevcontainer(t, work)
}

// TestGen_CertsDirPermission pins that ~/.cocoon/certs gen cannot make for
// lack of permission stops gen before it writes anything, naming the directory
// that refuses it.
//
//nolint:paralleltest // setupPermissionGen uses t.Setenv + t.Chdir
func TestGen_CertsDirPermission(t *testing.T) {
	for _, tc := range []struct {
		name, lang, under string
	}{
		{"HOME it cannot write", "en", ""},
		{"~/.cocoon it cannot write", "en", ".cocoon"},
		{"in Japanese", "ja", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := filepath.Join(t.TempDir(), "home")
			mustDo(t, os.Mkdir(home, 0o755))
			work := setupPermissionGen(t, minimalWorkspaceTOML+"\n[certificates]\nenable = true\n", home)
			denied := filepath.Join(home, tc.under)
			mustDo(t, os.MkdirAll(denied, 0o755))
			chmodRestored(t, denied, 0o500)
			_, _, err := runGenArgs(t)
			if !errors.Is(err, clihelpers.ErrFailure) {
				t.Fatalf("gen: err = %v, want ErrFailure", err)
			}
			certs := filepath.Join(home, ".cocoon", "certs")
			want := "Your user cannot write to " + denied + " (permission denied). " +
				"So cocoon cannot make the certificates directory ([certificates]) " + certs + ". " +
				"Let your user write to it (`chmod u+w`; if root owns it, change its owner with `sudo chown`). Then run `cocoon gen`."
			if tc.lang == "ja" {
				want = "あなたのユーザーは " + denied + " に書けません（permission denied）。そのため、cocoon は証明書のディレクトリ（[certificates]） " +
					certs + " を作れません。あなたのユーザーが書けるようにしてください（`chmod u+w`。root の持ち物なら `sudo chown` で持ち主を変える）。" +
					"その後 `cocoon gen` を実行してください。"
			}
			got := err.Error()
			if tc.lang == "ja" {
				got = localizeJA(t, err)
			}
			if got != want {
				t.Errorf("gen: err =\n%s\nwant\n%s", got, want)
			}
			assertNoDevcontainer(t, work)
		})
	}
}

// TestGen_KeepsExistingHomeFileInReadOnlyDirectory pins that gen does not ask
// to write to the directory of a [home_files] file that is already there: it
// leaves the file as it is.
//
//nolint:paralleltest // sets HOME and the working directory.
func TestGen_KeepsExistingHomeFileInReadOnlyDirectory(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	gh := filepath.Join(home, ".config", "gh")
	mustDo(t, os.MkdirAll(gh, 0o755))
	mustDo(t, os.WriteFile(filepath.Join(gh, "hosts.yml"), nil, 0o600))
	setupPermissionGen(t, minimalWorkspaceTOML+"\n[home_files]\nfiles = [\".config/gh/hosts.yml\"]\n", home)
	chmodRestored(t, gh, 0o555)
	if _, _, err := runGenArgs(t); err != nil {
		t.Fatalf("gen: %v", err)
	}
}

// TestGen_UnwritableOutputWritesNothing pins that an --output directory your
// user cannot write to stops gen before it makes any [home_files] file, and
// the fix names --output as another way.
//
//nolint:paralleltest // sets HOME and the working directory.
func TestGen_UnwritableOutputWritesNothing(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	mustDo(t, os.Mkdir(home, 0o755))
	work := setupPermissionGen(t, minimalWorkspaceTOML+"\n[home_files]\nfiles = [\".gitconfig\"]\n", home)
	out := filepath.Join(work, "out")
	mustDo(t, os.Mkdir(out, 0o755))
	chmodRestored(t, out, 0o555)
	_, _, err := runGenArgs(t, "--output", out)
	if !errors.Is(err, clihelpers.ErrFailure) {
		t.Fatalf("gen: err = %v, want ErrFailure", err)
	}
	if want := "Your user cannot write to " + out + " (permission denied)."; !strings.HasPrefix(err.Error(), want) ||
		!strings.Contains(err.Error(), "Or pass another path to --output.") {
		t.Errorf("gen: err = %v\nwant it to start with %q and name --output", err, want)
	}
	if _, err := os.Lstat(filepath.Join(home, ".gitconfig")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("~/.gitconfig was made before gen failed (lstat err = %v)", err)
	}
}
