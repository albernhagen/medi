package usgs

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestClientSendsUserAgent(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("User-Agent")
		_, _ = w.Write([]byte("{}"))
	}))
	defer srv.Close()

	c := NewClient(slog.New(slog.NewTextHandler(io.Discard, nil)), "medi-test (https://example.org/contact)")
	c.baseURL = srv.URL
	// The decoded result doesn't matter; the header the server saw does.
	_, _ = c.GetElevationPoint(1, 2)

	if got != "medi-test (https://example.org/contact)" {
		t.Errorf("User-Agent = %q", got)
	}
}

func TestClientTimesOutAfterEightSeconds(t *testing.T) {
	c := NewClient(slog.New(slog.NewTextHandler(io.Discard, nil)), "medi-test")
	if c.httpClient.Timeout != 8*time.Second {
		t.Errorf("Timeout = %v, want 8s", c.httpClient.Timeout)
	}
}

func TestClientGivenSlowServer_ThenFailsAtItsTimeout(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)

	c := NewClient(slog.New(slog.NewTextHandler(io.Discard, nil)), "medi-test")
	c.baseURL = srv.URL
	c.httpClient.Timeout = 50 * time.Millisecond
	if _, err := c.GetElevationPoint(39.1, -107.6); err == nil {
		t.Error("want a timeout error")
	}
}
