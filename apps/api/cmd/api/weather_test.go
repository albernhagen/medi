package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"medi/docs"
	"medi/internal/config"
	"medi/internal/location"
	"medi/internal/providers/openmeteo"
	"medi/internal/types"
	"medi/internal/weather"

	"github.com/gin-gonic/gin"
)

const forecastURL = "/weather/forecast?latitude=39.11539&longitude=-107.65840"

type stubWeatherService struct {
	forecast   *weather.Forecast
	discussion *weather.ForecastDiscussion
	err        error
	gotPoint   types.ForecastPoint
	gotFeet    float64
}

func (s *stubWeatherService) GetForecast(point types.ForecastPoint) (*weather.Forecast, error) {
	s.gotPoint = point
	return s.forecast, s.err
}

func (s *stubWeatherService) GetForecastAtElevation(point types.ForecastPoint, feet float64) (*weather.Forecast, error) {
	s.gotPoint = point
	s.gotFeet = feet
	return s.forecast, s.err
}

// snapshotProvider answers with the Open-Meteo snapshot in internal/weather/testdata.
type snapshotProvider struct {
	t             *testing.T
	gotElevationM float64
	calls         int
}

func (p *snapshotProvider) GetForecast(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) (*openmeteo.ForecastAPIResponse, error) {
	p.gotElevationM = elevationMeters
	p.calls++
	raw, err := os.ReadFile("../../internal/weather/testdata/openmeteo_forecast_response.json")
	if err != nil {
		p.t.Fatal(err)
	}
	var resp openmeteo.ForecastAPIResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		p.t.Fatal(err)
	}
	resp.FetchedAt = time.Date(2026, 2, 19, 20, 0, 0, 0, time.UTC)
	return &resp, nil
}

type denverTimezone struct{}

func (denverTimezone) GetTimezone(latitude, longitude float64) (string, error) {
	return "America/Denver", nil
}

func testPoint() *types.ForecastPoint {
	return &types.ForecastPoint{
		Coordinates:     types.NewCoords(39.11539, -107.65840),
		Elevation:       types.NewElevationFromFeet(10318),
		ElevationSource: types.ElevationSourceUSGS,
		Location:        types.LocationInfo{Name: "Mesa Lakes", State: "Colorado", Country: "United States", CountryCode: "us"},
		TimeZone:        "America/Denver",
	}
}

func TestHandleGetWeatherForecast_GivenFallbackElevation_WhenCalled_ThenNamesItsSource(t *testing.T) {
	point := testPoint()
	point.Elevation = types.NewElevationFromMeters(3145)
	point.ElevationSource = types.ElevationSourceOpenMeteo
	// The weather service copies the point it is given into the forecast.
	forecast := oneDayForecast(func(*weather.DailyForecast) {})
	forecast.ForecastPoint = *point
	app := newWeatherTestApp(&stubLocationService{fp: point}, &stubWeatherService{forecast: forecast})

	w, body := getForecast(t, app, forecastURL)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body)
	}
	if body.Point.ElevationSource != "open-meteo" {
		t.Errorf("elevationSource = %q, want open-meteo", body.Point.ElevationSource)
	}
}

func newWeatherTestApp(loc location.Service, svc weather.Service) *App {
	gin.SetMode(gin.TestMode)
	app := &App{
		router:          gin.New(),
		logger:          slog.New(slog.DiscardHandler),
		locationService: loc,
		weatherService:  svc,
	}
	app.router.GET("/weather/forecast", app.handleGetWeatherForecast)
	return app
}

func getForecast(t *testing.T, app *App, url string) (*httptest.ResponseRecorder, WeatherForecastResponse) {
	t.Helper()
	w := httptest.NewRecorder()
	app.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, url, nil))
	var body WeatherForecastResponse
	if w.Code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
	}
	return w, body
}

