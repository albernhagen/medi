// Package prodlogs reads the log lines of Medi's own Cloud Run services and jobs for Medi's owner (MEDI-904,
// ADR-0943). It can only read: Source, its one port, has no way to write, delete or change anything. Every
// line goes through redact.go before it leaves the package.
package prodlogs

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	// MaxLines is how many lines one answer holds.
	MaxLines = 200
	// MaxRange is the longest time range of one search.
	MaxRange = 48 * time.Hour

	// maxPages caps the requests of one search. Cloud Logging allows a project 60 a minute.
	maxPages = 5
	// maxTime bounds a whole search. The web server in front waits 60 seconds.
	maxTime = 45 * time.Second
	// maxFilter is the longest text filter, in characters.
	maxFilter = 200
	// maxLine is where one line's text is cut, in characters.
	maxLine = 2000
)

// Service is one Cloud Run service or job.
type Service struct {
	Name string
	// Job is true for a job. Cloud Logging labels jobs and services differently.
	Job bool
}

// Services are Medi's Cloud Run services and jobs. A test compares them with infra/prod.
var Services = []Service{
	{Name: "medi-api"},
	{Name: "medi-web"},
	{Name: "medi-digest", Job: true},
	{Name: "medi-alerts", Job: true},
	{Name: "medi-video-forecast", Job: true},
	{Name: "medi-forecast-check", Job: true},
	{Name: "medi-benchmark", Job: true},
}

func serviceNames() string {
	names := make([]string, len(Services))
	for i, s := range Services {
		names[i] = s.Name
	}
	return strings.Join(names, ", ")
}

// Query is what the owner asked for. Empty Text and MinSeverity don't filter; a zero To is now.
type Query struct {
	Service     string
	From, To    time.Time
	Text        string
	MinSeverity string
}

// Search is a checked Query, for a Source.
type Search struct {
	Service  Service
	From, To time.Time
	// Text is what the owner typed, to look for in a line as it is shown. A Source narrows by Words instead.
	Text string
	// MinSeverity is Unknown for no minimum.
	MinSeverity Severity
}

// Source is Cloud Logging, or a stand-in. It returns one page of the service's lines in the time range, newest
// first. It may return more than Words and MinSeverity ask for, never fewer: the package checks each line again.
type Source interface {
	Entries(ctx context.Context, search Search, pageToken string) (Page, error)
}

// Page is one page of entries. Next is empty once the whole time range is searched. A page can be empty and
// still have a Next.
type Page struct {
	Entries []Entry
	Next    string
}

// Entry is one log line as it was written, before anything is hidden. It has one of Request, Fields and Text.
type Entry struct {
	Time time.Time
	// Severity is Cloud Logging's own, or Unknown when the entry has none.
	Severity Severity
	// Request is set on the lines Cloud Run writes for each HTTP request.
	Request *Request
	// Fields is a line written as JSON. Numbers are json.Number.
	Fields map[string]any
	Text   string
}

// Request is the part of an HTTP request a line may show. It has no field for a header or an address.
type Request struct {
	Method string
	URL    string
	Status int
	// Duration is 0 when it isn't known.
	Duration time.Duration
}

// Line is one line of the answer, with everything private hidden.
type Line struct {
	Time     time.Time
	Severity Severity
	Text     string
}

// Result is the answer to a Query.
type Result struct {
	Search Search
	// Lines are newest first.
	Lines []Line
	// Cut is true when more than MaxLines matched. Lines then holds the newest.
	Cut bool
	// Incomplete is true when the search stopped before the start of the time range.
	Incomplete bool
}

// ErrNoAccess means Cloud Logging refused Medi's account.
var ErrNoAccess = errors.New("no access to Cloud Logging")

// QueryError is a query that can't be run. Its text says what is allowed.
type QueryError struct{ reason string }

func (e *QueryError) Error() string { return e.reason }

func refuse(format string, args ...any) error {
	return &QueryError{reason: fmt.Sprintf(format, args...)}
}

// Reader runs queries.
type Reader struct {
	source Source
	now    func() time.Time
}

// NewReader returns a Reader over source.
func NewReader(source Source, now func() time.Time) *Reader { return &Reader{source: source, now: now} }

