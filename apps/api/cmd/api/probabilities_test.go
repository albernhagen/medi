package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"medi/docs"
	"medi/internal/location"
	"medi/internal/providers/openmeteo"
	"medi/internal/types"
	"medi/internal/weather"

	"github.com/gin-gonic/gin"
)

const probabilitiesURL = "/weather/probabilities?latitude=39.11539&longitude=-107.65840"

// ensembleSnapshot answers each request with its ensemble fixture in internal/weather/testdata, or err
// when set. failing names a request that fails with err while the other answers.
type ensembleSnapshot struct {
	t       *testing.T
	err     error
	failing string
}

var ensembleSnapshotFiles = map[string]string{
	openmeteo.EnsembleWithGusts.Name:    "openmeteo_ensemble_response.json",
	openmeteo.EnsembleWithoutGusts.Name: "openmeteo_ensemble_without_gusts_response.json",
}

func (p *ensembleSnapshot) GetEnsemble(request openmeteo.EnsembleRequest, latitude, longitude, elevationMeters float64, forecastDays int, timezone string) (*openmeteo.EnsembleAPIResponse, error) {
	if p.err != nil && (p.failing == "" || p.failing == request.Name) {
		return nil, p.err
	}
	raw, err := os.ReadFile("../../internal/weather/testdata/" + ensembleSnapshotFiles[request.Name])
	if err != nil {
		p.t.Fatal(err)
	}
	var resp openmeteo.EnsembleAPIResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		p.t.Fatal(err)
	}
	resp.FetchedAt = time.Date(2026, 12, 25, 17, 0, 0, 0, time.UTC)
	return &resp, nil
}

// failingForecasts has no forecast, so the ensembles use the default snow ratio (ADR-0109).
type failingForecasts struct{}

func (failingForecasts) GetForecast(types.ForecastPoint) (*weather.Forecast, error) {
	return nil, errors.New("no forecast in this test")
}

func (failingForecasts) GetForecastAtElevation(types.ForecastPoint, float64) (*weather.Forecast, error) {
	return nil, errors.New("no forecast in this test")
}

func newProbabilitiesTestApp(loc location.Service, provider weather.EnsembleProvider) *App {
	gin.SetMode(gin.TestMode)
	logger := slog.New(slog.DiscardHandler)
	app := &App{
		router:             gin.New(),
		logger:             logger,
		locationService:    loc,
		probabilityService: weather.NewProbabilityServiceWithProvider(provider, failingForecasts{}, nil, logger),
	}
	app.router.GET("/weather/probabilities", app.handleGetWeatherProbabilities)
	return app
}

func getProbabilities(t *testing.T, app *App) (*httptest.ResponseRecorder, WeatherProbabilitiesResponse) {
	t.Helper()
	w := httptest.NewRecorder()
	app.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, probabilitiesURL, nil))
	var body WeatherProbabilitiesResponse
	if w.Code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
	}
	return w, body
}