// oneDayForecast has one day of two hours, with the given hourly and daily values set by fill.
func oneDayForecast(fill func(day *weather.DailyForecast)) *weather.Forecast {
	loc, _ := time.LoadLocation("America/Denver")
	start := time.Date(2026, 2, 19, 0, 0, 0, 0, loc)
	day := weather.DailyForecast{
		Timestamp: start,
		HourlyForecasts: []weather.HourlyForecast{
			emptyHour(start),
			emptyHour(start.Add(time.Hour)),
		},
		HighTemperature:    weather.ModelValues[types.Temperature]{},
		LowTemperature:     weather.ModelValues[types.Temperature]{},
		TotalSnowfall:      weather.ModelValues[types.Precipitation]{},
		TotalPrecipitation: weather.ModelValues[types.Precipitation]{},
		MaxWindSpeed:       weather.ModelValues[types.WindSpeed]{},
		MaxWindGusts:       weather.ModelValues[types.WindSpeed]{},
		PartialDay:         weather.ModelValues[bool]{},
	}
	fill(&day)
	return &weather.Forecast{
		ForecastPoint:  *testPoint(),
		Timezone:       "America/Denver",
		PrimaryModel:   weather.ModelGfsSeamless,
		DailyForecasts: []weather.DailyForecast{day},
	}
}

func emptyHour(start time.Time) weather.HourlyForecast {
	return weather.HourlyForecast{
		Start:               start,
		End:                 start.Add(time.Hour),
		FreezingLevelHeight: weather.ModelValues[float64]{},
		Temperature:         weather.ModelValues[types.Temperature]{},
		Precipitation:       weather.ModelValues[types.Precipitation]{},
		CloudCover:          weather.ModelValues[float64]{},
		Wind:                weather.ModelValues[types.Wind]{},
		Snowfall:            weather.ModelValues[types.Precipitation]{},
		SnowDepth:           weather.ModelValues[types.SnowDepth]{},
		SnowWater:           weather.ModelValues[types.Precipitation]{},
		RainWater:           weather.ModelValues[types.Precipitation]{},
	}
}

