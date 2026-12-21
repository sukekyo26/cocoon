package lockfile_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/fsx"
	"github.com/sukekyo26/cocoon/internal/i18n"
	"github.com/sukekyo26/cocoon/internal/lockfile"
)

const (
	hexA = "a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6c7d8e9f0a1b2"
	hexB = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"
)

func sampleLock() *lockfile.Lock {
	return &lockfile.Lock{
		LockVersion: lockfile.Version,
		InputsHash:  "deadbeef",
		Plugins: []lockfile.LockPlugin{
			// Intentionally unsorted to prove Save sorts by ID.
			{ID: "node", Requested: "latest", Version: "22.15.0", ChecksumAMD64: hexA, ChecksumARM64: hexA, ChecksumSourceHash: hexB},
			{ID: "go", Requested: "=1.23.4", Version: "1.23.4"},
			{ID: "android-sdk", Requested: "=14742923", Version: "14742923", Extra: map[string]string{"api_level": "35"}},
		},
	}
}

// TestSave_CanonicalSortedAndOmitEmpty pins that Save writes the canonical
// form: the header, plugins sorted by id (deterministic diffs), and omitted
// empty checksums.
func TestSave_CanonicalSortedAndOmitEmpty(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), config.DefaultLockFileName)
	require.NoError(t, lockfile.Save(path, sampleLock()))
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	s := string(got)
	require.True(t, strings.HasPrefix(s, "# cocoon.lock"), "missing header:\n%s", s)
	// Sorted by id: android-sdk < go < node.
	iAndroid := strings.Index(s, "id = 'android-sdk'")
	iGo := strings.Index(s, "id = 'go'")
	iNode := strings.Index(s, "id = 'node'")
	require.Positive(t, iAndroid)
	require.Less(t, iAndroid, iGo)
	require.Less(t, iGo, iNode)
	// go has no checksum (omitempty); node carries both.
	require.NotContains(t, s[iGo:iNode], "checksum_")
	require.Contains(t, s, "checksum_amd64 = '"+hexA+"'")
	require.Contains(t, s, "checksum_arm64 = '"+hexA+"'")
	require.Contains(t, s, "checksum_source_hash = '"+hexB+"'")
	require.Contains(t, s, "[plugins.extra]")
}

// TestSave_StableAcrossRuns pins byte-for-byte determinism (the whole
// reason cocoon.lock is committed and diffed).
func TestSave_StableAcrossRuns(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	pathA := filepath.Join(dir, "a.lock")
	pathB := filepath.Join(dir, "b.lock")
	require.NoError(t, lockfile.Save(pathA, sampleLock()))
	require.NoError(t, lockfile.Save(pathB, sampleLock()))
	a, err := os.ReadFile(pathA)
	require.NoError(t, err)
	b, err := os.ReadFile(pathB)
	require.NoError(t, err)
	require.Equal(t, string(a), string(b))
}

// TestSaveLoad_RoundTrip pins that Save → Load preserves the (sorted) lock.
func TestSaveLoad_RoundTrip(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), config.DefaultLockFileName)
	require.NoError(t, lockfile.Save(path, sampleLock()))

	got, err := lockfile.Load(path)
	require.NoError(t, err)
	require.Equal(t, lockfile.Version, got.LockVersion)
	require.Equal(t, "deadbeef", got.InputsHash)
	require.Len(t, got.Plugins, 3)
	require.Equal(t, "android-sdk", got.Plugins[0].ID) // sorted on Save
	node, ok := got.Find("node")
	require.True(t, ok)
	require.Equal(t, hexA, node.ChecksumAMD64)
	require.Equal(t, hexB, node.ChecksumSourceHash)
	require.Equal(t, map[string]string{"api_level": "35"}, got.Plugins[0].Extra)
}

