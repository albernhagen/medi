package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/internal/config"
	"medi/internal/location"
	"medi/internal/providers/openmeteo"
	"medi/internal/types"
	"medi/internal/weather"
)

// weatherToolNow is the afternoon of the first day of the forecast fixture, which has 16 days.
var weatherToolNow = time.Date(2026, 2, 19, 20, 0, 0, 0, time.UTC)

// countingHost is Open-Meteo: the recorded answers for every point, counting each request. A latitude in broken
// fails.
type countingHost struct {
	t      *testing.T
	change func(hourly map[string][]any) // edits the forecast before it is sent
	broken map[float64]bool

	mu    sync.Mutex
	calls int
}

func (h *countingHost) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.calls
}

func (h *countingHost) answer(file string, latitude float64) ([]byte, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.calls++
	if h.broken[latitude] {
		return nil, errors.New("status 500 from a server with a secret name")
	}
	body, err := os.ReadFile("../../internal/weather/testdata/" + file)
	if err != nil {
		h.t.Error(err)
	}
	return body, err
}

func (h *countingHost) GetForecastRaw(latitude, _, _ float64, _ int, _ string) ([]byte, error) {
	body, err := h.answer("openmeteo_forecast_response.json", latitude)
	if err != nil || h.change == nil {
		return body, err
	}
	var all map[string]any
	if err := json.Unmarshal(body, &all); err != nil {
		return nil, err
	}
	hourly := map[string][]any{}
	for k, v := range all["hourly"].(map[string]any) {
		hourly[k] = v.([]any)
	}
	h.change(hourly)
	all["hourly"] = hourly
	return json.Marshal(all)
}

// GetConditionsRaw has one weather code a day: snow, snow, rain, clear and cloudy in turn.
func (h *countingHost) GetConditionsRaw(latitude, _, _ float64, _ int, _ string) ([]byte, error) {
	if _, err := h.answer("openmeteo_forecast_response.json", latitude); err != nil {
		return nil, err
	}
	var times []string
	var codes []int
	var feels []float64
	for i := range 16 * 24 {
		times = append(times, time.Date(2026, 2, 19, i, 0, 0, 0, time.UTC).Format("2006-01-02T15:04"))
		codes = append(codes, []int{73, 73, 61, 0, 3}[i/24%5])
		feels = append(feels, 10.25)
	}
	return json.Marshal(map[string]any{"timezone": "America/Denver",
		"hourly": map[string]any{"time": times, "weather_code": codes, "apparent_temperature": feels}, "daily": map[string]any{"time": []string{}}})
}

func (h *countingHost) GetUpperAirRaw(latitude, _, _ float64, _ int, _ string) ([]byte, error) {
	if _, err := h.answer("openmeteo_forecast_response.json", latitude); err != nil {
		return nil, err
	}
	return []byte(`{"hourly":{"time":[]}}`), nil
}

func (h *countingHost) GetEnsembleRaw(request openmeteo.EnsembleRequest, latitude, _, _ float64, _ int, _ string) ([]byte, error) {
	return h.answer(ensembleSnapshotFiles[request.Name], latitude)
}

// answerStore is the saved answers in Firestore.
type answerStore struct {
	mu      sync.Mutex
	answers map[string]openmeteo.StoredAnswer
}

func (s *answerStore) Get(_ context.Context, key string) (*openmeteo.StoredAnswer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if a, ok := s.answers[key]; ok {
		return &a, nil
	}
	return nil, nil
}

func (s *answerStore) Put(_ context.Context, key string, answer openmeteo.StoredAnswer) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.answers[key] = answer
	return nil
}

// passPoints are points along -107, all in Colorado's time zone. Above 60 degrees is outside coverage.
type passPoints struct{}

func (passPoints) GetForecastPoint(latitude, longitude float64) (*types.ForecastPoint, error) {
	switch {
	case latitude > 90:
		return nil, fmt.Errorf("%w: got %v", location.ErrInvalidLatitude, latitude)
	case latitude > 60:
		return nil, location.ErrNotCovered
	}
	p := testPoint()
	p.Coordinates = types.NewCoords(latitude, longitude)
	return p, nil
}

