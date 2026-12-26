package avcan

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func quietLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func TestGetPointForecast_SendsLatAndLongAndDecodesTheForecast(t *testing.T) {
	body, err := os.ReadFile("../../avalanche/testdata/avcan_point_response.json")
	if err != nil {
		t.Fatal(err)
	}
	var query, path, agent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query, path, agent = r.URL.RawQuery, r.URL.Path, r.Header.Get("User-Agent")
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	c := NewClient(quietLogger(), "medi-test")
	c.baseURL = srv.URL
	got, err := c.GetPointForecast(51.3014, -117.52)
	if err != nil {
		t.Fatal(err)
	}
	if path != "/forecasts/en/products/point" || query != "lat=51.3014&long=-117.52" || agent != "medi-test" {
		t.Errorf("path=%q query=%q agent=%q", path, query, agent)
	}
	if got.ID == "" || got.Owner.Value != "parks-glacier" || len(got.Report.DangerRatings) != 3 {
		t.Errorf("got id=%q owner=%q days=%d", got.ID, got.Owner.Value, len(got.Report.DangerRatings))
	}
	if got.Report.ValidUntil.IsZero() || got.Report.DateIssued.IsZero() {
		t.Error("times with and without milliseconds should both parse")
	}
	if string(got.Report.Problems[0].Data.ExpectedSize.Max) != "3.5" {
		t.Errorf("max size = %q", got.Report.Problems[0].Data.ExpectedSize.Max)
	}
}

func TestGetPointForecast_GivenAPointOutsideEveryZone_ThenTheIDIsBlank(t *testing.T) {
	body, err := os.ReadFile("../../avalanche/testdata/avcan_not_covered_response.json")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	c := NewClient(quietLogger(), "medi-test")
	c.baseURL = srv.URL
	got, err := c.GetPointForecast(51.05, -114.07)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "" || !got.Report.ValidUntil.IsZero() || got.Report.DangerRatings != nil {
		t.Errorf("got %+v, want a blank forecast", got)
	}
}

func TestGetPointForecast_GivenAnAuthError_ThenItFails(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusInternalServerError} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
		}))
		c := NewClient(quietLogger(), "medi-test")
		c.baseURL = srv.URL
		if _, err := c.GetPointForecast(51, -117); err == nil {
			t.Errorf("status %d: want an error", status)
		}
		srv.Close()
	}
}

func TestGetPointForecast_GivenAnOversizedBody_ThenItFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"`))
		_, _ = w.Write(make([]byte, maxForecastBytes))
		_, _ = w.Write([]byte(`"}`))
	}))
	defer srv.Close()
	c := NewClient(quietLogger(), "medi-test")
	c.baseURL = srv.URL
	if _, err := c.GetPointForecast(51, -117); err == nil {
		t.Fatal("want an error for a body over the cap")
	}
}
