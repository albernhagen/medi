// Package summary owns the port for AI-written summaries (MEDI-181, ADR-0075). Writer (MEDI-182)
// builds the prompt from a bundle, asks the summarizer and checks its answer; only cmd/summarize calls
// it so far. The Claude adapter lives in internal/providers/anthropic; the daily call count lives in
// Firestore through internal/summary/firestorecalls; summarytest has fakes for both. Service
// (MEDI-184, ADR-0084, store.go) keeps the latest summary per share key, and one copy per share key and
// local date (ADR-0254), in a Store, whose Firestore adapter is internal/summary/firestoresummaries.
package summary

import (
	"context"
	"errors"
)

// ErrNotConfigured means the summarizer has no API key, so it never makes a request.
var ErrNotConfigured = errors.New("summarizer not configured")

// ErrNoSummary means the model answered but its answer must not be shown: it refused, or it hit
// the max_tokens cap and the text is cut off. The Result still carries the token counts, because
// they were spent.
var ErrNoSummary = errors.New("no summary")

// ErrUnavailable means the model could not be reached, or answered with an error, after the
// adapter's one retry.
var ErrUnavailable = errors.New("summarizer unavailable")

// ErrNoCallCount comes with ErrUnavailable when the day's call count could not be read or written, so no
// request was sent.
var ErrNoCallCount = errors.New("daily call count unavailable")

// ErrLimitReached means the adapter made no request because it would pass one of its spend limits: the
// day's request cap, or the size cap on one prompt.
var ErrLimitReached = errors.New("summarizer limit reached")

// Request is one summary to write. Prompt is the untrusted text to summarise; System holds Medi's
// own instructions and never includes untrusted text.
type Request struct {
	System string
	Prompt string
}

// Result is a summary and what it cost.
type Result struct {
	Text         string
	InputTokens  int
	OutputTokens int
}

// CallCounter counts summarizer calls per UTC day in storage every API instance shares, so the
// daily cap holds across restarts and instances (MEDI-183, ADR-0079).
type CallCounter interface {
	// Take records one call on day ("2006-01-02", UTC) if fewer than limit are recorded, and returns
	// the day's count with it. At the limit it records nothing and returns the count with
	// ErrLimitReached. Any other error means the count could not be read or written: make no call.
	Take(ctx context.Context, day string, limit int) (int, error)
}

// Summarizer writes one summary. It returns ErrNotConfigured, ErrNoSummary, ErrUnavailable or
// ErrLimitReached (possibly wrapped) when there is no summary to show.
type Summarizer interface {
	Summarize(ctx context.Context, req Request) (Result, error)
}
