package plugin

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"time"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/fsx"
	"github.com/sukekyo26/cocoon/internal/warn"
)

// errIsDirectory is the sentinel returned by [LayeredFS]'s synthetic root
// directory file when a caller mistakes it for a regular file.
var errIsDirectory = errors.New("is a directory")

// Plugin source layer names. Returned by [LayeredFS.Source].
const (
	SourceEmbedded = "embedded"
	SourceUser     = "user"
	SourceProject  = "project"
)

// LayeredFS overlays plugin catalogs in priority order:
//
//	project (<project>/.cocoon/plugins) > user (~/.cocoon/plugins) > embedded
//
// Same-id directories are not merged: the highest-priority layer wins
// completely. Absent layers are skipped (see [NewLayeredFS]). The receiver
// implements [fs.FS] and [fs.ReadDirFS] so it can be passed directly to
// [fs.WalkDir].
type LayeredFS struct {
	// layers is in priority order (highest first). Always ends with the
	// embedded catalog.
	layers []layeredEntry
	// sources maps a top-level plugin id to the layer name that owns it.
	sources map[string]string
	// notDirs holds the owned ids whose entry is not a plugin directory, and
	// why (fsx.Check).
	notDirs map[string]error
}

type layeredEntry struct {
	name string
	fsys fs.FS
	// dir is the layer's directory on disk; "" for the embedded catalog.
	dir string
}

// NewLayeredFS returns a LayeredFS overlaying project (highest) > user >
// embedded. userDir / projectDir may be empty, or name a path where nothing is
// and whose nearest existing parent is a directory; those layers are skipped.
// Any other layer path that is not a readable directory (a file, a broken
// link, a parent that is a file) is a *fsx.PathError.
//
// A layer owns each id whose entry is named like a plugin id
// (config.IsValidPluginID), whatever the entry is: one that is not a directory
// or a symlink resolving to one still hides lower layers, and loading it fails
// with [NotDirectoryError] instead of silently using a lower layer.
func NewLayeredFS(embedded fs.FS, userDir, projectDir string) (*LayeredFS, error) {
	var layers []layeredEntry
	for _, c := range []struct{ name, dir string }{
		{SourceProject, projectDir}, {SourceUser, userDir},
	} {
		dir, err := layerDirFS(c.dir)
		if err != nil {
			return nil, err
		}
		if dir != nil {
			layers = append(layers, layeredEntry{name: c.name, fsys: dir, dir: c.dir})
		}
	}
	layers = append(layers, layeredEntry{name: SourceEmbedded, fsys: embedded, dir: ""})

	sources := make(map[string]string)
	notDirs := make(map[string]error)
	for _, l := range layers {
		ents, err := fs.ReadDir(l.fsys, ".")
		if err != nil {
			if l.dir == "" {
				return nil, fmt.Errorf("read the embedded plugin catalog: %w", err)
			}
			return nil, fsx.Describe(fsx.Classify(l.dir, fsx.OpRead, err), layerDescription)
		}
		for _, e := range ents {
			id := e.Name()
			if _, claimed := sources[id]; claimed || !config.IsValidPluginID(id) {
				continue
			}
			sources[id] = l.name
			if err := entryNotDir(l, e); err != nil {
				notDirs[id] = err
			}
		}
	}
	return &LayeredFS{layers: layers, sources: sources, notDirs: notDirs}, nil
}

// Source returns the layer name that owns the top-level plugin id, or "" if
// the id is not present in any layer. Layer names are [SourceProject],
// [SourceUser], or [SourceEmbedded].
func (l *LayeredFS) Source(id string) string { return l.sources[id] }

// PluginDir returns the on-disk directory of the plugin id in the layer
// that owns it, or "" when the embedded catalog owns it (or no layer does).
func (l *LayeredFS) PluginDir(id string) string {
	src := l.sources[id]
	for _, e := range l.layers {
		if e.name == src && e.dir != "" {
			return filepath.Join(e.dir, id)
		}
	}
	return ""
}

