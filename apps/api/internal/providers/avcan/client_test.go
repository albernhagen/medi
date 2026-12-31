package avcan

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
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
	got, err := c.GetSubmissions("2026-12-19", "")
	if err != nil {
		t.Fatal(err)
	}
	if path != "/min/submissions" || query != "fromdate=2026-12-19" {
		t.Errorf("path=%q query=%q", path, query)
	}
	// The fifth item has an object for a latitude: it is skipped, not the whole answer.
	if len(got.Items) != 4 || got.Skipped != 1 {
		t.Fatalf("got %d reports and %d skipped, want 4 and 1", len(got.Items), got.Skipped)
	}
	first := got.Items[0]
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

func TestGetSubmissions_GivenAnEndDate_ThenBothDatesAreSent(t *testing.T) {
	var query string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		_, _ = w.Write([]byte(`{"items":[]}`))
	}))
	defer srv.Close()
	c := NewClient(quietLogger(), "medi-test")
	c.baseURL = srv.URL
	if _, err := c.GetSubmissions("2024-01-01", "2024-01-31"); err != nil {
		t.Fatal(err)
	}
	if query != "fromdate=2024-01-01&todate=2024-01-31" {
		t.Errorf("query = %q", query)
	}
}

func TestDecodeSubmissions_GivenTheOlderShape_ThenOddValuesCostNothingButThemselves(t *testing.T) {
	got, err := DecodeSubmissions([]byte(`{"items":[
		{"submissionID":"a","datetime":"2024-01-09T07:00:00.000Z","tags":["quick"],"username":"secret_name",
		 "observations":{"quick":{"comment":"Windy.","ridingConditions":{"open":true}},
		 "avalanche":{"avalancheSize":"2.5","triggerType":{"Skier":true,"Natural":false},"startZoneAspect":["N","NE"],"startZoneElevationBand":7,"comment":[1]}}},
		{"submissionID":"b","activities":{"skiing":true},"caught":"2","observations":{"quick":{"comment":null}}},
		{"submissionID":"c","caught":1,"observations":null},
		{"submissionID":"d","observations":"none"}]}`))
	if err != nil || len(got.Items) != 3 || got.Skipped != 1 {
		t.Fatalf("got %+v, %v; want 3 reports and 1 skipped", got, err)
	}
	a, b, c := got.Items[0], got.Items[1], got.Items[2]
	av := a.Observations.Avalanche
	if a.Datetime != "2024-01-09T07:00:00.000Z" || a.Observations.Quick.Comment != "Windy." || av == nil {
		t.Fatalf("a = %+v", a)
	}
	if av.Size[0] != "2.5" || len(av.Trigger) != 1 || av.Trigger[0] != "Skier" || len(av.Aspect) != 2 || av.Elevation != nil || av.Comment != "" {
		t.Errorf("avalanche = %+v", av)
	}
	if len(b.Activities) != 1 || b.Caught.Given || b.Observations.Quick.Comment != "" {
		t.Errorf("b = %+v", b)
	}
	if c.Caught != (Count{N: 1, Given: true}) || c.Observations.Quick != nil {
		t.Errorf("c = %+v", c)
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
		if _, err := c.GetSubmissions("2026-12-19", ""); err == nil {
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
	got, err := c.GetSubmissions("2026-12-19", "")
	if err != nil || len(got.Items) != 1 || len(got.Items[0].Avalanches) != 3 {
		t.Fatalf("got %+v, error %v; want one report with three avalanches", got, err)
	}
	a := got.Items[0].Avalanches
	if len(a[0].Aspect) != 2 || len(a[0].StartedBy) != 1 || len(a[1].Aspect) != 1 || len(a[1].StartedBy) != 0 || len(a[2].Aspect) != 0 {
		t.Errorf("avalanches = %+v", a)
	}
}

// serveRecorded answers every request with a recorded answer and notes the path.
func serveRecorded(t *testing.T, file string, path *string) *Client {
	t.Helper()
	body, err := os.ReadFile("../../avalanche/testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*path = r.URL.Path
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	c := NewClient(quietLogger(), "medi-test")
	c.baseURL = srv.URL
	return c
}

// The answer was recorded from api.avalanche.ca on 2026-12-29: 25 areas, all MultiPolygons.
func TestGetForecastAreas_GivenTheRecordedAnswer_ThenEveryAreaHasAnIDAndAnOutline(t *testing.T) {
	var path string
	got, err := serveRecorded(t, "avcan_areas_response.json", &path).GetForecastAreas()
	if err != nil {
		t.Fatal(err)
	}
	if path != "/forecasts/en/areas" || len(got.Features) != 25 {
		t.Fatalf("path=%q areas=%d", path, len(got.Features))
	}
	for _, f := range got.Features {
		polygons := f.Geometry.Polygons()
		if f.ID == "" || len(polygons) == 0 || len(polygons[0]) == 0 || len(polygons[0][0]) < 4 {
			t.Errorf("area %q has no id or outline", f.ID)
		}
	}
	// Kananaskis's first point, [longitude, latitude].
	first := got.Features[0]
	if first.ID != "d15dff296f550c29a26e3203191d60ed0a36eeda9361320a324047b0850d77ea" ||
		first.Geometry.Polygons()[0][0][0] != [2]float64{-115.4685, 51.1237} {
		t.Errorf("first area = %q, first point %v", first.ID, first.Geometry.Polygons()[0][0][0])
	}
}

func TestGetForecastProducts_GivenTheRecordedAnswer_ThenEveryForecastNamesItsArea(t *testing.T) {
	var path string
	got, err := serveRecorded(t, "avcan_products_response.json", &path).GetForecastProducts()
	if err != nil {
		t.Fatal(err)
	}
	if path != "/forecasts/en/products" || len(got) != 25 {
		t.Fatalf("path=%q products=%d", path, len(got))
	}
	for _, p := range got {
		if p.Area.ID == "" || p.Report.Title == "" || p.Report.ValidUntil.IsZero() || len(p.Report.DangerRatings) != 3 || p.Owner.Display == "" {
			t.Errorf("product %q: area %q, title %q, %d days", p.ID, p.Area.ID, p.Report.Title, len(p.Report.DangerRatings))
		}
	}
}

func TestGetForecastProductsAt_AsksForTheTimeInUTC(t *testing.T) {
	var asked string
	answer := `[]`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.Path + " " + r.URL.Query().Get("date")
		_, _ = w.Write([]byte(answer))
	}))
	defer srv.Close()
	c := NewClient(quietLogger(), "medi-test")
	c.baseURL = srv.URL
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.FixedZone("PST", -8*3600))
	if got, err := c.GetForecastProductsAt(context.Background(), at); err != nil || len(got) != 0 || asked != "/forecasts/en/products 2026-12-01T20:00:00Z" {
		t.Errorf("asked %q, got %v, %v", asked, got, err)
	}
	// An answer that isn't a list is not a day without forecasts.
	answer = `{"message":"bad date"}`
	if _, err := c.GetForecastProductsAt(context.Background(), at); err == nil {
		t.Error("an answer that is no list: want an error")
	}
	stopped, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.GetForecastProductsAt(stopped, at); !errors.Is(err, context.Canceled) {
		t.Errorf("a stopped run: err = %v", err)
	}
}

