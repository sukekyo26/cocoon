package plugin_test

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/fsx"
	"github.com/sukekyo26/cocoon/internal/plugin"
	"github.com/sukekyo26/cocoon/internal/warn"
)

// makeEmbedded fakes the embedded catalog with two plugins.
func makeEmbedded() fs.FS {
	return fstest.MapFS{
		"alpha/plugin.toml": &fstest.MapFile{Data: []byte("# alpha embedded\n")},
		"alpha/install.sh":  &fstest.MapFile{Data: []byte("echo alpha-embedded\n"), Mode: 0o755},
		"bravo/plugin.toml": &fstest.MapFile{Data: []byte("# bravo embedded\n")},
		"bravo/install.sh":  &fstest.MapFile{Data: []byte("echo bravo-embedded\n"), Mode: 0o755},
	}
}

// writeUserOverlay writes a user override for `bravo` and a brand-new `delta`.
func writeUserOverlay(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, p := range []struct {
		rel  string
		body string
	}{
		{"bravo/plugin.toml", "# bravo from user\n"},
		{"bravo/install.sh", "echo bravo-user\n"},
		{"delta/plugin.toml", "# delta from user\n"},
		{"delta/install.sh", "echo delta-user\n"},
	} {
		full := filepath.Join(dir, p.rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(full, []byte(p.body), 0o644); err != nil { //nolint:gosec // fixture under t.TempDir
			t.Fatalf("write: %v", err)
		}
	}
	return dir
}

// writeProjectOverlay writes a project override for `alpha`.
func writeProjectOverlay(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	full := filepath.Join(dir, "alpha", "plugin.toml")
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(full, []byte("# alpha from project\n"), 0o644); err != nil { //nolint:gosec // fixture under t.TempDir
		t.Fatalf("write: %v", err)
	}
	return dir
}

func TestNewLayeredFS_PriorityOrder(t *testing.T) {
	t.Parallel()

	embedded := makeEmbedded()
	userDir := writeUserOverlay(t)
	projectDir := writeProjectOverlay(t)

	layered := newLayered(t, embedded, userDir, projectDir)

	want := map[string]string{
		"alpha": plugin.SourceProject, // project beats user (absent here) and embedded
		"bravo": plugin.SourceUser,    // user beats embedded
		"delta": plugin.SourceUser,    // user-only plugin
	}
	for id, src := range want {
		if got := layered.Source(id); got != src {
			t.Errorf("Source(%q) = %q, want %q", id, got, src)
		}
	}
}

// TestLayeredFS_PluginDir pins that PluginDir names the winning layer's
// directory on disk, and "" for the embedded catalog and unknown ids.
func TestLayeredFS_PluginDir(t *testing.T) {
	t.Parallel()
	userDir := writeUserOverlay(t)
	projectDir := writeProjectOverlay(t)
	layered := newLayered(t, makeEmbedded(), userDir, projectDir)
	want := map[string]string{
		"alpha": filepath.Join(projectDir, "alpha"),
		"bravo": filepath.Join(userDir, "bravo"),
		"delta": filepath.Join(userDir, "delta"),
		"nope":  "",
	}
	for id, dir := range want {
		if got := layered.PluginDir(id); got != dir {
			t.Errorf("PluginDir(%q) = %q, want %q", id, got, dir)
		}
	}
	if got := newLayered(t, makeEmbedded(), "", "").PluginDir("alpha"); got != "" {
		t.Errorf("PluginDir(embedded alpha) = %q, want \"\"", got)
	}
}

// TestLoadEnabledFromFS_LabelNamesLayerFile pins that a project plugin's
// validation error names its file on disk, the one its author must edit.
func TestLoadEnabledFromFS_LabelNamesLayerFile(t *testing.T) {
	t.Parallel()
	projectDir := t.TempDir()
	dir := filepath.Join(projectDir, "foo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := "[metadata]\nname = \"foo\"\ndescription = \"x\"\nurl = \"https://example.com\"\n" +
		"[install]\nrequires_root = false\n[install.env]\nPATH = \"/opt/foo/bin:$PATH\"\n"
	if err := os.WriteFile(filepath.Join(dir, "plugin.toml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	layered := newLayered(t, makeEmbedded(), "", projectDir)
	_, err := plugin.LoadEnabledFromFS(layered, []string{"foo"}, "", "")
	if err == nil || !strings.Contains(err.Error(), filepath.Join(dir, "plugin.toml")) {
		t.Fatalf("err = %v, want it to name %s", err, filepath.Join(dir, "plugin.toml"))
	}
}

// TestReadPluginTOML pins the label of each kind of source (the path under
// pathPrefix, the path in the layer that owns the id, or the path in src) and
// the error class: fs.ErrNotExist for a missing file, and an error naming the
// label for one that cannot be read (a *fsx.PathError for a file on disk).
func TestReadPluginTOML(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writePluginDir(t, dir, "good", map[string]string{"plugin.toml": "x = 1\n"})
	for _, d := range []string{"empty", filepath.Join("bad", "plugin.toml")} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	sources := []struct {
		name   string
		src    fs.FS
		prefix string
		root   string // what the label starts with
	}{
		{name: "prefix", src: os.DirFS(dir), prefix: "/plugins", root: "/plugins"},
		{name: "project layer", src: newLayered(t, makeEmbedded(), "", dir), root: dir},
		{name: "user layer", src: newLayered(t, makeEmbedded(), dir, ""), root: dir},
		{name: "embedded layer", src: newLayered(t, os.DirFS(dir), "", ""), root: ""},
		{name: "plain", src: os.DirFS(dir), root: ""},
	}
	for _, s := range sources {
		t.Run(s.name, func(t *testing.T) {
			t.Parallel()
			data, label, err := plugin.ReadPluginTOML(s.src, "good", s.prefix)
			if want := filepath.Join(s.root, "good", "plugin.toml"); err != nil || string(data) != "x = 1\n" || label != want {
				t.Errorf("good = %q, %q, %v; want the file, %q and no error", data, label, err, want)
			}
			if _, _, err = plugin.ReadPluginTOML(s.src, "empty", s.prefix); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("empty: err = %v, want fs.ErrNotExist", err)
			}
			_, label, err = plugin.ReadPluginTOML(s.src, "bad", s.prefix)
			if !fsx.Is(err, fsx.KindIsDir) || !strings.Contains(err.Error(), label) {
				t.Errorf("bad: err = %v, want a directory error naming %s", err, label)
			}
			var pe *fsx.PathError
			if onDisk := s.root != ""; errors.As(err, &pe) != onDisk || (onDisk && pe.Role != fsx.RolePluginFile) {
				t.Errorf("bad: err = %v (%T), want a *fsx.PathError for the plugin file: %v", err, err, onDisk)
			}
		})
	}
}

func TestNewLayeredFS_OnlyEmbeddedWhenOverlaysAbsent(t *testing.T) {
	t.Parallel()

	layered := newLayered(t, makeEmbedded(), "", "")
	for _, id := range []string{"alpha", "bravo"} {
		if got := layered.Source(id); got != plugin.SourceEmbedded {
			t.Errorf("Source(%q) = %q, want embedded", id, got)
		}
	}
}

func TestLayeredFS_OpenAndReadDirRouteToWinningLayer(t *testing.T) {
	t.Parallel()

	embedded := makeEmbedded()
	userDir := writeUserOverlay(t)
	layered := newLayered(t, embedded, userDir, "")

	// bravo/install.sh must come from the user overlay, not the embedded one.
	body, err := fs.ReadFile(layered, "bravo/install.sh")
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if !strings.Contains(string(body), "bravo-user") {
		t.Errorf("user overlay not honored: got %q", string(body))
	}

	// alpha/install.sh stays embedded since neither overlay covers it.
	body, err = fs.ReadFile(layered, "alpha/install.sh")
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if !strings.Contains(string(body), "alpha-embedded") {
		t.Errorf("embedded fallback failed: got %q", string(body))
	}

	// ReadDir(".") returns all visible top-level ids.
	ents, err := fs.ReadDir(layered, ".")
	if err != nil {
		t.Fatalf("ReadDir(.): %v", err)
	}
	got := make([]string, 0, len(ents))
	for _, e := range ents {
		got = append(got, e.Name())
	}
	sort.Strings(got)
	wantIDs := []string{"alpha", "bravo", "delta"}
	if strings.Join(got, ",") != strings.Join(wantIDs, ",") {
		t.Errorf("root ids: got %v, want %v", got, wantIDs)
	}
}

// methodOverlayTOML is reused by the 3-layer method-resolution tests
// below. It declares two methods so cross-layer scenarios can fail on a
// missing script even if one of them happens to exist somewhere.
const methodOverlayTOML = `[metadata]
name = "multi"
description = "two-method fixture"
url = "https://example.test/multi"
default = false

[install]
requires_root = false
default_method = "official"

[install.methods.official]
description = "Official installer"

[install.methods.binary]
description = "Direct binary"

[version]
version_capable = false
`

// TestLayeredFS_MethodScriptsResolveInWinningLayer pins the architectural
// guarantee the design plan calls "同 layer 完結": LayeredFS routes every
// file under a plugin id (plugin.toml AND install.<method>.sh) through the
// one layer that owns that id, so a multi-method plugin must ship its
// declarations and all method scripts together in the same layer.
//
// The two subtests cover both sides of the contract:
//
//   - same_layer_visible: all files in user overlay → all readable through
//     LayeredFS at that id.
//   - cross_layer_hidden: plugin.toml in project (the winner) but
//     install.<method>.sh only in user → method scripts NOT readable, even
//     though they physically exist somewhere; layerFor(id) selected project
//     and never looks at user for the same id.
func TestLayeredFS_MethodScriptsResolveInWinningLayer(t *testing.T) {
	t.Parallel()

	t.Run("same_layer_visible", func(t *testing.T) {
		t.Parallel()
		userDir := t.TempDir()
		writePluginDir(t, userDir, "multi", map[string]string{
			"plugin.toml":         methodOverlayTOML,
			"install.official.sh": "#!/bin/sh\necho official-user\n",
			"install.binary.sh":   "#!/bin/sh\necho binary-user\n",
		})
		// Embedded ships only an unrelated plugin so the LayeredFS root
		// is non-empty but never wins for "multi".
		embedded := fstest.MapFS{
			"alpha/plugin.toml": &fstest.MapFile{Data: []byte("# alpha embedded\n")},
			"alpha/install.sh":  &fstest.MapFile{Data: []byte("echo alpha\n"), Mode: 0o755},
		}
		layered := newLayered(t, embedded, userDir, "")

		if got := layered.Source("multi"); got != plugin.SourceUser {
			t.Fatalf("Source(multi) = %q, want user", got)
		}
		for _, rel := range []string{
			"multi/plugin.toml",
			"multi/install.official.sh",
			"multi/install.binary.sh",
		} {
			body, err := fs.ReadFile(layered, rel)
			if err != nil {
				t.Errorf("ReadFile(%q) = %v, want success", rel, err)
				continue
			}
			if len(body) == 0 {
				t.Errorf("ReadFile(%q) returned empty body", rel)
			}
		}

		// LoadEnabledFromFS — the path cocoon gen actually uses — must
		// succeed end-to-end: validateMethodScripts walks the SAME
		// LayeredFS, so all method scripts are visible at the winning
		// layer and the loader accepts the plugin.
		plugins, err := plugin.LoadEnabledFromFS(layered, []string{"multi"}, "", "")
		if err != nil {
			t.Fatalf("LoadEnabledFromFS: %v", err)
		}
		p, ok := plugins["multi"]
		if !ok {
			t.Fatalf("LoadEnabledFromFS returned no entry for multi: %v", plugins)
		}
		if len(p.Install.Methods) != 2 {
			t.Errorf("Methods = %v, want 2 declared", p.Install.Methods)
		}
	})

	t.Run("cross_layer_hidden", func(t *testing.T) {
		t.Parallel()
		// User overlay has the method scripts but NOT the plugin.toml.
		userDir := t.TempDir()
		writePluginDir(t, userDir, "multi", map[string]string{
			"install.official.sh": "#!/bin/sh\necho official-user\n",
			"install.binary.sh":   "#!/bin/sh\necho binary-user\n",
		})
		// Project overlay has plugin.toml only. layerFor("multi") will
		// pick project (highest priority) and never read from user, so
		// the method scripts effectively vanish at this id.
		projectDir := t.TempDir()
		writePluginDir(t, projectDir, "multi", map[string]string{
			"plugin.toml": methodOverlayTOML,
		})
		layered := newLayered(t, fstest.MapFS{}, userDir, projectDir)

		if got := layered.Source("multi"); got != plugin.SourceProject {
			t.Fatalf("Source(multi) = %q, want project", got)
		}
		// plugin.toml is reachable from project.
		if _, err := fs.ReadFile(layered, "multi/plugin.toml"); err != nil {
			t.Fatalf("ReadFile(plugin.toml): %v", err)
		}
		// Method scripts are invisible — even though user overlay has
		// them on disk, LayeredFS routes "multi/*" through project only.
		for _, rel := range []string{
			"multi/install.official.sh",
			"multi/install.binary.sh",
		} {
			if _, err := fs.ReadFile(layered, rel); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("ReadFile(%q) err = %v, want fs.ErrNotExist (cross-layer must NOT resolve)", rel, err)
			}
		}

		// End-to-end: LoadEnabledFromFS surfaces this as a method-script
		// validation failure, so cross-layer splits fail loud at load
		// time instead of silently shipping a half-installed plugin.
		// The validator aggregates multiple "does not exist" errors and
		// renders the trailing ones as "(and N more)", so the assertion
		// checks for the leading entry + the aggregation marker.
		_, err := plugin.LoadEnabledFromFS(layered, []string{"multi"}, "", "")
		if err == nil {
			t.Fatal("LoadEnabledFromFS unexpectedly succeeded for cross-layer split")
		}
		msg := err.Error()
		for _, want := range []string{"does not exist", "and 1 more"} {
			if !strings.Contains(msg, want) {
				t.Errorf("error %q missing substring %q", msg, want)
			}
		}
		// At least one of the two method script names must appear by
		// name; the validator picks one deterministically as the
		// "leader" and stuffs the other into "and N more".
		if !strings.Contains(msg, "install.official.sh") && !strings.Contains(msg, "install.binary.sh") {
			t.Errorf("error %q must name at least one of install.official.sh / install.binary.sh", msg)
		}
	})
}

// writePluginDir materialises one plugin directory under root with the
// given <relative-file>:<body> entries. Empty maps create the dir but no
// files (used to seed an id whose plugin.toml lives in *another* layer).
func writePluginDir(t *testing.T, root, id string, files map[string]string) {
	t.Helper()
	dir := filepath.Join(root, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	for rel, body := range files {
		full := filepath.Join(dir, rel)
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil { //nolint:gosec // testdata
			t.Fatalf("write %s: %v", full, err)
		}
	}
}

// makeThreePluginLayered builds a LayeredFS whose root has three top-level
// ids ("alpha", "bravo", "delta"), used by the synthetic-root tests below.
func makeThreePluginLayered(t *testing.T) *plugin.LayeredFS {
	t.Helper()
	embedded := makeEmbedded() // alpha, bravo
	userDir := writeUserOverlay(t)
	return newLayered(t, embedded, userDir, "") // adds delta
}

func TestLayeredFS_OpenRootReturnsSyntheticDir(t *testing.T) {
	t.Parallel()

	layered := makeThreePluginLayered(t)

	f, err := layered.Open(".")
	if err != nil {
		t.Fatalf("Open(.): %v", err)
	}
	t.Cleanup(func() { _ = f.Close() })

	info, err := f.Stat()
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if !info.IsDir() {
		t.Error("Stat().IsDir() = false, want true")
	}
	if info.Name() != "." {
		t.Errorf("Stat().Name() = %q, want %q", info.Name(), ".")
	}
	if info.Mode()&fs.ModeDir == 0 {
		t.Errorf("Stat().Mode() = %v, missing fs.ModeDir", info.Mode())
	}
	if info.Size() != 0 {
		t.Errorf("Stat().Size() = %d, want 0 for synthetic dir", info.Size())
	}
	if !info.ModTime().IsZero() {
		t.Errorf("Stat().ModTime() = %v, want zero", info.ModTime())
	}
	if info.Sys() != nil {
		t.Errorf("Stat().Sys() = %v, want nil", info.Sys())
	}

	// Open(".") must satisfy fs.ReadDirFile so callers like fs.WalkDir work.
	if _, ok := f.(fs.ReadDirFile); !ok {
		t.Errorf("Open(.) returned %T, does not implement fs.ReadDirFile", f)
	}
}

func TestLayeredFS_OpenRootReadIsDirectoryError(t *testing.T) {
	t.Parallel()

	layered := makeThreePluginLayered(t)
	f, err := layered.Open(".")
	if err != nil {
		t.Fatalf("Open(.): %v", err)
	}
	t.Cleanup(func() { _ = f.Close() })

	buf := make([]byte, 16)
	_, readErr := f.Read(buf)
	if readErr == nil {
		t.Fatal("Read on synthetic root returned nil err, want is-a-directory PathError")
	}
	var pe *fs.PathError
	if !errors.As(readErr, &pe) {
		t.Fatalf("Read err = %T (%v), want *fs.PathError", readErr, readErr)
	}
	if pe.Op != "read" || pe.Path != "." {
		t.Errorf("PathError = {Op:%q Path:%q}, want {read .}", pe.Op, pe.Path)
	}
	if !strings.Contains(pe.Err.Error(), "is a directory") {
		t.Errorf("PathError.Err = %v, want substring %q", pe.Err, "is a directory")
	}
}

func TestLayeredFS_RootReadDirPagination(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		ns       []int
		wantLens []int
		wantEOF  bool
	}{
		{name: "one_at_a_time", ns: []int{1, 1, 1, 1}, wantLens: []int{1, 1, 1, 0}, wantEOF: true},
		{name: "two_then_remainder", ns: []int{2, 2}, wantLens: []int{2, 1}, wantEOF: false},
		{name: "n_zero_returns_all", ns: []int{0}, wantLens: []int{3}, wantEOF: false},
		{name: "n_negative_returns_all", ns: []int{-1}, wantLens: []int{3}, wantEOF: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			layered := makeThreePluginLayered(t)
			f, err := layered.Open(".")
			if err != nil {
				t.Fatalf("Open(.): %v", err)
			}
			t.Cleanup(func() { _ = f.Close() })
			rd, ok := f.(fs.ReadDirFile)
			if !ok {
				t.Fatalf("Open(.) returned %T, want fs.ReadDirFile", f)
			}

			var lastErr error
			for i, n := range tc.ns {
				ents, err := rd.ReadDir(n)
				lastErr = err
				if len(ents) != tc.wantLens[i] {
					t.Errorf("ReadDir(%d)[step %d] len = %d, want %d", n, i, len(ents), tc.wantLens[i])
				}
			}
			if tc.wantEOF {
				if !errors.Is(lastErr, io.EOF) {
					t.Errorf("final ReadDir err = %v, want io.EOF", lastErr)
				}
			} else if lastErr != nil {
				t.Errorf("final ReadDir err = %v, want nil", lastErr)
			}
		})
	}
}

func TestLayeredFS_InvalidPathRejected(t *testing.T) {
	t.Parallel()

	layered := makeThreePluginLayered(t)

	cases := []struct {
		name string
		op   string
		path string
	}{
		{name: "open_parent_escape", op: "open", path: "../x"},
		{name: "open_double_slash", op: "open", path: "foo//bar"},
		{name: "open_absolute", op: "open", path: "/abs"},
		{name: "readdir_parent_escape", op: "readdir", path: "../x"},
		{name: "readdir_double_slash", op: "readdir", path: "foo//bar"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var err error
			switch tc.op {
			case "open":
				_, err = layered.Open(tc.path)
			case "readdir":
				_, err = layered.ReadDir(tc.path)
			}
			if err == nil {
				t.Fatalf("%s(%q) err = nil, want fs.ErrInvalid", tc.op, tc.path)
			}
			if !errors.Is(err, fs.ErrInvalid) {
				t.Errorf("%s(%q) err = %v, want errors.Is fs.ErrInvalid", tc.op, tc.path, err)
			}
		})
	}
}

