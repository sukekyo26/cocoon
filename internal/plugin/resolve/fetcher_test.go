package resolve_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sukekyo26/cocoon/internal/plugin/resolve"
)

// TestHTTPFetcher_Get covers the body contract: a small 2xx body is returned
// verbatim, an oversized body fails fast with ErrBodyTooLarge (rather than
// being silently truncated), and a non-2xx status maps to ErrHTTPStatus.
func TestHTTPFetcher_Get(t *testing.T) {
	t.Parallel()

	t.Run("small_body_ok", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("v1.2.3\n")) //nolint:errcheck // test mock server response
		}))
		t.Cleanup(srv.Close)
		body, err := resolve.HTTPFetcher{Client: srv.Client()}.Get(context.Background(), srv.URL)
		require.NoError(t, err)
		require.Equal(t, "v1.2.3\n", string(body))
	})

	t.Run("oversized_body_fails_fast", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write(make([]byte, 33<<20)) //nolint:errcheck // 33 MiB > maxBody; client closes early so a broken pipe is expected
		}))
		t.Cleanup(srv.Close)
		_, err := resolve.HTTPFetcher{Client: srv.Client()}.Get(context.Background(), srv.URL)
		require.ErrorIs(t, err, resolve.ErrBodyTooLarge)
	})

	t.Run("non_2xx_is_ErrHTTPStatus", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		}))
		t.Cleanup(srv.Close)
		_, err := resolve.HTTPFetcher{Client: srv.Client()}.Get(context.Background(), srv.URL)
		require.ErrorIs(t, err, resolve.ErrHTTPStatus)
	})

	t.Run("sends_user_agent", func(t *testing.T) {
		t.Parallel()
		var gotUA string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotUA = r.Header.Get("User-Agent")
			_, _ = w.Write([]byte("ok")) //nolint:errcheck // test mock server response
		}))
		t.Cleanup(srv.Close)
		_, err := resolve.HTTPFetcher{Client: srv.Client()}.Get(context.Background(), srv.URL)
		require.NoError(t, err)
		// GitHub rejects an empty User-Agent (403); assert cocoon identifies itself.
		require.Contains(t, gotUA, "cocoon")
	})
}

// TestHTTPFetcher_NilClientUsesDefault sends nothing, as the context is already
// canceled: every httptest.Server.Close closes the idle connections of
// http.DefaultTransport, which can break a parallel test that sends through it.
func TestHTTPFetcher_NilClientUsesDefault(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := resolve.HTTPFetcher{}.Get(ctx, "http://127.0.0.1")
	require.ErrorIs(t, err, context.Canceled)
}

// TestHTTPFetcher_Modified pins that the date comes from one HEAD request, and
// that a server that does not tell is no error, unlike one that refuses.
func TestHTTPFetcher_Modified(t *testing.T) {
	t.Parallel()
	const date = "Tue, 08 Dec 2026 16:47:09 GMT"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodHead {
			t.Errorf("method = %s, want HEAD", r.Method)
		}
		switch r.URL.Path {
		case "/dated":
			w.Header().Set("Last-Modified", date)
		case "/garbled":
			w.Header().Set("Last-Modified", "yesterday")
		case "/missing":
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	f := resolve.HTTPFetcher{Client: srv.Client()}
	got, err := f.Modified(t.Context(), srv.URL+"/dated")
	require.NoError(t, err)
	require.Equal(t, date, got.UTC().Format(http.TimeFormat))
	for _, path := range []string{"/undated", "/garbled"} {
		got, err = f.Modified(t.Context(), srv.URL+path)
		require.NoError(t, err)
		require.True(t, got.IsZero())
	}
	_, err = f.Modified(t.Context(), srv.URL+"/missing")
	require.ErrorIs(t, err, resolve.ErrNotFound)
}