func TestHandleGetWeatherForecast_GivenSnapshot_WhenCalled_ThenEveryModelWithDataHasHourlyAndDailyValuesInNamedUnits(t *testing.T) {
	provider := &snapshotProvider{t: t}
	svc := weather.NewWeatherServiceWithProvider(provider, nil, denverTimezone{},
		&config.Config{App: config.AppConfig{ForecastDays: 16}}, slog.New(slog.DiscardHandler))
	app := newWeatherTestApp(&stubLocationService{fp: testPoint()}, svc)

	w, body := getForecast(t, app, forecastURL)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body)
	}
	if got, want := provider.gotElevationM, testPoint().Elevation.Meters; got != want {
		t.Errorf("forecast elevation = %v m, want the point's %v m", got, want)
	}
	if body.Point.Latitude != 39.11539 || body.Point.Elevation != 10318 || body.Point.TimeZone != "America/Denver" ||
		body.Point.ElevationSource != "usgs" {
		t.Errorf("point = %+v", body.Point)
	}
	if body.Units.Temperature != "°F" || body.Units.Precipitation != "in" || body.Units.WindSpeed != "mph" ||
		body.Units.FreezingLevel != "ft" || body.Units.SnowDepth != "ft" || body.Units.Elevation != "ft" {
		t.Errorf("units = %+v, want US units", body.Units)
	}
	if body.Source.Name != "Open-Meteo" || body.Source.Licence == "" || body.Source.URL == "" {
		t.Errorf("source = %+v, want the Open-Meteo credit line", body.Source)
	}
	if body.FetchedAt == nil || !body.FetchedAt.Equal(time.Date(2026, 2, 19, 20, 0, 0, 0, time.UTC)) {
		t.Errorf("fetchedAt = %v, want 2026-02-19T20:00:00Z", body.FetchedAt)
	}
	if len(body.Models) == 0 || len(body.Models) != len(body.Hourly.Models) || len(body.Models) != len(body.Daily.Models) {
		t.Fatalf("models = %d, hourly = %d, daily = %d; want the same, above 0", len(body.Models), len(body.Hourly.Models), len(body.Daily.Models))
	}
	if len(body.Hourly.Times) == 0 || !strings.HasSuffix(body.Hourly.Times[0], "-07:00") {
		t.Errorf("first hour = %v, want a time with its UTC offset", body.Hourly.Times)
	}
	if len(body.Hourly.SnowRatio) != len(body.Hourly.Times) {
		t.Errorf("snowRatio has %d entries, want one per time (%d)", len(body.Hourly.SnowRatio), len(body.Hourly.Times))
	}
	for i, r := range body.Hourly.SnowRatio {
		if r < 5 || r > 25 {
			t.Errorf("snowRatio[%d] = %v, want 5 to 25", i, r)
		}
	}
	if len(body.Hourly.SnowRatioSource) != len(body.Hourly.Times) {
		t.Errorf("snowRatioSource has %d entries, want one per time (%d)", len(body.Hourly.SnowRatioSource), len(body.Hourly.Times))
	}
	for i, s := range body.Hourly.SnowRatioSource {
		if s != "nbm" && s != "temperature" && s != "default" {
			t.Errorf("snowRatioSource[%d] = %q, want nbm, temperature or default", i, s)
		}
	}
	if provider.calls != 1 {
		t.Errorf("Open-Meteo calls = %d, want 1: the ratio's source comes from the same answer", provider.calls)
	}
	if len(body.Daily.Dates) == 0 || body.Daily.Dates[0] != "2026-02-19" {
		t.Errorf("dates = %v, want to start on 2026-02-19", body.Daily.Dates)
	}
	for i, m := range body.Models {
		if m.Name == "" || m.ID != body.Hourly.Models[i].Model || m.ID != body.Daily.Models[i].Model {
			t.Errorf("model %d = %+v, want a name and the same order in hourly and daily", i, m)
		}
		h := body.Hourly.Models[i]
		if len(h.Temperature) != len(body.Hourly.Times) || len(h.WindGust) != len(body.Hourly.Times) {
			t.Errorf("%s: hourly arrays have %d entries, want %d", m.ID, len(h.Temperature), len(body.Hourly.Times))
		}
		if countValues(h.Temperature) == 0 {
			t.Errorf("%s: no hourly temperature", m.ID)
		}
		for _, g := range h.WindGust {
			if g != nil && *g < 0 {
				t.Errorf("%s: gust %v, want null for a missing gust", m.ID, *g)
			}
		}
		d := body.Daily.Models[i]
		if len(d.High) != len(body.Daily.Dates) || countValues(d.High) == 0 {
			t.Errorf("%s: daily highs = %d of %d dates", m.ID, countValues(d.High), len(body.Daily.Dates))
		}
	}
	aifs := hourlyFor(t, body, weather.ModelEcmwfAifs025Single)
	if countValues(aifs.WindGust) != 0 {
		t.Errorf("AIFS has %d gusts, want none: the snapshot has no gusts for it", countValues(aifs.WindGust))
	}
	if len(body.Models) != 8 {
		t.Errorf("models = %+v, want the 8 Medi asks for", body.Models)
	}
	for _, m := range body.Models {
		wantAI := m.ID == weather.ModelEcmwfAifs025Single || m.ID == weather.ModelNcepAigfs025
		if (m.Kind == "ai") != wantAI || m.Kind == "" {
			t.Errorf("%s kind = %q", m.ID, m.Kind)
		}
		if m.InConsensus != (m.ID != weather.ModelNcepAigfs025) {
			t.Errorf("%s inConsensus = %v, want false only for AIGFS", m.ID, m.InConsensus)
		}
	}
	// The snapshot has no conditions answer: the forecast is still whole, without conditions.
	if body.Conditions != nil {
		t.Errorf("conditions = %+v, want none without the conditions answer", body.Conditions)
	}
	if len(body.Daily.Sunrise) != len(body.Daily.Dates) || countStrings(body.Daily.Sunrise) != 0 {
		t.Errorf("sunrise = %v, want one null per date", body.Daily.Sunrise)
	}
}

func countStrings(values []*string) int {
	n := 0
	for _, v := range values {
		if v != nil {
			n++
		}
	}
	return n
}

func TestHandleGetWeatherForecast_GivenConditions_WhenCalled_ThenTheyAreSentForThePointWithSunriseAndSunset(t *testing.T) {
	denver, _ := time.LoadLocation("America/Denver")
	sunrise := time.Date(2026, 2, 19, 6, 58, 0, 0, denver)
	f := oneDayForecast(func(d *weather.DailyForecast) {
		d.Sunrise = &sunrise
		temp, humidity, code, day := 12.5, 0.81, 73, true
		d.HourlyForecasts[0].Temperature[weather.ModelGfsSeamless] = types.NewTemperatureFromFahrenheit(20)
		d.HourlyForecasts[0].Conditions = &weather.PointConditions{
			ApparentTemperatureF: &temp, RelativeHumidity: &humidity, WeatherCode: &code, IsDay: &day,
		}
	})
	f.HasConditions = true
	app := newWeatherTestApp(&stubLocationService{fp: testPoint()}, &stubWeatherService{forecast: f})

	_, body := getForecast(t, app, forecastURL)

	c := body.Conditions
	if c == nil {
		t.Fatal("conditions missing")
	}
	if len(c.ApparentTemperature) != len(body.Hourly.Times) {
		t.Fatalf("conditions have %d hours, want %d", len(c.ApparentTemperature), len(body.Hourly.Times))
	}
	if *c.ApparentTemperature[0] != 12.5 || *c.RelativeHumidity[0] != 81 || *c.WeatherCode[0] != 73 || !*c.IsDay[0] {
		t.Errorf("hour 0 conditions = %v %v %v %v", *c.ApparentTemperature[0], *c.RelativeHumidity[0], *c.WeatherCode[0], *c.IsDay[0])
	}
	if c.ApparentTemperature[1] != nil || c.Visibility[0] != nil {
		t.Error("a missing condition is not null")
	}
	if body.Daily.Sunrise[0] == nil || *body.Daily.Sunrise[0] != "2026-02-19T06:58:00-07:00" || body.Daily.Sunset[0] != nil {
		t.Errorf("sunrise %v, sunset %v", body.Daily.Sunrise, body.Daily.Sunset)
	}
}