func (passPoints) GetLocationInfo(float64, float64) (types.LocationInfo, error) {
	return types.LocationInfo{}, errors.New("not used")
}

// everyFit has a factor for every model, so every adjusted value there can be is in the answer.
type everyFit struct{}

func (everyFit) StationFit(float64, float64) (weather.StationFit, bool, error) {
	fit := weather.StationFit{StationName: "Red Mountain Pass", From: "2025-12-01", To: "2026-02-10", Factors: map[string]float64{}}
	for i, m := range weather.AllModels {
		fit.Factors[m.ID] = 1.1 + float64(i)/10
	}
	return fit, true, nil
}

// weatherTools is /mcp and the site's own routes over one cache, one budget of 1,000 and Claude's share of it.
type weatherTools struct {
	*snowTools
	host  *countingHost
	store *answerStore
	// budget is the API's whole budget, and ensembleHalf the ensembles' share of it.
	budget, ensembleHalf *openmeteo.DailyBudget
}

func newWeatherTools(t *testing.T, now time.Time, host *countingHost, store *answerStore, fits weather.StationFits) *weatherTools {
	t.Helper()
	host.t = t
	f := newMCPFixture(t, mcpTestIssuer)
	f.now = now
	cfg := &config.Config{App: config.AppConfig{ForecastDays: 16}}
	budget := openmeteo.NewDailyBudget(1000, f.clock, f.app.logger)
	opts := openmeteo.CacheOptions{Now: f.clock, Store: store}
	forecasts := openmeteo.NewCachingClient(host, budget, opts, f.app.logger)
	ensembles := openmeteo.NewEnsembleCachingClient(host, budget.Share(500, "ensemble"), opts, f.app.logger)
	site, err := weather.NewWeatherServiceWithCache(cfg, f.app.logger, forecasts)
	if err != nil {
		t.Fatal(err)
	}
	f.app.locationService, f.app.weatherService, f.app.stationFits = passPoints{}, site, fits
	f.app.probabilityService = weather.NewProbabilityServiceWithProvider(ensembles, site, fits, f.app.logger)
	f.app.claude, err = newClaudeWeather(cfg, f.app.logger, budget.Share(budget.Limit()*weather.MCPCapShare, "mcp"), passPoints{}, forecasts, ensembles, fits)
	if err != nil {
		t.Fatal(err)
	}
	return &weatherTools{snowTools: &snowTools{mcpFixture: f, token: f.connect(t, "friend@example.com").AccessToken}, host: host, store: store, budget: budget, ensembleHalf: ensembles.Budget()}
}

func newStore() *answerStore { return &answerStore{answers: map[string]openmeteo.StoredAnswer{}} }

// ask calls a tool and decodes its answer into out.
func (w *weatherTools) ask(t *testing.T, tool, arguments string, out any) {
	t.Helper()
	answer, failure := w.call(t, tool, arguments)
	if failure != "" {
		t.Fatalf("%s: %s", tool, failure)
	}
	body, _ := json.Marshal(answer)
	if err := json.Unmarshal(body, out); err != nil {
		t.Fatal(err)
	}
}

// page is the site's own answer for a route.
func (w *weatherTools) page(t *testing.T, target string, out any) {
	t.Helper()
	r := w.send(http.MethodGet, target, w.firebaseToken("friend@example.com"), "", "")
	if err := json.Unmarshal(r.Body.Bytes(), out); err != nil || r.Code != http.StatusOK {
		t.Fatalf("%s: %d %s", target, r.Code, r.Body)
	}
}

func onePass(latitude float64, more string) string {
	return fmt.Sprintf(`{"places":[{"name":"The pass","latitude":%v,"longitude":-107}]%s}`, latitude, more)
}

func near(t *testing.T, what string, got *float64, want, within float64) {
	t.Helper()
	if got == nil || math.Abs(*got-want) > within {
		t.Errorf("%s = %v, want %v", what, show(got), want)
	}
}