func TestLayeredFS_ReadDirUnknownPluginID(t *testing.T) {
	t.Parallel()

	layered := makeThreePluginLayered(t)
	_, err := layered.ReadDir("ghost")
	if err == nil {
		t.Fatal("ReadDir(ghost) err = nil, want fs.ErrNotExist")
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("ReadDir(ghost) err = %v, want errors.Is fs.ErrNotExist", err)
	}
}

func TestLayeredFS_RootFileClose(t *testing.T) {
	t.Parallel()

	layered := makeThreePluginLayered(t)
	f, err := layered.Open(".")
	if err != nil {
		t.Fatalf("Open(.): %v", err)
	}
	if err := f.Close(); err != nil {
		t.Errorf("Close() = %v, want nil", err)
	}
}

func TestLogOverrides_OnlyOverriddenIDs(t *testing.T) {
	t.Parallel()

	embedded := makeEmbedded()
	userDir := writeUserOverlay(t)
	projectDir := writeProjectOverlay(t)
	layered := newLayered(t, embedded, userDir, projectDir)

	sink := warn.New()
	layered.LogOverrides(sink, []string{"delta", "bravo", "alpha"})

	got := make([]string, 0, len(sink.All()))
	for _, w := range sink.All() {
		if w.Level != warn.LevelInfo || w.Code != warn.PluginOverridden {
			t.Fatalf("unexpected diagnostic: %+v", w)
		}
		got = append(got, fmt.Sprintf("%v overridden by %v", w.Args[0], w.Args[1]))
	}
	// delta is only in the user layer: a new plugin, not an override.
	want := []string{
		"alpha overridden by project",
		"bravo overridden by user",
	}
	if !slices.Equal(got, want) {
		t.Errorf("LogOverrides = %v, want %v", got, want)
	}
}