func TestHandleGetWeatherForecast_GivenNoNbmFields_WhenCalled_ThenTheOtherFourAreReturnedWithoutNbm(t *testing.T) {
	// White Pass, BC (59.71, -135.05) is outside NBM's area: Open-Meteo leaves its fields out.
	f := oneDayForecast(func(d *weather.DailyForecast) {
		for i, id := range []string{weather.ModelEcmwIfs, weather.ModelGemSeamless, weather.ModelGfsSeamless, weather.ModelEcmwfAifs025Single} {
			d.HourlyForecasts[0].Temperature[id] = types.NewTemperatureFromFahrenheit(float64(10 + i))
			d.HighTemperature[id] = types.NewTemperatureFromFahrenheit(float64(10 + i))
		}
	})
	app := newWeatherTestApp(&stubLocationService{fp: testPoint()}, &stubWeatherService{forecast: f})

	w, body := getForecast(t, app, forecastURL)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body)
	}
	var ids []string
	for _, m := range body.Models {
		ids = append(ids, m.ID)
	}
	want := []string{weather.ModelEcmwIfs, weather.ModelEcmwfAifs025Single, weather.ModelGfsSeamless, weather.ModelGemSeamless}
	if fmt.Sprint(ids) != fmt.Sprint(want) {
		t.Errorf("models = %v, want %v", ids, want)
	}
	for _, h := range body.Hourly.Models {
		if h.Model == weather.ModelNcepNbmConus {
			t.Error("hourly has an NBM entry, want none")
		}
	}
	for _, d := range body.Daily.Models {
		if d.Model == weather.ModelNcepNbmConus {
			t.Error("daily has an NBM entry, want none")
		}
	}
}

func TestHandleGetWeatherForecast_GivenMissingHour_WhenCalled_ThenItIsNullNotZero(t *testing.T) {
	f := oneDayForecast(func(d *weather.DailyForecast) {
		d.HourlyForecasts[1].Temperature[weather.ModelGfsSeamless] = types.NewTemperatureFromFahrenheit(0)
		d.HourlyForecasts[1].CloudCover[weather.ModelGfsSeamless] = 0.57
	})
	app := newWeatherTestApp(&stubLocationService{fp: testPoint()}, &stubWeatherService{forecast: f})

	w, body := getForecast(t, app, forecastURL)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body)
	}
	gfs := hourlyFor(t, body, weather.ModelGfsSeamless)
	if gfs.Temperature[0] != nil {
		t.Errorf("hour 0 temperature = %v, want null", *gfs.Temperature[0])
	}
	if gfs.Temperature[1] == nil || *gfs.Temperature[1] != 0 {
		t.Errorf("hour 1 temperature = %v, want a real 0 °F", gfs.Temperature[1])
	}
	if gfs.CloudCover[1] == nil || *gfs.CloudCover[1] != 57 {
		t.Errorf("hour 1 cloud cover = %v, want 57 (%%)", gfs.CloudCover[1])
	}
	if !strings.Contains(w.Body.String(), `"temperature":[null,0]`) {
		t.Errorf("body does not send the missing hour as null: %s", w.Body)
	}
}