func TestHandleGetWeatherProbabilities_GivenCoveredPoint_WhenCalled_ThenReturnsPercentilesAndDayChancesWithMemberCounts(t *testing.T) {
	app := newProbabilitiesTestApp(&stubLocationService{fp: testPoint()}, &ensembleSnapshot{t: t})

	w, body := getProbabilities(t, app)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body)
	}
	// The fixture's AI ensembles have 3 members each, made by hand.
	if len(body.Models) != 5 || body.Combined.ID != "All" || body.Combined.Members != 109 || body.Combined.Kind != "" {
		t.Fatalf("models = %d, combined = %s with %d members, kind %q; want 5 models and All with 109 and no kind", len(body.Models), body.Combined.ID, body.Combined.Members, body.Combined.Kind)
	}
	want := []struct{ id, name, kind string }{
		{"GfsEnsemble", "GFS ensemble", "conventional"},
		{"EcmwfEnsemble", "ECMWF ensemble", "conventional"},
		{"GemEnsemble", "GEM ensemble", "conventional"},
		{"EcmwfAiEnsemble", "ECMWF AI ensemble", "ai"},
		{"GfsAiEnsemble", "GFS AI ensemble", "ai"},
	}
	for i, m := range body.Models {
		if m.ID != want[i].id || m.Name != want[i].name || m.Kind != want[i].kind {
			t.Errorf("model %d = %s %q %s, want %+v", i, m.ID, m.Name, m.Kind, want[i])
		}
	}
	if strings.Contains(w.Body.String(), `"wind"`) {
		t.Error("the response still has wind speed")
	}
	if fmt.Sprint(body.Percentiles) != "[10 25 50 75 90]" {
		t.Errorf("percentiles = %v", body.Percentiles)
	}
	n := len(body.Hourly.Times)
	if n != 51 || !strings.HasSuffix(body.Hourly.Times[0], "-07:00") {
		t.Fatalf("times = %d starting %q, want 51 local hours", n, body.Hourly.Times[0])
	}
	h := body.Combined.Hourly
	for name, s := range map[string][]*ProbabilitySpread{"snowTotal": h.SnowTotal, "precipitationTotal": h.PrecipitationTotal, "gust": h.Gust} {
		if len(s) != n || s[n-1] == nil || s[n-1].Members == 0 || s[n-1].P10 > s[n-1].P90 {
			t.Errorf("%s last hour = %+v, want percentiles with a member count", name, s[n-1])
		}
	}
	day := body.Combined.Daily[0]
	if day.Date != "2026-12-25" || len(day.Snow) != 3 || len(day.Gust) != 2 {
		t.Fatalf("day = %+v, want 3 snow and 2 gust chances on 2026-12-25", day)
	}
	for i, want := range []float64{1, 6, 12} {
		if day.Snow[i].AtLeast != want || day.Snow[i].Chance == nil || day.Snow[i].Members != 109 {
			t.Errorf("snow chance %d = %+v, want at least %v from 109 members", i, day.Snow[i], want)
		}
	}
	for i, want := range []float64{30, 50} {
		if day.Gust[i].AtLeast != want || day.Gust[i].Chance == nil || day.Gust[i].Members != 82 {
			t.Errorf("gust chance %d = %+v, want at least %v from 82 members", i, day.Gust[i], want)
		}
	}
	for _, m := range append(body.Models, body.Combined) {
		r := m.Daily[0].Snowfall
		if r.P10 == nil || r.P50 == nil || r.P90 == nil || *r.P10 > *r.P50 || *r.P50 > *r.P90 || r.Members != m.Members {
			t.Errorf("%s day 1 snowfall = %+v, want p10 <= p50 <= p90 from %d members", m.ID, r, m.Members)
		}
	}
	// The third day is only 3 hours long in the fixture: no chance and no snowfall range.
	if third := body.Combined.Daily[2].Snow[0]; third.Chance != nil || third.Members != 0 {
		t.Errorf("part day chance = %+v, want null", third)
	}
	if !strings.Contains(w.Body.String(), `"snowfall":{"p10":null,"p50":null,"p90":null,"members":0}`) {
		t.Error("the part day's snowfall range is not null with 0 members")
	}
	// GEM and the AI ensembles send no gusts: null, never 0.
	for _, m := range body.Models[2:] {
		if m.Hourly.Gust[0] != nil || m.Daily[0].Gust[0].Chance != nil {
			t.Errorf("%s gust = %+v, chance %+v; want null", m.ID, m.Hourly.Gust[0], m.Daily[0].Gust[0])
		}
	}
	if body.Units.Snowfall != "in" || body.Units.WindSpeed != "mph" || body.Units.Chance != "%" || body.Source.Name != "Open-Meteo" {
		t.Errorf("units %+v or source %+v wrong", body.Units, body.Source)
	}
	if body.FetchedAt == nil {
		t.Error("fetchedAt missing")
	}
}

