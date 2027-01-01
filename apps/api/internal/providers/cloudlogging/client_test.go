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

type token string

func (t token) Token(context.Context) (string, error) {
	if t == "" {
		return "", errors.New("metadata server answered 500")
	}
	return string(t), nil
}

var search = prodlogs.Search{
	Service: prodlogs.Service{Name: "medi-digest", Job: true}, PageToken: "page-2", MinSeverity: prodlogs.Warning,
	Start: time.Date(2026, 12, 31, 5, 0, 0, 0, time.FixedZone("", -7*3600)), End: time.Date(2026, 12, 31, 13, 0, 0, 500, time.UTC),
}

func TestPage_GivenASearch_ThenOneReadOfThatJobsLogsNewestFirst(t *testing.T) {
	var sent map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v2/entries:list" || r.Header.Get("Authorization") != "Bearer abc" || r.Header.Get("User-Agent") != "medi (test)" {
			t.Errorf("%s %s %v", r.Method, r.URL, r.Header)
		}
		// Google is asked to leave out the caller's address and browser.
		if got := r.URL.Query().Get("fields"); got != fields || strings.Contains(got, "Ip") || strings.Contains(got, "userAgent") || strings.Contains(got, "httpRequest,") {
			t.Errorf("fields = %s", got)
		}
		if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
			t.Error(err)
		}
		_, _ = io.WriteString(w, `{"nextPageToken":"page-3","entries":[
			{"timestamp":"2026-12-31T12:59:00.123456789Z","severity":"ERROR","textPayload":"a line"},
			{"timestamp":"2026-12-31T12:58:00Z","jsonPayload":{"msg":"b","level":"WARN"}},
			{"timestamp":"2026-12-31T12:57:00Z","severity":"INFO","httpRequest":{"requestMethod":"GET","requestUrl":"https://a.example/x?y=z","status":200,"latency":"0.035s","remoteIp":"203.0.113.7"}}]}`)
	}))
	defer server.Close()
	got, err := NewClient("medi-prod-1", "medi (test)", token("abc"), server.URL+"/v2/entries:list").Page(t.Context(), search)
	if err != nil {
		t.Fatal(err)
	}
	want := prodlogs.Page{Next: "page-3", Entries: []prodlogs.Entry{
		{Time: time.Date(2026, 12, 31, 12, 59, 0, 123456789, time.UTC), Severity: prodlogs.Error, Text: "a line"},
		{Time: time.Date(2026, 12, 31, 12, 58, 0, 0, time.UTC), Fields: map[string]any{"msg": "b", "level": "WARN"}},
		{Time: time.Date(2026, 12, 31, 12, 57, 0, 0, time.UTC), Severity: prodlogs.Info,
			Request: &prodlogs.Request{Method: "GET", URL: "https://a.example/x?y=z", Status: 200, Duration: 35 * time.Millisecond}},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
	wantSent := map[string]any{
		"resourceNames": []any{"projects/medi-prod-1"}, "orderBy": "timestamp desc", "pageSize": 1000.0, "pageToken": "page-2",
		"filter": `resource.type="cloud_run_job" AND resource.labels.job_name="medi-digest" AND ` +
			`logName=("projects/medi-prod-1/logs/run.googleapis.com%2Frequests" OR "projects/medi-prod-1/logs/run.googleapis.com%2Fstdout" OR ` +
			`"projects/medi-prod-1/logs/run.googleapis.com%2Fstderr" OR "projects/medi-prod-1/logs/run.googleapis.com%2Fvarlog%2Fsystem") AND ` +
			`timestamp>="2026-12-31T12:00:00Z" AND timestamp<="2026-12-31T13:00:00.0000005Z" AND (severity>=WARNING OR severity=DEFAULT)`,
	}
	if !reflect.DeepEqual(sent, wantSent) {
		t.Errorf("sent %v\nwant %v", sent, wantSent)
	}
}

func TestFilter_GivenAServiceAndNoSeverity_ThenItsRevisionsAndNoSeverity(t *testing.T) {
	got := NewClient("p", "", token("abc"), "").filter(prodlogs.Search{Service: prodlogs.Service{Name: "medi-api"}})
	if !strings.HasPrefix(got, `resource.type="cloud_run_revision" AND resource.labels.service_name="medi-api" AND `) || strings.Contains(got, "severity") {
		t.Error(got)
	}
}

func TestPage_GivenAFailure_ThenItsKindWithoutGooglesText(t *testing.T) {
	const googlesText = "Permission denied for medi-api@medi-prod-1"
	for name, c := range map[string]struct {
		status int
		body   string
		token  token
		want   error
	}{
		"refused":         {http.StatusForbidden, googlesText, "abc", prodlogs.ErrNoAccess},
		"a dead token":    {http.StatusUnauthorized, googlesText, "abc", prodlogs.ErrNoAccess},
		"over the limit":  {http.StatusTooManyRequests, googlesText, "abc", prodlogs.ErrUnavailable},
		"a bad request":   {http.StatusBadRequest, googlesText, "abc", prodlogs.ErrUnavailable},
		"a redirect":      {http.StatusFound, googlesText, "abc", prodlogs.ErrUnavailable},
		"down":            {http.StatusServiceUnavailable, googlesText, "abc", prodlogs.ErrUnavailable},
		"not JSON":        {http.StatusOK, googlesText, "abc", prodlogs.ErrUnavailable},
		"a huge answer":   {http.StatusOK, strings.Repeat(" ", maxResponseBytes+1), "abc", prodlogs.ErrUnavailable},
		"no access token": {http.StatusOK, "{}", "", prodlogs.ErrUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				requests++
				w.Header().Set("Location", "/elsewhere")
				w.WriteHeader(c.status)
				_, _ = io.WriteString(w, c.body)
			}))
			defer server.Close()
			_, err := NewClient("p", "", c.token, server.URL).Page(t.Context(), search)
			if !errors.Is(err, c.want) || strings.Contains(err.Error(), "Permission") || requests > 1 {
				t.Errorf("%v after %d requests", err, requests)
			}
		})
	}
}

func TestPage_GivenGoogleTakesTooLong_ThenUnavailable(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer server.Close()
	defer close(release)
	client := NewClient("p", "", token("abc"), server.URL)
	client.http.Timeout = 20 * time.Millisecond
	if _, err := client.Page(t.Context(), search); !errors.Is(err, prodlogs.ErrUnavailable) {
		t.Errorf("%v, want ErrUnavailable", err)
	}
}
