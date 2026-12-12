package initcli

// pathFixEnvEntry is one `K = "V"` pair the auto-path-fix adds to
// [container.shell.env]. Slice order is preserved as the cocoon.toml
// emit order; shellrc.go sorts alphabetically at render time so runtime
// order is independent of this list.
type pathFixEnvEntry struct {
	Key   string
	Value string
}

// pathFixVolume is one `<name> = "<path>"` entry the auto-path-fix adds to
// the top-level [volumes] section so the env-targeted install destination
// survives `docker compose down && up --build`. Name follows
// plugin.DeriveVolumeName conventions (basename of Path with leading dot
// stripped) so image-path-fix and the equivalent catalog plugin emit the
// same compose volume key — swapping image⇄plugin yields a structurally
// equivalent compose snapshot.
type pathFixVolume struct {
	Name string
	Path string
}

// npmrcPrefixLine is the ~/.npmrc line that sends the container user's
// `npm install -g` to ~/.npm-global from every shell. The node image's fix
// seeds it through [[container.skel]]; the node plugin's install_user.sh
// writes the same line (a test keeps the two equal). npm expands ${HOME}
// when it reads the file, and root reads only its own ~/.npmrc.
const npmrcPrefixLine = "prefix=${HOME}/.npm-global"

// pathFixSkel is a file `cocoon init` writes into the workspace and seeds
// into the user's home through a [[container.skel]] entry. Source is
// relative to the workspace root (the build context), Target to the home.
type pathFixSkel struct {
	Source  string
	Target  string
	Content string
}

// imagePathFix describes the auto-injection cocoon offers for one language
// base image. Command is the user-facing example command (e.g. `npm install
// -g <pkg>`) that the entries make work without sudo; it is spliced into
// the prompt description and the cocoon.toml auto-comment so both
// surfaces explain the *why* in concrete terms. Volumes pairs with Entries
// to persist the install destinations across container rebuilds — the two
// are emitted together (same prompt answer / same flag) because env
// without volumes leaves rebuilds losing user installs, and volumes
// without env mounts a directory the runtime never writes to.
//
// Entries go to [container.shell.env] for the interactive shell, where the
// bin dir is prepended so a tool the user upgrades wins over the image's.
// ContainerEnvPath goes to [container.env] (a Dockerfile ENV) so
// non-interactive shells and docker exec find the same bin dir; it appends,
// so root's PATH keeps the system dirs first. Skel carries an install
// prefix that must reach the user's non-interactive shells but not root
// (npm's, in ~/.npmrc); nil for images whose prefix needs no file.
type imagePathFix struct {
	Entries          []pathFixEnvEntry
	ContainerEnvPath string
	Volumes          []pathFixVolume
	Skel             *pathFixSkel
	Command          string
}

// imagePathFixes lists every base image whose official Docker variant
// writes user installs to a root-owned directory (or to a directory that
// is not on PATH). Keys match config.SupportedImages exactly so the prompt
// gate can rely on map lookup. Images absent from this map (ubuntu,
// debian) do not surface the prompt or the auto-comment.
//
// For rust, CARGO_INSTALL_ROOT is preferred over overriding CARGO_HOME so
// rustup and `cargo build`'s registry cache stay on the image-default
// /usr/local/cargo while only `cargo install` writes under $HOME. The
// rust image keeps rustup state at /usr/local/rustup, so $HOME/.rustup is
// not used — only $HOME/.cargo needs a named volume.
//
// Python carries no Volumes: $HOME/.local/bin (the install target for
// `pip install --user`) lives under $HOME/.local, which cocoon already
// mounts unconditionally via the reserved `local:` named volume
// (internal/generate/compose/compose.go). Adding a redundant entry would
// collide with that reservation.
//
//nolint:gochecknoglobals // tabular configuration data, file-scoped by design.
var imagePathFixes = map[string]imagePathFix{
	"node": {
		Entries: []pathFixEnvEntry{
			{Key: "PATH", Value: "$HOME/.npm-global/bin:$PATH"},
		},
		ContainerEnvPath: "$PATH:/home/${USERNAME}/.npm-global/bin",
		Volumes: []pathFixVolume{
			{Name: "npm-global", Path: "/home/${USERNAME}/.npm-global"},
			{Name: "npm", Path: "/home/${USERNAME}/.npm"},
		},
		Skel: &pathFixSkel{
			Source:  ".cocoon/skel/npmrc",
			Target:  ".npmrc",
			Content: npmrcPrefixLine + "\n",
		},
		Command: "npm install -g <pkg>",
	},
	"python": {
		Entries: []pathFixEnvEntry{
			{Key: "PATH", Value: "$HOME/.local/bin:$PATH"},
		},
		ContainerEnvPath: "$PATH:/home/${USERNAME}/.local/bin",
		// Volumes intentionally nil: $HOME/.local is already covered by
		// the reserved `local:` named volume, so no extra entry is needed.
		Volumes: nil,
		Skel:    nil,
		Command: "pip install --user <pkg>",
	},
	"golang": {
		Entries: []pathFixEnvEntry{
			{Key: "PATH", Value: "$HOME/go/bin:$PATH"},
		},
		ContainerEnvPath: "$PATH:/home/${USERNAME}/go/bin",
		Volumes: []pathFixVolume{
			{Name: "go", Path: "/home/${USERNAME}/go"},
		},
		Skel:    nil,
		Command: "go install <pkg>@latest",
	},
	"rust": {
		Entries: []pathFixEnvEntry{
			{Key: "CARGO_INSTALL_ROOT", Value: "$HOME/.cargo"},
			{Key: "PATH", Value: "$HOME/.cargo/bin:$PATH"},
		},
		ContainerEnvPath: "$PATH:/home/${USERNAME}/.cargo/bin",
		Volumes: []pathFixVolume{
			{Name: "cargo", Path: "/home/${USERNAME}/.cargo"},
		},
		Skel:    nil,
		Command: "cargo install <pkg>",
	},
	"denoland/deno": {
		Entries: []pathFixEnvEntry{
			{Key: "PATH", Value: "$HOME/.deno/bin:$PATH"},
		},
		ContainerEnvPath: "$PATH:/home/${USERNAME}/.deno/bin",
		Volumes: []pathFixVolume{
			{Name: "deno", Path: "/home/${USERNAME}/.deno"},
		},
		Skel:    nil,
		Command: "deno install <script>",
	},
}

// imagePathFixApplies reports whether the prompt and auto-injection are
// relevant for the given base image. Returns false for any image not in
// imagePathFixes (ubuntu, debian, future additions) so callers can use it
// as a single gate.
func imagePathFixApplies(image string) bool {
	_, ok := imagePathFixes[image]
	return ok
}

// imagePathFixSkelFor returns the skel file the fix writes for the chosen
// image, or nil when the fix is off or writes none.
func imagePathFixSkelFor(image string, enabled bool) *pathFixSkel {
	if !enabled || !imagePathFixApplies(image) {
		return nil
	}
	return imagePathFixFor(image).Skel
}

// imagePathFixFor returns the entries and example command for image, or
// the zero value when the image has no fix. Callers must gate on
// imagePathFixApplies before treating the result as meaningful.
func imagePathFixFor(image string) imagePathFix {
	return imagePathFixes[image]
}
