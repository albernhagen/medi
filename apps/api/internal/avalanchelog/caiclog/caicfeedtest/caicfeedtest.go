// Package caicfeedtest is a stand-in for CAIC's feed over HTTP, for tests (MEDI-691). It serves caiclogtest's
// made-up avalanches.
package caicfeedtest

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"medi/internal/avalanchelog/caiclog/caiclogtest"
	"medi/internal/providers/caic"
)

// UserAgent is what Client sends.
const UserAgent = "medi-test (+https://example.org/contact)"

// Feed is the stand-in. Page 1 has the made-up avalanches and every other page is empty.
type Feed struct {
	mu           sync.Mutex
	robotsStatus int
	robots       string
	status       int
	observations []byte
	requests     []string
	url          string
}

// New starts a feed with the made-up avalanches, dated around 2026-12-26, and no robots.txt.
func New(t *testing.T) *Feed {
	t.Helper()
	body, err := caiclogtest.Answer(caiclogtest.SampleDay)
	if err != nil {
		t.Fatal(err)
	}
	f := &Feed{robotsStatus: http.StatusNotFound, status: http.StatusOK, observations: body}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	f.url = server.URL
	return f
}

// Client is the real client over the feed.
func (f *Feed) Client() *caic.Client {
	return caic.NewClientWithBaseURL(slog.New(slog.DiscardHandler), UserAgent, f.url)
}

// Robots sets the answer to robots.txt.
func (f *Feed) Robots(status int, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.robotsStatus, f.robots = status, body
}

// Answer sets the status and body of page 1. An empty body keeps the one before.
func (f *Feed) Answer(status int, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status = status
	if body != "" {
		f.observations = []byte(body)
	}
}

// Requests are the paths asked for, each after its User-Agent when that isn't UserAgent.
func (f *Feed) Requests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string{}, f.requests...)
}

func (f *Feed) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	asked := r.URL.RequestURI()
	if agent := r.UserAgent(); agent != UserAgent {
		asked = agent + " " + asked
	}
	f.requests = append(f.requests, asked)
	switch {
	case r.URL.Path == caic.RobotsPath:
		w.WriteHeader(f.robotsStatus)
		_, _ = io.WriteString(w, f.robots)
	case f.status != http.StatusOK:
		w.WriteHeader(f.status)
	case r.URL.Query().Get("page") == "1":
		_, _ = w.Write(f.observations)
	default:
		_, _ = fmt.Fprint(w, "[]")
	}
}
