package warn

// Diagnostic codes. Each constant equals the i18n catalog key the drain site
// resolves; TestWarnCodesHaveCatalogEntries (internal/i18n) asserts every code
// here exists in both language tables. Codes commented "Ref" are used as
// nested [Ref] args, not as a top-level [Warning.Code].
const (
	// Volume dedup (internal/generate/compose).
	//nolint:gosec // G101 false positive: i18n catalog key, not a credential.
	VolumeDupWorkspace = "warn_volume_dup_workspace"
	VolLabelPlugin     = "warn_vol_label_plugin"    // Ref
	VolLabelWorkspace  = "warn_vol_label_workspace" // Ref
	VolLabelCocoon     = "warn_vol_label_cocoon"    // Ref

	// The shell rc file hidden by a bind mount (internal/generate/compose).
	RCHidden = "warn_rc_hidden"

	// A skel file in a named volume not refreshed from the image
	// (internal/generate/compose).
	SkelInVolume = "warn_skel_in_volume"

	// A [[mounts]] entry at a plugin's refresh_volumes dir
	// (internal/generate/dockerfile).
	RefreshVolumeMounted = "warn_refresh_volume_mounted"

	// Dockerfile (internal/generate/dockerfile).
	AptRedundant       = "warn_apt_redundant"
	DockerfileVerbatim = "warn_dockerfile_verbatim"
	// ShellPackageMissing: the image's repositories lack a login shell package.
	ShellPackageMissing = "warn_shell_package_missing"

	// Plugin version pins (internal/generate/dockerfile).
	PinNoChecksum = "warn_pin_no_checksum"
	PinNoVerify   = "warn_pin_no_verify"
	PinNotLocked  = "warn_pin_not_locked"
	// PinUpstreamChecksum is info-level: the install step still verifies.
	PinUpstreamChecksum = "info_pin_upstream_checksum"

	// Ports skipped for devcontainer.json forwardPorts (internal/config).
	PortSkip                   = "warn_port_skip"
	PortReasonType             = "warn_port_reason_type"              // Ref
	PortReasonShortInvalid     = "warn_port_reason_short_invalid"     // Ref
	PortReasonShortUDP         = "warn_port_reason_short_udp"         // Ref
	PortReasonRange            = "warn_port_reason_range"             // Ref
	PortReasonUnparseable      = "warn_port_reason_unparseable"       // Ref
	PortReasonHostMode         = "warn_port_reason_host_mode"         // Ref
	PortReasonLongUDP          = "warn_port_reason_long_udp"          // Ref
	PortReasonMissingTarget    = "warn_port_reason_missing_target"    // Ref
	PortReasonNonIntegerTarget = "warn_port_reason_noninteger_target" // Ref

	// Top-level keys of [devcontainer] (internal/config).
	DevcontainerUnknown = "warn_devcontainer_unknown"
	DevcontainerIgnored = "warn_devcontainer_ignored"
	DevcontainerMoved   = "warn_devcontainer_moved"

	// Plugin layering (internal/plugin).
	PluginOverridden = "info_plugin_overridden"
)

// Codes returns every diagnostic code (including Ref-only ones) so the i18n
// parity test can assert each has a catalog entry in both languages.
func Codes() []string {
	return []string{
		VolumeDupWorkspace, VolLabelPlugin, VolLabelWorkspace, VolLabelCocoon,
		RCHidden, SkelInVolume, RefreshVolumeMounted,
		AptRedundant, DockerfileVerbatim, ShellPackageMissing,
		PinNoChecksum, PinNoVerify, PinNotLocked, PinUpstreamChecksum,
		PortSkip, PortReasonType, PortReasonShortInvalid, PortReasonShortUDP,
		PortReasonRange, PortReasonUnparseable, PortReasonHostMode,
		PortReasonLongUDP, PortReasonMissingTarget, PortReasonNonIntegerTarget,
		DevcontainerUnknown, DevcontainerIgnored, DevcontainerMoved,
		PluginOverridden,
	}
}
