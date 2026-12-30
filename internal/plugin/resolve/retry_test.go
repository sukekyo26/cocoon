package resolve_test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"testing/iotest"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/plugin"
	"github.com/sukekyo26/cocoon/internal/plugin/resolve"
)

var (
	errReset     = errors.New("connection reset by peer")
	errRedirects = errors.New("stopped after 10 redirects")
)

// answers serves one after the other, the last one from then on: an error, or a
// status whose body is "ok".
type answers struct {
	next  []any
	asked int
}

func (a *answers) RoundTrip(req *http.Request) (*http.Response, error) {
	answer := a.next[min(a.asked, len(a.next)-1)]
	a.asked++
	if err, ok := answer.(error); ok {
		return nil, err
	}
	code, ok := answer.(int)
	if !ok {
		return nil, errNoStub
	}
	return &http.Response{
		StatusCode: code, Status: http.StatusText(code), Header: http.Header{},
		Body: io.NopCloser(strings.NewReader("ok")), ContentLength: 2, Request: req,
	}, nil
}

func fetcherOf(rt http.RoundTripper) resolve.HTTPFetcher {
	return resolve.HTTPFetcher{Client: &http.Client{Transport: rt}}
}

// TestHTTPFetcher_Retry pins which failures are tried again, how often and after
// how long.
func TestHTTPFetcher_Retry(t *testing.T) {
	t.Parallel()
	const all = 3 * time.Second // both waits
	for _, tc := range []struct {
		name    string
		answers []any
		asked   int
		waited  time.Duration
		ok      bool
	}{
		{"ok", []any{200}, 1, 0, true},
		{"502_once", []any{502, 200}, 2, time.Second, true},
		{"502_twice", []any{502, 502, 200}, 3, all, true},
		{"502_stays", []any{502}, 3, all, false},
		{"500", []any{500}, 3, all, false},
		{"connection_twice", []any{errReset, errReset, 200}, 3, all, true},
		{"connection_stays", []any{&net.OpError{Op: "dial", Err: errReset}}, 3, all, false},
		{"404_after_502", []any{502, 404}, 2, time.Second, false},

		{"400", []any{400, 200}, 1, 0, false},
		{"401", []any{401, 200}, 1, 0, false},
		{"403", []any{403, 200}, 1, 0, false},
		{"404", []any{404, 200}, 1, 0, false},
		{"429", []any{429, 200}, 1, 0, false},
		{"timeout", []any{&net.OpError{Op: "dial", Err: os.ErrDeadlineExceeded}, 200}, 1, 0, false},
		{"name", []any{&net.OpError{Op: "dial", Err: &net.DNSError{Err: "no such host", Name: "x.test"}}, 200}, 1, 0, false},
		{"certificate", []any{&tls.CertificateVerificationError{Err: x509.UnknownAuthorityError{}}, 200}, 1, 0, false},
		{"canceled", []any{context.Canceled, 200}, 1, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				up := &answers{next: tc.answers}
				start := time.Now()
				body, err := fetcherOf(up).Get(t.Context(), "https://up.test/x")
				require.Equal(t, tc.ok, err == nil, "err = %v", err)
				if tc.ok {
					require.Equal(t, "ok", string(body))
				}
				require.Equal(t, tc.asked, up.asked)
				require.Equal(t, tc.waited, time.Since(start))
			})
		})
	}
}

// TestHTTPFetcher_RetryByMethod pins that every method of the Fetcher tries again.
func TestHTTPFetcher_RetryByMethod(t *testing.T) {
	t.Parallel()
	const file = "https://up.test/x"
	for name, ask := range map[string]func(context.Context, resolve.Fetcher) error{
		"Get":      func(ctx context.Context, f resolve.Fetcher) error { _, err := f.Get(ctx, file); return err },
		"SHA256":   func(ctx context.Context, f resolve.Fetcher) error { _, err := f.SHA256(ctx, file); return err },
		"Size":     func(ctx context.Context, f resolve.Fetcher) error { _, err := f.Size(ctx, file); return err },
		"Modified": func(ctx context.Context, f resolve.Fetcher) error { _, err := f.Modified(ctx, file); return err },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				up := &answers{next: []any{502, 502, 200}}
				require.NoError(t, ask(t.Context(), fetcherOf(up)))
				require.Equal(t, 3, up.asked)
			})
		})
	}
}

