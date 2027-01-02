package compose

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/fsx"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/generate/dockerfile"
	"github.com/sukekyo26/cocoon/internal/plugin"
	"github.com/sukekyo26/cocoon/internal/warn"
)

// CheckMounts refuses the mount places the config alone decides: the place
// rules of checkPlaces (a [volumes] value inside a volume of cocoon's
// (~/.local, ~/.cocoon) or of an enabled plugin, or at a reserved place; any
// mount inside ~/.image-sync, where the image keeps its snapshots; a volume or
// the workspace at a file of the image, the shell's rc file or a file
// /etc/skel gives every home, as a directory cannot sit on a file), two mounts
// with one target (checkMountOverlaps), a mount inside a file, a [home_files]
// entry, the Docker socket or a file of the image (checkUnderFiles), a
// [home_files] entry inside ~/.cocoon in any letter case, and two that meet
// only in other letter case (checkHomeFileCase), and a [[container.skel]]
// target at or below a bind mount (checkSkelHidden).
// A [volumes] value at a plugin volume is left to the volume merge, whose
// errors (a plugin volume at a reserved place, two volumes with one key or
// Docker name; planVolumes) it returns too. exceptions lists where a rule does
// not apply. Every command that loads a workspace calls it (cli/generate
// LoadContext), so they stop on the same values.
func CheckMounts(ctx *generate.WorkspaceContext) error {
	home := "/home/" + ctx.Username()
	pluginVols := plugin.GetVolumes(ctx.EnabledPlugins(), ctx.Plugins)
	entries := collectMounts(ctx, pluginVols)
	files := imageFiles(ctx)
	errs := checkPlaces(ctx, entries, files, home)
	errs = append(errs, checkMountOverlaps(entries)...)
	errs = append(errs, checkUnderFiles(ctx, entries, files, home)...)
	errs = append(errs, checkHomeFileCase(entries, home)...)
	errs = append(errs, checkSkelHidden(ctx, entries, home)...)
	errs = append(errs, checkSkelPlaces(ctx, files, home)...)
	// Generate warns about merged volumes; a nil sink keeps gen from warning twice.
	_, volErrs := planVolumes(ctx, pluginVols, entries, nil)
	errs = append(errs, volErrs...)
	if len(errs) > 0 {
		return &config.ValidationError{Path: ctx.ConfigPath, Errors: errs}
	}
	return nil
}

// innermostHolder returns the deepest mount v is strictly inside, other
// [volumes] entries left out, or nil. It decides whether v is inside a volume:
// a bind there (the workspace, [[mounts]], [home_files]) carries v. A
// [[mounts]] entry at a plugin volume's path replaces that volume, so at one
// depth the bind wins.
func innermostHolder(v mountEntry, entries []mountEntry) *mountEntry {
	var holder *mountEntry
	for i, e := range entries {
		if e.kind == kindVolume || e.kind == kindDockerSocket || v.target == e.target || !under(v.target, e.target) {
			continue
		}
		if holder == nil || len(e.target) > len(holder.target) ||
			len(e.target) == len(holder.target) && e.hidesImageFiles() {
			holder = &entries[i]
		}
	}
	return holder
}

// checkMountOverlaps applies the one-source-per-place rule to mounts with the
// same target: an error naming both entries, except that volume-only overlaps
// are left to the volume merge and a [[mounts]] entry replaces a plugin volume
// (replacedPluginVolumes).
func checkMountOverlaps(entries []mountEntry) []config.FieldError {
	var errs []config.FieldError
	seen := map[string]struct{}{}
	add := func(e config.FieldError) {
		k := e.Code + "\x00" + strings.Join(e.Loc, ".")
		if _, dup := seen[k]; !dup {
			seen[k] = struct{}{}
			errs = append(errs, e)
		}
	}
	for j, b := range entries {
		for _, a := range entries[:j] {
			if a.target != b.target || (a.isVolumeLike() && b.isVolumeLike()) {
				continue
			}
			if e := overlapError(a, b); e != nil {
				add(*e)
			}
		}
	}
	return errs
}