// Read returns the newest lines that match. A *QueryError means that nothing was asked of the Source. Any
// other error is the Source's: ErrNoAccess, or one that means the logs can't be read right now.
func (r *Reader) Read(ctx context.Context, query Query) (Result, error) {
	search, err := query.check(r.now())
	if err != nil {
		return Result{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, maxTime)
	defer cancel()
	result := Result{Search: search, Lines: []Line{}}
	token := ""
	for range maxPages {
		page, err := r.source.Entries(ctx, search, token)
		if err != nil {
			return Result{}, err
		}
		for _, entry := range page.Entries {
			line, ok := search.line(entry)
			if !ok {
				continue
			}
			if len(result.Lines) == MaxLines {
				result.Cut = true
				return result, nil
			}
			result.Lines = append(result.Lines, line)
		}
		if token = page.Next; token == "" {
			return result, nil
		}
	}
	result.Incomplete = true
	return result, nil
}

func (q Query) check(now time.Time) (Search, error) {
	search := Search{From: q.From, To: q.To, Text: strings.TrimSpace(q.Text)}
	for _, s := range Services {
		// "digest" is as clear as "medi-digest".
		if name := strings.ToLower(strings.TrimSpace(q.Service)); name == s.Name || "medi-"+name == s.Name {
			search.Service = s
		}
	}
	if search.Service.Name == "" {
		return Search{}, refuse("service must be one of %s", serviceNames())
	}
	if search.From.IsZero() {
		return Search{}, refuse("from is required: the start of the time range, at most 48 hours before its end")
	}
	if search.To.IsZero() {
		search.To = now
	}
	if search.To.Before(search.From) {
		return Search{}, refuse("the time range ends before it starts: from must be before to, and to is now when it is left out")
	}
	if search.To.Sub(search.From) > MaxRange {
		return Search{}, refuse("the time range can be at most 48 hours")
	}
	if text := strings.TrimSpace(q.MinSeverity); text != "" {
		severity, ok := parseSeverity(text)
		if !ok {
			return Search{}, refuse("minSeverity must be one of DEBUG, INFO, NOTICE, WARNING, ERROR, CRITICAL, ALERT, EMERGENCY")
		}
		search.MinSeverity = severity
	}
	if utf8.RuneCountInString(search.Text) > maxFilter || strings.ContainsFunc(search.Text, unicode.IsControl) {
		return Search{}, refuse("text must be one line of at most %d characters", maxFilter)
	}
	return search, nil
}

var (
	// standsIn is what show writes in place of something else, such as \n for a line break.
	standsIn = regexp.MustCompile(`\[(?:email|ip|request header|hidden|line cut)\]|\\(?:u[0-9a-f]{4}|[a-z])`)
	// word is a word of a shown line. One with "=" or ":" after it may be a field's name.
	word = regexp.MustCompile(`[^\s"'\\{}\[\](),=:]+(?:["\\]*[=:])?`)
	// notText is a value that isn't a string where it was written.
	notText = regexp.MustCompile(`^(?:[\d.eE+-]+s?|true|false|null)$`)
)

// Words are the words of Text that a matching line holds as it was written, in any case. They are fewer than
// Text has: what Medi shows also has field names, numbers and the words for what is hidden.
func (s Search) Words() []string {
	var out []string
	for _, w := range word.FindAllString(standsIn.ReplaceAllString(s.Text, " "), -1) {
		if !strings.HasSuffix(w, "=") && !strings.HasSuffix(w, ":") && !notText.MatchString(w) {
			out = append(out, w)
		}
	}
	return out
}

// line is the entry as the answer shows it, or false when it doesn't match. Text is looked for in what is
// shown, so a search can't be used to guess at what is hidden.
func (s Search) line(entry Entry) (Line, bool) {
	text := show(entry)
	severity := entry.Severity
	if severity == Unknown {
		severity = levelWritten(entry)
	}
	// A line with no level anywhere stays: it may be the one that matters.
	if severity != Unknown && severity < s.MinSeverity {
		return Line{}, false
	}
	if s.Text != "" && !contains(text, s.Text) {
		return Line{}, false
	}
	if runes := []rune(text); len(runes) > maxLine {
		text = string(runes[:maxLine]) + " [line cut]"
	}
	return Line{Time: entry.Time, Severity: severity, Text: text}, true
}

// unquoted drops the quotes and backslashes that a shown field's value can have around and in it.
var unquoted = strings.NewReplacer(`"`, "", `\`, "")

func contains(line, text string) bool {
	line, text = strings.ToLower(line), strings.ToLower(text)
	bare := unquoted.Replace(text)
	return strings.Contains(line, text) || bare != "" && strings.Contains(unquoted.Replace(line), bare)
}