func show(v *float64) string {
	if v == nil {
		return "null"
	}
	return fmt.Sprint(*v)
}

func TestGetForecastTool_GivenFreezingLevelsFor14Days_ThenOneValueOrNullADayWithTheModels(t *testing.T) {
	// GFS and ICON send it in the fixture. Without one daytime hour neither covers the second day.
	host := &countingHost{change: func(hourly map[string][]any) {
		hourly["freezing_level_height_gfs_seamless"][24+10] = nil
		hourly["freezing_level_height_icon_seamless"][24+10] = nil
	}}
	w := newWeatherTools(t, weatherToolNow, host, newStore(), weather.NoStationFits{})
	var got getForecastToolResult
	w.ask(t, "get_forecast", onePass(39, ""), &got)

	place := got.Places[0]
	if place.Status != weatherPlaceOK || len(place.Dates) != 14 || place.Dates[0] != "2026-02-19" || place.Dates[13] != "2026-03-04" {
		t.Fatalf("status %s, dates %v", place.Status, place.Dates)
	}
	levels := place.Daily.FreezingLevelFeet
	if len(levels.Average) != 14 || len(levels.Models) != 14 {
		t.Fatalf("%d values, %d models lists, want 14", len(levels.Average), len(levels.Models))
	}
	for i := range 14 {
		if i == 1 {
			if levels.Average[i] != nil || levels.Low[i] != nil || levels.Models[i] != nil {
				t.Errorf("day 2 = %v with models %v, want null", show(levels.Average[i]), levels.Models[i])
			}
			continue
		}
		if levels.Average[i] == nil || levels.Models[i] == nil {
			t.Fatalf("day %d has no value or no models", i+1)
		}
		want := []string{"GFS", "ICON"}
		if i > 6 {
			want = []string{"GFS"} // ICON stops on day 8
		}
		if names := got.ModelSets[*levels.Models[i]]; !slices.Equal(names, want) {
			t.Errorf("day %d: models %v, want %v", i+1, names, want)
		}
	}
	if place.FetchedAt == nil || !place.FetchedAt.Equal(weatherToolNow) || got.Source.Name != "Open-Meteo" {
		t.Errorf("fetched at %v, source %v", place.FetchedAt, got.Source)
	}
}

