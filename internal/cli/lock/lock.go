package lockcli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	generatecli "github.com/sukekyo26/cocoon/internal/cli/generate"
	"github.com/sukekyo26/cocoon/internal/config"
	"github.com/sukekyo26/cocoon/internal/generate"
	"github.com/sukekyo26/cocoon/internal/i18n"
	"github.com/sukekyo26/cocoon/internal/lockfile"
	"github.com/sukekyo26/cocoon/internal/logx"
	"github.com/sukekyo26/cocoon/internal/plugin"
	"github.com/sukekyo26/cocoon/internal/plugin/resolve"
)

// checkLock verifies (offline) that the lock matches the config file, the same
// check cocoon gen applies before it uses the lock, so CI can gate on it. A
// workspace with no lockable plugins and no stale lock passes ("nothing to
// lock"), even when the file is absent.
func checkLock(
	wctx *generate.WorkspaceContext, log *logx.Logger, cat *i18n.Catalog, lockPath string, lockable int,
) error {
	if err := generatecli.LoadLock(wctx, lockPath); err != nil {
		return err //nolint:wrapcheck // LoadLock attaches the error class
	}
	if err := generatecli.CheckLock(wctx, lockPath); err != nil {
		return err //nolint:wrapcheck // CheckLock attaches ErrOutOfDate
	}
	if lockable == 0 {
		log.Success(cat.Msg("lock_nothing_to_lock"))
		return nil
	}
	log.Success(cat.Msg("lock_up_to_date", lockPath, lockable))
	return nil
}

// unverified is a locked plugin the build downloads without verification on
// arches: the upstream publishes no checksum and none was computed. bytes is
// what computing it takes to download, 0 when unknown or not asked in this run.
type unverified struct {
	id, version string
	arches      []string
	bytes       int64
}

// unconfirmed are the pins locked without knowing that the version exists, as
// "<id> <version>", and the failure that kept cocoon lock from asking.
type unconfirmed struct {
	pins  []string
	cause error
}

// buildLock locks each plugin and assembles the new lock. It also returns the
// plugins left unverified, in enable order, and the pins left unconfirmed.
func buildLock(
	ctx context.Context,
	specs []generate.LockSpec,
	existing *lockfile.Lock,
	opts lockOptions,
	log *logx.Logger,
	cat *i18n.Catalog,
) (*lockfile.Lock, []unverified, unconfirmed, error) {
	b := builder{
		resolver: resolve.New(defaultFetcher), existing: existing, opts: opts, log: log, cat: cat,
		unconfirmed: unconfirmed{pins: nil, cause: nil},
	}
	entries := make([]lockfile.LockPlugin, 0, len(specs))
	var without []unverified
	for _, s := range specs {
		entry, missing, err := b.lockPlugin(ctx, s)
		if err != nil {
			return nil, nil, unconfirmed{}, err
		}
		entries = append(entries, entry)
		if len(missing.arches) > 0 {
			without = append(without, missing)
		}
	}
	return &lockfile.Lock{
		LockVersion: lockfile.Version,
		InputsHash:  lockfile.ComputeInputsHash(requestedByID(specs)),
		Plugins:     entries,
	}, without, b.unconfirmed, nil
}

// builder is what locking one plugin needs besides the plugin.
type builder struct {
	resolver *resolve.Resolver
	existing *lockfile.Lock
	opts     lockOptions
	log      *logx.Logger
	cat      *i18n.Catalog
	// unconfirmed collects over the plugins.
	unconfirmed unconfirmed
}

