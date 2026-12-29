// Package sudopass owns the password of password sudo ([container.sudo] mode =
// "password"): what may be one, its hash, and the file on the host that holds
// the hash for every project of the user.
package sudopass

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/crypto/bcrypt"

	"github.com/sukekyo26/cocoon/internal/fsx"
)

// RelPath is the file under HOME.
const RelPath = ".cocoon/sudo-password"

// HashPattern is the whole content of a usable file, without its trailing
// newlines. manage.sh and docker-entrypoint.sh spell the same pattern out, so
// what one accepts the others do too.
const HashPattern = `^\$2[aby]\$[0-9]{2}\$[./A-Za-z0-9]{53}$`

// maxBytes is where bcrypt stops reading a password.
const maxBytes = 72

// cost is above bcrypt's default of 10: code in the container can read the hash
// and guess at it. sudo then takes about a quarter of a second.
const cost = 12

var rxHash = regexp.MustCompile(HashPattern)

// ErrNotHash is Check's error for a file that holds something else.
var ErrNotHash = errors.New("not a password hash")

// Path returns the password file of the user.
func Path() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home dir: %w", err)
	}
	return filepath.Join(home, filepath.FromSlash(RelPath)), nil
}

// Problem returns the message key saying why password cannot be one, "" when
// it can.
func Problem(password string) string {
	switch {
	case strings.TrimSpace(password) == "":
		return "sudo_password_err_empty"
	case strings.ContainsAny(password, "\r\n\x00"):
		return "sudo_password_err_multiline"
	case len(password) > maxBytes:
		return "sudo_password_err_too_long"
	}
	return ""
}

// Check fails where the file at path cannot be used: a *fsx.PathError when it
// is missing or cannot be read, ErrNotHash when it does not hold a hash.
func Check(path string) error {
	body, err := fsx.ReadFile(path)
	if err != nil {
		return err
	}
	if !rxHash.MatchString(strings.TrimRight(string(body), "\n")) {
		return ErrNotHash
	}
	return nil
}

// CheckWrite fails where Write could not put the file at path.
func CheckWrite(path string) error {
	return fsx.CheckWrite(path, fsx.Target{Want: fsx.WantFile, There: fsx.ThereReplace, Missing: fsx.MissingCreate})
}

// Write puts the hash of password at path, readable by the user alone. What was
// there stays until the new file is complete; a symlink is replaced, not
// followed, so the hash does not end up in a dotfiles repository.
func Write(path, password string) error {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), cost)
	if err != nil {
		return fmt.Errorf("hash the password: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fsx.Classify(path, fsx.OpCreate, err)
	}
	return fsx.AtomicWriteFile(path, append(hash, '\n'), 0o600)
}