func TestHandleGetWeatherProbabilities_GivenDailyLimit_WhenCalled_ThenReturns503WithCode(t *testing.T) {
	limit := &openmeteo.DailyLimitError{ResetAt: time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)}
	app := newProbabilitiesTestApp(&stubLocationService{fp: testPoint()}, &ensembleSnapshot{t: t, err: limit})

	w, _ := getProbabilities(t, app)

	assertError(t, w, http.StatusServiceUnavailable, "daily_limit")
	if got := w.Header().Get("Retry-After"); got != "Sat, 26 Dec 2026 00:00:00 GMT" {
		t.Errorf("Retry-After = %q, want the reset time", got)
	}
}

func TestHandleGetWeatherProbabilities_GivenOneRequestRefused_WhenCalled_ThenReturnsTheOthersModels(t *testing.T) {
	limit := &openmeteo.DailyLimitError{ResetAt: time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)}
	app := newProbabilitiesTestApp(&stubLocationService{fp: testPoint()}, &ensembleSnapshot{t: t, err: limit, failing: openmeteo.EnsembleWithGusts.Name})

	w, body := getProbabilities(t, app)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body)
	}
	if len(body.Models) != 3 || body.Models[0].ID != "GemEnsemble" || body.Combined.Members != 27 {
		t.Errorf("models = %d from %s, combined members = %d; want GEM and the AI ensembles, 27 members", len(body.Models), body.Models[0].ID, body.Combined.Members)
	}
	if body.Combined.Hourly.Gust[0] != nil {
		t.Errorf("combined gust = %+v, want null: no model left sends gusts", body.Combined.Hourly.Gust[0])
	}
}

func TestHandleGetWeatherProbabilities_GivenProviderFailure_WhenCalled_ThenReturns502WithoutProviderText(t *testing.T) {
	app := newProbabilitiesTestApp(&stubLocationService{fp: testPoint()}, &ensembleSnapshot{t: t, err: errors.New("open-meteo said: secret detail")})

	w, _ := getProbabilities(t, app)

	if w.Code != http.StatusBadGateway || strings.Contains(w.Body.String(), "secret") {
		t.Errorf("status = %d body = %s, want 502 without provider text", w.Code, w.Body)
	}
}

func TestHandleGetWeatherProbabilities_GivenPointOutsideCoverage_WhenCalled_ThenReturnsNotCovered(t *testing.T) {
	app := newProbabilitiesTestApp(&stubLocationService{err: fmt.Errorf("wrapped: %w", location.ErrNotCovered)}, &ensembleSnapshot{t: t})

	w, _ := getProbabilities(t, app)

	assertError(t, w, http.StatusNotFound, "not_covered")
}

func TestSwagger_ListsWeatherProbabilitiesWithItsResponseShape(t *testing.T) {
	doc := docs.SwaggerInfo.ReadDoc()
	for _, want := range []string{`"/weather/probabilities"`, `"main.WeatherProbabilitiesResponse"`, `"main.ProbabilitySpread"`, `"main.ProbabilityDayRange"`, `"snowTotal"`, `"atLeast"`, `"anchorFactor"`, `"rawSnowTotal"`, `"rawPrecipitationTotal"`, `"rawSnow"`, `"rawSnowfall"`} {
		if !strings.Contains(doc, want) {
			t.Errorf("swagger has no %s", want)
		}
	}
	// The adjusted numbers start from the anchored members, so without a factor they equal those, not the raw ones.
	if !strings.Contains(doc, "equal the unadjusted ones (snow, not rawSnow") || strings.Contains(doc, "equal the raw ones") {
		t.Error("swagger does not say that the adjusted numbers equal the unadjusted ones when no factor applies")
	}
}

// everyModelDoubled is a stored station fit that doubles every model's water.
type everyModelDoubled struct{}