// checkHomeFileCase refuses a [home_files] entry inside ~/.cocoon: gen
// touches the entry on the host, where ~/.cocoon holds cocoon's own files (the
// user plugins, the [certificates] dir, a config file the discovery reads).
// ~/.cocoon itself is a reserved place (checkMountOverlaps). An entry whose
// first segment is .cocoon in other letter case is refused too, on every host:
// where the file system ignores case (the macOS default) it is ~/.cocoon. So
// are two entries that are one file there, or one inside the other
// (homeFileCaseErrors). The paths are compared as written, so an entry
// reaching ~/.cocoon through a host symlink is left to gen's host checks.
func checkHomeFileCase(entries []mountEntry, home string) []config.FieldError {
	dir := home + "/.cocoon"
	var errs []config.FieldError
	var files []mountEntry // the entries outside ~/.cocoon in any letter case
	for _, e := range entries {
		if e.kind != kindHomeFile || e.target == dir {
			continue
		}
		place := "~" + strings.TrimPrefix(e.target, home)
		first, _, _ := strings.Cut(strings.TrimPrefix(e.target, home+"/"), "/")
		switch {
		case under(e.target, dir):
			errs = append(errs, *fieldError(e.loc, "err_mount_home_file_in_cocoon_dir", place))
		case strings.EqualFold(first, ".cocoon"):
			errs = append(errs, *fieldError(e.loc, "err_mount_home_file_in_cocoon_dir_case", place))
		default:
			files = append(files, e)
		}
	}
	for k, e := range files {
		errs = append(errs, homeFileCaseErrors(e, files[:k], files)...)
	}
	return errs
}

// homeFileCaseErrors refuses [home_files] entry e where its path meets another
// entry's only with the letter case folded: the same path as an earlier entry
// (err_mount_home_file_case_same) or a path under any entry
// (err_mount_home_file_case_under), each naming the first such entry. A path
// under another as written is checkUnderFiles', and the same one as written
// the config's duplicate.
func homeFileCaseErrors(e mountEntry, earlier, all []mountEntry) []config.FieldError {
	var errs []config.FieldError
	for _, o := range earlier {
		if o.target != e.target && strings.EqualFold(o.target, e.target) {
			errs = append(errs, *fieldError(e.loc, "err_mount_home_file_case_same", e.target, o.key(), o.target))
			break
		}
	}
	for _, o := range all {
		folded := strings.ToLower(e.target)
		if folded != strings.ToLower(o.target) && under(folded, strings.ToLower(o.target)) && !under(e.target, o.target) {
			errs = append(errs, *fieldError(e.loc, "err_mount_home_file_case_under", e.target, o.key(), o.target))
			break
		}
	}
	return errs
}

// replacedPluginVolumes returns the targets of the plugin volumes a [[mounts]]
// entry at the same path replaces.
func replacedPluginVolumes(entries []mountEntry) map[string]struct{} {
	out := map[string]struct{}{}
	for _, pv := range entries {
		if pv.kind != kindPluginVolume {
			continue
		}
		for _, m := range entries {
			if m.kind == kindMount && m.target == pv.target {
				out[pv.target] = struct{}{}
			}
		}
	}
	return out
}

// overlapError judges one pair of mounts with the same target; a is the one
// emitted first. It returns nil when the pair is allowed (a [[mounts]] entry
// replacing a plugin volume).
func overlapError(a, b mountEntry) *config.FieldError {
	pv, other := a, b
	if b.kind == kindPluginVolume {
		pv, other = b, a
	}
	if pv.kind == kindPluginVolume {
		switch other.kind {
		case kindMount:
			return nil
		case kindHomeFile:
			return fieldError(other.loc, "err_mount_home_file_plugin_volume", other.target, pv.plugin)
		case kindWorkspace:
			return fieldError(other.loc, "err_mount_workspace_plugin_volume", other.target, pv.plugin)
		case kindReserved, kindDockerSocket, kindPluginVolume, kindVolume,
			kindRC, kindSkelDefault, kindSkelTarget, kindSkelFile:
		}
	}
	if a.kind == kindReserved {
		return fieldError(b.loc, "err_mount_reserved", b.target)
	}
	if b.kind == kindReserved {
		return fieldError(a.loc, "err_mount_reserved", a.target)
	}
	return fieldError(b.loc, "err_mount_same_target", b.target, a.key())
}

