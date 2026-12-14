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
	"sort"
	"syscall"
	"time"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/i18n"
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
	// notDirs holds the owned ids whose entry is not a plugin directory.
	notDirs map[string]notDirEntry
}

// notDirEntry is an owned id's entry that is not a directory. target is the
// link's target when the entry is a symlink; broken is set when that target
// cannot be opened.
type notDirEntry struct {
	target string
	broken bool
}

// ErrPluginLayer marks a project or user plugin layer directory that is there
// but is not a readable directory. errors.Is matches it through *LayerError.
var ErrPluginLayer = errors.New("plugin layer is not a readable directory")

// LayerError says which layer directory cannot be read and what to do. Code is
// an i18n catalog key rendered with Args.
type LayerError struct {
	Code string
	Args []any
}

func (e *LayerError) Error() string { return e.Localize(i18n.English()) }

func (*LayerError) Unwrap() error { return ErrPluginLayer }

// Localize renders the message in cat's language.
func (e *LayerError) Localize(cat *i18n.Catalog) string { return cat.Msg(e.Code, e.Args...) }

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
// link, a parent that is a file) is a *LayerError.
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
	notDirs := make(map[string]notDirEntry)
	for _, l := range layers {
		ents, err := fs.ReadDir(l.fsys, ".")
		if err != nil {
			if l.dir == "" {
				return nil, fmt.Errorf("read the embedded plugin catalog: %w", err)
			}
			return nil, &LayerError{Code: "err_plugin_layer_unreadable", Args: []any{l.dir, pathErrCause(err)}}
		}
		for _, e := range ents {
			id := e.Name()
			if _, claimed := sources[id]; claimed || !config.IsValidPluginID(id) {
				continue
			}
			sources[id] = l.name
			if nd, isNotDir := entryNotDir(l, e); isNotDir {
				notDirs[id] = nd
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
// for every id whose winning layer is not the embedded catalog and whose entry
// there is a plugin directory. sink may be
// nil (no-op). Notes are recorded in stable id order.
func (l *LayeredFS) LogOverrides(sink *warn.Sink) {
	overridden := make([]string, 0, len(l.sources))
	for id, src := range l.sources {
		if _, notDir := l.notDirs[id]; src == SourceEmbedded || notDir {
			continue
		}
		overridden = append(overridden, id)
	}
	sort.Strings(overridden)
	for _, id := range overridden {
		sink.Info(warn.PluginOverridden, id, l.sources[id])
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
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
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
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: fs.ErrNotExist}
	}
	ents, err := fs.ReadDir(target.fsys, name)
	if err != nil {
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

// entryNotDir reports whether e is not a plugin directory: a directory or a
// symlink that resolves to one, wherever the link points. fs.Stat through the
// layer's fs.FS follows the link.
func entryNotDir(l layeredEntry, e fs.DirEntry) (notDirEntry, bool) {
	if e.IsDir() {
		return notDirEntry{target: "", broken: false}, false
	}
	if e.Type()&fs.ModeSymlink == 0 {
		return notDirEntry{target: "", broken: false}, true
	}
	target, rerr := os.Readlink(filepath.Join(l.dir, e.Name()))
	if rerr != nil {
		target = rerr.Error()
	}
	info, err := fs.Stat(l.fsys, e.Name())
	if err != nil {
		return notDirEntry{target: target, broken: true}, true
	}
	if info.IsDir() {
		return notDirEntry{target: "", broken: false}, false
	}
	return notDirEntry{target: target, broken: false}, true
}

// layerDirFS returns the layer at dir, or nil when the layer is absent: dir is
// "", or nothing is there and its nearest existing parent is a directory.
func layerDirFS(dir string) (fs.FS, error) {
	if dir == "" {
		return nil, nil //nolint:nilnil // no layer configured.
	}
	if _, err := os.Lstat(dir); err != nil {
		if !isAbsent(err) {
			return nil, &LayerError{Code: "err_plugin_layer_unreadable", Args: []any{dir, pathErrCause(err)}}
		}
		return nil, absentLayer(dir)
	}
	if code, arg := checkDir(dir); code != "" {
		return nil, &LayerError{Code: "err_plugin_layer_" + code, Args: []any{dir, arg}}
	}
	return os.DirFS(dir), nil
}

// absentLayer checks the nearest existing parent of a layer dir where nothing
// is: a file or a broken link there would hide the layer without a word.
func absentLayer(dir string) error {
	for p := filepath.Dir(dir); ; p = filepath.Dir(p) {
		_, err := os.Lstat(p)
		if err != nil && isAbsent(err) {
			if p == filepath.Dir(p) {
				return nil
			}
			continue
		}
		if err != nil {
			return &LayerError{Code: "err_plugin_layer_unreadable", Args: []any{dir, pathErrCause(err)}}
		}
		if code, arg := checkDir(p); code != "" {
			return &LayerError{Code: "err_plugin_layer_parent_" + code, Args: []any{dir, arg, p}}
		}
		return nil
	}
}

// isAbsent reports a path where nothing is: it, or a parent, does not exist
// (ENOENT) or a parent is not a directory (ENOTDIR).
func isAbsent(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

// checkDir returns "" when p, which exists, is a directory or a link to one.
// Otherwise code is "not_dir", "broken_link" (arg: the link's target) or
// "unreadable" (arg: the stat error).
func checkDir(p string) (code string, arg any) {
	info, err := os.Stat(p)
	switch {
	case err == nil && info.IsDir():
		return "", nil
	case err == nil:
		return "not_dir", nil
	}
	if target, rerr := os.Readlink(p); rerr == nil {
		return "broken_link", target
	}
	return "unreadable", pathErrCause(err)
}

// pathErrCause drops the *fs.PathError wrapper: the message names the path
// itself, and os.DirFS reports it as ".".
func pathErrCause(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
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