// The page adds its day cards up in the browser from GET /weather/forecast. This does the same sums by the rules
// in apps/web/app/forecast/day-strip.ts and terrain-adjustment.ts, from the route's own answer.
func TestGetForecastTool_GivenTheForecastPagesAnswer_ThenTheSameDayCardValues(t *testing.T) {
	for name, query := range map[string]struct{ tool, route string }{
		"the place's own elevation": {"", ""},
		"another elevation":         {`,"elevationFeet":12500`, "&elevationFeet=12500"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWeatherTools(t, weatherToolNow, &countingHost{}, newStore(), everyFit{})
			var site WeatherForecastResponse
			w.page(t, "/weather/forecast?latitude=39&longitude=-107"+query.route, &site)
			var got getForecastToolResult
			w.ask(t, "get_forecast", fmt.Sprintf(`{"places":[{"latitude":39,"longitude":-107%s}]}`, query.tool), &got)
			place := got.Places[0]
			near(t, "elevation", place.ElevationFeet, site.Point.Elevation, 0.5)
			if !slices.Equal(place.Notes, site.Notes) || !place.FetchedAt.Equal(*site.FetchedAt) {
				t.Errorf("notes %v, fetched at %v", place.Notes, place.FetchedAt)
			}

			adjustedTotal := 0.0
			for d, date := range site.Daily.Dates[:14] {
				var names []string
				var snow, adjusted, water, highs, lows, gusts []float64
				for i, m := range site.Models {
					daily, hourly := site.Daily.Models[i], site.Hourly.Models[i]
					if !m.InConsensus || daily.Partial[d] || daily.Snowfall[d] == nil {
						continue
					}
					names = append(names, m.Name)
					snow, water = append(snow, *daily.Snowfall[d]), append(water, *daily.Precipitation[d])
					highs, lows = append(highs, *daily.High[d]), append(lows, *daily.Low[d])
					if daily.MaxWindGust[d] != nil {
						gusts = append(gusts, *daily.MaxWindGust[d])
					}
					sum := 0.0
					for h, at := range site.Hourly.Times {
						if strings.HasPrefix(at, date) {
							sum += *hourly.AdjustedSnowfall[h]
						}
					}
					adjusted = append(adjusted, sum)
				}
				mean := func(values []float64) float64 {
					total := 0.0
					for _, v := range values {
						total += v
					}
					return total / float64(len(values))
				}
				middle := func(values []float64) float64 {
					slices.Sort(values)
					n := len(values)
					return (values[(n-1)/2] + values[n/2]) / 2
				}
				day := place.Daily
				near(t, date+" snow", day.SnowInches.Average[d], mean(snow), 0.00501)
				near(t, date+" lowest snow", day.SnowInches.Low[d], slices.Min(snow), 0.00501)
				near(t, date+" highest snow", day.SnowInches.High[d], slices.Max(snow), 0.00501)
				near(t, date+" water", day.WaterInches.Average[d], mean(water), 0.00501)
				near(t, date+" adjusted snow", day.AdjustedSnowInches.Average[d], mean(adjusted), 0.00501)
				near(t, date+" high", day.HighF.Middle[d], middle(highs), 0.0501)
				near(t, date+" low", day.LowF.Middle[d], middle(lows), 0.0501)
				near(t, date+" gust", day.GustMph.Middle[d], middle(gusts), 0.0501)
				if models := got.ModelSets[*day.SnowInches.Models[d]]; !slices.Equal(models, names) {
					t.Errorf("%s: models %v, want %v", date, models, names)
				}
				adjustedTotal += mean(adjusted)
			}
			near(t, "adjusted total", place.Total.AdjustedSnowInches, adjustedTotal, 0.00501)
			if place.Total.Days != 14 || place.Adjustment.StationName != "Red Mountain Pass" {
				t.Errorf("total %+v, adjustment %+v", place.Total, place.Adjustment)
			}
			var sky []string
			for _, word := range place.Daily.Sky[:5] {
				sky = append(sky, *word)
			}
			if want := []string{"Snow", "Snow", "Rain", "Sunny", "Cloudy"}; !slices.Equal(sky, want) {
				t.Errorf("sky = %v, want %v", sky, want)
			}
		})
	}
}

func TestGetForecastTool_GivenTenPlacesWithEverythingThereIs_ThenOneAnswerUnder60000Characters(t *testing.T) {
	w := newWeatherTools(t, weatherToolNow, &countingHost{}, newStore(), everyFit{})
	var places []string
	for i := range 10 {
		places = append(places, fmt.Sprintf(`{"name":%q,"latitude":%d.123456,"longitude":-107.123456,"elevationFeet":12500}`, strings.Repeat("Long name ", 10), 37+i))
	}
	var got getForecastToolResult
	// call fails the test over 60,000 characters.
	w.ask(t, "get_forecast", `{"places":[`+strings.Join(places, ",")+`]}`, &got)
	for i, place := range got.Places {
		if place.Status != weatherPlaceOK || len(place.Daily.SnowInches.Average) != 14 || place.Daily.AdjustedSnowInches == nil {
			t.Errorf("place %d: %s %s", i, place.Status, place.Reason)
		}
	}
	body, _ := json.Marshal(got)
	t.Logf("10 places are %d characters", len(body))
	// The share is 250 here, and a forecast of 16 days costs about 11.5.
	if used := w.app.claude.budget.Used(); used < 100 || used != w.budget.Used() {
		t.Errorf("Claude's share counted %v and the API's budget %v, want the same", used, w.budget.Used())
	}
}