func fieldError(loc []string, code string, args ...any) *config.FieldError {
	return &config.FieldError{Loc: loc, Code: code, Args: args}
}

// checkImageFiles finds image files a mount cannot sit on, by what the skel
// sources in the build context hold: a bind below a skel directory is an error
// when the source holds that path, a mount inside a file the source puts and a
// volume at one are errors, and the shell's rc file at or below a bind is a
// warning. A skel file in a named volume that is not refreshed from the image
// is a warning (checkSkelVolume). Each entry first has its source checked
// (checkSkelSource), and one the build could not copy is that entry's error.
func checkImageFiles(
	ctx *generate.WorkspaceContext, entries []mountEntry, synced map[string]struct{}, warnings *warn.Sink,
) []config.FieldError {
	home := "/home/" + ctx.Username()
	var binds, vols []mountEntry
	for _, e := range entries {
		switch {
		case e.hidesImageFiles():
			binds = append(binds, e)
		case e.kind == kindVolume, e.kind == kindPluginVolume,
			e.kind == kindReserved && e.target != ctx.ContainerPath(imageSyncPath):
			vols = append(vols, e)
		case e.kind == kindDockerSocket, e.kind == kindReserved:
		}
	}
	var errs []config.FieldError
	for i, s := range ctx.SkelEntries() {
		if fe := checkSkelSource(ctx, i, s); fe != nil {
			errs = append(errs, *fe)
			continue
		}
		found, err := checkSkelEntry(ctx, home, i, s, binds)
		if err != nil {
			errs = append(errs, skelSourceErr(i, err))
			continue
		}
		found = append(found, checkSkelFileVolumes(ctx, home, i, s, vols)...)
		found = append(found, checkSkelTarget(ctx, home, i, s, vols)...)
		errs = append(errs, found...)
		if len(found) == 0 {
			if err := checkSkelVolume(ctx, home, i, s, vols, synced, warnings); err != nil {
				errs = append(errs, skelSourceErr(i, err))
			}
		}
	}
	rc := path.Clean(home + "/" + ctx.RCFilePath())
	for _, b := range binds {
		if under(rc, b.target) {
			warnings.Warn(warn.RCHidden, b.key(), "~/"+ctx.RCFilePath())
			break
		}
	}
	return errs
}

// checkSkelEntry returns the errors for skel entry i against the bind mounts
// below its target: one overlaps a path the source holds, or sits inside a file
// the entry puts. A bind at or above the target is CheckMounts' (checkSkelHidden).
func checkSkelEntry(
	ctx *generate.WorkspaceContext, home string, i int, s config.SkelEntry, binds []mountEntry,
) ([]config.FieldError, error) {
	target := path.Clean(home + "/" + s.Target)
	var errs []config.FieldError
	for _, b := range binds {
		if b.target == target || !under(b.target, target) || ctx.BuildContextDir == "" {
			continue
		}
		rel := strings.TrimPrefix(b.target, target+"/")
		kind, err := readSkelSource(ctx.BuildContextDir, s.Source, rel)
		if err != nil {
			return nil, err
		}
		if kind != skelAbsent {
			errs = append(errs, *fieldError(b.loc, "err_mount_skel_dir_overlap", b.target, i, path.Join(s.Source, rel)))
			continue
		}
		if f, ok := skelFileAt(ctx.BuildContextDir, target, i, s, rel); ok {
			place := tilde(f.target, home)
			errs = append(errs, *fieldError(b.loc, "err_mount_inside_image_file", b.target, place, fileNote(f)))
		}
	}
	return errs, nil
}

