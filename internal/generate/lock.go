package generate

import (
	"maps"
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
}

// LockSpecs returns the enabled version_capable plugins cocoon.lock records, in
// enable order, each with its requested constraint ("latest" when unpinned). A
// plugin with no [version.source] cannot resolve "latest" to a reproducible
// version, so an unpinned one is returned in skipped instead: the lock has no
// entry for it and gen installs the latest at build time (warned by
// UnlockedLatestPlugins). An exact-pinned sourceless plugin is still recorded.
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
		if p.Version.Source == nil && requested == config.VersionSpecLatest {
			skipped = append(skipped, id)
			continue
		}
		specs = append(specs, LockSpec{ID: id, Requested: requested, Override: ov, Plugin: p})
	}
	return specs, skipped
}

// LockDrift is why cocoon.lock does not match the config file. Code is an i18n
// message key; Args fill it (the lock path first), localized at the CLI.
type LockDrift struct {
	Code string
	Args []any
}

// LockDrift compares c.Lock (nil when the file is absent) with the config file
// and returns the first mismatch, or nil when the lock is what cocoon lock would
// write for it. With nothing to lock, an absent lock matches. Per-plugin
// mismatches are reported before the whole-lock one, in enable order, so the
// message names the plugin that changed.
func (c *WorkspaceContext) LockDrift(lockPath string) *LockDrift {
	specs, _ := c.LockSpecs()
	if c.Lock == nil {
		if len(specs) == 0 {
			return nil
		}
		return &LockDrift{Code: "err_lock_lock_missing", Args: []any{lockPath}}
	}
	requested := make(map[string]string, len(specs))
	for _, s := range specs {
		requested[s.ID] = s.Requested
		entry, ok := c.Lock.Find(s.ID)
		switch {
		case !ok:
			return &LockDrift{Code: "err_lock_no_entry", Args: []any{lockPath, s.ID}}
		case entry.Requested != s.Requested:
			return &LockDrift{Code: "err_lock_requested_mismatch", Args: []any{lockPath, s.ID, entry.Requested, s.Requested}}
		case !maps.Equal(entry.Extra, s.Override.Extra):
			return &LockDrift{Code: "err_lock_stale_options", Args: []any{lockPath, s.ID}}
		}
		if missing := MissingChecksumArches(entry, s.Plugin); len(missing) > 0 {
			return &LockDrift{Code: "err_lock_missing_checksum", Args: []any{lockPath, s.ID, strings.Join(missing, "/")}}
		}
	}
	for _, e := range c.Lock.Plugins {
		if _, ok := requested[e.ID]; !ok {
			return &LockDrift{Code: "err_lock_out_of_date", Args: []any{lockPath}}
		}
	}
	if c.Lock.InputsHash != lockfile.ComputeInputsHash(requested) {
		return &LockDrift{Code: "err_lock_out_of_date", Args: []any{lockPath}}
	}
	return nil
}

// MissingChecksumArches returns the architectures in p.ChecksumArches() whose
// checksum the entry lacks, or nil when the plugin's source cannot resolve a
// checksum at all (its entries never carry one).
func MissingChecksumArches(entry lockfile.LockPlugin, p *plugin.Plugin) []string {
	if !p.Version.Source.ResolvesChecksum() {
		return nil
	}
	recorded := map[string]string{plugin.ArchAMD64: entry.ChecksumAMD64, plugin.ArchARM64: entry.ChecksumARM64}
	var missing []string
	for _, arch := range p.ChecksumArches() {
		if recorded[arch] == "" {
			missing = append(missing, arch)
		}
	}
	return missing
}
