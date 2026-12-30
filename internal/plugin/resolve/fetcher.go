package resolve

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

// ErrHTTPStatus lets callers match a non-2xx response via errors.Is rather
// than pattern-matching the wrapped status message.
var ErrHTTPStatus = errors.New("resolve: unexpected http status")

// ErrNotFound is the ErrHTTPStatus of a 404 or 410: the file does not exist, as
// opposed to a server that fails or refuses to answer.
var ErrNotFound = fmt.Errorf("%w", ErrHTTPStatus)

// StatusError is a non-2xx response. It is ErrHTTPStatus, and ErrNotFound for a
// 404 or 410.
type StatusError struct {
	Code   int
	Status string // "404 Not Found"
	URL    string // as requested, before any redirect
	// TokenSent reports whether GITHUB_TOKEN was sent with the request.
	TokenSent bool
}

// Error renders the status and the URL.
func (e *StatusError) Error() string { return e.Status + ": " + e.URL }

// Unwrap returns the sentinel of the status.
func (e *StatusError) Unwrap() error {
	if e.Code == http.StatusNotFound || e.Code == http.StatusGone {
		return ErrNotFound
	}
	return ErrHTTPStatus
}

// FromGitHubAPI reports whether the request went to api.github.com, the only
// host that counts requests against GITHUB_TOKEN.
func (e *StatusError) FromGitHubAPI() bool { return strings.HasPrefix(e.URL, githubAPI) }

// refusesAll reports whether the GitHub API will refuse any other request too. A
// 403 of a request with a token is not such a one: the token may only lack access
// to that repository.
func (e *StatusError) refusesAll() bool {
	switch e.Code {
	case http.StatusUnauthorized, http.StatusTooManyRequests:
		return e.FromGitHubAPI()
	case http.StatusForbidden:
		return e.FromGitHubAPI() && !e.TokenSent
	default:
		return false
	}
}

// ErrBodyTooLarge is returned when a response exceeds maxBody. Get reads
// maxBody+1 bytes and checks the length so an oversized or misconfigured
// endpoint fails fast here instead of being silently truncated and surfacing
// as a confusing downstream parse error.
var ErrBodyTooLarge = errors.New("resolve: response body exceeds size limit")

// ErrNoSize is returned by Size when the server does not report one.
var ErrNoSize = errors.New("resolve: server reports no size")

// ErrStalled is returned by SHA256 when the server sends nothing for a while.
var ErrStalled = errors.New("resolve: download stalled")

const (
	// defaultTimeout caps a single GET when the caller's context carries no
	// deadline so a stalled upstream cannot freeze `cocoon lock`.
	defaultTimeout = 30 * time.Second
	// maxBody bounds a response read so a hostile or misconfigured endpoint
	// cannot exhaust memory. A page of GitHub releases with many assets (codex)
	// takes about 7 MB.
	maxBody = 32 << 20 // 32 MiB
	// userAgent identifies cocoon to upstreams. GitHub's REST API rejects a
	// request with no User-Agent (403), so relying on the implicit Go default
	// is fragile; send a stable, identifying string on every request.
	userAgent = "cocoon (+https://github.com/sukekyo26/cocoon)"
	githubAPI = "https://api.github.com/"
)

// identity asks for the file itself. Some servers (dl.google.com) gzip a file
// for a client that accepts it, and Go's transport accepts it unless told: the
// reported size is then that of the gzip, or missing, so a cut download goes
// unnoticed.
const identity = "identity"

// retryDelays are the waits before the attempts after the first one.
var retryDelays = [...]time.Duration{time.Second, 2 * time.Second}

// Fetcher performs HTTP requests. Tests inject a fake so the resolver runs with
// zero network. An error names the URL once; callers do not add it.
type Fetcher interface {
	// Get returns the 2xx response body, which is small.
	Get(ctx context.Context, url string) ([]byte, error)
	// SHA256 returns the hex digest of the 2xx response body, of any size,
	// without keeping it.
	SHA256(ctx context.Context, url string) (string, error)
	// Size returns the size in bytes of the file SHA256 would download, without
	// downloading it.
	Size(ctx context.Context, url string) (int64, error)
	// Modified returns when the file at url last changed, without downloading it,
	// or the zero time when the server does not tell.
	Modified(ctx context.Context, url string) (time.Time, error)
}

// HTTPFetcher is the production Fetcher. A nil Client uses http.DefaultClient.
// A request that failed in a way that may pass (temporary) is sent again, up to
// two times, until the response starts: a body that breaks off is an error.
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