// checkSkelHidden refuses a [[container.skel]] target at or below a bind mount
// (the workspace, [[mounts]], [home_files]), which always hides it, whatever
// the source is: one error per entry, naming the first such bind.
func checkSkelHidden(ctx *generate.WorkspaceContext, entries []mountEntry, home string) []config.FieldError {
	var errs []config.FieldError
	for i, s := range ctx.SkelEntries() {
		target := path.Clean(home + "/" + s.Target)
		for _, b := range entries {
			if !b.hidesImageFiles() || !under(target, b.target) {
				continue
			}
			code := "err_mount_skel_hidden"
			if target == home+"/.npmrc" {
				code = "err_mount_skel_hidden_npmrc"
			}
			errs = append(errs, *fieldError(skelLoc(i), code, "~"+strings.TrimPrefix(target, home), b.key(), b.target))
			break
		}
	}
	return errs
}

// skelLoc is where an error about the target of skel entry i points.
func skelLoc(i int) []string { return []string{"container", "skel", strconv.Itoa(i), "target"} }

// checkSkelPlaces refuses a [[container.skel]] target the config alone shows
// cannot go where it is: inside a file of the image (files), as the image would
// not build, or at or inside ~/.image-sync, which the image keeps root's for
// its snapshots. One error per entry.
func checkSkelPlaces(ctx *generate.WorkspaceContext, files []mountEntry, home string) []config.FieldError {
	imageSync := ctx.ContainerPath(imageSyncPath)
	var errs []config.FieldError
	for i, s := range ctx.SkelEntries() {
		target := path.Clean(home + "/" + s.Target)
		if under(target, imageSync) {
			errs = append(errs, *fieldError(skelLoc(i), "err_skel_in_image_sync", tilde(target, home)))
			continue
		}
		for _, f := range files {
			if target != f.target && under(target, f.target) {
				place := tilde(f.target, home)
				errs = append(errs, *fieldError(skelLoc(i), "err_skel_inside_image_file", tilde(target, home), place, fileNote(f)))
				break
			}
		}
	}
	return errs
}

// checkSkelTarget refuses the target of skel entry i where its source, as the
// build context holds it, cannot go, as the image would not build or the file
// would land elsewhere: inside a file another entry puts, a directory at a file
// of the image or one another entry puts, and a file at a directory (a volume
// dir of cocoon's among vols, or one another entry's source puts). A source
// that cannot be read is not judged.
func checkSkelTarget(
	ctx *generate.WorkspaceContext, home string, i int, s config.SkelEntry, vols []mountEntry,
) []config.FieldError {
	if ctx.BuildContextDir == "" {
		return nil
	}
	kind, err := readSkelSource(ctx.BuildContextDir, s.Source, "")
	if err != nil {
		return nil
	}
	target := path.Clean(home + "/" + s.Target)
	files, e := skelTargetAmongEntries(ctx, home, i, s, kind)
	if e != nil {
		return []config.FieldError{*e}
	}
	switch kind {
	case skelDir:
		for _, f := range append(imageFiles(ctx), files...) {
			if f.target == target {
				return []config.FieldError{*fieldError(skelLoc(i), "err_skel_dir_on_image_file",
					tilde(target, home), fileNote(f), s.Source)}
			}
		}
	case skelFile:
		for _, v := range vols {
			if v.kind == kindReserved && v.target == target {
				return []config.FieldError{*fieldError(skelLoc(i), "err_skel_file_on_dir",
					tilde(target, home), *fieldError(nil, "dir_cocoon_volume"), s.Source)}
			}
		}
	case skelAbsent, skelOther:
	}
	return nil
}

