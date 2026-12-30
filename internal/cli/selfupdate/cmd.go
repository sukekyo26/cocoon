package selfupdatecli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/sukekyo26/cocoon/internal/cli/clihelpers"
	"github.com/sukekyo26/cocoon/internal/fsx"
	"github.com/sukekyo26/cocoon/internal/i18n"
	"github.com/sukekyo26/cocoon/internal/logx"
	"github.com/sukekyo26/cocoon/internal/release"
	"github.com/sukekyo26/cocoon/internal/version"
)

// ErrInstallDirReadOnly is returned when the parent directory of the
// running binary is not writable by the current uid. Callers can
// identify the class via errors.Is and surface a remediation hint
// (reinstall to $HOME/.local/bin, or rerun with sudo).
var ErrInstallDirReadOnly = errors.New("install directory is not writable")

const (
	// apiTimeout caps the GitHub Releases lookup. The payload is a small
	// JSON blob, so a short deadline keeps the read-only / --check-only
	// path fast-failing when GitHub is unreachable.
	apiTimeout = 30 * time.Second
	// downloadTimeout caps each asset transfer (the ~12MB binary and the
	// SHA256SUMS file). It is deliberately far more generous than
	// apiTimeout: a slow-but-working connection (corporate proxy, throttled
	// link) needs more than 30s to pull 12MB, and tripping the deadline
	// mid-download surfaces as `context deadline exceeded`.
	downloadTimeout = 3 * time.Minute
)

func NewCommand(stdout, stderr io.Writer) *cobra.Command {
	cat := i18n.New(i18n.Detect())
	var checkOnly, force bool
	cmd := &cobra.Command{
		Use:           "self-update",
		Short:         cat.Msg("cmd_self_update_short"),
		Long:          cat.Msg("cmd_self_update_long"),
		Args:          clihelpers.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runSelfUpdate(cmd.Context(), stdout, stderr, checkOnly, force)
		},
	}
	cmd.Flags().BoolVar(&checkOnly, "check-only", false, cat.Msg("flag_self_update_check_only_usage"))
	cmd.Flags().BoolVar(&force, "force", false, cat.Msg("flag_self_update_force_usage"))
	return cmd
}

