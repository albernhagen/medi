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

// Counter is a summary.CallCounter in memory, one count per day, with the same rules as the
// Firestore adapter. When Err is set, Take returns it and counts nothing, as when Firestore can't
// be read. The zero value is ready to use and safe for concurrent use.
type Counter struct {
	Err error

	mu     sync.Mutex
	counts map[string]int
}

var _ summary.CallCounter = (*Counter)(nil)

// Take records one call on day unless limit are recorded already.
func (c *Counter) Take(_ context.Context, day string, limit int) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Err != nil {
		return 0, c.Err
	}
	if c.counts == nil {
		c.counts = map[string]int{}
	}
	if c.counts[day] >= limit {
		return c.counts[day], summary.ErrLimitReached
	}
	c.counts[day]++
	return c.counts[day], nil
}

// Count returns the calls recorded on day.
func (c *Counter) Count(day string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.counts[day]
}