// skelTargetAmongEntries judges the target of skel entry i, whose source is of
// kind, against the other entries' sources: an error for a target inside a file
// one puts, or for a file at a directory one puts; else the files they put at
// the target.
func skelTargetAmongEntries(
	ctx *generate.WorkspaceContext, home string, i int, s config.SkelEntry, kind skelPath,
) ([]mountEntry, *config.FieldError) {
	target := path.Clean(home + "/" + s.Target)
	var files []mountEntry
	for j, o := range ctx.SkelEntries() {
		at := path.Clean(home + "/" + o.Target)
		if j == i || target == at || !under(target, at) {
			continue
		}
		rel := strings.TrimPrefix(target, at+"/")
		if f, ok := skelFileAt(ctx.BuildContextDir, at, j, o, rel); ok {
			if f.target != target {
				return nil, fieldError(skelLoc(i), "err_skel_inside_image_file",
					tilde(target, home), tilde(f.target, home), fileNote(f))
			}
			files = append(files, f)
			continue
		}
		if k, err := readSkelSource(ctx.BuildContextDir, o.Source, rel); kind == skelFile && err == nil && k == skelDir {
			return nil, fieldError(skelLoc(i), "err_skel_file_on_dir",
				tilde(target, home), *fieldError(nil, "dir_skel", j), s.Source)
		}
	}
	return files, nil
}

// checkSkelFileVolumes refuses a volume at or inside a file skel entry i puts:
// a volume is a directory, so the image would not build.
func checkSkelFileVolumes(
	ctx *generate.WorkspaceContext, home string, i int, s config.SkelEntry, vols []mountEntry,
) []config.FieldError {
	if ctx.BuildContextDir == "" {
		return nil
	}
	target := path.Clean(home + "/" + s.Target)
	var errs []config.FieldError
	for _, v := range vols {
		if v.kind != kindVolume && v.kind != kindPluginVolume || !under(v.target, target) {
			continue
		}
		rel := ""
		if v.target != target {
			rel = strings.TrimPrefix(v.target, target+"/")
		}
		f, ok := skelFileAt(ctx.BuildContextDir, target, i, s, rel)
		place := tilde(f.target, home)
		switch {
		case !ok:
		case f.target != v.target:
			errs = append(errs,
				*fieldError(entryLoc(v), "err_mount_inside_image_file", writtenTarget(ctx, v), place, fileNote(f)))
		case v.kind == kindVolume:
			errs = append(errs, *fieldError(v.loc, "err_volume_on_image_file", writtenTarget(ctx, v), place, fileNote(f)))
		case f.kind == kindSkelTarget:
			errs = append(errs, *fieldError(pluginLoc, "err_mount_plugin_on_skel_file", v.pluginID, place, i))
		default:
			errs = append(errs, *fieldError(pluginLoc, "err_mount_plugin_on_image_file", v.pluginID, place, fileNote(f)))
		}
	}
	return errs
}

// skelFileAt returns the file of skel entry i at rel, a path at or below its
// target, or holding it: the target when the source is a file, or the first
// level of rel that is a file in the source. A level that cannot be read
// leaves rel unjudged.
func skelFileAt(buildDir, target string, i int, s config.SkelEntry, rel string) (mountEntry, bool) {
	var none mountEntry
	at := func(p string, kind mountKind) (mountEntry, bool) {
		e := newEntry(p, kind, nil, "")
		e.skel = i
		return e, true
	}
	kind, err := readSkelSource(buildDir, s.Source, "")
	switch {
	case err != nil:
		return none, false
	case kind == skelFile:
		return at(target, kindSkelTarget)
	case kind != skelDir || rel == "":
		return none, false
	}
	parts := strings.Split(rel, "/")
	for n := 1; n <= len(parts); n++ {
		level := strings.Join(parts[:n], "/")
		kind, err := readSkelSource(buildDir, s.Source, level)
		if err != nil || kind == skelAbsent {
			break
		}
		if kind == skelFile {
			return at(target+"/"+level, kindSkelFile)
		}
	}
	return none, false
}

// entryLoc is where an error about e points.
func entryLoc(e mountEntry) []string {
	if e.kind == kindPluginVolume {
		return pluginLoc
	}
	return e.loc
}