func TestHandleGetWeatherForecast_GivenPartialDay_WhenCalled_ThenThatModelsDayIsPartial(t *testing.T) {
	f := oneDayForecast(func(d *weather.DailyForecast) {
		d.HourlyForecasts[0].Temperature[weather.ModelEcmwfAifs025Single] = types.NewTemperatureFromFahrenheit(20)
		d.HourlyForecasts[0].Temperature[weather.ModelGfsSeamless] = types.NewTemperatureFromFahrenheit(21)
		d.HourlyForecasts[1].Temperature[weather.ModelGfsSeamless] = types.NewTemperatureFromFahrenheit(22)
		d.HighTemperature[weather.ModelEcmwfAifs025Single] = types.NewTemperatureFromFahrenheit(20)
		d.HighTemperature[weather.ModelGfsSeamless] = types.NewTemperatureFromFahrenheit(22)
		d.PartialDay[weather.ModelEcmwfAifs025Single] = true
	})
	app := newWeatherTestApp(&stubLocationService{fp: testPoint()}, &stubWeatherService{forecast: f})

	_, body := getForecast(t, app, forecastURL)

	if d := dailyFor(t, body, weather.ModelEcmwfAifs025Single); !d.Partial[0] {
		t.Errorf("AIFS partial = %v, want true", d.Partial)
	}
	if d := dailyFor(t, body, weather.ModelGfsSeamless); d.Partial[0] {
		t.Errorf("GFS partial = %v, want false", d.Partial)
	}
}

func TestHandleGetWeatherForecast_GivenModelWithoutGusts_WhenCalled_ThenGustIsNullNotMinusOne(t *testing.T) {
	f := oneDayForecast(func(d *weather.DailyForecast) {
		d.HourlyForecasts[0].Wind[weather.ModelEcmwfAifs025Single] = types.NewWind(12, -1, 270)
		d.HourlyForecasts[0].Wind[weather.ModelGfsSeamless] = types.NewWind(10, 25, 180)
		d.MaxWindSpeed[weather.ModelEcmwfAifs025Single] = types.NewWindSpeedFromMph(12)
		d.MaxWindGusts[weather.ModelGfsSeamless] = types.NewWindSpeedFromMph(25)
	})
	app := newWeatherTestApp(&stubLocationService{fp: testPoint()}, &stubWeatherService{forecast: f})

	_, body := getForecast(t, app, forecastURL)

	aifs := hourlyFor(t, body, weather.ModelEcmwfAifs025Single)
	if aifs.WindGust[0] != nil {
		t.Errorf("AIFS gust = %v, want null", *aifs.WindGust[0])
	}
	if aifs.WindSpeed[0] == nil || *aifs.WindSpeed[0] != 12 || aifs.WindDirection[0] == nil || *aifs.WindDirection[0] != 270 {
		t.Errorf("AIFS wind = %v / %v, want 12 mph from 270°", aifs.WindSpeed[0], aifs.WindDirection[0])
	}
	if d := dailyFor(t, body, weather.ModelEcmwfAifs025Single); d.MaxWindGust[0] != nil {
		t.Errorf("AIFS max gust = %v, want null", *d.MaxWindGust[0])
	}
	if gfs := hourlyFor(t, body, weather.ModelGfsSeamless); gfs.WindGust[0] == nil || *gfs.WindGust[0] != 25 {
		t.Errorf("GFS gust = %v, want 25", gfs.WindGust[0])
	}
}

func TestHandleGetWeatherForecast_GivenPrimaryModelMissing_WhenCalled_ThenOthersAreStillReturned(t *testing.T) {
	f := oneDayForecast(func(d *weather.DailyForecast) {
		d.HourlyForecasts[0].Temperature[weather.ModelNcepNbmConus] = types.NewTemperatureFromFahrenheit(18)
		d.HourlyForecasts[0].Snowfall[weather.ModelEcmwIfs] = types.NewPrecipitationFromInches(0.4)
	})
	app := newWeatherTestApp(&stubLocationService{fp: testPoint()}, &stubWeatherService{forecast: f})

	w, body := getForecast(t, app, forecastURL)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body)
	}
	var ids []string
	for _, m := range body.Models {
		ids = append(ids, m.ID)
		if m.Primary {
			t.Errorf("%s is marked primary, want no primary: GFS has no data", m.ID)
		}
	}
	if fmt.Sprint(ids) != fmt.Sprint([]string{weather.ModelNcepNbmConus, weather.ModelEcmwIfs}) {
		t.Errorf("models = %v, want NBM and ECMWF only", ids)
	}
}

