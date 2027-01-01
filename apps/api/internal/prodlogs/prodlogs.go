// Package prodlogs reads the log lines of Medi's production services and jobs for its owner (MEDI-904, ADR-0386).
// It only reads: the Source port has one method, and nothing here can write, delete or change a log.
//
// A log line is outside text. It can hold what a caller sent, so every line goes through Redact before anything
// else looks at it, the text filter included. The package doesn't check who asks: the caller must.
package prodlogs

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// MaxRange is the longest time one search may cover.
	MaxRange = 48 * time.Hour
	// MaxLines is the most lines one answer holds.
	MaxLines = 200
	// maxTextRunes is the longest text filter.
	maxTextRunes = 200
	// maxLineRunes is where one line is cut. Cloud Run takes lines of up to 256 KB.
	maxLineRunes = 2000
	// maxPages is the most requests one search makes, of a page each. Google allows 60 a minute for the project.
	maxPages = 10
	// pagingTime is how long a search goes on asking for more pages.
	pagingTime = 20 * time.Second
	// maxSearchTime ends a search, the wait for another one included. The web server gives up after 60 seconds.
	maxSearchTime = 45 * time.Second

	lineCutMark = " [the rest of this line is cut]"
)

var (
	// ErrNoAccess means Cloud Logging refused Medi's service account.
	ErrNoAccess = errors.New("no access to the production logs")
	// ErrUnavailable means Cloud Logging failed, took too long or its request limit is reached.
	ErrUnavailable = errors.New("the production logs can't be read")
)

// InvalidQueryError says what is wrong with a search and what is allowed. No request was made.
type InvalidQueryError struct{ reason string }

func (e *InvalidQueryError) Error() string { return e.reason }

// Service is one Cloud Run service or job.
type Service struct {
	Name string
	// Job is true for a job and false for a service, which Cloud Logging keeps apart.
	Job bool
}

// services are the Cloud Run services and jobs in infra/prod. A test compares the two.
var services = []Service{
	{Name: "medi-api"},
	{Name: "medi-web"},
	{Name: "medi-alerts", Job: true},
	{Name: "medi-benchmark", Job: true},
	{Name: "medi-digest", Job: true},
	{Name: "medi-forecast-check", Job: true},
	{Name: "medi-video-forecast", Job: true},
}

// ServiceNames lists what Query.Service may be.
func ServiceNames() []string {
	names := make([]string, len(services))
	for i, s := range services {
		names[i] = s.Name
	}
	return names
}

// Query is one search.
type Query struct {
	Service string
	// Start and End bound the lines' times, both included.
	Start, End time.Time
	// Text, when set, keeps the lines that hold it, in any case. It is plain text and is never sent to Google.
	Text string
	// MinSeverity, when set, keeps the lines at least this severe and those whose severity is unknown.
	MinSeverity string
}

// Search is what a Source is asked for, one page at a time.
type Search struct {
	Service    Service
	Start, End time.Time
	// MinSeverity leaves out entries that have a lower severity. Entries without one are still returned.
	MinSeverity Severity
	// PageToken is empty for the first page, else the last page's Next.
	PageToken string
}

// Entry is one log entry as the source has it, before Redact.
type Entry struct {
	Time     time.Time
	Severity Severity
	// Request is set for a request log entry; the rest of such an entry is never shown.
	Request *Request
	// Text is the line of a plain text entry.
	Text string
	// Fields is the object of a structured entry.
	Fields map[string]any
}

// Request is what Medi takes from a request log entry. It has no field for a header or an address.
type Request struct {
	Method, URL string
	Status      int
	Duration    time.Duration
}

// Page is one page of entries, newest first. Next is empty when the whole range was searched. A page can be empty
// and still have a Next.
type Page struct {
	Entries []Entry
	Next    string
}

// Source is where the entries come from. Its errors wrap ErrNoAccess or ErrUnavailable and hold no answer's text.
type Source interface {
	Page(ctx context.Context, search Search) (Page, error)
}