// TestLogOverrides_OnlyGivenIDs pins that only the ids passed in are named, in
// id order, that one no layer has or no lower layer has is not, and that ids is
// left in the order it was passed (callers pass [plugins].enable, whose order is
// the install order).
func TestLogOverrides_OnlyGivenIDs(t *testing.T) {
	t.Parallel()
	// alpha: project over embedded; bravo: user over embedded; delta: user only.
	layered := newLayered(t, makeEmbedded(), writeUserOverlay(t), writeProjectOverlay(t))
	cases := []struct {
		name string
		ids  []string
		want []string
	}{
		{name: "nil", ids: nil, want: []string{}},
		{name: "empty", ids: []string{}, want: []string{}},
		{name: "one overridden id of two", ids: []string{"ghost", "delta", "bravo"}, want: []string{"bravo user"}},
		{name: "both, passed out of order", ids: []string{"bravo", "ghost", "alpha"}, want: []string{"alpha project", "bravo user"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			passed := slices.Clone(tc.ids)
			sink := warn.New()
			layered.LogOverrides(sink, passed)
			got := make([]string, 0, len(sink.All()))
			for _, w := range sink.All() {
				got = append(got, fmt.Sprintf("%v %v", w.Args[0], w.Args[1]))
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("LogOverrides = %v, want %v", got, tc.want)
			}
			if !slices.Equal(passed, tc.ids) {
				t.Errorf("ids = %v after LogOverrides, want %v as passed", passed, tc.ids)
			}
		})
	}
}