func TestGetForecastTool_GivenPlacesThatFail_ThenTheOthersAndEachReason(t *testing.T) {
	w := newWeatherTools(t, weatherToolNow, &countingHost{broken: map[float64]bool{40: true}}, newStore(), weather.NoStationFits{})
	var got getForecastToolResult
	w.ask(t, "get_forecast", `{"places":[{"latitude":39,"longitude":-107},{"latitude":40,"longitude":-107},{"latitude":65,"longitude":-107},`+
		`{"latitude":91,"longitude":-107},{"latitude":41,"longitude":-107,"elevationFeet":20000},{"name":"Last","latitude":42,"longitude":-107}]}`, &got)
	want := []struct{ status, reason string }{
		{weatherPlaceOK, ""}, {weatherPlaceFailed, "The weather source failed"}, {weatherPlaceNotCovered, "only the US and Canada"},
		{weatherPlaceFailed, "latitude must be"}, {weatherPlaceFailed, "within 6000 ft"}, {weatherPlaceOK, ""},
	}
	for i, place := range got.Places {
		if place.Status != want[i].status || !strings.Contains(place.Reason, want[i].reason) || (place.Daily != nil) != (place.Status == weatherPlaceOK) {
			t.Errorf("place %d: %s %q, want %s %q", i, place.Status, place.Reason, want[i].status, want[i].reason)
		}
		if strings.Contains(place.Reason, "secret") {
			t.Errorf("the source's own error is in the answer: %s", place.Reason)
		}
	}
	if got.Places[5].Place != "Last" {
		t.Errorf("the last place is %q", got.Places[5].Place)
	}
}

func TestWeatherTools_GivenClaudesShareIsUsedUp_ThenSavedAnswersNoCallAndThePagesStillSpend(t *testing.T) {
	start := weatherToolNow.Add(-8 * time.Hour) // the test stays inside one UTC day
	w := newWeatherTools(t, start, &countingHost{}, newStore(), weather.NoStationFits{})
	var site WeatherForecastResponse
	w.page(t, "/weather/forecast?latitude=39&longitude=-107", &site)
	if err := w.app.claude.budget.Spend(w.app.claude.budget.Limit()); err != nil {
		t.Fatal(err)
	}
	// The page's answer is 4 hours old by then: too old to be fresh, and still the newest saved.
	w.wait(4 * time.Hour)
	w.token = w.refreshed(t)
	before := w.host.count()

	var got getForecastToolResult
	w.ask(t, "get_forecast", `{"places":[{"latitude":39,"longitude":-107},{"latitude":40,"longitude":-107}]}`, &got)
	if saved := got.Places[0]; saved.Status != weatherPlaceOK || !saved.FetchedAt.Equal(start) {
		t.Errorf("the saved place: %s %q, fetched at %v", saved.Status, saved.Reason, saved.FetchedAt)
	}
	if other := got.Places[1]; other.Status != weatherPlaceFailed || !strings.Contains(other.Reason, "daily limit") || !strings.Contains(other.Reason, "2026-02-20T00:00:00Z") {
		t.Errorf("the other place: %s %q", other.Status, other.Reason)
	}
	var chances getSnowChancesResult
	w.ask(t, "get_snow_chances", onePass(39, ""), &chances)
	if !strings.Contains(chances.Places[0].Reason, "daily limit") {
		t.Errorf("chances: %+v", chances.Places[0].weatherToolPoint)
	}
	if calls := w.host.count() - before; calls != 0 {
		t.Errorf("Claude made %d calls past its share", calls)
	}

	w.page(t, "/weather/forecast?latitude=40&longitude=-107", &site)
	w.page(t, "/weather/forecast?latitude=39&longitude=-107", &site)
	if calls := w.host.count() - before; calls != 6 {
		t.Errorf("the page's two forecasts made %d calls, want 6", calls)
	}
	if !site.FetchedAt.Equal(w.clock()) {
		t.Errorf("the page got the answer of %v, want a new one", site.FetchedAt)
	}
}

