// Package cloudlogging reads entries of Medi's Cloud Run services and jobs from Google's Cloud Logging
// (MEDI-904, ADR-0386). It implements prodlogs.Source with one request, entries.list, and has no other.
//
// It asks Google for the few fields prodlogs shows, so a caller's IP address and user agent are never sent to Medi.
// Its errors hold Google's status and never its text.
package cloudlogging

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"medi/internal/prodlogs"
	"medi/internal/providers/httpclient"
)

// EntriesURL is entries.list of the Cloud Logging API v2.
const EntriesURL = "https://logging.googleapis.com/v2/entries:list"

// MadeUpToken is the token the API sends when it runs on the emulators, where it has no service account. The
// made-up-data stack's stand-in (cmd/mockproviders) takes no other, and Google refuses it.
const MadeUpToken = "made-up"

const (
	// requestTimeout bounds one page.
	requestTimeout = 15 * time.Second
	// maxResponseBytes caps one page.
	maxResponseBytes = 16 << 20
	// pageSize is the most entries Google returns in one page.
	pageSize = 1000
	// fields names all that Google may send back.
	fields = "nextPageToken,entries(timestamp,severity,textPayload,jsonPayload,httpRequest(requestMethod,requestUrl,status,latency))"
)

// logNames are the logs Cloud Run writes: its request log, a program's output and the system's own lines, such as
// a container that ran out of memory. The project's audit logs are in none of them.
var logNames = []string{
	"run.googleapis.com%2Frequests", "run.googleapis.com%2Fstdout", "run.googleapis.com%2Fstderr", "run.googleapis.com%2Fvarlog%2Fsystem",
}

// TokenSource gives the access token of Medi's service account.
type TokenSource interface {
	Token(ctx context.Context) (string, error)
}

// Client reads one project's logs.
type Client struct {
	http    *http.Client
	project string
	tokens  TokenSource
	url     string
}

var _ prodlogs.Source = (*Client)(nil)

// NewClient returns a Client for project. An empty address means EntriesURL; tests point it at a local server.
func NewClient(project, userAgent string, tokens TokenSource, address string) *Client {
	hc := httpclient.New(userAgent)
	hc.Timeout = requestTimeout
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if address == "" {
		address = EntriesURL
	}
	return &Client{http: hc, project: project, tokens: tokens, url: address + "?" + url.Values{"fields": {fields}}.Encode()}
}

// Page returns one page of a service's or job's entries, newest first.
func (c *Client) Page(ctx context.Context, search prodlogs.Search) (prodlogs.Page, error) {
	token, err := c.tokens.Token(ctx)
	if err != nil {
		return prodlogs.Page{}, fmt.Errorf("%w: no access token: %w", prodlogs.ErrUnavailable, err)
	}
	body, err := json.Marshal(listRequest{
		ResourceNames: []string{"projects/" + c.project}, Filter: c.filter(search),
		OrderBy: "timestamp desc", PageSize: pageSize, PageToken: search.PageToken,
	})
	if err != nil {
		return prodlogs.Page{}, fmt.Errorf("%w: %w", prodlogs.ErrUnavailable, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(body))
	if err != nil {
		return prodlogs.Page{}, fmt.Errorf("%w: the request could not be built", prodlogs.ErrUnavailable)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return prodlogs.Page{}, fmt.Errorf("%w: %w", prodlogs.ErrUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return prodlogs.Page{}, fmt.Errorf("%w: Cloud Logging answered %d", prodlogs.ErrNoAccess, resp.StatusCode)
	default:
		return prodlogs.Page{}, fmt.Errorf("%w: Cloud Logging answered %d", prodlogs.ErrUnavailable, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return prodlogs.Page{}, fmt.Errorf("%w: read the answer: %w", prodlogs.ErrUnavailable, err)
	}
	if len(data) > maxResponseBytes {
		return prodlogs.Page{}, fmt.Errorf("%w: the answer is over %d bytes", prodlogs.ErrUnavailable, maxResponseBytes)
	}
	var answer listResponse
	if err := json.Unmarshal(data, &answer); err != nil {
		return prodlogs.Page{}, fmt.Errorf("%w: the answer is not the JSON expected", prodlogs.ErrUnavailable)
	}
	page := prodlogs.Page{Next: answer.NextPageToken}
	for _, e := range answer.Entries {
		page.Entries = append(page.Entries, e.entry())
	}
	return page, nil
}

// filter is the search in Cloud Logging's query language. Nothing in it is a person's text: the service comes from
// prodlogs' own list and the rest are times and a severity.
func (c *Client) filter(search prodlogs.Search) string {
	kind, label := "cloud_run_revision", "service_name"
	if search.Service.Job {
		kind, label = "cloud_run_job", "job_name"
	}
	names := make([]string, len(logNames))
	for i, name := range logNames {
		names[i] = fmt.Sprintf("%q", "projects/"+c.project+"/logs/"+name)
	}
	parts := []string{
		fmt.Sprintf("resource.type=%q", kind),
		fmt.Sprintf("resource.labels.%s=%q", label, search.Service.Name),
		"logName=(" + strings.Join(names, " OR ") + ")",
		fmt.Sprintf("timestamp>=%q", search.Start.UTC().Format(time.RFC3339Nano)),
		fmt.Sprintf("timestamp<=%q", search.End.UTC().Format(time.RFC3339Nano)),
	}
	if search.MinSeverity != prodlogs.Unknown {
		// DEFAULT is an entry without a severity, such as each line the API writes: its level is in the line.
		parts = append(parts, fmt.Sprintf("(severity>=%s OR severity=DEFAULT)", strings.ToUpper(search.MinSeverity.String())))
	}
	return strings.Join(parts, " AND ")
}