// lockPlugin returns the entry of s, reusing an unchanged existing one unless
// --upgrade forces a floating re-resolution, and what of it stays unverified.
func (b *builder) lockPlugin(ctx context.Context, s generate.LockSpec) (lockfile.LockPlugin, unverified, error) {
	none := lockfile.LockPlugin{} //nolint:exhaustruct_v5 // returned with an error
	req := resolve.Request{
		ID:       s.ID,
		Source:   s.Plugin.Version.Source,
		Version:  s.Override.Pin, // concrete for "=x.y.z", "" for "latest"
		IsLatest: s.Requested == config.VersionSpecLatest,
		Arches:   s.ChecksumArches(),
		Computed: computedChecksums(b.existing, s),
		Download: b.opts.download,
		OnDownload: func(version string, bytes int64) {
			announceDownload(b.log, b.cat, s.ID, version, bytes)
		},
	}
	reused, reuse := reuseEntry(b.existing, s, b.opts.upgrades(s.ID))
	kept := false
	older := "" // why the version is not the latest
	if !reuse && req.IsLatest && b.opts.minReleaseAge > 0 {
		aged, err := b.chooseAged(ctx, s, req)
		if err != nil {
			return none, unverified{}, err
		}
		if aged.keep {
			reused, reuse, kept = aged.kept, true, true
			b.log.Warn(aged.note)
		} else {
			req.Version, older = aged.version, aged.note
		}
	}
	if reuse {
		if b.reusable(reused, s) {
			// The pinned version + checksums are still valid, but the
			// [plugins.options] knobs (Extra) are not network-resolved — refresh
			// them from the current workspace so a changed option is reflected in
			// the output lock without forcing a re-resolution.
			reused.Extra = s.Override.Extra
			dropUndeclaredChecksums(&reused, s.Plugin)
			if !kept {
				b.log.Success(b.cat.Msg("lock_reused", s.ID, reused.Version))
			}
			return reused, unverified{
				id: s.ID, version: reused.Version, arches: generate.UnavailableChecksumArches(reused, s), bytes: 0,
			}, nil
		}
		// The plugin now declares an architecture the entry has no checksum
		// for, or fetches its checksums from another source (or none), or
		// --download is to compute the ones the upstream lacks: fetch them
		// again at the locked version, not a newer one.
		req.Version, req.IsLatest = reused.Version, false
	}
	// Not req.IsLatest, which is false for a locked version too.
	if !reuse && s.Requested != config.VersionSpecLatest && req.Source.ChecksPin() {
		if err := b.confirmPin(ctx, s, req); err != nil {
			return none, unverified{}, err
		}
	}
	res, err := b.resolver.Resolve(ctx, req)
	if err != nil {
		// A "latest" without [version.source.latest] never reaches here: LockSpecs skips it.
		return none, unverified{}, resolveFailure(err, s, req)
	}
	note := b.comparedToLocked(s.ID, res.Version) + older
	if len(res.Computed) > 0 {
		b.log.Success(b.cat.Msg("lock_locked_computed", s.ID, res.Version) + note)
	} else {
		b.log.Success(b.cat.Msg("lock_locked", s.ID, res.Version) + note)
	}
	return toLockPlugin(s, res), unverified{
		id: s.ID, version: res.Version, arches: res.Unavailable, bytes: res.UnavailableBytes,
	}, nil
}

// confirmPin fails when the version pinned for s does not exist. Being unable to
// ask is no failure, as no setting would lock the pin without asking. The pins
// after it are not asked about either, so that a host that does not answer
// is waited for once.
func (b *builder) confirmPin(ctx context.Context, s generate.LockSpec, req resolve.Request) error {
	if b.unconfirmed.cause == nil {
		err := b.resolver.CheckPin(ctx, req)
		if err == nil {
			return nil
		}
		failure := resolveFailure(err, s, req)
		var failed *resolve.Error
		if errors.As(err, &failed) && failed.VersionMissing {
			return failure
		}
		b.unconfirmed.cause = failure
	}
	b.unconfirmed.pins = append(b.unconfirmed.pins, s.ID+" "+s.Override.Pin)
	return nil
}

// reusable reports whether entry, of the version s is to have, needs no request.
func (b *builder) reusable(entry lockfile.LockPlugin, s generate.LockSpec) bool {
	return len(generate.MissingChecksumArches(entry, s)) == 0 && !generate.ChecksumSourceChanged(entry, s.Plugin) &&
		(len(generate.UnavailableChecksumArches(entry, s)) == 0 || !b.opts.download)
}