func TestLoad_Errors(t *testing.T) {
	t.Parallel()
	t.Run("missing_is_not_exist", func(t *testing.T) {
		t.Parallel()
		_, err := lockfile.Load(filepath.Join(t.TempDir(), "absent.lock"))
		require.Error(t, err)
		require.True(t, fsx.Is(err, fsx.KindMissing), "want fsx.KindMissing, got %v", err)
		require.ErrorIs(t, err, fs.ErrNotExist)
	})
	// An unknown field is rejected at decode time (config.StrictUnmarshal),
	// before validate's sentinels come into play, so it surfaces as a
	// *config.ValidationError rather than a lockfile sentinel.
	t.Run("unknown_field", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), config.DefaultLockFileName)
		require.NoError(t, os.WriteFile(path, []byte("lock_version = 1\ninputs_hash = 'x'\nbogus = true\n"), 0o600))
		_, err := lockfile.Load(path)
		var verr *config.ValidationError
		require.ErrorAsf(t, err, &verr, "expected *config.ValidationError, got %T: %v", err, err)
		require.Contains(t, err.Error(), "unknown field")
	})
	cases := []struct {
		name, body, wantContains string
		wantIs                   error
	}{
		{
			name:         "unsupported_version",
			body:         "lock_version = 999\ninputs_hash = 'x'\n",
			wantContains: "unsupported lock_version",
			wantIs:       lockfile.ErrUnsupportedVersion,
		},
		{
			name:         "bad_checksum",
			body:         "lock_version = 1\ninputs_hash = 'x'\n\n[[plugins]]\nid = 'go'\nrequested = '=1.0'\nversion = '1.0'\nchecksum_amd64 = 'NOPE'\n",
			wantContains: "64 lowercase hex",
			wantIs:       lockfile.ErrBadChecksum,
		},
		{
			name:         "empty_version",
			body:         "lock_version = 1\ninputs_hash = 'x'\n\n[[plugins]]\nid = 'go'\nrequested = 'latest'\nversion = ''\n",
			wantContains: "empty version",
			wantIs:       lockfile.ErrEmptyVersion,
		},
		{
			name:         "missing_lock_version",
			body:         "inputs_hash = 'x'\n",
			wantContains: "missing lock_version",
			wantIs:       lockfile.ErrMissingVersion,
		},
		{
			name:         "duplicate_plugin_id",
			body:         "lock_version = 1\ninputs_hash = 'x'\n\n[[plugins]]\nid = 'go'\nrequested = '=1.0'\nversion = '1.0'\n\n[[plugins]]\nid = 'go'\nrequested = '=1.1'\nversion = '1.1'\n",
			wantContains: "duplicate plugin id",
			wantIs:       lockfile.ErrDuplicatePlugin,
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), config.DefaultLockFileName)
			require.NoError(t, os.WriteFile(path, []byte(tc.body), 0o600))
			_, err := lockfile.Load(path)
			require.ErrorIs(t, err, tc.wantIs)
			require.Contains(t, err.Error(), tc.wantContains)
		})
	}
}

// TestLoad_RejectsUnsafeVersion pins that Load rejects a hand-tampered lock
// whose version — or an extra value — carries a character that would break out
// of the generated Dockerfile's env pairs (PIN="..." and the per-plugin
// [install.extra_versions] vars). The enable-array pin and [plugins.options]
// extras are already bounded by the same guard, so this is the lock-side half.
func TestLoad_RejectsUnsafeVersion(t *testing.T) {
	t.Parallel()
	const head = "lock_version = 1\ninputs_hash = 'x'\n\n[[plugins]]\nid = 'go'\nrequested = 'latest'\n"
	cases := []struct{ name, body string }{
		// TOML basic string: \n decodes to a real newline (the PoC payload that
		// splits PIN="..." and injects standalone RUN instructions).
		{"newline_version", `version = "1.0\nRUN touch /tmp/pwned"`},
		// TOML literal string: the double quote is preserved verbatim and would
		// close PIN="..." early.
		{"double_quote_version", `version = '1.0" CHECKSUM_AMD64="x'`},
		// An extra value lands in the same env pairs as the version, so a
		// hand-tampered one must be rejected too (the version here is safe).
		{"newline_extra", "version = '1.0'\n[plugins.extra]\napi_level = \"35\\nRUN touch /tmp/pwned\""},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), config.DefaultLockFileName)
			require.NoError(t, os.WriteFile(path, []byte(head+tc.body+"\n"), 0o600))
			_, err := lockfile.Load(path)
			require.ErrorIs(t, err, lockfile.ErrUnsafeVersion)
		})
	}
}