// TestHTTPFetcher_RetryEndsWithTheContext pins that a context that ends during a
// wait ends it, and that the error is the failure, not the context's.
func TestHTTPFetcher_RetryEndsWithTheContext(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 1500*time.Millisecond)
		defer cancel()
		up := &answers{next: []any{502}}
		start := time.Now()
		_, err := fetcherOf(up).Get(ctx, "https://up.test/x")
		require.ErrorIs(t, err, resolve.ErrHTTPStatus)
		require.Equal(t, 2, up.asked)
		require.Equal(t, 1500*time.Millisecond, time.Since(start))
	})
}

// slowPath answers 504 after 20 seconds for /slow, a redirect to itself for /loop,
// and 200 at once for any other path.
type slowPath struct{}

func (slowPath) RoundTrip(req *http.Request) (*http.Response, error) {
	code, header := http.StatusOK, http.Header{}
	switch req.URL.Path {
	case "/slow":
		select {
		case <-req.Context().Done():
			return nil, req.Context().Err() // as a transport may, instead of the cause
		case <-time.After(20 * time.Second):
		}
		code = http.StatusGatewayTimeout
	case "/loop":
		code = http.StatusFound
		header.Set("Location", "/loop")
	}
	return &http.Response{
		StatusCode: code, Status: http.StatusText(code), Header: header, Request: req,
		Body: io.NopCloser(strings.NewReader("2.0.0")), ContentLength: 5,
	}, nil
}

// TestHTTPFetcher_SlowErrorIsNotATimeout pins that when the time runs out in a later
// attempt, the error is the answer of the one before.
func TestHTTPFetcher_SlowErrorIsNotATimeout(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := fetcherOf(slowPath{})
		var status *resolve.StatusError
		_, err := f.Get(t.Context(), "https://up.test/slow")
		require.ErrorAs(t, err, &status)
		require.Equal(t, http.StatusGatewayTimeout, status.Code)
		_, err = f.SHA256(t.Context(), "https://up.test/slow")
		require.NotErrorIs(t, err, resolve.ErrStalled)
		require.ErrorAs(t, err, &status)
		f.StallTimeout = 10 * time.Second
		_, err = f.SHA256(t.Context(), "https://up.test/slow")
		require.ErrorIs(t, err, resolve.ErrStalled, "no answer at all")
	})
}

// TestResolver_AsksAgainAfterAFailureOfOneURL pins, with the production Fetcher, that
// a slow error and a loop of redirects leave the other URLs of the host alone.
func TestResolver_AsksAgainAfterAFailureOfOneURL(t *testing.T) {
	t.Parallel()
	for _, path := range []string{"/slow", "/loop"} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				r := resolve.New(fetcherOf(slowPath{}))
				_, err := r.Resolve(t.Context(), latestText("a", "https://up.test"+path))
				require.Error(t, err)
				res, err := r.Resolve(t.Context(), latestText("b", "https://up.test/latest"))
				require.NoError(t, err)
				require.Equal(t, "2.0.0", res.Version)
			})
		})
	}
}

// cutBody answers 200 with a body that breaks off.
type cutBody struct{ asked int }

func (c *cutBody) RoundTrip(req *http.Request) (*http.Response, error) {
	c.asked++
	return &http.Response{
		StatusCode: http.StatusOK, Status: "200 OK", Header: http.Header{}, Request: req, ContentLength: -1,
		Body: io.NopCloser(io.MultiReader(strings.NewReader("half"), iotest.ErrReader(errReset))),
	}, nil
}

// TestHTTPFetcher_NoRetryOnceTheBodyStarted pins that a body that breaks off is not
// downloaded again.
func TestHTTPFetcher_NoRetryOnceTheBodyStarted(t *testing.T) {
	t.Parallel()
	up := &cutBody{}
	_, err := fetcherOf(up).SHA256(t.Context(), "https://up.test/x")
	require.ErrorIs(t, err, errReset)
	_, err = fetcherOf(up).Get(t.Context(), "https://up.test/x")
	require.ErrorIs(t, err, errReset)
	require.Equal(t, 2, up.asked)
}

// urlCounter counts the Gets by URL.
type urlCounter struct {
	mapFetcher
	gets map[string]int
}

func (c *urlCounter) Get(ctx context.Context, rawURL string) ([]byte, error) {
	c.gets[rawURL]++
	return c.mapFetcher.Get(ctx, rawURL)
}