// resolveFailure says what to do about a failed resolution of s, asked as req,
// where the cause tells. The wording stays a possibility when it has others.
func resolveFailure(err error, s generate.LockSpec, req resolve.Request) error {
	var failed *resolve.Error
	if !errors.As(err, &failed) {
		return clihelpers.FailureWrap(err, "")
	}
	subject, cause := failed.Subject(), failed.Err
	latest := s.Requested == config.VersionSpecLatest
	if failed.VersionMissing && !latest {
		// The pin as written: req.Version may be the normalized one of the lock.
		pin := s.Override.Pin
		switch {
		case !s.ManualChecksum, checksumOfFile(s.Plugin), !s.Plugin.Version.Source.ResolvesChecksum():
			// A checksum written by hand is refused, or, as the release or the file
			// itself is missing, the lock would pass with it and the build fail.
			return clihelpers.FailureWrap(cause, "err_lockcmd_version_missing", subject, pin)
		default:
			return clihelpers.FailureWrap(cause, "err_lockcmd_version_or_checksum_missing", subject, pin)
		}
	}
	if failed.VersionMissing && !req.IsLatest {
		return clihelpers.FailureWrap(cause, "err_lockcmd_locked_version_missing", subject, req.Version, s.ID)
	}
	if refusal := githubRefusal(cause, subject); refusal != nil {
		return refusal
	}
	failure := clihelpers.FailureWrap(err, "")
	var status *resolve.StatusError
	var transport *url.Error
	if errors.As(cause, &status) || errors.As(cause, &transport) {
		failure = clihelpers.FailureWrap(cause, "err_lockcmd_request_failed", subject)
	}
	lines := manualLines(s, req)
	// Without the file upstream, the lock would pass and the build fail.
	noFile := errors.Is(cause, resolve.ErrChecksumNotFound) || (failed.VersionMissing && checksumOfFile(s.Plugin))
	if lines == "" || noFile {
		return failure
	}
	return &manualError{failure: failure, lines: lines}
}

// checksumOfFile reports whether the checksum of p is asked of the release or the
// file itself, not of a checksum file, so that a 404 means there is no file.
func checksumOfFile(p *plugin.Plugin) bool {
	source := p.Version.Source.Checksum.Type
	return source == plugin.ChecksumGitHubAsset || source == plugin.ChecksumDownload
}

// githubRefusal is the failure of a GitHub API response that refused the request,
// nil for any other cause.
func githubRefusal(cause error, subject string) error {
	var status *resolve.StatusError
	if !errors.As(cause, &status) {
		return nil
	}
	refused := status.Code == http.StatusForbidden || status.Code == http.StatusTooManyRequests
	switch {
	case status.TokenSent && status.Code == http.StatusUnauthorized:
		return clihelpers.FailureWrap(cause, "err_lockcmd_github_unauthorized", subject)
	case status.TokenSent && refused:
		return clihelpers.FailureWrap(cause, "err_lockcmd_github_refused_auth", subject)
	case status.FromGitHubAPI() && refused:
		return clihelpers.FailureWrap(cause, "err_lockcmd_github_refused", subject)
	default:
		return nil
	}
}

// manualError is a failure followed by the settings that lock the plugin without
// the upstream.
type manualError struct {
	failure error
	lines   string
}

func (e *manualError) Error() string { return e.Localize(i18n.English()) }

func (e *manualError) Localize(cat *i18n.Catalog) string {
	return cat.Msg("err_lockcmd_manual", e.failure, e.lines)
}

func (e *manualError) Unwrap() error { return e.failure }

// manualLines returns, a line each, the settings the config file lacks for s to
// be locked without the upstream, or "" when there are none to write.
func manualLines(s generate.LockSpec, req resolve.Request) string {
	src := s.Plugin.Version.Source
	var lines strings.Builder
	if s.Requested == config.VersionSpecLatest {
		version := req.Version // known when only the checksum is missing
		if version == "" {
			version = "<version>"
			if src.Latest.Type == plugin.LatestJSONList &&
				strings.Contains(src.Checksum.AssetPaths[0], "${version_after_dash}") {
				version = "<version>-<codename>"
			}
			if src.Latest.Type == plugin.LatestSDKRepository {
				version = "<build number>" // not the "24.0" people know it by
			}
		}
		fmt.Fprintf(&lines, "\n  [plugins].enable: \"%s=%s\"", s.ID, version)
	}
	// Not req.Arches, which can have the arches whose checksum is written already.
	arches := s.ChecksumArches()
	if !src.ResolvesChecksum() || len(arches) == 0 {
		return lines.String()
	}
	if !s.ManualChecksum {
		return ""
	}
	if s.Plugin.Version.SharesChecksum() {
		arches = arches[:1]
	}
	fmt.Fprintf(&lines, "\n  [plugins.options].%s: checksum_%s", s.ID, strings.Join(arches, ", checksum_"))
	return lines.String()
}

// computedChecksums returns the checksums the existing entry of s computed from
// the download, unless the plugin's checksum source changed since.
func computedChecksums(existing *lockfile.Lock, s generate.LockSpec) resolve.ComputedChecksums {
	entry, ok := existing.Find(s.ID)
	if !ok || generate.ChecksumSourceChanged(entry, s.Plugin) {
		return resolve.ComputedChecksums{Version: "", ByArch: nil}
	}
	recorded := map[string]string{plugin.ArchAMD64: entry.ChecksumAMD64, plugin.ArchARM64: entry.ChecksumARM64}
	byArch := make(map[string]string, len(entry.ChecksumComputed))
	for _, arch := range entry.ChecksumComputed {
		byArch[arch] = recorded[arch]
	}
	return resolve.ComputedChecksums{Version: entry.Version, ByArch: byArch}
}