// TestSave_RejectsUnsafeVersion pins that Save refuses to record a version or
// extra value resolved from a malicious upstream (the second injection vector)
// and never writes the file when it does. Covers every rune the sink treats as
// unsafe, plus an unsafe extra value.
func TestSave_RejectsUnsafeVersion(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		version string
		extra   map[string]string
	}{
		{name: "newline", version: "1.0\nRUN touch /tmp/pwned"},
		{name: "carriage_return", version: "1.0\rRUN touch /tmp/pwned"},
		{name: "double_quote", version: `1.0" CHECKSUM_AMD64="x`},
		{name: "backslash", version: `1.0\x`},
		{name: "dollar", version: "1.0$(touch /tmp/pwned)"},
		{name: "backtick", version: "1.0`touch /tmp/pwned`"},
		{name: "unsafe_extra", version: "1.0", extra: map[string]string{"api_level": "35\nRUN touch /tmp/pwned"}},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			l := &lockfile.Lock{
				LockVersion: lockfile.Version,
				InputsHash:  "x",
				Plugins: []lockfile.LockPlugin{
					{ID: "go", Requested: "latest", Version: tc.version, Extra: tc.extra},
				},
			}
			path := filepath.Join(t.TempDir(), config.DefaultLockFileName)
			err := lockfile.Save(path, l)
			require.ErrorIs(t, err, lockfile.ErrUnsafeVersion)
			_, statErr := os.Stat(path)
			require.Truef(t, os.IsNotExist(statErr), "Save must not write an invalid lock; stat err = %v", statErr)
		})
	}
}

// TestInvalidError_Localize pins that each reason Load refuses a lock for is
// rendered in the reader's language with the path kept, and still matches its
// sentinel.
func TestInvalidError_Localize(t *testing.T) {
	t.Parallel()
	const plugin = "lock_version = 1\n[[plugins]]\nid = 'go'\n"
	cases := []struct {
		name, body, en, ja string
		wantIs             error
	}{
		{"missing_version", "inputs_hash = 'x'\n", "missing lock_version", "lock_version がありません", lockfile.ErrMissingVersion},
		{
			"unsupported_version", "lock_version = 3\n", "unsupported lock_version: file is v3, this cocoon understands v2",
			"lock_version が v3 で、この cocoon が読めるのは v2 までです", lockfile.ErrUnsupportedVersion,
		},
		{
			"duplicate_plugin", plugin + "version = '1'\n[[plugins]]\nid = 'go'\nversion = '1'\n", `plugin "go": duplicate plugin id`,
			`プラグイン "go": id が重なっています`, lockfile.ErrDuplicatePlugin,
		},
		{"empty_version", plugin, `plugin "go": plugin entry has an empty version`, `プラグイン "go": version が空です`, lockfile.ErrEmptyVersion},
		{
			"unsafe_version", plugin + "version = '1$'\n", `plugin "go": version contains an unsafe character ('$')`,
			`プラグイン "go": version に使えない文字 '$' があります`, lockfile.ErrUnsafeVersion,
		},
		{
			"unsafe_extra", plugin + "version = '1'\n[plugins.extra]\nk = 'a$'\n", `plugin "go": extra "k" contains an unsafe character ('$')`,
			`プラグイン "go": extra の "k" に使えない文字 '$' があります`, lockfile.ErrUnsafeVersion,
		},
		{
			"bad_checksum", plugin + "version = '1'\nchecksum_arm64 = 'abc'\n", `plugin "go": checksum is not 64 lowercase hex chars`,
			`プラグイン "go": checksum が小文字の 16 進 64 文字ではありません`, lockfile.ErrBadChecksum,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), config.DefaultLockFileName)
			require.NoError(t, os.WriteFile(path, []byte(tc.body), 0o600))
			_, err := lockfile.Load(path)
			require.ErrorIs(t, err, tc.wantIs)
			require.Equal(t, path+": "+tc.en, err.Error())
			var loc i18n.Localizer
			require.ErrorAs(t, err, &loc)
			require.Equal(t, path+": "+tc.ja, loc.Localize(i18n.New(i18n.LangJA)))
		})
	}
}