func (everyModelDoubled) StationFit(float64, float64) (weather.StationFit, bool, error) {
	factors := map[string]float64{}
	for _, m := range weather.AllModels {
		factors[m.ID] = 2
	}
	return weather.StationFit{StationName: "Red Mountain Pass", From: "2026-10-31", To: "2026-12-24", Factors: factors}, true, nil
}

func TestHandleGetWeatherProbabilities_GivenAStationFit_WhenCalled_ThenReturnsRawAndAdjustedChances(t *testing.T) {
	raw := newProbabilitiesTestApp(&stubLocationService{fp: testPoint()}, &ensembleSnapshot{t: t})
	app := newProbabilitiesTestApp(&stubLocationService{fp: testPoint()}, &ensembleSnapshot{t: t})
	app.probabilityService = weather.NewProbabilityServiceWithProvider(&ensembleSnapshot{t: t}, failingForecasts{}, everyModelDoubled{}, app.logger)

	_, before := getProbabilities(t, raw)
	w, body := getProbabilities(t, app)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body)
	}
	if a := body.Adjustment; a.Status != "adjusted" || a.StationName != "Red Mountain Pass" || a.From != "2026-10-31" || a.To != "2026-12-24" {
		t.Errorf("adjustment = %+v", a)
	}
	if f := body.Models[0].AdjustmentFactor; f == nil || *f != 2 || body.Combined.AdjustmentFactor != nil {
		t.Errorf("factors: first model %v, combined %v; want 2 and none", f, body.Combined.AdjustmentFactor)
	}
	day, rawDay := body.Combined.Daily[0], before.Combined.Daily[0]
	if fmt.Sprint(chanceValues(day.Snow)) != fmt.Sprint(chanceValues(rawDay.Snow)) {
		t.Errorf("raw chances changed with a fit: %v, without %v", chanceValues(day.Snow), chanceValues(rawDay.Snow))
	}
	if len(day.AdjustedSnow) != 3 || day.AdjustedSnowfall.P50 == nil || day.Snowfall.P50 == nil {
		t.Fatalf("day = %+v, want three adjusted chances and both ranges", day)
	}
	if got, want := *day.AdjustedSnowfall.P50, 2**day.Snowfall.P50; got < want-0.02 || got > want+0.02 {
		t.Errorf("adjusted median = %v, want twice the raw %v", got, *day.Snowfall.P50)
	}
	for i, m := range append(body.Models, body.Combined) {
		was := append(before.Models, before.Combined)[i].Hourly
		if !reflect.DeepEqual(m.Hourly.SnowTotal, was.SnowTotal) || !reflect.DeepEqual(m.Hourly.PrecipitationTotal, was.PrecipitationTotal) || !reflect.DeepEqual(m.Hourly.Gust, was.Gust) {
			t.Errorf("%s raw bands or gusts changed with a fit", m.ID)
		}
		for name, pair := range map[string][2][]*ProbabilitySpread{
			"snow":          {m.Hourly.SnowTotal, m.Hourly.AdjustedSnowTotal},
			"precipitation": {m.Hourly.PrecipitationTotal, m.Hourly.AdjustedPrecipitationTotal},
		} {
			rawBand, band := pair[0], pair[1]
			if len(band) != len(body.Hourly.Times) || rawBand[23] == nil || band[23] == nil {
				t.Fatalf("%s adjusted %s band has %d hours, want one per time with a value at hour 23", m.ID, name, len(band))
			}
			if got, want := band[23].P90, 2*rawBand[23].P90; want <= 0 || got < want-0.02 || got > want+0.02 || band[23].Members != rawBand[23].Members {
				t.Errorf("%s adjusted %s band = %+v, want twice the raw %+v", m.ID, name, band[23], rawBand[23])
			}
		}
	}
}

