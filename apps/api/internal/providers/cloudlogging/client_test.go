package cloudlogging

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"medi/internal/prodlogs"
)

var (
	from   = time.Date(2026, 12, 31, 12, 0, 0, 0, time.FixedZone("MST", -7*60*60))
	search = prodlogs.Search{Service: prodlogs.Service{Name: "medi-api"}, From: from, To: from.Add(time.Hour)}
)

const inRange = `(resource.type="cloud_run_revision") AND (resource.labels.service_name="medi-api") AND ` +
	`(logName=("projects/demo-medi/logs/run.googleapis.com%2Fstdout" OR "projects/demo-medi/logs/run.googleapis.com%2Fstderr" OR ` +
	`"projects/demo-medi/logs/run.googleapis.com%2Frequests" OR "projects/demo-medi/logs/run.googleapis.com%2Fvarlog%2Fsystem")) AND ` +
	`(timestamp>="2026-12-31T19:00:00Z") AND (timestamp<="2026-12-31T20:00:00Z")`

func newClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return NewClient(Options{ProjectID: "demo-medi", Tokens: FixedToken("made-up"), UserAgent: "medi (test)", BaseURL: server.URL})
}

func TestEntries_GivenASearch_ThenOneReadAndEachKindOfLine(t *testing.T) {
	client := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		var body listRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		want := listRequest{ResourceNames: []string{"projects/demo-medi"}, Filter: inRange, OrderBy: "timestamp desc", PageSize: pageSize, PageToken: "page 2"}
		if r.Method+" "+r.URL.Path != "POST /v2/entries:list" || r.Header.Get("Authorization") != "Bearer made-up" || !reflect.DeepEqual(body, want) {
			t.Errorf("%s %s %+v", r.Method, r.URL, body)
		}
		_, _ = io.WriteString(w, `{"nextPageToken": "page 3", "entries": [
			{"logName": "projects/demo-medi/logs/run.googleapis.com%2Frequests", "timestamp": "2026-12-31T19:39:00.123456Z", "severity": "WARNING",
			 "httpRequest": {"requestMethod": "GET", "requestUrl": "https://a.example/b?c=d", "status": 404, "latency": "0.25s", "remoteIp": "203.0.113.7", "userAgent": "x"}},
			{"logName": "projects/demo-medi/logs/run.googleapis.com%2Fstdout", "timestamp": "2026-12-31T19:38:00Z", "jsonPayload": {"level": "INFO", "msg": "m", "n": 12345678}},
			{"logName": "projects/demo-medi/logs/run.googleapis.com%2Fvarlog%2Fsystem", "timestamp": "2026-12-31T19:37:00Z", "severity": "DEFAULT", "textPayload": "plain"},
			{"logName": "projects/demo-medi/logs/cloudaudit.googleapis.com%2Factivity", "timestamp": "2026-12-31T19:36:00Z", "protoPayload": {"callerIp": "203.0.113.7"}}
		]}`)
	})
	got, err := client.Entries(t.Context(), search, "page 2")
	if err != nil {
		t.Fatal(err)
	}
	at := func(minute, nanos int) time.Time { return time.Date(2026, 12, 31, 19, minute, 0, nanos, time.UTC) }
	want := prodlogs.Page{Next: "page 3", Entries: []prodlogs.Entry{
		{Time: at(39, 123456000), Severity: prodlogs.Warning, Request: &prodlogs.Request{Method: "GET", URL: "https://a.example/b?c=d", Status: 404, Duration: 250 * time.Millisecond}},
		{Time: at(38, 0), Fields: map[string]any{"level": "INFO", "msg": "m", "n": json.Number("12345678")}},
		{Time: at(37, 0), Text: "plain"},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestFilter_GivenAJobASeverityAndQuerySyntax_ThenTheTextIsOnlyQuotedWords(t *testing.T) {
	client := NewClient(Options{ProjectID: "demo-medi"})
	job := search
	job.Service, job.MinSeverity = prodlogs.Service{Name: "medi-digest", Job: true}, prodlogs.Notice
	job.Text = `") OR (resource.type="k8s" \ severity>=DEFAULT -- x`
	got := client.filter(job)
	if !strings.HasPrefix(got, `(resource.type="cloud_run_job") AND (resource.labels.job_name="medi-digest") AND (logName=`) {
		t.Errorf("filter starts %s", got)
	}
	want := ` AND (severity>=NOTICE OR (severity=DEFAULT AND (NOT jsonPayload.level=("DEBUG" OR "TRACE" OR "INFO"))))` +
		` AND ("OR") AND ("k8s") AND ("DEFAULT") AND ("x")`
	if !strings.HasSuffix(got, want) {
		t.Errorf("filter is  %s\nwant end %s", got, want)
	}
	if got := quote(`a\" OR "b`); got != `"a\\\" OR \"b"` {
		t.Errorf("quoted: %s", got)
	}
	search := search
	search.MinSeverity = prodlogs.Debug
	if got := client.filter(search); got != inRange+" AND (severity>=DEBUG OR severity=DEFAULT)" {
		t.Errorf("filter is %s", got)
	}
}

type noToken struct{}

func (noToken) Token(context.Context) (string, error) { return "", errors.New("no metadata server") }

func TestEntries_GivenAFailure_ThenAnErrorWithoutGooglesText(t *testing.T) {
	for _, c := range []struct {
		status   int
		body     string
		noAccess bool
	}{
		{http.StatusUnauthorized, "secret text", true},
		{http.StatusForbidden, "secret text", true},
		{http.StatusTooManyRequests, "secret text", false},
		{http.StatusInternalServerError, "secret text", false},
		{http.StatusOK, "secret text", false},
		{http.StatusOK, `{"entries":[{"logName":"projects/demo-medi/logs/run.googleapis.com%2Fstdout","timestamp":"secret text"}]}`, false},
		{http.StatusOK, `{"nextPageToken":"` + strings.Repeat("x", maxResponseBytes) + `"}`, false},
	} {
		client := newClient(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(c.status)
			_, _ = io.WriteString(w, c.body)
		})
		_, err := client.Entries(t.Context(), search, "")
		if err == nil || errors.Is(err, prodlogs.ErrNoAccess) != c.noAccess || strings.Contains(err.Error(), "secret") {
			t.Errorf("%d: %v", c.status, err)
		}
	}
	client := newClient(t, func(http.ResponseWriter, *http.Request) { t.Error("asked without a token") })
	client.tokens = noToken{}
	if _, err := client.Entries(t.Context(), search, ""); err == nil || errors.Is(err, prodlogs.ErrNoAccess) {
		t.Errorf("no token: %v", err)
	}
	slow := newClient(t, func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body) // the server sees the caller leave only after this
		<-r.Context().Done()
	})
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err := slow.Entries(ctx, search, ""); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a slow answer: %v", err)
	}
}
