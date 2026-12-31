package nws

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestClientSendsUserAgent(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("User-Agent")
		_, _ = w.Write([]byte("{}"))
	}))
	defer srv.Close()

	c := NewClient(slog.New(slog.NewTextHandler(io.Discard, nil)), "medi-test (https://example.org/contact)")
	c.baseURL = srv.URL
	// The decoded result doesn't matter; the header the server saw does.
	_, _ = c.GetPoint(1, 2)

	if got != "medi-test (https://example.org/contact)" {
		t.Errorf("User-Agent = %q", got)
	}
}

func TestClientReports404AsNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"title":"Data Unavailable For Requested Point"}`, http.StatusNotFound)
	}))
	defer srv.Close()

	c := NewClient(slog.New(slog.NewTextHandler(io.Discard, nil)), "medi-test")
	c.baseURL = srv.URL
	if _, err := c.GetPoint(51.18, -115.57); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetPoint error = %v, want ErrNotFound", err)
	}
	if _, err := c.GetAreaForecastDiscussion("XXX"); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetAreaForecastDiscussion error = %v, want ErrNotFound", err)
	}
}

func TestClientKeepsProductTextExactly(t *testing.T) {
	text := "\n.SYNOPSIS...\n  a  b\n\n 1   2\n"
	body, _ := json.Marshal(map[string]string{"productText": text})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	c := NewClient(slog.New(slog.NewTextHandler(io.Discard, nil)), "medi-test")
	c.baseURL = srv.URL
	resp, err := c.GetAreaForecastDiscussion("GJT")
	if err != nil {
		t.Fatal(err)
	}
	if resp.ProductText != text {
		t.Errorf("ProductText = %q, want %q", resp.ProductText, text)
	}
}

// alertClient answers every request with the status and body, and keeps the last request.
func alertClient(t *testing.T, status int, body string) (*Client, *http.Request) {
	t.Helper()
	got := new(http.Request)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*got = *r
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	c := NewClient(slog.New(slog.DiscardHandler), "medi-test")
	c.baseURL = srv.URL
	return c, got
}

func TestGetActiveAlertsAsksForThePointAndReadsNulls(t *testing.T) {
	c, got := alertClient(t, http.StatusOK, `{"type":"FeatureCollection","features":[{"properties":{
		"id":"urn:oid:1","event":"Avalanche Warning","ends":null,"instruction":null,"references":[{"identifier":"urn:oid:0"}]}}]}`)
	resp, err := c.GetActiveAlerts(37.89861234, -107.7)
	if err != nil {
		t.Fatal(err)
	}
	if got.URL.Path != "/alerts/active" || got.URL.Query().Get("point") != "37.8986,-107.7000" || got.Header.Get("User-Agent") != "medi-test" {
		t.Errorf("request = %s, User-Agent %q", got.URL, got.Header.Get("User-Agent"))
	}
	if len(resp.Features) != 1 || resp.Features[0].Properties.Ends != "" || resp.Features[0].Properties.References[0].Identifier != "urn:oid:0" {
		t.Errorf("features = %+v", resp.Features)
	}
}

func TestGetActiveAlertsReadsAnEmptyList(t *testing.T) {
	c, _ := alertClient(t, http.StatusOK, `{"type":"FeatureCollection","features":[]}`)
	if resp, err := c.GetActiveAlerts(37.9, -107.7); err != nil || len(resp.Features) != 0 {
		t.Errorf("resp = %+v, err = %v, want no alerts", resp, err)
	}
}

// An answer that can't be read as a list of alerts must never look like "no alerts".
func TestGetActiveAlertsGivenABadAnswerThenAnError(t *testing.T) {
	for name, tt := range map[string]struct {
		status int
		body   string
	}{
		"a server error":        {http.StatusServiceUnavailable, `{}`},
		"not found":             {http.StatusNotFound, `{"type":"FeatureCollection","features":[]}`},
		"not JSON":              {http.StatusOK, `<html>`},
		"another shape":         {http.StatusOK, `{}`},
		"no list":               {http.StatusOK, `{"type":"FeatureCollection"}`},
		"an alert with no name": {http.StatusOK, `{"type":"FeatureCollection","features":[{"properties":{"id":"1"}}]}`},
		"an alert with no id":   {http.StatusOK, `{"type":"FeatureCollection","features":[{"properties":{"event":"Winter Storm Warning"}}]}`},
		"over the size cap":     {http.StatusOK, `{"type":"FeatureCollection","features":[],"pad":"` + strings.Repeat("x", maxBodyBytes) + `"}`},
	} {
		c, _ := alertClient(t, tt.status, tt.body)
		if resp, err := c.GetActiveAlerts(37.9, -107.7); err == nil {
			t.Errorf("%s: resp = %+v, want an error", name, resp)
		}
	}
}

func TestGetActiveAlertsStopsAtTheDailyCap(t *testing.T) {
	c, _ := alertClient(t, http.StatusOK, `{"type":"FeatureCollection","features":[]}`)
	now := time.Date(2026, 12, 25, 23, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return now }
	c.alertCap = 1
	if _, err := c.GetActiveAlerts(37.9, -107.7); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetActiveAlerts(37.9, -107.7); !errors.Is(err, ErrAlertDailyLimit) {
		t.Errorf("err = %v, want ErrAlertDailyLimit", err)
	}
	now = now.Add(time.Hour)
	if _, err := c.GetActiveAlerts(37.9, -107.7); err != nil {
		t.Errorf("err = %v on a new day", err)
	}
}