func latestText(id, rawURL string) resolve.Request {
	return resolve.Request{ID: id, IsLatest: true, Source: &plugin.VersionSource{
		Latest: plugin.LatestSpec{Type: plugin.LatestText, URL: rawURL},
	}}
}

// TestResolver_AsksAnUnreachableHostOnce pins after which failures of one plugin its
// host is not asked for the next, and that the error then is the same one with the
// URL that was not asked.
func TestResolver_AsksAnUnreachableHostOnce(t *testing.T) {
	t.Parallel()
	const api = "https://api.github.com/repos/acme/"
	status := func(code int) func(string) error {
		return func(rawURL string) error {
			return &resolve.StatusError{Code: code, Status: http.StatusText(code), URL: rawURL}
		}
	}
	failsWith := func(cause error) func(string) error {
		return func(rawURL string) error { return &url.Error{Op: "Get", URL: rawURL, Err: cause} }
	}
	noAnswer := failsWith(&net.OpError{Op: "dial", Err: errReset})
	for _, tc := range []struct {
		name, first, second string
		fail                func(string) error
		again               bool
	}{
		{"no_answer", "https://up.test/a", "https://up.test/b", noAnswer, false},
		{"timeout", "https://up.test/a", "https://up.test/b", failsWith(context.DeadlineExceeded), false},
		{"name", "https://up.test/a", "https://up.test/b", failsWith(&net.DNSError{Err: "no such host", Name: "up.test"}), false},
		{
			"certificate", "https://up.test/a", "https://up.test/b",
			failsWith(&tls.CertificateVerificationError{Err: x509.UnknownAuthorityError{}}), false,
		},
		{"redirect_loop", "https://up.test/a", "https://up.test/b", failsWith(errRedirects), true},
		{"no_answer_other_host", "https://up.test/a", "https://other.test/b", noAnswer, true},
		{
			"no_answer_after_redirect", "https://up.test/a", "https://up.test/b",
			func(string) error { return noAnswer("https://files.test/a") }, true,
		},
		{"api_401", api + "a", api + "b", status(401), true},
		{"api_403", api + "a", api + "b", status(403), true},
		{"api_429", api + "a", api + "b", status(429), true},
		{"api_502", api + "a", api + "b", status(502), true},
		{"body", "https://up.test/a", "https://up.test/b", func(string) error { return errReset }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := &urlCounter{
				gets:   map[string]int{},
				bodies: map[string]string{tc.second: "2.0.0"}, errs: map[string]error{tc.first: tc.fail(tc.first)},
			}
			r := resolve.New(f)
			_, err := r.Resolve(t.Context(), latestText("a", tc.first))
			require.EqualError(t, err, "a: "+tc.fail(tc.first).Error())
			res, err := r.Resolve(t.Context(), latestText("b", tc.second))
			if tc.again {
				require.NoError(t, err)
				require.Equal(t, "2.0.0", res.Version)
				return
			}
			require.Zero(t, f.gets[tc.second])
			require.EqualError(t, err, "b: "+tc.fail(tc.second).Error())
			_, err = resolve.New(f).Resolve(t.Context(), latestText("b", tc.second))
			require.NoError(t, err, "another run asks again")
		})
	}
}

// TestResolver_FailedHeadSaysNothingOfTheHost pins that a host whose HEAD failed is
// still asked, as some servers answer only a GET.
func TestResolver_FailedHeadSaysNothingOfTheHost(t *testing.T) {
	t.Parallel()
	const file, latest = "https://up.test/file", "https://up.test/latest"
	r := resolve.New(mapFetcher{
		bodies: map[string]string{latest: "2.0.0"},
		errs:   map[string]error{"size:" + file: &url.Error{Op: "Head", URL: file, Err: &net.OpError{Op: "dial", Err: errReset}}},
	})
	res, err := r.Resolve(t.Context(), resolve.Request{ID: "a", Version: "1", Arches: []string{"amd64"}, Source: &plugin.VersionSource{
		Checksum: plugin.ChecksumSpec{Type: plugin.ChecksumDownload, AssetURL: file},
	}})
	require.NoError(t, err)
	require.Equal(t, []string{"amd64"}, res.Unavailable)
	res, err = r.Resolve(t.Context(), latestText("b", latest))
	require.NoError(t, err)
	require.Equal(t, "2.0.0", res.Version)
}