// Line is one log line, safe to show.
type Line struct {
	Time     time.Time
	Severity Severity
	Text     string
}

// Result is what a search found.
type Result struct {
	// Lines are newest first, at most MaxLines.
	Lines []Line
	// Cut is true when more lines matched than Lines holds.
	Cut bool
	// Incomplete is true when the search stopped before it reached Start.
	Incomplete bool
	// SearchedBackTo is the oldest entry looked at, zero when there was none.
	SearchedBackTo time.Time
}

// Reader searches the logs, one search at a time: a page can be several MB, and the API has 512 MB for everyone.
type Reader struct {
	source Source
	now    func() time.Time
	turn   chan struct{}
}

// NewReader returns a Reader over source.
func NewReader(source Source, now func() time.Time) *Reader {
	return &Reader{source: source, now: now, turn: make(chan struct{}, 1)}
}

// Read returns the newest lines that match. Its error is an *InvalidQueryError, or wraps ErrNoAccess or
// ErrUnavailable.
func (r *Reader) Read(ctx context.Context, q Query) (Result, error) {
	search, err := q.check()
	if err != nil {
		return Result{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, maxSearchTime)
	defer cancel()
	select {
	case r.turn <- struct{}{}:
		defer func() { <-r.turn }()
	case <-ctx.Done():
		return Result{}, fmt.Errorf("%w: another search is still running", ErrUnavailable)
	}

	text := strings.ToLower(strings.TrimSpace(q.Text))
	stopPaging := r.now().Add(pagingTime)
	var out Result
	for page := 1; ; page++ {
		found, err := r.source.Page(ctx, search)
		if err != nil {
			return Result{}, err
		}
		for _, entry := range found.Entries {
			out.SearchedBackTo = entry.Time
			line := entry.line()
			if !line.Severity.atLeast(search.MinSeverity) || !strings.Contains(strings.ToLower(line.Text), text) {
				continue
			}
			if len(out.Lines) == MaxLines {
				out.Cut = true
				return out, nil
			}
			line.Text = cut(line.Text)
			out.Lines = append(out.Lines, line)
		}
		if found.Next == "" {
			return out, nil
		}
		if page == maxPages || r.now().After(stopPaging) {
			out.Incomplete = true
			return out, nil
		}
		search.PageToken = found.Next
	}
}

// check returns the search for the first page, or what is wrong with the query.
func (q Query) check() (Search, error) {
	invalid := func(format string, args ...any) (Search, error) {
		return Search{}, &InvalidQueryError{reason: fmt.Sprintf(format, args...)}
	}
	search := Search{Start: q.Start, End: q.End}
	for _, s := range services {
		if s.Name == strings.TrimSpace(q.Service) {
			search.Service = s
		}
	}
	switch {
	case search.Service.Name == "":
		return invalid("service must be one of %s", strings.Join(ServiceNames(), ", "))
	case q.End.Before(q.Start):
		return invalid("end must not be before start")
	case q.End.Sub(q.Start) > MaxRange:
		return invalid("start and end must be at most %d hours apart", int(MaxRange.Hours()))
	case utf8.RuneCountInString(q.Text) > maxTextRunes:
		return invalid("text must be at most %d characters", maxTextRunes)
	}
	if strings.TrimSpace(q.MinSeverity) != "" {
		search.MinSeverity = ParseSeverity(q.MinSeverity)
		if search.MinSeverity == Unknown {
			return invalid("minSeverity must be one of %s", strings.Join(severityNames[1:], ", "))
		}
	}
	return search, nil
}

// cut shortens a long line. It runs after Redact, so it can't leave half of an address Redact would have known.
func cut(text string) string {
	if utf8.RuneCountInString(text) <= maxLineRunes {
		return text
	}
	return string([]rune(text)[:maxLineRunes]) + lineCutMark
}