func TestHandleGetWeatherProbabilities_GivenNoFit_WhenCalled_ThenAdjustedChancesEqualTheRawOnes(t *testing.T) {
	app := newProbabilitiesTestApp(&stubLocationService{fp: testPoint()}, &ensembleSnapshot{t: t})

	w, body := getProbabilities(t, app)

	if body.Adjustment.Status != "no_fit" || body.Adjustment.Reason == "" || strings.Contains(w.Body.String(), "adjustmentFactor") || strings.Contains(w.Body.String(), "adjustedSnowTotal") || strings.Contains(w.Body.String(), "adjustedPrecipitationTotal") {
		t.Errorf("adjustment = %+v, want no_fit with a reason, no factors and no adjusted bands", body.Adjustment)
	}
	for _, m := range append(body.Models, body.Combined) {
		for _, d := range m.Daily {
			if fmt.Sprint(chanceValues(d.AdjustedSnow)) != fmt.Sprint(chanceValues(d.Snow)) {
				t.Errorf("%s %s adjusted = %v, raw = %v", m.ID, d.Date, chanceValues(d.AdjustedSnow), chanceValues(d.Snow))
			}
		}
	}
}

// chanceValues is each chance as text, with its members; a missing chance reads as none.
func chanceValues(chances []ProbabilityChance) []string {
	out := make([]string, len(chances))
	for i, c := range chances {
		out[i] = "none"
		if c.Chance != nil {
			out[i] = fmt.Sprintf("%v of %d", *c.Chance, c.Members)
		}
	}
	return out
}

// wetGfsForecast is a forecast on the ensemble snapshot's hours, 25°F and 0.1 in of water an hour from GFS, and
// no water from any other model.
type wetGfsForecast struct{ failingForecasts }

func (wetGfsForecast) GetForecast(types.ForecastPoint) (*weather.Forecast, error) {
	denver, err := time.LoadLocation("America/Denver")
	if err != nil {
		return nil, err
	}
	day := weather.DailyForecast{}
	for i := range 51 {
		day.HourlyForecasts = append(day.HourlyForecasts, weather.HourlyForecast{
			Start:         time.Date(2026, 12, 25, i, 0, 0, 0, denver),
			SnowRatio:     13,
			Temperature:   weather.ModelValues[types.Temperature]{weather.ModelGfsSeamless: types.NewTemperatureFromFahrenheit(25)},
			Precipitation: weather.ModelValues[types.Precipitation]{weather.ModelGfsSeamless: types.NewPrecipitationFromInches(0.1)},
		})
	}
	return &weather.Forecast{DailyForecasts: []weather.DailyForecast{day}}, nil
}

// tenfoldWater is the ensemble snapshot with ten times the water: the recorded days are too dry to anchor.
type tenfoldWater struct{ ensembleSnapshot }

func (p *tenfoldWater) GetEnsemble(request openmeteo.EnsembleRequest, latitude, longitude, elevationMeters float64, forecastDays int, timezone string) (*openmeteo.EnsembleAPIResponse, error) {
	resp, err := p.ensembleSnapshot.GetEnsemble(request, latitude, longitude, elevationMeters, forecastDays, timezone)
	if err != nil {
		return nil, err
	}
	for name, column := range resp.Hourly.Columns {
		if strings.HasPrefix(name, openmeteo.EnsemblePrecipitation) {
			for _, v := range column {
				if v != nil {
					*v *= 10
				}
			}
		}
	}
	return resp, nil
}

