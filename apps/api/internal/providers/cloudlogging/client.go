// Package cloudlogging reads log entries from Google Cloud Logging's REST API (MEDI-904, ADR-0943). It
// implements prodlogs.Source with one method of that API, entries.list, which only reads.
//
// Its errors hold an HTTP status or a connection error, never Google's text, the filter or the token.
package cloudlogging

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"medi/internal/prodlogs"
	"medi/internal/providers/httpclient"
)

// BaseURL is Cloud Logging's API.
const BaseURL = "https://logging.googleapis.com"

const (
	// pageSize is over prodlogs.MaxLines, so most searches are one request.
	pageSize = 300
	// maxResponseBytes caps one page. A line of Medi's is well under 2 KB.
	maxResponseBytes = 8 << 20
)

// logs are the logs a Cloud Run service or job writes to: its output, its requests and what Cloud Run says
// about its container. Google's audit logs carry the same labels, and hold emails and callers' addresses.
var logs = []string{"stdout", "stderr", "requests", "varlog/system"}

// Tokens gives the access token of each request.
type Tokens interface {
	Token(ctx context.Context) (string, error)
}

// FixedToken is the made-up token for a stand-in. Never put a real one in code.
type FixedToken string

// Token returns the made-up token.
func (t FixedToken) Token(context.Context) (string, error) { return string(t), nil }

// Options sets up a Client.
type Options struct {
	// ProjectID is the one project whose logs are read.
	ProjectID string
	Tokens    Tokens
	UserAgent string
	// BaseURL replaces BaseURL, for tests.
	BaseURL string
}

// Client is a prodlogs.Source over Cloud Logging.
type Client struct {
	http    *http.Client
	project string
	tokens  Tokens
	baseURL string
}

var _ prodlogs.Source = (*Client)(nil)

// NewClient returns a Client. It makes no request.
func NewClient(opts Options) *Client {
	base := opts.BaseURL
	if base == "" {
		base = BaseURL
	}
	return &Client{http: httpclient.New(opts.UserAgent), project: "projects/" + opts.ProjectID, tokens: opts.Tokens, baseURL: base}
}

// Entries reads one page of the search.
func (c *Client) Entries(ctx context.Context, search prodlogs.Search, pageToken string) (prodlogs.Page, error) {
	token, err := c.tokens.Token(ctx)
	if err != nil {
		return prodlogs.Page{}, fmt.Errorf("cloud logging: get an access token: %w", err)
	}
	body, err := json.Marshal(listRequest{
		ResourceNames: []string{c.project}, Filter: c.filter(search), OrderBy: "timestamp desc", PageSize: pageSize, PageToken: pageToken,
	})
	if err != nil {
		return prodlogs.Page{}, errors.New("cloud logging: the request could not be written")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v2/entries:list", bytes.NewReader(body))
	if err != nil {
		return prodlogs.Page{}, errors.New("cloud logging: the request could not be built")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := c.http.Do(req)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return prodlogs.Page{}, fmt.Errorf("cloud logging: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return prodlogs.Page{}, fmt.Errorf("cloud logging answered %d: %w", resp.StatusCode, prodlogs.ErrNoAccess)
	default:
		return prodlogs.Page{}, fmt.Errorf("cloud logging answered %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return prodlogs.Page{}, fmt.Errorf("cloud logging: read the answer: %w", err)
	}
	if len(data) > maxResponseBytes {
		return prodlogs.Page{}, errors.New("cloud logging: the answer is too long")
	}
	return c.page(data)
}

// page reads an answer. A JSON error can quote a log line, so it isn't passed on.
func (c *Client) page(data []byte) (prodlogs.Page, error) {
	var answer listResponse
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&answer); err != nil {
		return prodlogs.Page{}, errors.New("cloud logging: the answer can't be read")
	}
	page := prodlogs.Page{Next: answer.NextPageToken}
	names := c.logNames()
	for _, e := range answer.Entries {
		if !slices.Contains(names, e.LogName) {
			continue
		}
		at, err := time.Parse(time.RFC3339Nano, e.Timestamp)
		if err != nil {
			return prodlogs.Page{}, errors.New("cloud logging: a line's time can't be read")
		}
		entry := prodlogs.Entry{Time: at, Severity: prodlogs.ParseSeverity(e.Severity), Text: e.TextPayload, Fields: e.JSONPayload}
		if r := e.HTTPRequest; r != nil {
			// An unknown duration is left out of the line.
			duration, _ := time.ParseDuration(r.Latency)
			entry.Request = &prodlogs.Request{Method: r.RequestMethod, URL: r.RequestURL, Status: r.Status, Duration: duration}
		}
		page.Entries = append(page.Entries, entry)
	}
	return page, nil
}

func (c *Client) logNames() []string {
	names := make([]string, len(logs))
	for i, name := range logs {
		names[i] = c.project + "/logs/run.googleapis.com%2F" + url.PathEscape(name)
	}
	return names
}

// filter is the search in Cloud Logging's query language. Every part is in brackets and joined with AND, and
// each of the owner's words is a quoted string, so no text can widen the search past the service and the time range.
func (c *Client) filter(search prodlogs.Search) string {
	resource, label := "cloud_run_revision", "service_name"
	if search.Service.Job {
		resource, label = "cloud_run_job", "job_name"
	}
	parts := []string{
		"resource.type=" + quote(resource),
		"resource.labels." + label + "=" + quote(search.Service.Name),
		"logName=" + anyOf(c.logNames()),
		"timestamp>=" + quote(search.From.UTC().Format(time.RFC3339Nano)),
		"timestamp<=" + quote(search.To.UTC().Format(time.RFC3339Nano)),
	}
	if search.MinSeverity != prodlogs.Unknown {
		minimum := "severity>=" + search.MinSeverity.String()
		// The lines without a severity of Google's own are wanted too, except the ones whose own level is known
		// to be lower: Medi's API writes thousands.
		if below := search.MinSeverity.LevelsBelow(); len(below) > 0 {
			minimum += " OR (severity=DEFAULT AND (NOT jsonPayload.level=" + anyOf(below) + "))"
		} else {
			minimum += " OR severity=DEFAULT"
		}
		parts = append(parts, minimum)
	}
	for _, word := range search.Words() {
		// A quoted string alone is looked for in every field, in any case.
		parts = append(parts, quote(word))
	}
	return "(" + strings.Join(parts, ") AND (") + ")"
}

func anyOf(values []string) string {
	quoted := make([]string, len(values))
	for i, value := range values {
		quoted[i] = quote(value)
	}
	return "(" + strings.Join(quoted, " OR ") + ")"
}

var escapes = strings.NewReplacer(`\`, `\\`, `"`, `\"`)

// quote writes a string of the query language. Its only special characters are the quote and the backslash.
func quote(text string) string { return `"` + escapes.Replace(text) + `"` }