func TestAreaGeometry_ReadsAPolygonAndDropsAPointsHeight(t *testing.T) {
	var g AreaGeometry
	if err := json.Unmarshal([]byte(`{"type":"Polygon","coordinates":[[[-117.5,51.3,1900],[-117.4,51.3,1900],[-117.4,51.2,1900],[-117.5,51.3,1900]]]}`), &g); err != nil {
		t.Fatal(err)
	}
	if p := g.Polygons(); len(p) != 1 || len(p[0]) != 1 || p[0][0][0] != [2]float64{-117.5, 51.3} {
		t.Errorf("polygons = %v", p)
	}
	if err := json.Unmarshal([]byte(`{"type":"Point","coordinates":[-117.5,51.3]}`), &g); err != nil || g.Polygons() != nil {
		t.Errorf("a point: err %v, polygons %v", err, g.Polygons())
	}
	if err := json.Unmarshal([]byte(`{"type":"Polygon","coordinates":[[[-117.5]]]}`), &g); err == nil {
		t.Error("a point with one number should be an error")
	}
}

func TestGetForecastAreasAndProducts_GivenAnErrorStatus_ThenAnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()
	c := NewClient(quietLogger(), "medi-test")
	c.baseURL = srv.URL
	if _, err := c.GetForecastAreas(); err == nil {
		t.Error("areas: want an error")
	}
	_, err := c.GetForecastProducts()
	var status *StatusError
	if !errors.As(err, &status) || status.Status != http.StatusForbidden {
		t.Errorf("products: err = %v, want status 403", err)
	}
}
