package eccc

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const cityPageJSON = `{"type":"FeatureCollection","features":[{"id":"bc-65","type":"Feature","geometry":{"type":"Point","coordinates":[-118.2,51.0,450.0]},"properties":{"lastUpdated":"2026-12-25T18:02:11Z","identifier":"bc-65","name":{"en":"Revelstoke","fr":"Revelstoke"},"region":{"en":"West Columbia"},"url":{"en":"https://weather.gc.ca/en/location/index.html?coords=51.0,-118.2"},"forecastGroup":{"timestamp":{"en":"2026-12-25T18:00:00Z"},"forecasts":[{"period":{"textForecastName":{"en":"Today"},"value":{"en":"Friday"}},"textSummary":{"en":"Periods of snow. Amount 2 to 4 cm. Wind becoming southeast 20 km/h this afternoon. High minus 1. Wind chill minus 8 this afternoon."}}]}}}]}`

func newTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	c := NewClient(slog.New(slog.DiscardHandler), "medi-test (https://example.com/contact)")
	c.baseURL = srv.URL
	return c
}

func TestGetCityPages_SendsTheBoxAndDecodesTheTown(t *testing.T) {
	var got *http.Request
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		got = r
		_, _ = w.Write([]byte(cityPageJSON))
	})
	resp, err := c.GetCityPages(-118.5, 50.7, -116.5, 51.9)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if got.URL.Path != "/collections/citypageweather-realtime/items" {
		t.Errorf("path = %s", got.URL.Path)
	}
	if q := got.URL.Query(); q.Get("f") != "json" || q.Get("bbox") != "-118.5000,50.7000,-116.5000,51.9000" {
		t.Errorf("query = %s", got.URL.RawQuery)
	}
	if ua := got.Header.Get("User-Agent"); ua != "medi-test (https://example.com/contact)" {
		t.Errorf("User-Agent = %q", ua)
	}
	// The usage policy asks for no no-cache headers.
	if got.Header.Get("Cache-Control") != "" || got.Header.Get("Pragma") != "" {
		t.Errorf("sent cache headers: %v", got.Header)
	}
	if len(resp.Features) != 1 {
		t.Fatalf("features = %d", len(resp.Features))
	}
	f := resp.Features[0]
	if f.Properties.Name.En != "Revelstoke" || len(f.Geometry.Coordinates) != 3 ||
		f.Properties.ForecastGroup.Forecasts[0].Period.TextForecastName.En != "Today" {
		t.Errorf("feature = %+v", f)
	}
}

func TestGetAlerts_SendsTheBoxAndALimit(t *testing.T) {
	var got *http.Request
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		got = r
		_, _ = w.Write([]byte(`{"type":"FeatureCollection","features":[]}`))
	})
	if _, err := c.GetAlerts(-117.55, 51.25, -117.45, 51.35); err != nil {
		t.Fatalf("err = %v", err)
	}
	if got.URL.Path != "/collections/weather-alerts/items" || got.URL.Query().Get("bbox") != "-117.5500,51.2500,-117.4500,51.3500" ||
		got.URL.Query().Get("limit") != "500" {
		t.Errorf("request = %s?%s", got.URL.Path, got.URL.RawQuery)
	}
}