func TestHandleGetWeatherProbabilities_GivenAParentForecast_WhenCalled_ThenReturnsTheAnchorFactorWithTheRawPercentiles(t *testing.T) {
	app := newProbabilitiesTestApp(&stubLocationService{fp: testPoint()}, &ensembleSnapshot{t: t})
	app.probabilityService = weather.NewProbabilityServiceWithProvider(&tenfoldWater{ensembleSnapshot{t: t}}, wetGfsForecast{}, nil, app.logger)

	w, body := getProbabilities(t, app)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body)
	}
	n := len(body.Hourly.Times)
	for _, m := range append(body.Models, body.Combined) {
		day, h := m.Daily[0], m.Hourly
		if len(h.RawSnowTotal) != n || len(h.RawPrecipitationTotal) != n || len(day.RawSnow) != 3 || day.RawSnowfall.P50 == nil {
			t.Fatalf("%s: %d and %d raw hours, day %+v; want the raw members' numbers for each", m.ID, len(h.RawSnowTotal), len(h.RawPrecipitationTotal), day)
		}
		if m.ID != "GfsEnsemble" {
			if day.AnchorFactor != nil {
				t.Errorf("%s anchor factor = %v, want none: its parent sent no water", m.ID, *day.AnchorFactor)
			}
			continue
		}
		// 2.4 in from the parent is over 2.5 times the ensemble's mean, so the factor stops at the ceiling.
		if day.AnchorFactor == nil || *day.AnchorFactor != weather.MaxAnchorFactor {
			t.Fatalf("GFS anchor factor = %v, want %v", day.AnchorFactor, weather.MaxAnchorFactor)
		}
		for name, pair := range map[string][2]float64{
			"water":        {h.PrecipitationTotal[23].P90, h.RawPrecipitationTotal[23].P90},
			"snow":         {h.SnowTotal[23].P90, h.RawSnowTotal[23].P90},
			"day snowfall": {*day.Snowfall.P90, *day.RawSnowfall.P90},
		} {
			// Each is rounded to 0.01.
			if anchored, raw := pair[0], pair[1]; raw <= 0 || anchored < 2.5*raw-0.02 || anchored > 2.5*raw+0.02 {
				t.Errorf("GFS %s = %v anchored and %v raw, want 2.5 times", name, anchored, raw)
			}
		}
	}
}

// withTemperature is the ensemble snapshot, recorded before Medi asked for temperature, with one: 20.004°F for
// the GFS ensemble's control run and 30°F for its first member, every hour.
type withTemperature struct{ ensembleSnapshot }

func (p *withTemperature) GetEnsemble(request openmeteo.EnsembleRequest, latitude, longitude, elevationMeters float64, forecastDays int, timezone string) (*openmeteo.EnsembleAPIResponse, error) {
	resp, err := p.ensembleSnapshot.GetEnsemble(request, latitude, longitude, elevationMeters, forecastDays, timezone)
	if err != nil || request.Name != openmeteo.EnsembleWithGusts.Name {
		return resp, err
	}
	for name, v := range map[string]float64{"temperature_2m_": 20.004, "temperature_2m_member01_": 30} {
		column := make([]*float64, len(resp.Hourly.Time))
		for i := range column {
			column[i] = &v
		}
		resp.Hourly.Columns[name+openmeteo.EnsembleKeyGFS] = column
	}
	return resp, nil
}

func TestHandleGetWeatherProbabilities_GivenOneEnsembleWithTemperature_WhenCalled_ThenOnlyItAndAllHaveASpread(t *testing.T) {
	app := newProbabilitiesTestApp(&stubLocationService{fp: testPoint()}, &withTemperature{ensembleSnapshot{t: t}})

	w, body := getProbabilities(t, app)

	if w.Code != http.StatusOK || body.Units.Temperature != "°F" {
		t.Fatalf("status = %d, unit %q: %s", w.Code, body.Units.Temperature, w.Body)
	}
	want := ProbabilitySpread{P10: 20, P25: 20, P50: 25, P75: 30, P90: 30, Members: 2}
	for _, m := range append(body.Models, body.Combined) {
		got := m.Hourly.Temperature
		if len(got) != len(body.Hourly.Times) {
			t.Fatalf("%s: %d temperatures for %d hours", m.ID, len(got), len(body.Hourly.Times))
		}
		if m.ID == "GfsEnsemble" || m.ID == "All" {
			if got[12] == nil || *got[12] != want {
				t.Errorf("%s temperature = %+v, want %+v", m.ID, got[12], want)
			}
		} else if got[12] != nil {
			t.Errorf("%s temperature = %+v, want null: it sent none", m.ID, got[12])
		}
	}
}
