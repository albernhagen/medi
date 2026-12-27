// Package summary owns the port for AI-written summaries (MEDI-181, ADR-0075). Writer (MEDI-182)
// builds the prompt from a bundle, asks the summarizer and checks its answer; only cmd/summarize calls
// it so far. The Claude adapter lives in internal/providers/anthropic; summarytest has a fake for
// domain tests.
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

// Summarizer writes one summary. It returns ErrNotConfigured, ErrNoSummary, ErrUnavailable or
// ErrLimitReached (possibly wrapped) when there is no summary to show.
type Summarizer interface {
	Summarize(ctx context.Context, req Request) (Result, error)
}
