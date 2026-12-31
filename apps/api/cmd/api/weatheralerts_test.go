package main

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"medi/internal/weather"

	"github.com/gin-gonic/gin"
)

type stubUSAlertService struct {
	alerts []weather.WeatherAlert
	err    error
}

func (s stubUSAlertService) GetAlerts(float64, float64) ([]weather.WeatherAlert, error) {
	return s.alerts, s.err
}

func getWeatherAlerts(t *testing.T, svc weather.USAlertService, query string) (int, map[string]any) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	app := &App{router: gin.New(), logger: slog.New(slog.DiscardHandler), usAlertService: svc}
	app.router.GET("/weather/alerts", app.handleGetWeatherAlerts)
	w := httptest.NewRecorder()
	app.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/weather/alerts"+query, nil))
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not JSON: %s", w.Body)
	}
	return w.Code, body
}

const redMountainQuery = "?latitude=37.8986&longitude=-107.7123"

func TestHandleGetWeatherAlerts_ReturnsAWarningInTheCanadianShape(t *testing.T) {
	start, end := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	url := "https://forecast.weather.gov/MapClick.php?lat=37.8986&lon=-107.7123"
	alert := weather.WeatherAlert{ID: "urn:oid:2", Replaces: []string{"urn:oid:1"}, Type: "warning", Name: "Winter Storm Warning",
		Severity: "severe", StartsAt: &start, EventEndsAt: &end, Issuer: "NWS Grand Junction CO", URL: url}
	code, body := getWeatherAlerts(t, stubUSAlertService{alerts: []weather.WeatherAlert{alert}}, redMountainQuery)
	if code != http.StatusOK {
		t.Fatalf("status = %d: %v", code, body)
	}
	us := body["alerts"].([]any)[0].(map[string]any)
	for field, want := range map[string]any{"id": "urn:oid:2", "type": "warning", "name": "Winter Storm Warning", "severity": "severe",
		"startsAt": "2026-12-26T00:00:00Z", "eventEndsAt": "2026-12-27T12:00:00Z", "url": url, "issuer": "NWS Grand Junction CO", "avalanche": false} {
		if us[field] != want {
			t.Errorf("%s = %v, want %v", field, us[field], want)
		}
	}
	if r := us["replaces"].([]any); len(r) != 1 || r[0] != "urn:oid:1" {
		t.Errorf("replaces = %v", r)
	}

	// A Canadian alert has exactly the same fields, null when Environment Canada has no value.
	_, town := getTownForecast(t, &stubTownForecastService{report: &weather.TownForecastReport{Town: golden(),
		Alerts: []weather.WeatherAlert{{Type: "warning", Name: "snowfall warning"}}}}, "?latitude=51.3&longitude=-117.52")
	canadian := part(t, town, "alerts")["items"].([]any)[0].(map[string]any)
	if len(canadian) != len(us) || canadian["severity"] != nil {
		t.Errorf("a Canadian alert = %v, want the fields of %v", canadian, us)
	}
	for field := range us {
		if _, ok := canadian[field]; !ok {
			t.Errorf("a Canadian alert has no %q", field)
		}
	}
}

func TestHandleGetWeatherAlerts_NoneIsAnEmptyList(t *testing.T) {
	code, body := getWeatherAlerts(t, stubUSAlertService{alerts: []weather.WeatherAlert{}}, redMountainQuery)
	if list, ok := body["alerts"].([]any); code != http.StatusOK || !ok || len(list) != 0 {
		t.Errorf("status %d, body %v, want an empty list", code, body)
	}
}

func TestHandleGetWeatherAlerts_Errors(t *testing.T) {
	for _, tt := range []struct {
		name, query string
		err         error
		status      int
		code        any
	}{
		{"missing latitude", "?longitude=1", nil, http.StatusBadRequest, nil},
		{"out of range", "?latitude=91&longitude=1", weather.ErrInvalidLatitude, http.StatusBadRequest, nil},
		{"outside the US", "?latitude=51.3&longitude=-117.52", weather.ErrNotCovered, http.StatusNotFound, "not_covered"},
		{"NWS failed", redMountainQuery, errors.New("timeout"), http.StatusBadGateway, "source_failed"},
	} {
		code, body := getWeatherAlerts(t, stubUSAlertService{err: tt.err}, tt.query)
		if _, has := body["alerts"]; code != tt.status || body["code"] != tt.code || has {
			t.Errorf("%s: status %d, body %v, want %d, code %v and no list", tt.name, code, body, tt.status, tt.code)
		}
		if tt.code == "source_failed" && !strings.Contains(body["error"].(string), "could not be read") {
			t.Errorf("error = %v, want it to say the warnings could not be read", body["error"])
		}
	}
}