// TestLogOverrides_NeedsSameIDBelow pins that an id is named only when a lower
// layer has a plugin of that id (its plugin.toml), and then by the winning layer.
func TestLogOverrides_NeedsSameIDBelow(t *testing.T) {
	t.Parallel()
	const builtin, mine = "alpha", "mytool" // alpha is in makeEmbedded; mytool is not
	cases := []struct {
		name          string
		id            string
		project, user bool
		userNoTOML    bool // the user layer has <id>/ without plugin.toml
		want          []string
	}{
		{name: "embedded only", id: builtin, want: []string{}},
		{name: "project only", id: mine, project: true, want: []string{}},
		{name: "user only", id: mine, user: true, want: []string{}},
		{name: "project over embedded", id: builtin, project: true, want: []string{"alpha project"}},
		{name: "user over embedded", id: builtin, user: true, want: []string{"alpha user"}},
		{name: "project over user", id: mine, project: true, user: true, want: []string{"mytool project"}},
		{name: "project over user over embedded", id: builtin, project: true, user: true, want: []string{"alpha project"}},
		{name: "project over a user dir without plugin.toml", id: mine, project: true, userNoTOML: true, want: []string{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			projectDir, userDir := "", ""
			if tc.project {
				projectDir = t.TempDir()
				writePluginDir(t, projectDir, tc.id, map[string]string{"plugin.toml": "# project\n"})
			}
			if tc.user || tc.userNoTOML {
				userDir = t.TempDir()
				name := "plugin.toml"
				if tc.userNoTOML {
					name = "install.sh"
				}
				writePluginDir(t, userDir, tc.id, map[string]string{name: "# user\n"})
			}
			sink := warn.New()
			newLayered(t, makeEmbedded(), userDir, projectDir).LogOverrides(sink, []string{tc.id})
			got := make([]string, 0, len(sink.All()))
			for _, w := range sink.All() {
				got = append(got, fmt.Sprintf("%v %v", w.Args[0], w.Args[1]))
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("LogOverrides = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestLoadEnabledFromFS_LayerDirWithoutPluginTOML pins the message for each way
// an enabled id fails to resolve through the layers: a project or user
// directory without plugin.toml names the highest lower layer whose plugin it
// hides (user, then built-in), or only says plugin.toml is missing when no lower
// layer has one; an id no layer has is unknown. A plugin only the project or
// user layer has still loads.
func TestLoadEnabledFromFS_LayerDirWithoutPluginTOML(t *testing.T) {
	t.Parallel()
	const (
		hidesUser    = "err_field_plugins_enable_hides_user"
		hidesBuiltin = "err_field_plugins_enable_hides_builtin"
		noTOML       = "err_field_plugins_enable_no_plugin_toml"
	)
	cases := []struct {
		name      string
		id        string // alpha is built in, zulu is not
		project   string // "" none, "empty" dir without plugin.toml, "plugin" a loadable plugin
		user      string
		wantCode  string // "" = loads
		wantOwner string // layer of the directory the error names
		wantHides string // layer whose plugin directory the error names; "" when none
	}{
		{name: "project empty, user has it", id: "zulu", project: "empty", user: "plugin", wantCode: hidesUser, wantOwner: "project", wantHides: "user"},
		{name: "project empty, built-in has it", id: "alpha", project: "empty", wantCode: hidesBuiltin, wantOwner: "project"},
		{name: "project empty, user and built-in have it", id: "alpha", project: "empty", user: "plugin", wantCode: hidesUser, wantOwner: "project", wantHides: "user"},
		{name: "project empty, no lower layer has it", id: "zulu", project: "empty", wantCode: noTOML, wantOwner: "project"},
		{name: "project and user empty, built-in has it", id: "alpha", project: "empty", user: "empty", wantCode: hidesBuiltin, wantOwner: "project"},
		{name: "user empty, built-in has it", id: "alpha", user: "empty", wantCode: hidesBuiltin, wantOwner: "user"},
		{name: "user empty, no built-in", id: "zulu", user: "empty", wantCode: noTOML, wantOwner: "user"},
		{name: "no layer has it", id: "zulu", wantCode: "err_field_plugins_enable_unknown_plugin"},
		{name: "project-only plugin loads", id: "zulu", project: "plugin"},
		{name: "user-only plugin loads", id: "zulu", user: "plugin"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dirs := map[string]string{"project": t.TempDir(), "user": t.TempDir()}
			for layer, kind := range map[string]string{"project": tc.project, "user": tc.user} {
				switch kind {
				case "plugin":
					writeSamplePlugin(t, dirs[layer], tc.id)
				case "empty":
					if err := os.MkdirAll(filepath.Join(dirs[layer], tc.id), 0o755); err != nil {
						t.Fatal(err)
					}
				}
			}
			layered := newLayered(t, makeEmbedded(), dirs["user"], dirs["project"])
			out, err := plugin.LoadEnabledFromFS(layered, []string{tc.id}, "/work/cocoon.toml", "")
			if tc.wantCode == "" {
				if err != nil || out[tc.id] == nil {
					t.Fatalf("out = %v, err = %v, want %s loaded", out, err, tc.id)
				}
				return
			}
			var ve *config.ValidationError
			if !errors.As(err, &ve) || len(ve.Errors) != 1 {
				t.Fatalf("err = %v, want one *config.ValidationError", err)
			}
			want := []any{tc.id}
			if tc.wantOwner != "" {
				want = append(want, filepath.Join(dirs[tc.wantOwner], tc.id))
			}
			if tc.wantHides != "" {
				want = append(want, filepath.Join(dirs[tc.wantHides], tc.id))
			}
			if got := ve.Errors[0]; got.Code != tc.wantCode || !slices.Equal(got.Args, want) {
				t.Errorf("FieldError = %s %v, want %s %v", got.Code, got.Args, tc.wantCode, want)
			}
		})
	}
}

// TestNewLayeredFS_SymlinkedPluginDir pins that a project or user layer owns an
// id whose entry is a symlink resolving to a directory (even outside the layer,
// or through another link), and loads the plugin through it.
func TestNewLayeredFS_SymlinkedPluginDir(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		id    string // alpha is built in, zulu is not
		layer string // "project" or "user"
		make  func(t *testing.T, layerDir, outside, id string)
		want  string // owning layer; "" when no layer has it
	}{
		{name: "project link outside the layer hides built-in", id: "alpha", layer: "project", make: linkToPlugin, want: plugin.SourceProject},
		{name: "project link to a new id", id: "zulu", layer: "project", make: linkToPlugin, want: plugin.SourceProject},
		{name: "user link to a new id", id: "zulu", layer: "user", make: linkToPlugin, want: plugin.SourceUser},
		{name: "user link hides built-in", id: "alpha", layer: "user", make: linkToPlugin, want: plugin.SourceUser},
		{name: "link to a link to a directory", id: "zulu", layer: "project", make: linkToLinkToPlugin, want: plugin.SourceProject},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dirs := map[string]string{"project": t.TempDir(), "user": t.TempDir()}
			tc.make(t, dirs[tc.layer], t.TempDir(), tc.id)
			layered := newLayered(t, makeEmbedded(), dirs["user"], dirs["project"])
			if got := layered.Source(tc.id); got != tc.want {
				t.Fatalf("Source(%q) = %q, want %q", tc.id, got, tc.want)
			}
			if got, want := layered.PluginDir(tc.id), filepath.Join(dirs[tc.layer], tc.id); got != want {
				t.Errorf("PluginDir(%q) = %q, want %q", tc.id, got, want)
			}
			out, err := plugin.LoadEnabledFromFS(layered, []string{tc.id}, "/work/cocoon.toml", "")
			if err != nil || out[tc.id] == nil {
				t.Fatalf("LoadEnabledFromFS: out = %v, err = %v, want %s loaded through the link", out, err, tc.id)
			}
		})
	}
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

// linkToPlugin writes a loadable plugin outside the layer and links layerDir/<id> to it.
func linkToPlugin(t *testing.T, layerDir, outside, id string) {
	t.Helper()
	writeSamplePlugin(t, outside, id)
	symlink(t, filepath.Join(outside, id), filepath.Join(layerDir, id))
}

func linkToLinkToPlugin(t *testing.T, layerDir, outside, id string) {
	t.Helper()
	writeSamplePlugin(t, outside, id)
	symlink(t, filepath.Join(outside, id), filepath.Join(outside, "hop"))
	symlink(t, filepath.Join(outside, "hop"), filepath.Join(layerDir, id))
}

func regularFile(t *testing.T, layerDir, _, id string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(layerDir, id), []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func brokenLink(t *testing.T, layerDir, outside, id string) {
	t.Helper()
	symlink(t, filepath.Join(outside, "nowhere"), filepath.Join(layerDir, id))
}

func linkToFile(t *testing.T, layerDir, outside, id string) {
	t.Helper()
	regularFile(t, outside, "", "afile")
	symlink(t, filepath.Join(outside, "afile"), filepath.Join(layerDir, id))
}

func selfLink(t *testing.T, layerDir, _, id string) {
	t.Helper()
	symlink(t, id, filepath.Join(layerDir, id))
}

func newLayered(t *testing.T, embedded fs.FS, userDir, projectDir string) *plugin.LayeredFS {
	t.Helper()
	l, err := plugin.NewLayeredFS(embedded, userDir, projectDir)
	if err != nil {
		t.Fatalf("NewLayeredFS: %v", err)
	}
	return l
}
