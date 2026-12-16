package resolve

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// ErrHTTPStatus lets callers match a non-2xx response via errors.Is rather
// than pattern-matching the wrapped status message.
var ErrHTTPStatus = errors.New("resolve: unexpected http status")

// ErrBodyTooLarge is returned when a response exceeds maxBody. Get reads
// maxBody+1 bytes and checks the length so an oversized or misconfigured
// endpoint fails fast here instead of being silently truncated and surfacing
// as a confusing downstream parse error.
var ErrBodyTooLarge = errors.New("resolve: response body exceeds size limit")

// ErrStalled is returned by SHA256 when the server sends nothing for a while.
var ErrStalled = errors.New("resolve: download stalled")

const (
	// defaultTimeout caps a single GET when the caller's context carries no
	// deadline so a stalled upstream cannot freeze `cocoon lock`.
	defaultTimeout = 30 * time.Second
	// maxBody bounds a response read so a hostile or misconfigured endpoint
	// cannot exhaust memory; version indexes and checksum files are tiny.
	maxBody = 8 << 20 // 8 MiB
	// userAgent identifies cocoon to upstreams. GitHub's REST API rejects a
	// request with no User-Agent (403), so relying on the implicit Go default
	// is fragile; send a stable, identifying string on every request.
	userAgent = "cocoon (+https://github.com/sukekyo26/cocoon)"
)

// Fetcher performs HTTP GETs. Tests inject a fake so the resolver runs with
// zero network.
type Fetcher interface {
	// Get returns the 2xx response body, which is small.
	Get(ctx context.Context, url string) ([]byte, error)
	// SHA256 returns the hex digest of the 2xx response body, of any size,
	// without keeping it.
	SHA256(ctx context.Context, url string) (string, error)
}

// HTTPFetcher is the production Fetcher. A nil Client uses http.DefaultClient.
// When ctx has no deadline a per-request defaultTimeout applies. When
// GITHUB_TOKEN is set it is sent as a bearer token to api.github.com to lift
// the unauthenticated rate limit (60 req/hr) that a large `cocoon lock` over
// many github-release plugins could otherwise hit.
type HTTPFetcher struct {
	Client *http.Client
	// StallTimeout is how long SHA256 waits for the next byte; 0 means
	// defaultTimeout. The whole download has no limit, as its size has none.
	StallTimeout time.Duration
}

// Get issues the request and returns the body, wrapping a non-2xx status in
// ErrHTTPStatus and any transport error with the URL for context.
func (f HTTPFetcher) Get(ctx context.Context, url string) ([]byte, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultTimeout)
		defer cancel()
	}
	resp, err := f.do(ctx, url)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, fmt.Errorf("read body %s: %w", url, err)
	}
	if int64(len(body)) > maxBody {
		return nil, fmt.Errorf("%w: %s (limit %d bytes)", ErrBodyTooLarge, url, maxBody)
	}
	return body, nil
}

// do issues the GET and returns the 2xx response, whose body the caller closes.
func (f HTTPFetcher) do(ctx context.Context, url string) (*http.Response, error) {
	client := f.Client
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("build request %s: %w", url, err)
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/vnd.github+json, */*")
	if tok := os.Getenv("GITHUB_TOKEN"); tok != "" && strings.HasPrefix(url, "https://api.github.com/") {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("get %s: %w", url, err)
	}
	if resp.StatusCode/100 != 2 {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("%w: %s for %s", ErrHTTPStatus, resp.Status, url)
	}
	return resp, nil
}

// SHA256 streams the body through the hash. A body cut short of its
// Content-Length is an error, as is one that stalls (ErrStalled).
func (f HTTPFetcher) SHA256(ctx context.Context, url string) (string, error) {
	stall := f.StallTimeout
	if stall == 0 {
		stall = defaultTimeout
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	timer := time.AfterFunc(stall, func() { cancel(ErrStalled) })
	defer timer.Stop()
	resp, err := f.do(ctx, url)
	if err != nil {
		return "", stalled(ctx, err)
	}
	defer func() { _ = resp.Body.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, &resettingReader{r: resp.Body, timer: timer, stall: stall}); err != nil {
		return "", stalled(ctx, fmt.Errorf("read body %s: %w", url, err))
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// stalled names ErrStalled as the cause of err when the stall timer ended the
// request, which by itself reads "context canceled".
func stalled(ctx context.Context, err error) error {
	if cause := context.Cause(ctx); errors.Is(cause, ErrStalled) {
		return cause //nolint:wrapcheck // the sentinel itself
	}
	return err
}

// resettingReader restarts timer whenever r delivers bytes.
type resettingReader struct {
	r     io.Reader
	timer *time.Timer
	stall time.Duration
}

func (s *resettingReader) Read(p []byte) (int, error) {
	n, err := s.r.Read(p)
	if n > 0 {
		s.timer.Reset(s.stall)
	}
	return n, err //nolint:wrapcheck // io.Reader contract: io.EOF must stay bare
}