func TestHandleGetWeatherForecast_GivenBadCoordinates_WhenCalled_ThenReturns400(t *testing.T) {
	// The real location service, so its range check runs. Its providers are never reached.
	loc := location.NewLocationServiceWithProviders(slog.New(slog.DiscardHandler), nil, nil, nil, denverTimezone{})
	svc := &stubWeatherService{forecast: oneDayForecast(func(*weather.DailyForecast) {})}
	app := newWeatherTestApp(loc, svc)

	for _, query := range []string{"", "?latitude=39.1", "?longitude=-107.6", "?latitude=91&longitude=-107.6",
		"?latitude=39.1&longitude=-181", "?latitude=abc&longitude=-107.6"} {
		w, _ := getForecast(t, app, "/weather/forecast"+query)
		if w.Code != http.StatusBadRequest {
			t.Errorf("query %q: status = %d, want 400", query, w.Code)
		}
	}
}

func TestHandleGetWeatherForecast_GivenPointOutsideCoverage_WhenCalled_ThenReturnsNotCovered(t *testing.T) {
	app := newWeatherTestApp(&stubLocationService{err: fmt.Errorf("wrapped: %w", location.ErrNotCovered)}, &stubWeatherService{})

	w, _ := getForecast(t, app, "/weather/forecast?latitude=45.9&longitude=6.9")

	assertError(t, w, http.StatusNotFound, "not_covered")
}

func TestHandleGetWeatherForecast_GivenDailyLimit_WhenCalled_ThenReturns503WithCode(t *testing.T) {
	reset := time.Date(2026, 2, 20, 0, 0, 0, 0, time.UTC)
	limit := fmt.Errorf("failed to get forecast: %w", &openmeteo.DailyLimitError{ResetAt: reset})
	app := newWeatherTestApp(&stubLocationService{fp: testPoint()}, &stubWeatherService{err: limit})

	w, _ := getForecast(t, app, forecastURL)

	assertError(t, w, http.StatusServiceUnavailable, "daily_limit")
	if got := w.Header().Get("Retry-After"); got != "Fri, 20 Feb 2026 00:00:00 GMT" {
		t.Errorf("Retry-After = %q, want the reset time", got)
	}
}

func TestHandleGetWeatherForecast_GivenProviderFailure_WhenCalled_ThenReturns502WithoutProviderText(t *testing.T) {
	cases := map[string]*App{
		"location": newWeatherTestApp(&stubLocationService{err: errors.New("usgs said: secret detail")}, &stubWeatherService{}),
		"weather":  newWeatherTestApp(&stubLocationService{fp: testPoint()}, &stubWeatherService{err: errors.New("open-meteo said: secret detail")}),
	}
	for name, app := range cases {
		w, _ := getForecast(t, app, forecastURL)
		if w.Code != http.StatusBadGateway {
			t.Errorf("%s: status = %d, want 502", name, w.Code)
		}
		if strings.Contains(w.Body.String(), "secret") {
			t.Errorf("%s: body leaks provider text: %s", name, w.Body)
		}
	}
}

func TestSwagger_ListsWeatherForecastWithItsResponseShape(t *testing.T) {
	doc := docs.SwaggerInfo.ReadDoc()
	for _, want := range []string{`"/weather/forecast"`, `"main.WeatherForecastResponse"`, `"main.WeatherHourlyModel"`, `"windGust"`, `"partial"`, `"snowRatio"`, `"snowRatioSource"`} {
		if !strings.Contains(doc, want) {
			t.Errorf("swagger has no %s", want)
		}
	}
}

func TestAllModels_NameEveryModel(t *testing.T) {
	seen := map[string]bool{}
	for _, m := range weather.AllModels {
		if m.ID == "" || m.Name == "" || seen[m.ID] {
			t.Errorf("model %+v: want a unique id and a name", m)
		}
		seen[m.ID] = true
	}
	if len(seen) != 8 {
		t.Errorf("AllModels names %d models, want the 8 Medi asks for", len(seen))
	}
}

func assertError(t *testing.T, w *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if w.Code != status {
		t.Fatalf("status = %d, want %d: %s", w.Code, status, w.Body)
	}
	var body ErrorResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Code != code {
		t.Errorf("code = %q, want %q", body.Code, code)
	}
}

func hourlyFor(t *testing.T, body WeatherForecastResponse, model string) WeatherHourlyModel {
	t.Helper()
	for _, m := range body.Hourly.Models {
		if m.Model == model {
			return m
		}
	}
	t.Fatalf("no hourly values for %s", model)
	return WeatherHourlyModel{}
}