// HiddenLayer returns the highest layer below the one that owns id whose
// <id>/plugin.toml the owner's directory hides, and that plugin's directory on
// disk ("" for the embedded catalog). name is "" when no lower layer has one.
func (l *LayeredFS) HiddenLayer(id string) (name, dir string) {
	below := false
	for _, e := range l.layers {
		if !below {
			below = e.name == l.sources[id]
			continue
		}
		if e.fsys == nil {
			continue
		}
		if _, err := fs.Stat(e.fsys, path.Join(id, "plugin.toml")); err == nil {
			if e.dir != "" {
				dir = filepath.Join(e.dir, id)
			}
			return e.name, dir
		}
	}
	return "", ""
}

// Sources returns a copy of the id-to-source map covering every plugin id
// visible through the layered view.
func (l *LayeredFS) Sources() map[string]string {
	out := make(map[string]string, len(l.sources))
	for k, v := range l.sources {
		out[k] = v
	}
	return out
}

// LogOverrides records one "plugin <id> overridden by <source>" note in sink
// for each id in ids, and no other, whose owner is a plugin directory that
// hides a plugin of the same id in a lower layer ([LayeredFS.HiddenLayer]); an
// id no lower layer has is new, not an override. Callers pass the enabled ids:
// a plugin the config file does not enable is not loaded, so overrides nothing.
// ids is left as it is. sink may be nil (no-op). Notes are recorded in stable
// id order.
func (l *LayeredFS) LogOverrides(sink *warn.Sink, ids []string) {
	for _, id := range slices.Sorted(slices.Values(ids)) {
		if _, notDir := l.notDirs[id]; notDir {
			continue
		}
		if hidden, _ := l.HiddenLayer(id); hidden != "" {
			sink.Info(warn.PluginOverridden, id, l.sources[id])
		}
	}
}

// Open implements [fs.FS]. For "." it returns a synthetic root directory
// that lists the union of top-level plugin ids (winner per id). For any
// nested path "<id>/..." it forwards to the layer that owns <id>.
func (l *LayeredFS) Open(name string) (fs.File, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
	}
	if name == "." {
		return l.openRoot(), nil
	}
	id := firstSegment(name)
	target := l.layerFor(id)
	if target == nil {
		return nil, fsx.NotExist("open", name)
	}
	if target.dir != "" {
		f, err := fsx.Open(filepath.Join(target.dir, filepath.FromSlash(name)))
		if err != nil {
			return nil, fsx.Describe(err, fileDescription)
		}
		return f, nil
	}
	f, err := target.fsys.Open(name)
	if err != nil {
		return nil, fmt.Errorf("layered open %s: %w", name, err)
	}
	return f, nil
}

// ReadDir implements [fs.ReadDirFS]. For "." it returns the union of
// top-level ids; nested names route to the layer that owns the id.
func (l *LayeredFS) ReadDir(name string) ([]fs.DirEntry, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: fs.ErrInvalid}
	}
	if name == "." {
		return l.readRoot()
	}
	id := firstSegment(name)
	target := l.layerFor(id)
	if target == nil {
		return nil, fsx.NotExist("readdir", name)
	}
	ents, err := fs.ReadDir(target.fsys, name)
	switch {
	case err == nil:
	case target.dir != "":
		return nil, fsx.Describe(fsx.Classify(filepath.Join(target.dir, filepath.FromSlash(name)), fsx.OpRead, err),
			dirDescription)
	default:
		return nil, fmt.Errorf("layered readdir %s: %w", name, err)
	}
	return ents, nil
}

func (l *LayeredFS) layerFor(id string) *layeredEntry {
	src := l.sources[id]
	if src == "" {
		return nil
	}
	for i := range l.layers {
		if l.layers[i].name == src {
			return &l.layers[i]
		}
	}
	return nil
}

func (l *LayeredFS) openRoot() fs.File {
	return &layeredRootFile{l: l, entries: nil, pos: 0}
}

func (l *LayeredFS) readRoot() ([]fs.DirEntry, error) {
	ids := slices.Sorted(maps.Keys(l.sources))
	out := make([]fs.DirEntry, 0, len(ids))
	for _, id := range ids {
		target := l.layerFor(id)
		info, err := fs.Stat(target.fsys, id)
		if err != nil {
			return nil, fmt.Errorf("layered: stat %s: %w", id, err)
		}
		out = append(out, fs.FileInfoToDirEntry(info))
	}
	return out, nil
}

