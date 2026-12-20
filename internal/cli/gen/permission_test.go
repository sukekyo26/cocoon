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

func homeFilePermissionEN(cfg string, i int, dir, p string) string {
	return cfg + ": home_files.files." + strconv.Itoa(i) + ": your user cannot write to or enter " + dir +
		" (permission denied), so `cocoon gen` cannot create " + p + ": let your user write to and enter " + dir +
		" (if root owns it, change its owner with `sudo chown`), or fix this entry"
}

func homeFilePermissionJA(cfg string, i int, dir, p string) string {
	return cfg + ": home_files.files." + strconv.Itoa(i) + ": " + dir +
		" の権限が足りない（あなたのユーザーに書き込みか中に入る権限が無い）ので、`cocoon gen` は " + p + " を作れません。" + dir +
		" にあなたのユーザーが書き込めて中に入れるようにする（root の持ち物なら `sudo chown` で持ち主を変える）か、この項を直してください"
}

func assertNoDevcontainer(t *testing.T, work string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(work, ".devcontainer")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf(".devcontainer exists after a failed gen: %v", err)
	}
}

// TestGen_HomeFilePermission pins that a [home_files] file gen cannot create
// for lack of permission stops gen before it writes .devcontainer/, naming the
// entry and the directory that refuses it: the nearest one in HOME that gen
// can see, or HOME as written when HOME is a symbolic link.
func TestGen_HomeFilePermission(t *testing.T) {
	const hosts = ".config/gh/hosts.yml"
	for _, tc := range []struct {
		name, files, entry, lang string
		index                    int
		homeLink                 bool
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
			name: "lstat below a directory it cannot enter", files: `".config/gh/hosts.yml"`, entry: hosts, lang: "en",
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
			want := homeFilePermissionEN(cfg, tc.index, tc.denied(home), filepath.Join(home, tc.entry))
			if tc.lang == "ja" {
				want = homeFilePermissionJA(cfg, tc.index, tc.denied(home), filepath.Join(home, tc.entry))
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

// TestGen_HostPermissionRawError pins that gen names no directory, and says
// to chown none, where the one it would name is not one to change: above HOME
// (HOME missing below a directory it cannot write, with or without a trailing
// slash), or a symbolic link on the way (its target may be anywhere). It
// keeps the raw error and still writes no .devcontainer/.
func TestGen_HostPermissionRawError(t *testing.T) {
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
			return home, "mkdir parent of " + filepath.Join(home, ".gitconfig") + ": mkdir " + home + ": permission denied"
		}},
		{"HOME missing, with a trailing slash", "\n[home_files]\nfiles = [\".gitconfig\"]\n", func(t *testing.T, root string) (string, string) {
			t.Helper()
			ro := filepath.Join(root, "ro")
			mustDo(t, os.Mkdir(ro, 0o755))
			chmodRestored(t, ro, 0o500)
			home := filepath.Join(ro, "home")
			return home + "/", "mkdir parent of " + filepath.Join(home, ".gitconfig") + ": mkdir " + home + ": permission denied"
		}},
		{"symbolic link on the way", hosts, func(t *testing.T, root string) (string, string) {
			t.Helper()
			home := filepath.Join(root, "home")
			ro := filepath.Join(root, "ro")
			mustDo(t, os.Mkdir(home, 0o755))
			mustDo(t, os.Mkdir(ro, 0o755))
			chmodRestored(t, ro, 0o500)
			mustDo(t, os.Symlink("../ro", filepath.Join(home, ".config")))
			gh := filepath.Join(home, ".config", "gh")
			return home, "mkdir parent of " + filepath.Join(gh, "hosts.yml") + ": mkdir " + gh + ": permission denied"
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
			if strings.Contains(err.Error(), "sudo chown") {
				t.Errorf("gen says to chown: %v", err)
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
	if want := "Your user cannot enter the directory " + locked + " (permission denied)."; !strings.HasPrefix(err.Error(), want) {
		t.Errorf("gen: err = %q, want it to start with %q", err.Error(), want)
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
			want := "your user cannot write to or enter " + denied + " (permission denied), so `cocoon gen` cannot create " + certs +
				", the directory [certificates] builds from: let your user write to and enter " + denied +
				" (if root owns it, change its owner with `sudo chown`), then run `cocoon gen`"
			if tc.lang == "ja" {
				want = denied + " の権限が足りない（あなたのユーザーに書き込みか中に入る権限が無い）ので、`cocoon gen` は [certificates] がビルドに使うディレクトリ " +
					certs + " を作れません。" + denied + " にあなたのユーザーが書き込めて中に入れるようにして（root の持ち物なら `sudo chown` で持ち主を変える）から `cocoon gen` を実行してください"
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