//nolint:gocyclo,gocognit,funlen // self-update has many sequential phases; splitting hurts readability.
func runSelfUpdate(ctx context.Context, stdout, stderr io.Writer, checkOnly, force bool) error {
	log := logx.New(stdout, stderr)
	cat := i18n.New(i18n.Detect())

	current := strings.TrimSpace(version.Get())
	if current == "" || current == "dev" {
		// Carry the message on the error so the boundary renders it once in the
		// active language; logging here + returning the bare sentinel would also
		// print "cocoon: failure" (English) from the boundary.
		return clihelpers.FailureErr("selfupdate_dev_build")
	}
	current = strings.TrimPrefix(current, "v")

	// --check-only is read-only by design — skip the install-dir preflight
	// so users without write access (binary in a root-owned dir like
	// /usr/local/bin) can still query the latest release without sudo.
	// For the install path, resolve self path and verify the parent dir is
	// writable before any network I/O so a permission problem fails fast
	// (saves a 12MB download + SHA256 check) and the error carries a
	// remediation hint.
	var selfPath string
	if !checkOnly {
		var err error
		selfPath, err = executablePath()
		if err != nil {
			return clihelpers.FailureWrap(err, "err_selfupdate_locate_self")
		}
		if err = checkInstallDirWritable(selfPath); err != nil {
			if errors.Is(err, ErrInstallDirReadOnly) {
				// hint first, then the failing dir + cause on its own line, so
				// FailureWrap's appended cause never glues onto the "sudo …" line.
				return clihelpers.FailureWrap(ErrInstallDirReadOnly, "err_selfupdate_install_dir_readonly",
					clihelpers.L("err_selfupdate_dir_hint", selfPath, selfPath), filepath.Dir(selfPath))
			}
			return clihelpers.FailureWrap(err, "")
		}
	}

	tctx, cancel := context.WithTimeout(ctx, apiTimeout)
	defer cancel()
	rel, err := fetchLatest(tctx)
	if err != nil {
		return clihelpers.FailureWrap(err, "")
	}
	latest := strings.TrimPrefix(rel.TagName, "v")

	log.Infof("%s %s", log.Bold(cat.Msg("selfupdate_label_current")), current)
	log.Infof("%s %s", log.Bold(cat.Msg("selfupdate_label_latest")), latest)

	upToDate := latest == current
	if upToDate && (checkOnly || !force) {
		log.Success(cat.Msg("selfupdate_up_to_date"))
	}
	if checkOnly {
		// Before the out-of-date error: its exit code would say that the versions
		// were printed.
		if err = log.StdoutErr(); err != nil {
			return fmt.Errorf("print versions: %w", err)
		}
		if !upToDate {
			return clihelpers.OutOfDateErr("selfupdate_newer_available", latest)
		}
		return nil
	}
	if upToDate && !force {
		return nil
	}

	assetName := fmt.Sprintf("cocoon-%s-%s", runtime.GOOS, runtime.GOARCH)
	assetURL := rel.AssetURL(assetName)
	sumsURL := rel.AssetURL("SHA256SUMS")
	if assetURL == "" {
		return clihelpers.FailureErr("err_selfupdate_asset_not_found", assetName, rel.TagName)
	}
	if sumsURL == "" {
		return clihelpers.FailureErr("err_selfupdate_sums_not_found", rel.TagName)
	}

	tmp, err := os.MkdirTemp("", "cocoon-update-")
	if err != nil {
		// A name inside TMPDIR, so that the error names TMPDIR, not its parent.
		at := filepath.Join(os.TempDir(), "cocoon-update-")
		return clihelpers.FailureWrap(fsx.Classify(at, fsx.OpCreate, err), "err_selfupdate_mktemp")
	}
	defer func() { _ = os.RemoveAll(tmp) }() //nolint:errcheck // a leftover in TMPDIR harms nothing

	binPath := filepath.Join(tmp, assetName)
	sumsPath := filepath.Join(tmp, "SHA256SUMS")
	// Progress writes to stderr (transient, not data) so stdout-grep
	// scripts see only the stable version / success output.
	log.Progress(cat.Msg("selfupdate_downloading", assetName))
	if err = downloadFile(ctx, assetURL, binPath); err != nil {
		return clihelpers.FailureWrap(err, "err_selfupdate_download_asset", assetName)
	}
	if err = downloadFile(ctx, sumsURL, sumsPath); err != nil {
		return clihelpers.FailureWrap(err, "err_selfupdate_download_sums")
	}

	expected, err := readChecksum(sumsPath, assetName)
	if err != nil {
		return clihelpers.FailureWrap(err, "")
	}
	actual, err := sha256File(binPath)
	if err != nil {
		return clihelpers.FailureWrap(err, "")
	}
	if !strings.EqualFold(actual, expected) {
		return clihelpers.FailureErr("err_selfupdate_checksum_mismatch", actual, expected)
	}

	if err = os.Chmod(binPath, 0o755); err != nil { //nolint:gosec // every user runs the binary
		return clihelpers.FailureWrap(err, "err_selfupdate_chmod")
	}

	if err = atomicReplace(binPath, selfPath); err != nil {
		// preflight already caught the common "root-owned dir" case; this
		// branch handles late-arriving EACCES (immutable bit, SELinux MAC,
		// preflight↔rename race) by reusing the same hint so the user
		// still sees actionable remediation rather than a raw syscall error.
		if fsx.Is(err, fsx.KindUnwritable, fsx.KindUnsearchable) {
			return clihelpers.FailureWrap(err, "err_selfupdate_replace_perm",
				clihelpers.L("err_selfupdate_dir_hint", selfPath, selfPath), selfPath)
		}
		// The failure may be on the download's side (EXDEV, its temporary file),
		// so the raw cause goes along rather than a sentence about selfPath.
		return clihelpers.FailureWrap(err, "err_selfupdate_replace", selfPath)
	}

	log.Success(cat.Msg("selfupdate_updated", latest, selfPath))
	return nil
}

func downloadFile(ctx context.Context, url, dst string) error {
	tctx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(tctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("get %s: %w", url, err)
	}
	defer closeRead(resp.Body)
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("%w: download %s: %s", release.ErrHTTPStatus, url, resp.Status)
	}
	f, err := os.Create(dst) //nolint:gosec // in the temporary directory self-update made
	if err != nil {
		return fmt.Errorf("create %s: %w", dst, err)
	}
	_, err = io.Copy(f, resp.Body)
	// A write can fail as late as Close.
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("write %s: %w", dst, err)
	}
	return nil
}

