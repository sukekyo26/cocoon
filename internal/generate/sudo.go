package generate

// Password-sudo constants shared by the compose generator, the gen
// missing-secret warning and cocoon init. The entrypoint and manage.sh, which
// are static files, spell the same values out.

const (
	// SudoPasswordSecretName is the compose secret id; the container gets the
	// file mounted at /run/secrets/<name>, where the entrypoint reads it.
	SudoPasswordSecretName = "sudo_password"

	// SudoPasswordSecretFile is the compose secret source file, resolved
	// relative to the compose project directory (.devcontainer/). It is
	// gitignored and never committed.
	//nolint:gosec // G101: a gitignored filename, not a hardcoded credential.
	SudoPasswordSecretFile = ".env.local"

	// SudoPasswordEnvKey is the key the entrypoint parses out of the secret
	// file (an env-file): the line `SUDO_PASSWORD=<value>` supplies the
	// container user's sudo password.
	SudoPasswordEnvKey = "SUDO_PASSWORD"
)

// SudoPasswordGitignoreComment documents the SudoPasswordSecretFile ignore line
// that `cocoon gen` and `cocoon init` upsert into .devcontainer/.gitignore (via
// fsx.EnsureGitignoreEntry). Only the secret file is ignored — the generated
// .env is committable and intentionally not ignored. The upsert preserves any
// existing user rules rather than overwriting the file.
//
//nolint:gosec // G101: a .gitignore comment string, not a hardcoded credential.
const SudoPasswordGitignoreComment = "# cocoon: local sudo password secret — never commit"