// The ways a layer, a plugin directory and a file in it are described: the
// command that runs into them is not known here, so the fix ends with "run the
// command again".
var (
	layerDescription = fsx.Description{Role: fsx.RolePluginLayer, Entry: false, Command: "", NoRerun: false}
	dirDescription   = fsx.Description{Role: fsx.RolePluginDir, Entry: false, Command: "", NoRerun: false}
	fileDescription  = fsx.Description{Role: fsx.RolePluginFile, Entry: false, Command: "", NoRerun: false}
	// nestedFileDescription is fileDescription for a sentence that another
	// message wraps and follows with its own advice.
	nestedFileDescription = fsx.Description{Role: fsx.RolePluginFile, Entry: false, Command: "", NoRerun: true}
)

// entryNotDir returns why the on-disk entry e is not a plugin directory, or
// nil when it is one: a directory or a symlink that resolves to one, wherever
// the link points. The embedded catalog holds directories only.
func entryNotDir(l layeredEntry, e fs.DirEntry) error {
	if e.IsDir() || l.dir == "" {
		return nil
	}
	return fsx.Check(filepath.Join(l.dir, e.Name()), fsx.Target{
		Want: fsx.WantDir, There: fsx.ThereUse, Missing: fsx.MissingFail,
	})
}

// layerDirFS returns the layer at dir, or nil when the layer is absent: dir is
// "", or nothing is there and its nearest existing parent is a directory.
func layerDirFS(dir string) (fs.FS, error) {
	if dir == "" {
		return nil, nil //nolint:nilnil // no layer configured.
	}
	if err := fsx.Check(dir, fsx.Target{Want: fsx.WantDir, There: fsx.ThereRead, Missing: fsx.MissingSkip}); err != nil {
		return nil, fsx.Describe(err, layerDescription)
	}
	if _, err := os.Stat(dir); err != nil {
		return nil, nil //nolint:nilnil,nilerr // Check passed: nothing is there, so there is no layer.
	}
	// LIMIT: forbidigo does not see a file opened through os.DirFS, so every
	// read goes through LayeredFS.Open (fsx.Open); the DirFS serves Stat and
	// ReadDir only. Wrap it if a reader starts to use fs.ReadFile on it.
	return os.DirFS(dir), nil
}

func firstSegment(p string) string {
	for i := 0; i < len(p); i++ {
		if p[i] == '/' {
			return p[:i]
		}
	}
	return p
}

// layeredRootFile is the synthetic directory returned for ".".
type layeredRootFile struct {
	l       *LayeredFS
	entries []fs.DirEntry
	pos     int
}

func (*layeredRootFile) Stat() (fs.FileInfo, error) { return layeredRootInfo{}, nil }

func (*layeredRootFile) Read(_ []byte) (int, error) {
	return 0, &fs.PathError{Op: "read", Path: ".", Err: errIsDirectory}
}

func (*layeredRootFile) Close() error { return nil }

// ReadDir implements [fs.ReadDirFile]. n <= 0 returns every remaining entry
// (nil error); positive n returns up to n with [io.EOF] when no more remain.
func (r *layeredRootFile) ReadDir(n int) ([]fs.DirEntry, error) {
	if r.entries == nil {
		ents, err := r.l.readRoot()
		if err != nil {
			return nil, err
		}
		r.entries = ents
	}
	if n <= 0 {
		rest := r.entries[r.pos:]
		r.pos = len(r.entries)
		return rest, nil
	}
	if r.pos >= len(r.entries) {
		return nil, io.EOF
	}
	end := r.pos + n
	if end > len(r.entries) {
		end = len(r.entries)
	}
	out := r.entries[r.pos:end]
	r.pos = end
	return out, nil
}

// layeredRootInfo describes the synthetic "." directory. Name() returns "."
// because [fs.WalkDir] reports the root via Stat().Name(); Mode carries
// [fs.ModeDir] so callers see a directory.
type layeredRootInfo struct{}

func (layeredRootInfo) Name() string       { return "." }
func (layeredRootInfo) Size() int64        { return 0 }
func (layeredRootInfo) Mode() fs.FileMode  { return fs.ModeDir | 0o555 }
func (layeredRootInfo) ModTime() time.Time { return time.Time{} }
func (layeredRootInfo) IsDir() bool        { return true }
func (layeredRootInfo) Sys() any           { return nil }
