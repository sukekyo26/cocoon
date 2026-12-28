package generate

import (
	"maps"
	"slices"
	"strings"

	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/lockfile"
	"github.com/sukekyo26/cocoon/internal/plugin"
)

// LockSpec is one enabled plugin cocoon.lock records: its id, the requested
// constraint ("latest" or "=1.2.3"), the workspace override and the plugin.
type LockSpec struct {
	ID        string
	Requested string
	Override  config.PluginVersionOverride
	Plugin    *plugin.Plugin
	// ManualChecksum reports whether [plugins.options] may have its checksum.
	ManualChecksum bool
}

// LockSpecs returns the enabled version_capable plugins cocoon.lock records, in
// enable order, each with its requested constraint ("latest" when unpinned). A
// plugin with no [version.source.latest] cannot resolve "latest" to a reproducible
// version, so an unpinned one is returned in skipped instead: the lock has no
// entry for it and gen installs the latest at build time (warned by
// UnlockedLatestPlugins). An exact-pinned one is still recorded.
func (c *WorkspaceContext) LockSpecs() (specs []LockSpec, skipped []string) {
	for _, id := range c.EnabledPlugins() {
		p, ok := c.Plugins[id]
		if !ok || !p.Version.VersionCapable {
			continue
		}
		ov := c.WS.Plugins.Versions[id]
		requested := config.VersionSpecLatest
		if ov.Spec != "" {
			requested = ov.Spec
		}
		if !p.Version.Source.ResolvesLatest() && requested == config.VersionSpecLatest {
			skipped = append(skipped, id)
			continue
		}
		specs = append(specs, LockSpec{
			ID: id, Requested: requested, Override: ov, Plugin: p,
			ManualChecksum: plugin.TakesManualChecksum(id, p, c.WS.Plugins.Methods, c.Image().Family),
		})
	}
	return specs, skipped
}

// LockDrift is why cocoon.lock does not match the config file. Code is an i18n
// message key; Args fill it (the lock path first), localized at the CLI.
type LockDrift struct {
	Code string
	Args []any
	// UserOverride is the directory of the user-layer plugin the drift is about
	// when the config file enables it and the drift is a kind a layer can cause
	// (an entry missing, left over, without a checksum or locked from another
	// checksum source); "" otherwise. The user layer is not committed, so
	// another machine may lock that plugin differently.
	UserOverride string
}

// UserOverrideDir returns the on-disk directory of plugin id when the config
// file enables id and the user layer (~/.cocoon/plugins/) owns it, or "" when
// id is not enabled (no layer's plugin of it is loaded), another layer owns it
// or PluginsFS is not layered.
func (c *WorkspaceContext) UserOverrideDir(id string) string {
	if _, enabled := c.Plugins[id]; !enabled {
		return ""
	}
	l, ok := c.PluginsFS.(*plugin.LayeredFS)
	if !ok || l.Source(id) != plugin.SourceUser {
		return ""
	}
	return l.PluginDir(id)
}