func TestGetAlerts_DecodesTheCodeAndColourWhenTheyAreThere(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"type":"FeatureCollection","features":[{"id":"a","properties":{"alert_type":"warning","alert_code":"SFW","risk_colour_en":"Orange"}},` +
			`{"id":"b","properties":{"alert_type":"warning","alert_name_en":"wind warning","alert_code":null}}]}`))
	})
	resp, err := c.GetAlerts(-117.55, 51.25, -117.45, 51.35)
	if err != nil || len(resp.Features) != 2 {
		t.Fatalf("%+v, %v", resp, err)
	}
	if p := resp.Features[0].Properties; p.AlertCode != "SFW" || p.RiskColourEn != "Orange" {
		t.Errorf("first = %+v", p)
	}
	if p := resp.Features[1].Properties; p.AlertCode != "" || p.RiskColourEn != "" || p.AlertNameEn != "wind warning" {
		t.Errorf("second = %+v", p)
	}
}

func TestClient_FailsOnErrorStatusAndOversizeBody(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusServiceUnavailable)
	})
	if _, err := c.GetAlerts(-117.55, 51.25, -117.45, 51.35); err == nil {
		t.Error("503: want an error")
	}

	big := `{"type":"FeatureCollection","features":[],"pad":"` + strings.Repeat("x", maxAlertBytes) + `"}`
	c = newTestClient(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(big)) })
	if _, err := c.GetAlerts(-117.55, 51.25, -117.45, 51.35); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Errorf("oversize body: err = %v", err)
	}
}

func TestClient_FailsWhenTheAnswerIsCutShort(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"type":"FeatureCollection","numberMatched":3,"numberReturned":0,"features":[]}`))
	})
	if _, err := c.GetAlerts(-117.55, 51.25, -117.45, 51.35); err == nil {
		t.Error("alerts: want an error, not an empty list")
	}
	if _, err := c.GetCityPages(-118.5, 50.7, -116.5, 51.9); err == nil {
		t.Error("towns: want an error")
	}
}

func TestClient_StopsAtTheDailyCap(t *testing.T) {
	calls := 0
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		_, _ = w.Write([]byte(`{"type":"FeatureCollection","features":[]}`))
	})
	now := time.Date(2026, 12, 25, 23, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return now }
	c.caps[alertPath] = 2
	for i := 0; i < 2; i++ {
		if _, err := c.GetAlerts(-117.05, 50.95, -116.95, 51.05); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	if _, err := c.GetAlerts(-117.05, 50.95, -116.95, 51.05); !errors.Is(err, ErrDailyLimit) {
		t.Errorf("third call: err = %v, want ErrDailyLimit", err)
	}
	if calls != 2 {
		t.Errorf("server calls = %d, want 2", calls)
	}
	if _, err := c.GetCityPages(-118.5, 50.7, -116.5, 51.9); err != nil {
		t.Errorf("town lookup after the alert cap: err = %v, want its own cap", err)
	}
	now = now.Add(2 * time.Hour) // the next UTC day
	if _, err := c.GetAlerts(-117.05, 50.95, -116.95, 51.05); err != nil {
		t.Errorf("next day: err = %v", err)
	}
}

func TestAlertGeometry_PolygonMultiPolygonAndHoles(t *testing.T) {
	var g AlertGeometry
	poly := `{"type":"Polygon","coordinates":[[[-118,51,0],[-117,51,0],[-117,52,0],[-118,52,0],[-118,51,0]],[[-117.6,51.4],[-117.4,51.4],[-117.4,51.6],[-117.6,51.6],[-117.6,51.4]]]}`
	if err := json.Unmarshal([]byte(poly), &g); err != nil {
		t.Fatal(err)
	}
	if !g.Contains(51.2, -117.5) {
		t.Error("point inside the outer ring: want true")
	}
	if g.Contains(51.5, -117.5) {
		t.Error("point inside the hole: want false")
	}
	if g.Contains(53, -117.5) {
		t.Error("point outside: want false")
	}

	multi := `{"type":"MultiPolygon","coordinates":[[[[-120,50],[-119,50],[-119,51],[-120,50]]],[[[-118,51],[-117,51],[-117,52],[-118,52],[-118,51]]]]}`
	if err := json.Unmarshal([]byte(multi), &g); err != nil {
		t.Fatal(err)
	}
	if !g.Contains(51.5, -117.5) || len(g.Polygons) != 2 {
		t.Errorf("multipolygon: contains = %v, polygons = %d", g.Contains(51.5, -117.5), len(g.Polygons))
	}

	if err := json.Unmarshal([]byte(`null`), &g); err != nil || g.Contains(51.5, -117.5) {
		t.Errorf("null geometry: err %v, contains %v; want no error and false", err, g.Contains(51.5, -117.5))
	}
	if err := json.Unmarshal([]byte(`{"type":"Polygon","coordinates":[[[1]]]}`), &g); err == nil {
		t.Error("position with one number: want an error")
	}
}