func dailyFor(t *testing.T, body WeatherForecastResponse, model string) WeatherDailyModel {
	t.Helper()
	for _, m := range body.Daily.Models {
		if m.Model == model {
			return m
		}
	}
	t.Fatalf("no daily values for %s", model)
	return WeatherDailyModel{}
}

func countValues(values []*float64) int {
	n := 0
	for _, v := range values {
		if v != nil {
			n++
		}
	}
	return n
}

// stationFitsStub is a stored station fit for the adjusted water tests (MEDI-357).
type stationFitsStub struct {
	fit   weather.StationFit
	found bool
	err   error
	calls int
}

func (s *stationFitsStub) StationFit(float64, float64) (weather.StationFit, bool, error) {
	s.calls++
	return s.fit, s.found, s.err
}

func snapshotForecastApp(t *testing.T, fits weather.StationFits) (*App, *snapshotProvider) {
	t.Helper()
	provider := &snapshotProvider{t: t}
	svc := weather.NewWeatherServiceWithProvider(provider, nil, denverTimezone{},
		&config.Config{App: config.AppConfig{ForecastDays: 16}}, slog.New(slog.DiscardHandler))
	app := newWeatherTestApp(&stubLocationService{fp: testPoint()}, svc)
	app.stationFits = fits
	return app, provider
}

func TestHandleGetWeatherForecast_GivenStationFit_WhenCalled_ThenAdjustedWaterAndSnowAreBesideTheRawWithOneOpenMeteoCall(t *testing.T) {
	fits := &stationFitsStub{found: true, fit: weather.StationFit{
		StationName: "Red Mountain Pass", From: "2026-10-31", To: "2026-12-29",
		Factors: map[string]float64{weather.ModelGfsSeamless: 0.5},
	}}
	app, provider := snapshotForecastApp(t, fits)

	w, body := getForecast(t, app, forecastURL)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body)
	}
	if provider.calls != 1 || fits.calls != 1 {
		t.Errorf("Open-Meteo calls = %d, fit reads = %d; want 1 each", provider.calls, fits.calls)
	}
	a := body.Adjustment
	if a.Status != "adjusted" || a.StationName != "Red Mountain Pass" || a.From != "2026-10-31" || a.To != "2026-12-29" {
		t.Errorf("adjustment = %+v", a)
	}
	if a.Reason == "" || len(a.ModelsWithoutFactor) != len(body.Models)-1 {
		t.Errorf("adjustment = %+v, want a reason and every model but GFS listed", a)
	}

	gfs := hourlyFor(t, body, weather.ModelGfsSeamless)
	if gfs.AdjustmentFactor == nil || *gfs.AdjustmentFactor != 0.5 {
		t.Fatalf("GFS factor = %v, want 0.5", gfs.AdjustmentFactor)
	}
	if len(gfs.AdjustedPrecipitation) != len(body.Hourly.Times) || len(gfs.AdjustedSnowfall) != len(body.Hourly.Times) {
		t.Fatalf("adjusted arrays %d and %d long, want %d", len(gfs.AdjustedPrecipitation), len(gfs.AdjustedSnowfall), len(body.Hourly.Times))
	}
	snowHours := 0
	for i := range body.Hourly.Times {
		if (gfs.Precipitation[i] == nil) != (gfs.AdjustedPrecipitation[i] == nil) {
			t.Fatalf("hour %d: raw %v, adjusted %v; want both or neither", i, gfs.Precipitation[i], gfs.AdjustedPrecipitation[i])
		}
		if gfs.Precipitation[i] != nil && math.Abs(*gfs.AdjustedPrecipitation[i]-*gfs.Precipitation[i]*0.5) > 0.0006 {
			t.Errorf("hour %d: adjusted water %v, want %v times 0.5", i, *gfs.AdjustedPrecipitation[i], *gfs.Precipitation[i])
		}
		if gfs.SnowWater[i] != nil && gfs.AdjustedSnowfall[i] != nil {
			want := *gfs.SnowWater[i] * 0.5 * body.Hourly.SnowRatio[i]
			if math.Abs(*gfs.AdjustedSnowfall[i]-want) > 0.02 {
				t.Errorf("hour %d: adjusted snow %v, want %v (adjusted snow water times the hour's ratio)", i, *gfs.AdjustedSnowfall[i], want)
			}
			if *gfs.SnowWater[i] > 0 {
				snowHours++
			}
		}
	}
	if snowHours == 0 {
		t.Error("the snapshot has no GFS snow hour, so adjusted snow went untested")
	}
	ecmwf := hourlyFor(t, body, weather.ModelEcmwIfs)
	if ecmwf.AdjustmentFactor != nil || ecmwf.AdjustedPrecipitation != nil || ecmwf.AdjustedSnowfall != nil {
		t.Errorf("ECMWF has no factor but got %+v", ecmwf)
	}
}