func TestGetSnowChancesTool_GivenItsEnsembleCalls_ThenTheyStayWithinTheEnsemblesHalfOfTheCap(t *testing.T) {
	w := newWeatherTools(t, weatherToolNow, &countingHost{}, newStore(), weather.NoStationFits{})
	var got getSnowChancesResult
	w.ask(t, "get_snow_chances", onePass(39, ""), &got)
	cost := openmeteo.EnsembleWithGusts.Cost(openmeteo.EnsembleForecastDays) + openmeteo.EnsembleWithoutGusts.Cost(openmeteo.EnsembleForecastDays)
	near(t, "the ensembles' half", new(w.ensembleHalf.Used()), cost, 0.001)
	// Each call is in the whole budget once: all of it is Claude's so far.
	near(t, "the whole budget", new(w.budget.Used()), w.app.claude.budget.Used(), 0.001)

	// The site has used the rest of the half. Claude's share still has room.
	if err := w.ensembleHalf.Spend(w.ensembleHalf.Limit() - w.ensembleHalf.Used()); err != nil {
		t.Fatal(err)
	}
	before := w.host.count()
	w.ask(t, "get_snow_chances", onePass(40, ""), &got)
	if place := got.Places[0]; place.Status != weatherPlaceFailed || !strings.Contains(place.Reason, "daily limit") {
		t.Errorf("past the ensembles' half: %s %q", place.Status, place.Reason)
	}
	if calls := w.host.count() - before; calls != 0 {
		t.Errorf("Claude made %d calls past the ensembles' half", calls)
	}
}

// refreshed is a token that works at the fixture's time now.
func (w *weatherTools) refreshed(t *testing.T) string {
	t.Helper()
	return w.connect(t, "friend@example.com").AccessToken
}

func TestWeatherTools_GivenSavedAnswers_ThenNoOpenMeteoCall(t *testing.T) {
	store := newStore()
	first := newWeatherTools(t, weatherToolNow, &countingHost{}, store, weather.NoStationFits{})
	var site WeatherForecastResponse
	var chances WeatherProbabilitiesResponse
	first.page(t, "/weather/forecast?latitude=39&longitude=-107", &site)
	first.page(t, "/weather/probabilities?latitude=39&longitude=-107", &chances)

	// The first is the page's memory, the second a new API instance that has only what Firestore saved.
	for name, w := range map[string]*weatherTools{"memory": first, "Firestore": newWeatherTools(t, weatherToolNow, &countingHost{}, store, weather.NoStationFits{})} {
		before := w.host.count()
		for tool, arguments := range map[string]string{
			"get_forecast":     onePass(39, `,"detail":"hourly"`),
			"get_snow_chances": onePass(39, `,"detail":"hourly"`),
		} {
			var got struct{ Places []weatherToolPoint }
			w.ask(t, tool, arguments, &got)
			if got.Places[0].Status != weatherPlaceOK {
				t.Errorf("%s, %s: %+v", name, tool, got.Places[0])
			}
		}
		if calls := w.host.count() - before; calls != 0 || w.app.claude.budget.Used() != 0 {
			t.Errorf("%s: %d calls and %v spent, want none", name, calls, w.app.claude.budget.Used())
		}
	}
}