// warnUnverified names each plugin the build downloads without verification and
// how to record its checksum.
func warnUnverified(log *logx.Logger, cat *i18n.Catalog, without []unverified) {
	for _, u := range without {
		arches := strings.Join(u.arches, "/")
		if u.bytes == 0 {
			log.Warn(cat.Msg("lock_unverified", u.id, u.version, arches))
			continue
		}
		log.Warn(cat.Msg("lock_unverified_size", u.id, u.version, arches, megabytes(u.bytes)))
	}
}

// warnUnconfirmed names the pins whose version may not exist, and why it is not
// known.
func warnUnconfirmed(log *logx.Logger, cat *i18n.Catalog, u unconfirmed) {
	if len(u.pins) > 0 {
		log.Warn(cat.Msg("lock_unconfirmed", strings.Join(u.pins, ", "), u.cause))
	}
}

// announceDownload says what is about to be downloaded; bytes is 0 when unknown.
func announceDownload(log *logx.Logger, cat *i18n.Catalog, id, version string, bytes int64) {
	if bytes == 0 {
		log.Progress(cat.Msg("lock_downloading", id, version))
		return
	}
	log.Progress(cat.Msg("lock_downloading_size", id, version, megabytes(bytes)))
}

// megabytes renders a download size, with a decimal while it is small.
func megabytes(n int64) string {
	mb := float64(n) / 1e6
	if mb < 10 {
		return fmt.Sprintf("%.1f MB", mb)
	}
	return fmt.Sprintf("%.0f MB", mb)
}

// reuseEntry returns an existing lock entry when it still matches the request
// and need not be re-resolved: exact pins are fixed by definition, and a
// floating "latest" is reused unless --upgrade asks to refresh it.
func reuseEntry(existing *lockfile.Lock, s generate.LockSpec, upgrade bool) (lockfile.LockPlugin, bool) {
	if existing == nil {
		return lockfile.LockPlugin{}, false //nolint:exhaustruct_v5 // not-found
	}
	entry, ok := existing.Find(s.ID)
	if !ok || entry.Requested != s.Requested {
		return lockfile.LockPlugin{}, false //nolint:exhaustruct_v5 // not-found
	}
	if upgrade && s.Requested == config.VersionSpecLatest {
		return lockfile.LockPlugin{}, false //nolint:exhaustruct_v5 // forced refresh
	}
	return entry, true
}

// dropUndeclaredChecksums clears what the entry records about the checksum of
// every architecture p does not install on, as a fresh resolution would not
// record it.
func dropUndeclaredChecksums(entry *lockfile.LockPlugin, p *plugin.Plugin) {
	arches := p.ChecksumArches()
	if !slices.Contains(arches, plugin.ArchAMD64) {
		entry.ChecksumAMD64 = ""
	}
	if !slices.Contains(arches, plugin.ArchARM64) {
		entry.ChecksumARM64 = ""
	}
	undeclared := func(arch string) bool { return !slices.Contains(arches, arch) }
	entry.ChecksumComputed = slices.DeleteFunc(slices.Clone(entry.ChecksumComputed), undeclared)
	entry.ChecksumUnavailable = slices.DeleteFunc(slices.Clone(entry.ChecksumUnavailable), undeclared)
}

func toLockPlugin(s generate.LockSpec, res resolve.Resolved) lockfile.LockPlugin {
	return lockfile.LockPlugin{
		ID:                  s.ID,
		Requested:           s.Requested,
		Version:             res.Version,
		ChecksumAMD64:       derefOr(res.ChecksumAMD64),
		ChecksumARM64:       derefOr(res.ChecksumARM64),
		ChecksumComputed:    res.Computed,
		ChecksumUnavailable: res.Unavailable,
		// The source the checksums were just fetched with.
		ChecksumSourceHash: s.Plugin.Version.Source.ChecksumSourceHash(),
		Extra:              s.Override.Extra,
	}
}

func requestedByID(specs []generate.LockSpec) map[string]string {
	m := make(map[string]string, len(specs))
	for _, s := range specs {
		m[s.ID] = s.Requested
	}
	return m
}

func derefOr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