// closeRead drops the error: c was only read, so closing it loses nothing.
func closeRead(c io.Closer) {
	_ = c.Close() //nolint:errcheck // see above
}

func readChecksum(sumsPath, asset string) (string, error) {
	data, err := os.ReadFile(sumsPath) //nolint:forbidigo,gosec // a temporary file self-update downloaded itself
	if err != nil {
		return "", fmt.Errorf("read SHA256SUMS: %w", err)
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		if strings.TrimPrefix(fields[1], "*") == asset {
			return fields[0], nil
		}
	}
	return "", fmt.Errorf("%w: %s", ErrAssetMissing, asset)
}

func sha256File(path string) (string, error) {
	f, err := os.Open(path) //nolint:forbidigo,gosec // a temporary file self-update downloaded itself
	if err != nil {
		return "", fmt.Errorf("open %s: %w", path, err)
	}
	defer closeRead(f)
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("hash %s: %w", path, err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// fetchLatest / executablePath are test seams (same pattern as renameFn
// below). They let runSelfUpdate be exercised end-to-end without a real
// GitHub Releases roundtrip.
// Production always points at the std library / package impls.
var (
	fetchLatest    = release.FetchLatest
	executablePath = os.Executable
)

// renameFn is a test seam: it lets the EXDEV copy fallback in
// atomicReplace be exercised deterministically without a second real
// filesystem. Production always uses os.Rename.
var renameFn = os.Rename

// binaryDescription describes the cocoon binary self-update replaces.
var binaryDescription = fsx.Description{Role: fsx.RoleBinary, Entry: false, Command: "", NoRerun: false}

// checkInstallDirWritable verifies the parent of selfPath is writable
// without doing the full network/checksum round-trip. It does a real
// create-and-remove test rather than guessing from mode bits, so RO
// mounts / immutable attributes / SELinux MAC / NFS root_squash are all
// caught. Returns ErrInstallDirReadOnly on EACCES so callers can attach
// a remediation hint specific to the "binary lives in a root-owned dir"
// case; other I/O errors (including Close/Remove of the probe file)
// propagate verbatim so a half-written probe never gets silently left
// behind — the helper's contract is "no artefacts on return".
func checkInstallDirWritable(selfPath string) error {
	dir := filepath.Dir(selfPath)
	f, err := os.CreateTemp(dir, ".cocoon-update-preflight-")
	if err != nil {
		if fsx.Is(err, fsx.KindUnwritable, fsx.KindUnsearchable) {
			return fmt.Errorf("%w: %s", ErrInstallDirReadOnly, dir)
		}
		return fsx.Describe(fsx.Classify(selfPath, fsx.OpOverwrite, err), binaryDescription)
	}
	name := f.Name()
	if cerr := f.Close(); cerr != nil {
		_ = os.Remove(name) //nolint:errcheck // the close error is returned
		return fmt.Errorf("preflight close %s: %w", name, cerr)
	}
	if rerr := os.Remove(name); rerr != nil {
		return fmt.Errorf("preflight cleanup %s: %w", name, rerr)
	}
	return nil
}

// atomicReplace falls back to copy+chmod when src and dst are on
// different filesystems (os.Rename's EXDEV).
func atomicReplace(src, dst string) error {
	if err := renameFn(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src) //nolint:forbidigo,gosec // a temporary file self-update downloaded itself
	if err != nil {
		return fmt.Errorf("open src: %w", err)
	}
	defer closeRead(in)
	tmp := dst + ".cocoon-update.tmp"
	//nolint:gosec // next to the cocoon that runs, and every user runs it
	out, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o755)
	if err != nil {
		return fmt.Errorf("create %s: %w", tmp, err)
	}
	removeTmp := func() {
		_ = os.Remove(tmp) //nolint:errcheck // the earlier error is returned
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close() //nolint:errcheck // the copy error is returned
		removeTmp()
		return fmt.Errorf("copy: %w", err)
	}
	if err := out.Close(); err != nil {
		removeTmp()
		return fmt.Errorf("close %s: %w", tmp, err)
	}
	if err := renameFn(tmp, dst); err != nil {
		removeTmp()
		return fmt.Errorf("rename %s -> %s: %w", tmp, dst, err)
	}
	return nil
}