// checkSkelVolume warns when skel entry i seeds a file into a named volume the
// entrypoint does not refresh from the image: the volume takes it only while
// empty, so a changed file stops reaching the container after the first start.
// The deepest volume over the target decides, as the refresh of a volume skips
// the mounts below it. A volume below a skel directory, refreshed one or not
// above it, warns when the build context holds that path in the skel source.
func checkSkelVolume(
	ctx *generate.WorkspaceContext, home string, i int, s config.SkelEntry,
	vols []mountEntry, synced map[string]struct{}, warnings *warn.Sink,
) error {
	target := path.Clean(home + "/" + s.Target)
	var deepest *mountEntry
	for j, v := range vols {
		if under(target, v.target) && (deepest == nil || len(v.target) > len(deepest.target)) {
			deepest = &vols[j]
		}
	}
	if deepest != nil {
		if !refreshed(target, synced) {
			warnSkelVolume(warnings, *deepest, i, "~"+strings.TrimPrefix(target, home))
			return nil
		}
	}
	if ctx.BuildContextDir == "" {
		return nil
	}
	for _, v := range vols {
		if _, ok := synced[v.target]; ok || !under(v.target, target) {
			continue
		}
		kind, err := readSkelSource(ctx.BuildContextDir, s.Source, strings.TrimPrefix(v.target, target+"/"))
		if err != nil {
			return err
		}
		if kind != skelAbsent {
			warnSkelVolume(warnings, v, i, "~"+strings.TrimPrefix(v.target, home))
			return nil
		}
	}
	return nil
}

// refreshed reports whether the entrypoint refreshes target from the image: a
// dir in synced holds it. No volume can lie between the two: CheckMounts stops
// on a [volumes] place inside ~/.local or a plugin's volume, and on a skel
// target under the [[mounts]] entry that would allow one.
func refreshed(target string, synced map[string]struct{}) bool {
	for dir := range synced {
		if under(target, dir) {
			return true
		}
	}
	return false
}

func warnSkelVolume(warnings *warn.Sink, v mountEntry, i int, seeded string) {
	var label warn.Ref
	switch v.kind {
	case kindPluginVolume:
		label = warn.Reason(warn.VolLabelPlugin, v.plugin)
	case kindVolume:
		label = warn.Reason(warn.VolLabelWorkspace, v.loc[1])
	default:
		label = warn.Reason(warn.VolLabelCocoon, strings.TrimPrefix(path.Base(v.target), "."))
	}
	warnings.Warn(warn.SkelInVolume, label, v.target, i, seeded)
}

// imageSyncTargets returns the container paths of the dirs the entrypoint
// refreshes from the image after each build (~/.local and the plugins'
// refresh_volumes).
func imageSyncTargets(
	ctx *generate.WorkspaceContext, plugins map[string]*plugin.Plugin, enabled []string,
) map[string]struct{} {
	home := "/home/" + ctx.Username()
	out := map[string]struct{}{}
	for _, d := range dockerfile.ImageSyncDirs(ctx, plugins, enabled) {
		out[home+"/"+d] = struct{}{}
	}
	return out
}

// skelPath is what the build context holds at a path of a skel source.
type skelPath int

const (
	skelAbsent skelPath = iota
	skelFile
	skelDir
	skelOther // a symlink inside the source, or a special file
)

// readSkelSource reads rel inside the skel source in the build context as the
// Dockerfile's COPY takes it: the source itself through a symlink, a path
// inside it with the OS following the symlinks on the way and the last element
// read as is. A path that is not there (ENOENT, ENOTDIR) is skelAbsent; this is
// the one place the skel checks read errno.
// LIMIT: .dockerignore is not read, so a file it leaves out still counts as
// copied. Read it if that gives a false error.
func readSkelSource(buildDir, source, rel string) (skelPath, error) {
	stat := os.Lstat
	if rel == "" {
		stat = os.Stat
	}
	p := filepath.Join(buildDir, filepath.FromSlash(source), filepath.FromSlash(rel))
	fi, err := stat(p)
	switch {
	case err == nil:
	case fsx.Is(err, fsx.KindMissing, fsx.KindBrokenLink, fsx.KindNotDir, fsx.KindLinkThroughFile):
		return skelAbsent, nil
	default:
		return skelAbsent, fsx.Classify(p, fsx.OpRead, err)
	}
	switch {
	case fi.Mode().IsRegular():
		return skelFile, nil
	case fi.IsDir():
		return skelDir, nil
	}
	return skelOther, nil
}

