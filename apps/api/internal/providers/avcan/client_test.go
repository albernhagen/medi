package avcan

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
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

func TestGetSubmissions_SendsFromDateAndDropsTheUserFields(t *testing.T) {
	body, err := os.ReadFile("../../avalanche/testdata/avcan_submissions_response.json")
	if err != nil {
		t.Fatal(err)
	}
	var query, path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query, path = r.URL.RawQuery, r.URL.Path
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	c := NewClient(quietLogger(), "medi-test")
	c.baseURL = srv.URL
	got, err := c.GetSubmissions("2026-12-19")
	if err != nil {
		t.Fatal(err)
	}
	if path != "/min/submissions" || query != "fromdate=2026-12-19" {
		t.Errorf("path=%q query=%q", path, query)
	}
	// The fifth item has an object for a latitude: it is skipped, not the whole answer.
	if len(got) != 4 {
		t.Fatalf("got %d reports, want 4", len(got))
	}
	first := got[0]
	if first.Title != "Tree skiing near the pass" || first.SawAvalanche != "yes" || len(first.Avalanches) != 1 ||
		first.Avalanches[0].Size != "1" || first.Location.Latitude != "51.30" {
		t.Errorf("first = %+v", first)
	}
	encoded, _ := json.Marshal(got)
	for _, secret := range []string{"secret_poster_name", "user-secret-id-123", "userID", "username", "photo.jpg"} {
		if strings.Contains(string(encoded), secret) {
			t.Errorf("decoded reports still hold %q", secret)
		}
	}
}

func TestGetSubmissions_GivenAnOversizedBodyOrAnError_ThenItFails(t *testing.T) {
	for name, handler := range map[string]http.HandlerFunc{
		"oversized": func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"items":["`))
			_, _ = w.Write(make([]byte, maxSubmissionsBytes))
			_, _ = w.Write([]byte(`"]}`))
		},
		"status 500": func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusInternalServerError) },
		"no items":   func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{}`)) },
	} {
		srv := httptest.NewServer(handler)
		c := NewClient(quietLogger(), "medi-test")
		c.baseURL = srv.URL
		if _, err := c.GetSubmissions("2026-12-19"); err == nil {
			t.Errorf("%s: want an error", name)
		}
		srv.Close()
	}
}

func TestGetSubmissions_ReadsAspectAndTriggerAsAListATextOrNull(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"items":[{"submissionID":"a","sawAvalanche":"yes","avalanches":[
			{"aspect":["N","NE"],"startedBy":["natural"],"size":"1.5"},
			{"aspect":"W","startedBy":"","size":null},
			{"aspect":null,"startedBy":null}]}]}`))
	}))
	defer srv.Close()
	c := NewClient(quietLogger(), "medi-test")
	c.baseURL = srv.URL
	got, err := c.GetSubmissions("2026-12-19")
	if err != nil || len(got) != 1 || len(got[0].Avalanches) != 3 {
		t.Fatalf("got %+v, error %v; want one report with three avalanches", got, err)
	}
	a := got[0].Avalanches
	if len(a[0].Aspect) != 2 || len(a[0].StartedBy) != 1 || len(a[1].Aspect) != 1 || len(a[1].StartedBy) != 0 || len(a[2].Aspect) != 0 {
		t.Errorf("avalanches = %+v", a)
	}
}
