package main

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"medi/internal/weather"

	"github.com/gin-gonic/gin"
)

type stubTownForecastService struct {
	report *weather.TownForecastReport
	err    error
}

func (s *stubTownForecastService) GetTownForecast(float64, float64) (*weather.TownForecastReport, error) {
	return s.report, s.err
}

type stubCanadaAlertService struct {
	alerts []weather.WeatherAlert
	err    error
}

func (s *stubCanadaAlertService) GetAlerts(float64, float64) ([]weather.WeatherAlert, error) {
	return s.alerts, s.err
}

// getTownForecast serves the route with no weather service at all, so a call to the NWS side would panic.
func getTownForecast(t *testing.T, svc weather.TownForecastService, query string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	app := &App{router: gin.New(), logger: slog.New(slog.DiscardHandler), townForecastService: svc}
	app.router.GET("/weather/town-forecast", app.handleGetTownForecast)
	w := httptest.NewRecorder()
	app.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/weather/town-forecast"+query, nil))
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not JSON: %s", w.Body)
	}
	return w, body
}

func golden() *weather.TownForecast {
	return &weather.TownForecast{
		ID: "bc-34", Name: "Golden", Region: "East Columbia", Latitude: 51.3, Longitude: -116.97, DistanceKm: 38.2,
		IssuedAt: time.Date(2026, 12, 25, 18, 0, 0, 0, time.UTC),
		URL:      "https://weather.gc.ca/en/location/index.html?coords=51.3,-116.97",
		Periods:  []weather.TownForecastPeriod{{Name: "Today", Label: "Friday", Text: "Cloudy. High minus 4."}},
	}
}

func part(t *testing.T, body map[string]any, key string) map[string]any {
	t.Helper()
	m, ok := body[key].(map[string]any)
	if !ok {
		t.Fatalf("%s = %v, want an object", key, body[key])
	}
	return m
}

func TestHandleGetTownForecast_ReturnsTownAlertsAndLinks(t *testing.T) {
	exp := time.Date(2026, 12, 26, 18, 0, 0, 0, time.UTC)
	svc := &stubTownForecastService{report: &weather.TownForecastReport{
		Town: golden(),
		Alerts: []weather.WeatherAlert{{Type: "warning", Name: "snowfall warning", Text: "Heavy snowfall.", Status: "issued",
			Areas: []string{"Glacier National Park - Rogers Pass"}, ExpiresAt: &exp}},
	}}
	w, body := getTownForecast(t, svc, "?latitude=51.3&longitude=-117.52")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body)
	}
	tf := part(t, body, "townForecast")
	town := tf["town"].(map[string]any)
	if tf["status"] != "ok" || town["name"] != "Golden" || town["distanceKm"] != 38.2 ||
		town["issuedAt"] != "2026-12-25T18:00:00Z" || town["url"] != "https://weather.gc.ca/en/location/index.html?coords=51.3,-116.97" {
		t.Errorf("townForecast = %v", tf)
	}
	alerts := part(t, body, "alerts")
	items := alerts["items"].([]any)
	a := items[0].(map[string]any)
	if alerts["status"] != "ok" || len(items) != 1 || a["name"] != "snowfall warning" || a["text"] != "Heavy snowfall." ||
		a["expiresAt"] != "2026-12-26T18:00:00Z" {
		t.Errorf("alerts = %v", alerts)
	}
	if mwf := part(t, body, "mountainWeatherForecast"); mwf["url"] != "https://www.avalanche.ca/weather/forecast" {
		t.Errorf("mountainWeatherForecast = %v", mwf)
	}
	src := part(t, body, "source")
	if src["credit"] != "Data Source: Environment and Climate Change Canada" ||
		src["licenceUrl"] != "https://eccc-msc.github.io/open-data/licence/readme_en" {
		t.Errorf("source = %v", src)
	}
}

func TestHandleGetTownForecast_NoAlertsIsAnEmptyList(t *testing.T) {
	svc := &stubTownForecastService{report: &weather.TownForecastReport{Town: golden(), Alerts: []weather.WeatherAlert{}}}
	_, body := getTownForecast(t, svc, "?latitude=51.3&longitude=-117.52")
	alerts := part(t, body, "alerts")
	if items, ok := alerts["items"].([]any); alerts["status"] != "ok" || !ok || len(items) != 0 {
		t.Errorf("alerts = %v, want status ok and items []", alerts)
	}
}

func TestHandleGetTownForecast_FailedAlertsHaveNoList(t *testing.T) {
	svc := &stubTownForecastService{report: &weather.TownForecastReport{Town: golden(), AlertsErr: errors.New("timeout")}}
	w, body := getTownForecast(t, svc, "?latitude=51.3&longitude=-117.52")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	alerts := part(t, body, "alerts")
	if _, has := alerts["items"]; has || alerts["status"] != "failed" || alerts["error"] == "" {
		t.Errorf("alerts = %v, want status failed, an error and no items", alerts)
	}
	if part(t, body, "townForecast")["status"] != "ok" {
		t.Errorf("townForecast = %v, want ok", body["townForecast"])
	}
}

func TestHandleGetTownForecast_FailedTownStillReturnsAlerts(t *testing.T) {
	svc := &stubTownForecastService{report: &weather.TownForecastReport{
		TownErr: errors.New("503"),
		Alerts:  []weather.WeatherAlert{{Type: "warning", Name: "snowfall warning"}},
	}}
	w, body := getTownForecast(t, svc, "?latitude=51.3&longitude=-117.52")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	tf := part(t, body, "townForecast")
	if _, has := tf["town"]; has || tf["status"] != "failed" {
		t.Errorf("townForecast = %v, want failed and no town", tf)
	}
	if items := part(t, body, "alerts")["items"].([]any); len(items) != 1 {
		t.Errorf("alerts items = %v, want 1", items)
	}
}

func TestHandleGetTownForecast_NoTownNearby(t *testing.T) {
	svc := &stubTownForecastService{report: &weather.TownForecastReport{TownErr: weather.ErrNoTownNearby, Alerts: []weather.WeatherAlert{}}}
	_, body := getTownForecast(t, svc, "?latitude=80&longitude=-70")
	if tf := part(t, body, "townForecast"); tf["status"] != "none" {
		t.Errorf("townForecast = %v, want none", tf)
	}
}

func TestHandleGetTownForecast_Errors(t *testing.T) {
	tests := []struct {
		name     string
		query    string
		svc      *stubTownForecastService
		wantCode int
		wantBody string
	}{
		{"missing latitude", "?longitude=1", &stubTownForecastService{}, http.StatusBadRequest, ""},
		{"out of range", "?latitude=91&longitude=1", &stubTownForecastService{err: weather.ErrInvalidLatitude}, http.StatusBadRequest, ""},
		{"not in Canada", "?latitude=39.1&longitude=-107.6", &stubTownForecastService{err: weather.ErrNotInCanada}, http.StatusNotFound, "not_covered"},
		{"both parts failed", "?latitude=51.3&longitude=-117.52", &stubTownForecastService{report: &weather.TownForecastReport{
			TownErr: errors.New("a"), AlertsErr: errors.New("b")}}, http.StatusBadGateway, "source_failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w, body := getTownForecast(t, tt.svc, tt.query)
			if w.Code != tt.wantCode {
				t.Fatalf("status = %d, want %d: %s", w.Code, tt.wantCode, w.Body)
			}
			if tt.wantBody != "" && body["code"] != tt.wantBody {
				t.Errorf("code = %v, want %s", body["code"], tt.wantBody)
			}
		})
	}
}
