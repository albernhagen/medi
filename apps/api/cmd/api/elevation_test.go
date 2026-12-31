package main

import (
	"encoding/json"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"medi/internal/config"
	"medi/internal/providers/openmeteo"
	"medi/internal/weather"
)

// rawSnapshotFetcher is the Open-Meteo call behind the caching client: it answers the forecast snapshot
// and counts every call, with the elevation asked for.
type rawSnapshotFetcher struct {
	t          *testing.T
	calls      int
	elevations []float64
}

func (f *rawSnapshotFetcher) GetForecastRaw(_, _, elevationMeters float64, _ int, _ string) ([]byte, error) {
	f.calls++
	f.elevations = append(f.elevations, elevationMeters)
	raw, err := os.ReadFile("../../internal/weather/testdata/openmeteo_forecast_response.json")
	if err != nil {
		f.t.Fatal(err)
	}
	return raw, nil
}

// cachedWeatherApp is the forecast route over the real weather service and caching client, so the test
// sees every Open-Meteo call.
func cachedWeatherApp(t *testing.T) (*App, *rawSnapshotFetcher) {
	fetcher := &rawSnapshotFetcher{t: t}
	logger := slog.New(slog.DiscardHandler)
	cache := openmeteo.NewCachingClient(fetcher, openmeteo.NewDailyBudget(100, nil, logger), openmeteo.CacheOptions{}, logger)
	svc := weather.NewWeatherServiceWithProvider(cache, nil, denverTimezone{}, &config.Config{App: config.AppConfig{ForecastDays: 16}}, logger)
	return newWeatherTestApp(&stubLocationService{fp: testPoint()}, svc), fetcher
}

func TestHandleGetWeatherForecast_GivenElevationFeet_ThenDerivedFromThePointsOwnWithNoOtherCall(t *testing.T) {
	app, fetcher := cachedWeatherApp(t)

	// No stored forecast yet: the point's own elevation is fetched once and the answer derived from it.
	w, up := getForecast(t, app, forecastURL+"&elevationFeet=11818")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body)
	}
	if fetcher.calls != 1 || fetcher.elevations[0] != math.Round(testPoint().Elevation.Meters) {
		t.Fatalf("calls = %d at %v m, want 1 at the point's own %v m", fetcher.calls, fetcher.elevations, testPoint().Elevation.Meters)
	}
	_, own := getForecast(t, app, forecastURL)
	if _, again := getForecast(t, app, forecastURL+"&elevationFeet=9000"); !again.Derived {
		t.Error("second derived answer not marked derived")
	}
	if fetcher.calls != 1 {
		t.Errorf("calls = %d after the own and another derived answer, want still 1", fetcher.calls)
	}

	if !up.Derived || up.DerivedFromElevation == nil || *up.DerivedFromElevation != 10318 || up.Point.Elevation != 11818 {
		t.Errorf("derived = %v from %v at %v ft, want true from 10318 at 11818", up.Derived, up.DerivedFromElevation, up.Point.Elevation)
	}
	if len(up.Notes) == 0 || !strings.HasPrefix(up.Notes[0], "Worked out from the forecast at 10,318 ft.") {
		t.Errorf("notes = %q", up.Notes)
	}
	if own.Derived || own.DerivedFromElevation != nil || len(own.Notes) != 0 {
		t.Errorf("own answer: derived %v from %v, notes %q; want none", own.Derived, own.DerivedFromElevation, own.Notes)
	}
	// 1,500 ft up is about 5.35°F colder; water and wind stay.
	o, u := own.Hourly.Models[0], up.Hourly.Models[0]
	for i := range o.Temperature {
		if o.Temperature[i] == nil {
			continue
		}
		if diff := *u.Temperature[i] - *o.Temperature[i]; diff > -5.34 || diff < -5.36 {
			t.Fatalf("hour %d: temperature moved by %.3f°F, want about -5.35", i, diff)
		}
		if *u.Precipitation[i] != *o.Precipitation[i] || *u.WindSpeed[i] != *o.WindSpeed[i] {
			t.Fatalf("hour %d: water or wind moved", i)
		}
	}
}

func TestHandleGetWeatherForecast_GivenABadElevationFeet_ThenAnswers400InvalidElevationWithNoCall(t *testing.T) {
	for _, q := range []string{"abc", "NaN", "16319", "4317", "-10", "20501"} {
		app, fetcher := cachedWeatherApp(t)
		w, _ := getForecast(t, app, forecastURL+"&elevationFeet="+q)
		assertError(t, w, http.StatusBadRequest, errorCodeInvalidElevation)
		if fetcher.calls != 0 {
			t.Errorf("%s: %d calls, want 0", q, fetcher.calls)
		}
	}
}

func TestHandleGetWeatherProbabilities_GivenElevationFeet_ThenDerivedFromTheSameEnsembles(t *testing.T) {
	app := newProbabilitiesTestApp(&stubLocationService{fp: testPoint()}, &ensembleSnapshot{t: t})
	fetcher := &rawSnapshotFetcher{t: t}
	logger := slog.New(slog.DiscardHandler)
	cache := openmeteo.NewCachingClient(fetcher, openmeteo.NewDailyBudget(100, nil, logger), openmeteo.CacheOptions{}, logger)
	forecasts := weather.NewWeatherServiceWithProvider(cache, nil, denverTimezone{}, &config.Config{App: config.AppConfig{ForecastDays: 16}}, logger)
	app.probabilityService = weather.NewProbabilityServiceWithProvider(&ensembleSnapshot{t: t}, forecasts, nil, logger)

	w, body := getProbabilitiesAt(t, app, probabilitiesURL+"&elevationFeet=11818")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body)
	}
	if !body.Derived || body.DerivedFromElevation == nil || *body.DerivedFromElevation != 10318 || body.Point.Elevation != 11818 {
		t.Errorf("derived = %v from %v at %v ft", body.Derived, body.DerivedFromElevation, body.Point.Elevation)
	}
	if fetcher.calls != 1 || fetcher.elevations[0] != math.Round(testPoint().Elevation.Meters) {
		t.Errorf("forecast calls = %d at %v m, want 1 at the point's own", fetcher.calls, fetcher.elevations)
	}

	w, _ = getProbabilitiesAt(t, app, probabilitiesURL+"&elevationFeet=30000")
	assertError(t, w, http.StatusBadRequest, errorCodeInvalidElevation)
}

func getProbabilitiesAt(t *testing.T, app *App, url string) (*httptest.ResponseRecorder, WeatherProbabilitiesResponse) {
	t.Helper()
	w := httptest.NewRecorder()
	app.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, url, nil))
	var body WeatherProbabilitiesResponse
	if w.Code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
	}
	return w, body
}
