package nac

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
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
	_, _ = c.GetMapLayer()

	if got != "medi-test (https://example.org/contact)" {
		t.Errorf("User-Agent = %q", got)
	}
}

func TestClientRejectsOversizedForecast(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"author":"`))
		_, _ = w.Write(make([]byte, maxForecastBytes))
		_, _ = w.Write([]byte(`"}`))
	}))
	defer srv.Close()

	c := NewClient(slog.New(slog.NewTextHandler(io.Discard, nil)), "medi-test")
	c.baseURL = srv.URL
	if _, err := c.GetForecast("CAIC", 1); err == nil {
		t.Fatal("expected an error for a forecast body over the cap")
	}
}

func TestClientAsksForTheWarningTheMapNames(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.String()
		// Made up: nulls must decode as "none", so a missing expiry or text doesn't fail the answer.
		_, _ = w.Write([]byte(`{"id":7,"product_type":"warning","expires_time":null,"bottom_line":"<p>Stay out.</p>","hazard_discussion":null}`))
	}))
	defer srv.Close()

	c := NewClient(slog.New(slog.NewTextHandler(io.Discard, nil)), "medi-test")
	c.baseURL = srv.URL
	resp, err := c.GetWarning("CAIC", 2690, "warning&x=1")
	if err != nil {
		t.Fatal(err)
	}
	if want := "/v2/public/product?center_id=CAIC&type=warning%26x%3D1&zone_id=2690"; got != want {
		t.Errorf("asked %q, want %q", got, want)
	}
	if resp.Id != 7 || resp.ProductType != "warning" || !resp.ExpiresTime.IsZero() || resp.BottomLine != "<p>Stay out.</p>" || resp.HazardDiscussion != "" {
		t.Errorf("answer = %+v", resp)
	}
}

func TestClientHasTimeout(t *testing.T) {
	c := NewClient(slog.New(slog.NewTextHandler(io.Discard, nil)), "medi-test")
	if c.httpClient.Timeout != requestTimeout {
		t.Errorf("Timeout = %v, want %v", c.httpClient.Timeout, requestTimeout)
	}
}
