// Package caicfeedtest is a stand-in for CAIC's feed over HTTP, for tests (MEDI-691, MEDI-763). It serves
// caiclogtest's made-up avalanches and field reports.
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

// Feed is the stand-in. Page 1 of each list has the made-up records and every other page is empty, unless
// AnswerOlderReports says otherwise.
type Feed struct {
	mu           sync.Mutex
	robotsStatus int
	robots       string
	status       int
	observations []byte
	reports      []byte
	olderReports []byte
	requests     []string
	url          string
}

// New starts a feed with the made-up records, dated around 2026-12-26, and no robots.txt.
func New(t *testing.T) *Feed {
	t.Helper()
	body, err := caiclogtest.Answer(caiclogtest.SampleDay)
	if err != nil {
		t.Fatal(err)
	}
	reports, err := caiclogtest.Reports(caiclogtest.SampleDay)
	if err != nil {
		t.Fatal(err)
	}
	f := &Feed{robotsStatus: http.StatusNotFound, status: http.StatusOK, observations: body, reports: reports}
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

// AnswerReports sets the body of page 1 of the field reports.
func (f *Feed) AnswerReports(body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reports = []byte(body)
}

// AnswerOlderReports sets the body of every page of the field reports after the first.
func (f *Feed) AnswerOlderReports(body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.olderReports = []byte(body)
}

// Answer sets the status of every list and the body of page 1 of the avalanches. An empty body keeps the one
// before.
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
	case r.URL.Path == "/api/v2/observation_reports" && r.URL.Query().Get("page") != "1" && f.olderReports != nil:
		_, _ = w.Write(f.olderReports)
	case r.URL.Query().Get("page") != "1":
		_, _ = fmt.Fprint(w, "[]")
	case r.URL.Path == "/api/v2/observation_reports":
		_, _ = w.Write(f.reports)
	default:
		_, _ = w.Write(f.observations)
	}
}