// checkSkelSource returns why the image build cannot copy skel entry i's
// source from the build context: a symbolic link on the way that the build
// does not follow as the host does (resolveInContext), or a source that is not
// there or that your user cannot read, it or anything in it.
func checkSkelSource(ctx *generate.WorkspaceContext, i int, s config.SkelEntry) *config.FieldError {
	if ctx.BuildContextDir == "" {
		return nil
	}
	// A build context (the --output directory) that is not a directory is
	// CheckTargets' to name, with the flag.
	isDir := fsx.Target{Want: fsx.WantDir, There: fsx.ThereUse, Missing: fsx.MissingSkip}
	if fsx.Check(ctx.BuildContextDir, isDir) != nil {
		return nil
	}
	p := filepath.Join(ctx.BuildContextDir, filepath.FromSlash(s.Source))
	resolved, link := resolveInContext(ctx.BuildContextDir, s.Source)
	if link != "" {
		return fieldError(skelSourceLoc(i), "err_skel_source_link", s.Source, link)
	}
	if err := fsx.Check(p, fsx.Target{Want: fsx.WantEither, There: fsx.ThereRead, Missing: fsx.MissingFail}); err != nil {
		fe := skelSourceErr(i, err)
		return &fe
	}
	// LIMIT: walks the whole source; a skel source is a few dotfiles. Links and
	// other non-regular entries inside are copied as they are, so not judged.
	walkErr := filepath.WalkDir(resolved, func(q string, d fs.DirEntry, err error) error {
		if err != nil {
			return fsx.Classify(q, fsx.OpRead, err)
		}
		if !d.IsDir() && !d.Type().IsRegular() {
			return nil
		}
		return fsx.Check(q, fsx.Target{Want: fsx.WantEither, There: fsx.ThereRead, Missing: fsx.MissingFail})
	})
	if walkErr != nil {
		fe := skelSourceErr(i, walkErr)
		return &fe
	}
	return nil
}

func skelSourceLoc(i int) []string { return []string{"container", "skel", strconv.Itoa(i), "source"} }

func skelSourceErr(i int, err error) config.FieldError {
	d := fsx.Description{Role: fsx.RoleSkelSource, Entry: true, Command: "", NoRerun: false}
	return config.FieldError{Loc: skelSourceLoc(i), Code: "err_host_path", Args: []any{fsx.Describe(err, d)}}
}

// resolveInContext returns where source leads below root, or the first
// symbolic link on the way that the image build does not follow as the host
// does: the build reads root as "/", reads an absolute link from root, stops
// a ".." at root and folds a ".." after a name in a link by the letters. So a
// link must be relative, with any ".." only at its start, and stay below root.
// A loop returns the path itself, for Check to name.
func resolveInContext(root, source string) (resolved, badLink string) {
	parts := strings.Split(source, "/")
	var cur []string
	via := ""
	for hops := 0; len(parts) > 0; {
		part := parts[0]
		parts = parts[1:]
		switch part {
		case "", ".":
			continue
		case "..":
			if len(cur) == 0 {
				return "", via
			}
			cur = cur[:len(cur)-1]
			continue
		}
		next := filepath.Join(root, filepath.Join(cur...), part)
		target, err := os.Readlink(next)
		if err != nil {
			cur = append(cur, part)
			continue
		}
		segs := strings.Split(filepath.ToSlash(target), "/")
		if filepath.IsAbs(target) || dotsAfterName(segs) {
			return "", next
		}
		if hops++; hops > 40 {
			return filepath.Join(root, filepath.FromSlash(source)), ""
		}
		via = next
		parts = append(segs, parts...)
	}
	return filepath.Join(root, filepath.Join(cur...)), ""
}

// dotsAfterName reports a ".." after a name among the segments of a link's
// target, which the image build folds by the letters, not through the name.
func dotsAfterName(segs []string) bool {
	named := false
	for _, seg := range segs {
		switch seg {
		case "", ".":
		case "..":
			if named {
				return true
			}
		default:
			named = true
		}
	}
	return false
}
