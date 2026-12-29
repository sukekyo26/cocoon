package generate

import "github.com/sukekyo26/cocoon/internal/sudopass"

const (
	// SudoPasswordSecretName is the compose secret id; the container gets the
	// file mounted at /run/secrets/<name>, where the entrypoint, a static
	// file that spells the path out, reads it.
	SudoPasswordSecretName = "sudo_password"

	// SudoPasswordHostPath is the source of the secret. Like CertsHostPath it
	// fails when HOME is unset.
	SudoPasswordHostPath = HomeFilesHostPathPrefix + "/" + sudopass.RelPath
)