func TestGetForecastTool_GivenDetailHourlyOrModels_ThenTheValuesTheChartsDrawFor3Days(t *testing.T) {
	w := newWeatherTools(t, weatherToolNow, &countingHost{}, newStore(), everyFit{})
	var site WeatherForecastResponse
	w.page(t, "/weather/forecast?latitude=39&longitude=-107", &site)

	var got getForecastToolResult
	w.ask(t, "get_forecast", onePass(39, `,"detail":"hourly","startDate":"2026-02-20","days":2`), &got)
	hours := got.Places[0].Hours
	if len(hours.Times) != 48 || hours.Times[0] != site.Hourly.Times[24] || got.Units == nil {
		t.Fatalf("%d hours from %v", len(hours.Times), hours.Times[0])
	}
	// The running total goes on from the forecast's first hour, as the chart's does.
	total, n := 0.0, 0
	for i, m := range site.Models {
		if m.InConsensus {
			n++
			for _, v := range site.Hourly.Models[i].Snowfall[:24+48] {
				total += *v
			}
		}
	}
	near(t, "snow total", hours.SnowTotalInches.Average[47], total/float64(n), 0.00501)
	if names := slices.Sorted(maps.Keys(hours.FreezingLevelFeet)); !slices.Equal(names, []string{"GFS", "ICON"}) {
		t.Errorf("freezing levels from %v", names)
	}
	near(t, "feels like", hours.Conditions.ApparentTemperature[0], 10.3, 0.01)

	got = getForecastToolResult{}
	w.ask(t, "get_forecast", onePass(39, `,"detail":"models"`), &got)
	byModel := got.Places[0].ByModel
	if len(byModel.Times) != 72 || len(byModel.Models) != len(site.Models) {
		t.Fatalf("%d hours, %d models", len(byModel.Times), len(byModel.Models))
	}
	for i, m := range byModel.Models {
		raw := site.Hourly.Models[i]
		near(t, m.Name+" snow", m.Hourly.Snowfall[30], *raw.Snowfall[30], 0.00501)
		near(t, m.Name+" adjusted snow", m.Hourly.AdjustedSnowfall[30], *raw.AdjustedSnowfall[30], 0.00501)
		near(t, m.Name+" day's snow", m.Daily.Snowfall[2], *site.Daily.Models[i].Snowfall[2], 0.00501)
		if (m.Hourly.FreezingLevel != nil) != (m.Name == "GFS" || m.Name == "ICON") {
			t.Errorf("%s: freezing level %v", m.Name, m.Hourly.FreezingLevel != nil)
		}
	}
}

func TestGetSnowChancesTool_GivenTheForecastPagesAnswer_ThenTheSameChances(t *testing.T) {
	now := time.Date(2026, 12, 25, 17, 0, 0, 0, time.UTC)
	w := newWeatherTools(t, now, &countingHost{}, newStore(), everyFit{})
	var site WeatherProbabilitiesResponse
	w.page(t, "/weather/probabilities?latitude=39&longitude=-107", &site)
	var got getSnowChancesResult
	w.ask(t, "get_snow_chances", onePass(39, `,"detail":"hourly"`), &got)

	place := got.Places[0]
	if place.Status != weatherPlaceOK || len(place.Dates) != 3 || len(place.Ensembles) != len(site.Models) {
		t.Fatalf("%+v, %d ensembles", place.weatherToolPoint, len(place.Ensembles))
	}
	for i, e := range append([]weatherToolEnsemble{*place.All}, place.Ensembles...) {
		model := append([]ProbabilityModel{site.Combined}, site.Models...)[i]
		if e.Name != model.Name {
			t.Errorf("ensemble %d is %s, want %s", i, e.Name, model.Name)
		}
		for d, day := range model.Daily {
			for what, pair := range map[string][2]*float64{
				"1 inch":          {e.Snow1InchPercent[d], day.Snow[0].Chance},
				"6 inches":        {e.Snow6InchPercent[d], day.Snow[1].Chance},
				"12 inches":       {e.SnowFootPercent[d], day.Snow[2].Chance},
				"adjusted 1 inch": {e.Adjusted1Inch[d], day.AdjustedSnow[0].Chance},
				"middle":          {e.SnowP50Inches[d], day.Snowfall.P50},
				"30 mph":          {e.Gust30Percent[d], day.Gust[0].Chance},
			} {
				if show(pair[0]) != show(pair[1]) {
					t.Errorf("%s day %d, %s: %s, want %s", e.Name, d, what, show(pair[0]), show(pair[1]))
				}
			}
			if e.Runs[d] != day.Snowfall.Members {
				t.Errorf("%s day %d: %d runs, want %d", e.Name, d, e.Runs[d], day.Snowfall.Members)
			}
		}
	}
	for i, spread := range site.Combined.Hourly.SnowTotal {
		near(t, "snow total", place.Hours.SnowTotalInches.P90[i], spread.P90, 0)
		near(t, "adjusted snow total", place.Hours.AdjustedSnowTotal.P10[i], site.Combined.Hourly.AdjustedSnowTotal[i].P10, 0)
		near(t, "gust", place.Hours.GustMph.P50[i], site.Combined.Hourly.Gust[i].P50, 0)
	}
	for i, spread := range site.Combined.Hourly.Temperature {
		if (spread == nil) != (place.Hours.TemperatureF.P50[i] == nil) {
			t.Errorf("hour %d: temperature %v", i, show(place.Hours.TemperatureF.P50[i]))
		}
	}
}

