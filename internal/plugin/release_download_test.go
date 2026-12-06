package plugin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// archiveHostRewrite sends every request to the test server. Redirect policy still sees real hosts.
type archiveHostRewrite struct {
	base http.RoundTripper
	addr string
}

func (h archiveHostRewrite) RoundTrip(r *http.Request) (*http.Response, error) {
	clone := r.Clone(r.Context())
	clone.URL.Host = h.addr
	clone.Host = h.addr
	return h.base.RoundTrip(clone)
}

// archiveTestClient returns a TLS test server and a client that uses the production redirect policy.
func archiveTestClient(t *testing.T, handler http.HandlerFunc) *http.Client {
	t.Helper()
	srv := httptest.NewTLSServer(handler)
	t.Cleanup(srv.Close)
	return &http.Client{
		Transport:     archiveHostRewrite{base: srv.Client().Transport, addr: srv.Listener.Addr().String()},
		CheckRedirect: checkReleaseRedirect,
		Timeout:       5 * time.Second,
	}
}

func TestDownloadReleaseArchive(t *testing.T) {
	const body = "archive-bytes"
	ctx := context.Background()

	t.Run("success", func(t *testing.T) {
		client := archiveTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(body))
		})
		got, err := downloadReleaseArchive(ctx, client, testArtifact, 1024)
		if err != nil || string(got) != body {
			t.Fatalf("got %q, %v; want %q", got, err, body)
		}
	})

	t.Run("allowlisted cross-host redirect", func(t *testing.T) {
		client := archiveTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/final" {
				_, _ = w.Write([]byte(body))
				return
			}
			http.Redirect(w, r, "https://objects.githubusercontent.com/final", http.StatusFound)
		})
		got, err := downloadReleaseArchive(ctx, client, testArtifact, 1024)
		if err != nil || string(got) != body {
			t.Fatalf("got %q, %v; want %q", got, err, body)
		}
	})

	redirects := map[string]string{
		"non-allowlisted host": "https://evil.example.com/steal",
		"http downgrade":       "http://objects.githubusercontent.com/steal",
	}
	for name, target := range redirects {
		t.Run("blocked redirect: "+name, func(t *testing.T) {
			var hits atomic.Int32
			client := archiveTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/steal" {
					hits.Add(1)
					_, _ = w.Write([]byte("stolen"))
					return
				}
				http.Redirect(w, r, target, http.StatusFound)
			})
			if _, err := downloadReleaseArchive(ctx, client, testArtifact, 1024); err == nil {
				t.Fatal("expected blocked redirect to fail")
			}
			if n := hits.Load(); n != 0 {
				t.Fatalf("blocked redirect target was requested %d times", n)
			}
		})
	}

	t.Run("non-200 status", func(t *testing.T) {
		client := archiveTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			http.NotFound(w, r)
		})
		if _, err := downloadReleaseArchive(ctx, client, testArtifact, 1024); err == nil {
			t.Fatal("expected status error")
		}
	})

	t.Run("declared oversize", func(t *testing.T) {
		client := archiveTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(strings.Repeat("x", 17)))
		})
		if _, err := downloadReleaseArchive(ctx, client, testArtifact, 16); err == nil {
			t.Fatal("expected oversize error for declared length")
		}
	})

	t.Run("streamed oversize", func(t *testing.T) {
		client := archiveTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			w.(http.Flusher).Flush() // forces chunked encoding, so Content-Length is unknown
			_, _ = w.Write([]byte(strings.Repeat("x", 17)))
		})
		if _, err := downloadReleaseArchive(ctx, client, testArtifact, 16); err == nil {
			t.Fatal("expected oversize error for streamed body")
		}
	})

	t.Run("timeout", func(t *testing.T) {
		client := archiveTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
			}
		})
		client.Timeout = 100 * time.Millisecond
		if _, err := downloadReleaseArchive(ctx, client, testArtifact, 1024); err == nil {
			t.Fatal("expected timeout error")
		}
	})

	t.Run("canceled context", func(t *testing.T) {
		client := archiveTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(body))
		})
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := downloadReleaseArchive(canceled, client, testArtifact, 1024); err == nil {
			t.Fatal("expected cancellation error")
		}
	})

	t.Run("rejects non-release url before network", func(t *testing.T) {
		var hits atomic.Int32
		client := archiveTestClient(t, func(w http.ResponseWriter, r *http.Request) { hits.Add(1) })
		if _, err := downloadReleaseArchive(ctx, client, "https://evil.example.com/a.tar.gz", 1024); err == nil {
			t.Fatal("expected URL policy error")
		}
		if hits.Load() != 0 {
			t.Fatal("request reached network for rejected URL")
		}
	})
}