// LockDrift compares c.Lock (nil when the file is absent) with the config file
// and returns the first mismatch, or nil when the lock is what cocoon lock would
// write for it. A leftover checksum of an architecture the plugin no longer
// declares is not a mismatch: the build does not use it. With nothing to lock,
// an absent lock matches. Per-plugin mismatches are reported before the
// whole-lock one, in enable order, so the message names the plugin that
// changed. A drift about an enabled plugin the user layer owns carries its
// directory in UserOverride (see [LockDrift]).
func (c *WorkspaceContext) LockDrift(lockPath string) *LockDrift {
	specs, _ := c.LockSpecs()
	if c.Lock == nil {
		if len(specs) == 0 {
			return nil
		}
		return &LockDrift{Code: "err_lock_lock_missing", Args: []any{lockPath}, UserOverride: ""}
	}
	requested := make(map[string]string, len(specs))
	for _, s := range specs {
		requested[s.ID] = s.Requested
		entry, ok := c.Lock.Find(s.ID)
		switch {
		case !ok:
			return &LockDrift{Code: "err_lock_no_entry", Args: []any{lockPath, s.ID}, UserOverride: c.UserOverrideDir(s.ID)}
		case entry.Requested != s.Requested:
			return &LockDrift{
				Code: "err_lock_requested_mismatch", Args: []any{lockPath, s.ID, entry.Requested, s.Requested}, UserOverride: "",
			}
		case !maps.Equal(entry.Extra, s.Override.Extra):
			return &LockDrift{Code: "err_lock_stale_options", Args: []any{lockPath, s.ID}, UserOverride: ""}
		}
		if missing := MissingChecksumArches(entry, s); len(missing) > 0 {
			return &LockDrift{
				Code:         "err_lock_missing_checksum",
				Args:         []any{lockPath, s.ID, strings.Join(missing, "/")},
				UserOverride: c.UserOverrideDir(s.ID),
			}
		}
		if ChecksumSourceChanged(entry, s.Plugin) {
			return &LockDrift{
				Code: "err_lock_checksum_source_changed", Args: []any{lockPath, s.ID}, UserOverride: c.UserOverrideDir(s.ID),
			}
		}
	}
	for _, e := range c.Lock.Plugins {
		if _, ok := requested[e.ID]; !ok {
			return &LockDrift{Code: "err_lock_out_of_date", Args: []any{lockPath}, UserOverride: c.UserOverrideDir(e.ID)}
		}
	}
	if c.Lock.InputsHash != lockfile.ComputeInputsHash(requested) {
		return &LockDrift{Code: "err_lock_out_of_date", Args: []any{lockPath}, UserOverride: ""}
	}
	return nil
}

// ChecksumSourceChanged reports whether the entry's checksums were fetched from
// another source than p declares now, or the entry carries a checksum although
// p fetches none any more: the entry is then stale.
func ChecksumSourceChanged(entry lockfile.LockPlugin, p *plugin.Plugin) bool {
	current := p.Version.Source.ChecksumSourceHash()
	if current == "" && (entry.ChecksumAMD64 != "" || entry.ChecksumARM64 != "") {
		return true
	}
	return entry.ChecksumSourceHash != current
}

// ChecksumArches returns the architectures whose checksum cocoon lock records
// for the plugin: those it installs on, without the ones whose checksum is in
// [plugins.options]. One such checksum covers every architecture of a plugin
// that shares its checksum.
func (s LockSpec) ChecksumArches() []string {
	manual := map[string]bool{
		plugin.ArchAMD64: s.Override.ChecksumAmd64 != nil,
		plugin.ArchARM64: s.Override.ChecksumArm64 != nil,
	}
	if s.Plugin.Version.SharesChecksum() && (manual[plugin.ArchAMD64] || manual[plugin.ArchARM64]) {
		return nil
	}
	var out []string
	for _, arch := range s.Plugin.ChecksumArches() {
		if !manual[arch] {
			out = append(out, arch)
		}
	}
	return out
}

// MissingChecksumArches returns the architectures in s.ChecksumArches() whose
// checksum the entry lacks without saying that the upstream publishes none
// ([UnavailableChecksumArches]), or nil when the plugin's source cannot resolve
// a checksum at all (its entries never carry one).
func MissingChecksumArches(entry lockfile.LockPlugin, s LockSpec) []string {
	if !s.Plugin.Version.Source.ResolvesChecksum() {
		return nil
	}
	recorded := map[string]string{plugin.ArchAMD64: entry.ChecksumAMD64, plugin.ArchARM64: entry.ChecksumARM64}
	var missing []string
	for _, arch := range s.ChecksumArches() {
		if recorded[arch] == "" && !slices.Contains(entry.ChecksumUnavailable, arch) {
			missing = append(missing, arch)
		}
	}
	return missing
}

// UnavailableChecksumArches returns the architectures in s.ChecksumArches()
// the entry records the upstream publishes no checksum for: the build downloads
// them without verification until cocoon lock --download computes one.
func UnavailableChecksumArches(entry lockfile.LockPlugin, s LockSpec) []string {
	var out []string
	for _, arch := range s.ChecksumArches() {
		if slices.Contains(entry.ChecksumUnavailable, arch) {
			out = append(out, arch)
		}
	}
	return out
}