func TestWeatherTools_GivenWrongArguments_ThenTheyAreRefusedWithoutACall(t *testing.T) {
	w := newWeatherTools(t, weatherToolNow, &countingHost{}, newStore(), weather.NoStationFits{})
	two := `{"places":[{"latitude":39,"longitude":-107},{"latitude":40,"longitude":-107}]`
	for name, c := range map[string]struct{ tool, arguments, want string }{
		"no place":               {"get_forecast", `{"places":[]}`, "give 1 to 10 places"},
		"11 places":              {"get_forecast", passArguments(11), "give 1 to 10 places"},
		"hourly for two places":  {"get_forecast", two + `,"detail":"hourly"}`, "one place"},
		"4 days of models":       {"get_forecast", onePass(39, `,"detail":"models","days":4`), "1 to 3"},
		"15 days":                {"get_forecast", onePass(39, `,"days":15`), "1 to 14"},
		"no such detail":         {"get_forecast", onePass(39, `,"detail":"weekly"`), "daily, hourly or models"},
		"a start that isn't one": {"get_forecast", onePass(39, `,"startDate":"Friday"`), "YYYY-MM-DD"},
		"a start last month":     {"get_forecast", onePass(39, `,"startDate":"2026-01-20"`), "no past"},
		"chances of 4 places":    {"get_snow_chances", passArguments(4), "give 1 to 3 places"},
		"chances by model":       {"get_snow_chances", onePass(39, `,"detail":"models"`), "daily or hourly"},
	} {
		if _, failure := w.call(t, c.tool, c.arguments); !strings.Contains(failure, c.want) {
			t.Errorf("%s: %q, want %q", name, failure, c.want)
		}
	}
	if w.host.count() != 0 {
		t.Errorf("%d calls for refused arguments", w.host.count())
	}
}

func TestAtEachPlace_GivenASlowPlaceAndAPanic_ThenTheOthersAndTheReasons(t *testing.T) {
	w := newWeatherTools(t, weatherToolNow, &countingHost{}, newStore(), weather.NoStationFits{})
	release := make(chan struct{})
	defer close(release)
	places := make([]weatherToolPlace, 3)
	for i := range places {
		places[i].Latitude = float64(38 + i)
	}
	answers, errs := atEachPlace(context.Background(), w.app, places, 200*time.Millisecond, func(place weatherToolPlace, _ types.ForecastPoint) (string, error) {
		switch place.Latitude {
		case 39:
			<-release
		case 40:
			panic("a bug")
		}
		return "done", nil
	})
	if answers[0] != "done" || errs[0] != nil || !errors.Is(errs[1], context.DeadlineExceeded) || errs[2] == nil {
		t.Errorf("answers %v, errors %v", answers, errs)
	}
	if got := w.app.failedWeatherPlace(places[1], errs[1]); !strings.Contains(got.Reason, "too long") {
		t.Errorf("the slow place's reason: %q", got.Reason)
	}
}

func TestNewApp_WhenStarted_ThenClaudesToolsHaveAQuarterOfTheCapAndTheirOwnServices(t *testing.T) {
	app, _, err := newAppForPush(t, "")
	if err != nil {
		t.Fatal(err)
	}
	c := app.claude
	if c.budget == nil || c.budget.Limit() != app.cfg.OpenMeteo.DailyCap/4 {
		t.Fatalf("Claude's share = %v, want a quarter of %v", c.budget, app.cfg.OpenMeteo.DailyCap)
	}
	// The app's own services spend from the whole cap.
	if c.locations == nil || c.locations == app.locationService || c.forecasts == app.weatherService || c.chances == app.probabilityService {
		t.Error("a tool for Claude would spend from the site's budget")
	}
	if alerts, ok := app.townForecastService.(weather.CanadaAlertService); !ok || app.canadaAlertService != alerts {
		t.Error("the Canadian alerts don't come from the town forecast service's cache")
	}
}
