// Package summarytest has a fake summary.Summarizer for domain tests: no network, no API key.
package summarytest

import (
	"context"
	"sync"

	"medi/internal/summary"
)

// Fake is a summary.Summarizer that returns Result and Err, and records each request. The zero
// value returns an empty Result and no error. Safe for concurrent use.
type Fake struct {
	Result summary.Result
	Err    error

	mu       sync.Mutex
	requests []summary.Request
}

var _ summary.Summarizer = (*Fake)(nil)

// Summarize records req and returns f.Result and f.Err.
func (f *Fake) Summarize(_ context.Context, req summary.Request) (summary.Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, req)
	return f.Result, f.Err
}

// Requests returns a copy of every request Summarize got, in order.
func (f *Fake) Requests() []summary.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]summary.Request(nil), f.requests...)
}