// TestSave_InvalidErrorKeepsPathInJapanese pins that Save's refusal names the
// file in the reader's language too.
func TestSave_InvalidErrorKeepsPathInJapanese(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), config.DefaultLockFileName)
	err := lockfile.Save(path, &lockfile.Lock{
		LockVersion: lockfile.Version, InputsHash: "x", Plugins: []lockfile.LockPlugin{{ID: "go", Requested: "latest", Version: "1$"}},
	})
	var loc i18n.Localizer
	require.ErrorAs(t, err, &loc)
	require.Equal(t, path+`: プラグイン "go": version に使えない文字 '$' があります`, loc.Localize(i18n.New(i18n.LangJA)))
}

func TestComputeInputsHash(t *testing.T) {
	t.Parallel()
	base := map[string]string{"go": "=1.23.4", "node": "latest"}
	// Order-independent: a different map literal with the same pairs hashes equal.
	reordered := map[string]string{"node": "latest", "go": "=1.23.4"}
	require.Equal(t, lockfile.ComputeInputsHash(base), lockfile.ComputeInputsHash(reordered))
	// A changed spec changes the hash.
	changed := map[string]string{"go": "=1.24.0", "node": "latest"}
	require.NotEqual(t, lockfile.ComputeInputsHash(base), lockfile.ComputeInputsHash(changed))
	// An added plugin changes the hash.
	added := map[string]string{"go": "=1.23.4", "node": "latest", "uv": "latest"}
	require.NotEqual(t, lockfile.ComputeInputsHash(base), lockfile.ComputeInputsHash(added))
}

func TestFind_NilSafe(t *testing.T) {
	t.Parallel()
	var l *lockfile.Lock
	_, ok := l.Find("go")
	require.False(t, ok)
}

// TestPathFor pins the lock path resolution: with no [lockfile] section the
// basename defaults to config.DefaultLockFileName; with a configured name it
// wins. Both join to the workspace.toml directory.
func TestPathFor(t *testing.T) {
	t.Parallel()
	wsPath := filepath.Join("proj", "workspace.toml")
	require.Equal(t,
		filepath.Join("proj", config.DefaultLockFileName),
		lockfile.PathFor(wsPath, &config.Workspace{}))
	name := "custom.lock"
	require.Equal(t,
		filepath.Join("proj", "custom.lock"),
		lockfile.PathFor(wsPath, &config.Workspace{Lockfile: &config.LockFileSpec{Name: &name}}))
}

// TestSave_UnwritableDirectory pins that Save names the lock file and the
// directory your user cannot write to, and the command to run then.
func TestSave_UnwritableDirectory(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root writes to any directory")
	}
	dir := t.TempDir()
	require.NoError(t, os.Chmod(dir, 0o555))
	t.Cleanup(func() { require.NoError(t, os.Chmod(dir, 0o755)) })
	path := filepath.Join(dir, "cocoon.lock")
	err := lockfile.Save(path, sampleLock())
	var pe *fsx.PathError
	require.ErrorAs(t, err, &pe)
	require.Equal(t, fsx.KindUnwritable, pe.Kind)
	require.Equal(t, fsx.RoleLock, pe.Role)
	require.Equal(t, path, pe.Path)
	require.Contains(t, err.Error(), "So cocoon cannot write the lock file "+path+".")
	require.True(t, strings.HasSuffix(err.Error(), "Then run `cocoon lock`."), err.Error())
}