func TestHandleGetWeatherForecast_GivenNoStationFit_WhenCalled_ThenNoAdjustedValuesAndItSaysWhy(t *testing.T) {
	cases := map[string]struct {
		fits       weather.StationFits
		wantStatus string
	}{
		"no store yet":   {weather.NoStationFits{}, "no_fit"},
		"not stored":     {&stationFitsStub{}, "no_fit"},
		"store failed":   {&stationFitsStub{err: errors.New("store down")}, "unavailable"},
		"no fits at all": {nil, "no_fit"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			app, provider := snapshotForecastApp(t, tc.fits)

			w, body := getForecast(t, app, forecastURL)

			if w.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200: %s", w.Code, w.Body)
			}
			if provider.calls != 1 {
				t.Errorf("Open-Meteo calls = %d, want 1", provider.calls)
			}
			a := body.Adjustment
			if a.Status != tc.wantStatus || a.Reason == "" || a.StationName != "" || a.From != "" {
				t.Errorf("adjustment = %+v, want %s with a reason and no fit", a, tc.wantStatus)
			}
			for _, key := range []string{"adjustmentFactor", "adjustedPrecipitation", "adjustedSnowfall"} {
				if strings.Contains(w.Body.String(), `"`+key+`"`) {
					t.Errorf("body has %s, want no adjusted values", key)
				}
			}
		})
	}
}

func TestHandleGetWeatherForecast_GivenStationFitAndElevationFeet_WhenCalled_ThenAdjustedSnowFollowsTheDerivedSplit(t *testing.T) {
	fits := &stationFitsStub{found: true, fit: weather.StationFit{
		StationName: "Red Mountain Pass", From: "2026-10-31", To: "2026-12-29",
		Factors: map[string]float64{weather.ModelGfsSeamless: 0.5},
	}}
	app, _ := snapshotForecastApp(t, fits)

	w, own := getForecast(t, app, forecastURL)
	if w.Code != http.StatusOK {
		t.Fatalf("own: status = %d, want 200: %s", w.Code, w.Body)
	}
	w, up := getForecast(t, app, forecastURL+"&elevationFeet=13000")
	if w.Code != http.StatusOK {
		t.Fatalf("derived: status = %d, want 200: %s", w.Code, w.Body)
	}
	if !up.Derived || up.Adjustment.Status != "adjusted" {
		t.Fatalf("derived = %v, adjustment = %+v; want a derived, adjusted answer", up.Derived, up.Adjustment)
	}
	gfsOwn, gfs := hourlyFor(t, own, weather.ModelGfsSeamless), hourlyFor(t, up, weather.ModelGfsSeamless)
	if len(gfs.AdjustedSnowfall) != len(up.Hourly.Times) {
		t.Fatalf("adjusted snow %d long, want %d", len(gfs.AdjustedSnowfall), len(up.Hourly.Times))
	}
	snowHours, changedHours := 0, 0
	for i := range up.Hourly.Times {
		if gfs.SnowWater[i] == nil || gfs.AdjustedSnowfall[i] == nil {
			continue
		}
		want := *gfs.SnowWater[i] * 0.5 * up.Hourly.SnowRatio[i]
		if math.Abs(*gfs.AdjustedSnowfall[i]-want) > 0.02 {
			t.Errorf("hour %d: adjusted snow %v, want %v (derived snow water times 0.5 times the derived ratio)", i, *gfs.AdjustedSnowfall[i], want)
		}
		if *gfs.SnowWater[i] > 0 {
			snowHours++
		}
		if gfsOwn.AdjustedSnowfall[i] != nil && math.Abs(*gfsOwn.AdjustedSnowfall[i]-*gfs.AdjustedSnowfall[i]) > 0.001 {
			changedHours++
		}
	}
	if snowHours == 0 {
		t.Error("the derived answer has no GFS snow hour, so adjusted snow went untested")
	}
	if changedHours == 0 {
		t.Error("adjusted snow is the same at 13,000 ft as at the point's own, want it to follow the derived split")
	}
}