// Get issues the request and returns the body. A non-2xx status is a
// StatusError, a transport error a *url.Error.
func (f HTTPFetcher) Get(ctx context.Context, url string) ([]byte, error) {
	ctx, cancel := withDefaultTimeout(ctx)
	defer cancel()
	resp, err := f.do(ctx, http.MethodGet, url, "")
	if err != nil {
		return nil, err
	}
	defer closeBody(resp)
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, fmt.Errorf("read body %s: %w", url, err)
	}
	if int64(len(body)) > maxBody {
		return nil, fmt.Errorf("%w: %s (limit %d bytes)", ErrBodyTooLarge, url, maxBody)
	}
	return body, nil
}

// Size asks with one HEAD request. A server that reports no size is ErrNoSize.
func (f HTTPFetcher) Size(ctx context.Context, url string) (int64, error) {
	ctx, cancel := withDefaultTimeout(ctx)
	defer cancel()
	resp, err := f.do(ctx, http.MethodHead, url, identity)
	if err != nil {
		return 0, err
	}
	closeBody(resp)
	if resp.ContentLength <= 0 {
		return 0, fmt.Errorf("%w: %s", ErrNoSize, url)
	}
	return resp.ContentLength, nil
}

// Modified asks with one HEAD request. A missing or unreadable Last-Modified is
// the zero time.
func (f HTTPFetcher) Modified(ctx context.Context, url string) (time.Time, error) {
	ctx, cancel := withDefaultTimeout(ctx)
	defer cancel()
	resp, err := f.do(ctx, http.MethodHead, url, identity)
	if err != nil {
		return time.Time{}, err
	}
	closeBody(resp)
	modified, err := http.ParseTime(resp.Header.Get("Last-Modified"))
	if err != nil {
		return time.Time{}, nil
	}
	return modified, nil
}

// closeBody drops the error: a body is only read, so closing it loses nothing.
func closeBody(resp *http.Response) {
	_ = resp.Body.Close() //nolint:errcheck // see above
}

// withDefaultTimeout gives ctx the defaultTimeout when it has no deadline.
func withDefaultTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if _, ok := ctx.Deadline(); ok {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, defaultTimeout)
}

// do issues the request, again after a temporary failure, and returns the 2xx
// response, whose body the caller closes. An empty acceptEncoding leaves
// compression to Go's transport.
func (f HTTPFetcher) do(ctx context.Context, method, url, acceptEncoding string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/vnd.github+json, */*")
	if acceptEncoding != "" {
		req.Header.Set("Accept-Encoding", acceptEncoding)
	}
	tok := os.Getenv("GITHUB_TOKEN")
	sendToken := tok != "" && strings.HasPrefix(url, githubAPI)
	if sendToken {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	for _, delay := range retryDelays {
		resp, err := f.send(req, sendToken)
		if err == nil || !temporary(err) {
			return resp, err
		}
		select {
		case <-ctx.Done():
			return nil, err
		case <-time.After(delay):
		}
	}
	return f.send(req, sendToken)
}

// send issues req once.
func (f HTTPFetcher) send(req *http.Request, tokenSent bool) (*http.Response, error) {
	client := f.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req) //nolint:gosec // asking the URLs a plugin declares is what cocoon lock is for
	if err != nil {
		return nil, err //nolint:wrapcheck // a *url.Error, which names the method and the URL
	}
	if resp.StatusCode/100 != 2 {
		closeBody(resp)
		return nil, &StatusError{
			Code: resp.StatusCode, Status: resp.Status, URL: req.URL.String(), TokenSent: tokenSent,
		}
	}
	return resp, nil
}

// temporary reports whether the request that failed with err may succeed a moment
// later. It names the failures that do not, as those of a broken connection come
// in many shapes. A timeout is one: the wait was long already.
func temporary(err error) bool {
	if status, ok := errors.AsType[*StatusError](err); ok {
		return status.Code >= http.StatusInternalServerError
	}
	var timeout net.Error
	var name *net.DNSError
	var certificate *tls.CertificateVerificationError
	return !errors.Is(err, context.Canceled) &&
		(!errors.As(err, &timeout) || !timeout.Timeout()) &&
		!errors.As(err, &name) && !errors.As(err, &certificate)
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
	resp, err := f.do(ctx, http.MethodGet, url, identity)
	if err != nil {
		return "", stalled(ctx, url, err)
	}
	defer closeBody(resp)
	h := sha256.New()
	if _, err := io.Copy(h, &resettingReader{r: resp.Body, timer: timer, stall: stall}); err != nil {
		return "", stalled(ctx, url, fmt.Errorf("read body %s: %w", url, err))
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// stalled names ErrStalled as the cause of err when the stall timer ended the
// request, which by itself reads "context canceled".
func stalled(ctx context.Context, url string, err error) error {
	if cause := context.Cause(ctx); errors.Is(cause, ErrStalled) {
		return fmt.Errorf("%w: %s", cause, url)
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
