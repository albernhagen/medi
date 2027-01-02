package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/internal/areas"
	"medi/internal/avalanche"
	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/avcanlog/avcanlogtest"
	"medi/internal/location"
	"medi/internal/providers/avcan"
	"medi/internal/providers/openmeteo"
	"medi/internal/snowpack"
	"medi/internal/types"
	"medi/internal/weather"
)

type stubTodayService struct {
	today *weather.Today
	err   error
	calls int
	// asked holds the other elevations of the last call.
	asked []float64
}

func (s *stubTodayService) GetToday(_ types.ForecastPoint, elevationsFeet ...float64) (*weather.Today, error) {
	s.calls++
	s.asked = elevationsFeet
	return s.today, s.err
}

func sampleToday() *weather.Today {
	gust := 34.0
	return &weather.Today{
		Date: "2026-12-26", TimeZone: "America/Denver", FetchedAt: time.Date(2026, 12, 26, 15, 0, 0, 0, time.UTC),
		Snow: &weather.SnowRange{Low: 0.5, High: 3.0, Average: 1.4, LikelyLow: 0.9, LikelyHigh: 2.1, Models: 7}, GustMph: &gust,
		Next24h:       &weather.SnowRange{Low: 1, High: 3, Models: 7},
		Next3d:        &weather.SnowRange{Low: 4, High: 9, Average: 6.5, LikelyLow: 5, LikelyHigh: 7.5, Split: true, Models: 7},
		Next7d:        &weather.SnowRange{Low: 6, High: 14, Models: 5},
		Next14d:       &weather.SnowRange{Low: 9, High: 21, Average: 14.5, LikelyLow: 9, LikelyHigh: 21, Models: 3},
		FreezingToday: &weather.FreezingRange{LowFt: 8200, HighFt: 10400, Models: 6},
	}
}

func sampleAvalanche() *avalanche.AvalancheForecast {
	return &avalanche.AvalancheForecast{
		Center:        avalanche.AvalancheCenter{Name: "Avalanche Canada"},
		ExpiresTime:   time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC),
		Kind:          avalanche.KindForecast,
		DangerRatings: []avalanche.DangerRating{{ValidDay: "tomorrow", Date: "2026-12-27", DayName: "Sunday", Upper: avalanche.DangerConsiderable, Lower: avalanche.DangerLow}},
	}
}

// newGlanceTestApp has one area for uid-1 and returns its ID.
func newGlanceTestApp(t *testing.T, loc *stubLocationService, today *stubTodayService, aval *stubAvalancheService) (*App, string) {
	t.Helper()
	app, _ := newAreasTestApp(t)
	app.locationService = loc
	app.todayService = today
	app.avalancheService = aval
	app.snowDepthService = &stubSnowDepthService{}
	w := areasRequest(app, http.MethodPost, "/areas", tokenFor("uid-1"), `{"name":"Mesa Lakes","latitude":39.1,"longitude":-107.6}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	return app, decodeArea(t, w).ID
}

func getGlance(t *testing.T, app *App, id, uid string) (int, AreaGlanceResponse) {
	t.Helper()
	w := areasRequest(app, http.MethodGet, "/areas/"+id+"/glance", tokenFor(uid), "")
	var body AreaGlanceResponse
	if w.Code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("Cache-Control = %q", w.Header().Get("Cache-Control"))
		}
	}
	return w.Code, body
}

func TestGetAreaGlance_GivenTheOwner_ThenTodaysSnowWindAndTheFirstRatedDaysDanger(t *testing.T) {
	app, id := newGlanceTestApp(t, &stubLocationService{fp: testPoint()}, &stubTodayService{today: sampleToday()},
		&stubAvalancheService{forecast: sampleAvalanche()})

	code, body := getGlance(t, app, id, "uid-1")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	w := body.Weather
	if w.Status != "ok" || w.Date != "2026-12-26" || w.Snow == nil || w.Snow.Middle != 1.4 || w.GustMph == nil || *w.GustMph != 34 {
		t.Errorf("weather = %+v", w)
	}
	if !w.ModelsDisagree || w.NoSnow {
		t.Errorf("modelsDisagree = %v, noSnow = %v; want true, false", w.ModelsDisagree, w.NoSnow)
	}
	a := body.Avalanche
	if a.Status != "rated" || a.Level == nil || *a.Level != 3 || a.Rating != "considerable" || a.Day != "tomorrow" || a.DayName != "Sunday" || a.Center != "Avalanche Canada" || a.ExpiresAt == nil {
		t.Errorf("avalanche = %+v", a)
	}
	if body.AreaID != id || body.Source.Name != "Open-Meteo" {
		t.Errorf("areaId = %q, source = %+v", body.AreaID, body.Source)
	}
}

func TestGetAreaGlance_GivenAnotherUsersOrAMissingArea_Then404WithoutAskingTheSources(t *testing.T) {
	today := &stubTodayService{today: sampleToday()}
	app, id := newGlanceTestApp(t, &stubLocationService{fp: testPoint()}, today, &stubAvalancheService{forecast: sampleAvalanche()})
	for _, tc := range []struct{ id, uid string }{{id, "uid-2"}, {"AAAAAAAAAAAAAAAAAAAA", "uid-1"}, {"bad", "uid-1"}} {
		if code, _ := getGlance(t, app, tc.id, tc.uid); code != http.StatusNotFound {
			t.Errorf("%s as %s: status = %d, want 404", tc.id, tc.uid, code)
		}
	}
	if today.calls != 0 {
		t.Errorf("today service called %d times", today.calls)
	}
}

func TestGetAreaGlance_GivenOneSourceFails_ThenTheOtherStillShows(t *testing.T) {
	app, id := newGlanceTestApp(t, &stubLocationService{fp: testPoint()}, &stubTodayService{err: errors.New("open-meteo down")},
		&stubAvalancheService{forecast: sampleAvalanche()})
	_, body := getGlance(t, app, id, "uid-1")
	if body.Weather.Status != "failed" || body.Weather.Snow != nil || body.Avalanche.Status != "rated" {
		t.Errorf("weather fails: %+v", body)
	}

	app, id = newGlanceTestApp(t, &stubLocationService{fp: testPoint()}, &stubTodayService{today: sampleToday()},
		&stubAvalancheService{err: avalanche.ErrSourceFailed})
	_, body = getGlance(t, app, id, "uid-1")
	if body.Weather.Status != "ok" || body.Avalanche.Status != "failed" || body.Avalanche.Level != nil {
		t.Errorf("avalanche fails: %+v", body)
	}

	app, id = newGlanceTestApp(t, &stubLocationService{err: errors.New("usgs down")}, &stubTodayService{today: sampleToday()},
		&stubAvalancheService{forecast: sampleAvalanche()})
	_, body = getGlance(t, app, id, "uid-1")
	if body.Weather.Status != "failed" || body.Avalanche.Status != "rated" {
		t.Errorf("lookup fails: %+v", body)
	}
}

func TestGetAreaGlance_GivenTheDailyLimit_ThenDailyLimitWithItsResetAndTheDangerStillShows(t *testing.T) {
	reset := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	app, id := newGlanceTestApp(t, &stubLocationService{fp: testPoint()}, &stubTodayService{err: &openmeteo.DailyLimitError{ResetAt: reset}},
		&stubAvalancheService{forecast: sampleAvalanche()})
	_, body := getGlance(t, app, id, "uid-1")
	if body.Weather.Status != "daily_limit" || body.Weather.ResetAt == nil || !body.Weather.ResetAt.Equal(reset) {
		t.Errorf("weather = %+v", body.Weather)
	}
	if body.Avalanche.Status != "rated" {
		t.Errorf("avalanche = %+v", body.Avalanche)
	}
}

func TestGetAreaGlance_GivenThePointLookupStoppedAtTheDailyLimit_ThenDailyLimit(t *testing.T) {
	reset := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	loc := &stubLocationService{fp: testPoint()}
	app, id := newGlanceTestApp(t, loc, &stubTodayService{today: sampleToday()}, &stubAvalancheService{forecast: sampleAvalanche()})
	loc.err = fmt.Errorf("failed to get elevation: %w", errors.Join(errors.New("usgs timed out"), &openmeteo.DailyLimitError{ResetAt: reset}))
	_, body := getGlance(t, app, id, "uid-1")
	if body.Weather.Status != "daily_limit" || body.Weather.ResetAt == nil || body.Avalanche.Status != "rated" {
		t.Errorf("glance = %+v", body)
	}
}

func TestGetAreaGlance_GivenAnswersWithoutARating_ThenTheirOwnStatusAndNoLevel(t *testing.T) {
	expired := sampleAvalanche()
	expired.Expired = true
	for _, tc := range []struct {
		svc  *stubAvalancheService
		want string
	}{
		{&stubAvalancheService{forecast: expired}, "expired"},
		{&stubAvalancheService{err: avalanche.ErrOffSeason}, "off_season"},
		{&stubAvalancheService{err: avalanche.ErrNoZone}, "no_zone"},
		{&stubAvalancheService{err: avalanche.ErrNoForecast}, "no_forecast"},
		{&stubAvalancheService{forecast: &avalanche.AvalancheForecast{Kind: avalanche.KindForecast, DangerRatings: []avalanche.DangerRating{{ValidDay: "current"}}}}, "no_rating"},
	} {
		app, id := newGlanceTestApp(t, &stubLocationService{fp: testPoint()}, &stubTodayService{today: sampleToday()}, tc.svc)
		_, body := getGlance(t, app, id, "uid-1")
		if body.Avalanche.Status != tc.want || body.Avalanche.Level != nil || body.Avalanche.Rating != "" {
			t.Errorf("%s: avalanche = %+v", tc.want, body.Avalanche)
		}
	}
}

func TestGetAreaGlance_GivenAPointNoLongerCovered_ThenWeatherNotCovered(t *testing.T) {
	app, id := newGlanceTestApp(t, &stubLocationService{err: location.ErrNotCovered}, &stubTodayService{today: sampleToday()},
		&stubAvalancheService{err: avalanche.ErrNoZone})
	_, body := getGlance(t, app, id, "uid-1")
	if body.Weather.Status != "not_covered" {
		t.Errorf("weather = %+v", body.Weather)
	}
}

func TestGetAreaGlance_GivenAWarningNotice_ThenTheJSONSaysSo(t *testing.T) {
	for kind, want := range map[avalanche.NoticeKind]string{
		avalanche.NoticeWarning: `"warning":true`,
		avalanche.NoticeInfo:    `"warning":false`,
		avalanche.NoticeWatch:   `"bulletin":"watch"`,
		avalanche.NoticeSpecial: `"bulletin":"special"`,
	} {
		f := sampleAvalanche()
		f.Notices = []avalanche.Notice{{Kind: kind, Content: "text"}}
		app, id := newGlanceTestApp(t, &stubLocationService{fp: testPoint()}, &stubTodayService{today: sampleToday()}, &stubAvalancheService{forecast: f})
		w := areasRequest(app, http.MethodGet, "/areas/"+id+"/glance", tokenFor("uid-1"), "")
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), want) {
			t.Errorf("notice %q: %d %s, want %s", kind, w.Code, w.Body, want)
		}
	}
}

func TestGetAreaGlance_GivenAWarningThatOutlastsItsForecast_ThenExpiredWithTheWarning(t *testing.T) {
	f := sampleAvalanche()
	f.Expired = true
	f.Notices = []avalanche.Notice{{Kind: avalanche.NoticeWarning}}
	app, id := newGlanceTestApp(t, &stubLocationService{fp: testPoint()}, &stubTodayService{today: sampleToday()}, &stubAvalancheService{forecast: f})
	if _, body := getGlance(t, app, id, "uid-1"); body.Avalanche.Status != "expired" || !body.Avalanche.Warning || body.Avalanche.Level != nil {
		t.Errorf("avalanche = %+v, want expired with a warning and no level", body.Avalanche)
	}
}

func TestGetAreaGlance_GivenEverySourceAnswers_ThenTheComparisonTablesNumbers(t *testing.T) {
	f := sampleAvalanche()
	f.Center.Id = "avalanche-canada"
	f.DangerRatings = []avalanche.DangerRating{
		{ValidDay: "current", Upper: avalanche.DangerConsiderable, Middle: avalanche.DangerModerate},
		{ValidDay: "tomorrow", Upper: avalanche.DangerHigh, Middle: avalanche.DangerConsiderable, Lower: avalanche.DangerModerate},
	}
	f.Problems = []avalanche.AvalancheProblem{{Name: "Wind Slab", Rank: 1}}
	app, id := newGlanceTestApp(t, &stubLocationService{fp: testPoint()}, &stubTodayService{today: sampleToday()}, &stubAvalancheService{forecast: f})
	depth, newSnow := 48.0, 4.0
	app.snowDepthService = &stubSnowDepthService{stations: []snowpack.StationReadings{
		{Station: snowpack.Station{Name: "Mesa Lakes", Network: snowpack.NetworkSNOTEL, DistanceMiles: 0.8}, Date: "2026-12-26", DepthIn: &depth, NewSnow24hIn: &newSnow},
		{Station: snowpack.Station{Name: "Further", Network: snowpack.NetworkSNOTEL}},
	}}

	w := areasRequest(app, http.MethodGet, "/areas/"+id+"/glance", tokenFor("uid-1"), "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	raw := w.Body.String()
	for _, want := range []string{
		`"elevationFeet":10318`,
		`"snow":{"low":0.5,"middle":1.4,"high":3,"average":1.4,"likelyLow":0.9,"likelyHigh":2.1,"modelsSplit":false}`,
		`"next24h":{"low":1,"high":3,"models":7,`,
		`"next3d":{"low":4,"high":9,"models":7,"average":6.5,"likelyLow":5,"likelyHigh":7.5,"modelsSplit":true}`,
		`"next7d":{"low":6,"high":14,"models":5,`,
		`"next14d":{"low":9,"high":21,"models":3,"average":14.5,"likelyLow":9,"likelyHigh":21,"modelsSplit":false}`,
		`"freezingToday":{"lowFt":8200,"highFt":10400,"models":6}`, `"freezingTomorrow":null`,
		`"centerShortName":"avalanche-canada"`,
		`"today":{"above":3,"near":2,"below":null}`,
		`"tomorrow":{"above":4,"near":3,"below":2}`,
		`"problems":["Wind Slab"]`,
		`"rowDanger":4`,
		`"station":{"name":"Mesa Lakes","distanceMiles":0.8,"date":"2026-12-26","newSnow24hInches":4,"depthInches":48}`,
	} {
		if !strings.Contains(raw, want) {
			t.Errorf("body lacks %s:\n%s", want, raw)
		}
	}
	for _, gone := range []string{`"peakGust"`, `"highF"`, `"lowF"`} {
		if strings.Contains(raw, gone) {
			t.Errorf("body has %s:\n%s", gone, raw)
		}
	}
	if strings.Contains(strings.ToLower(raw), "chance") || strings.Contains(strings.ToLower(raw), "probabilit") {
		t.Errorf("the glance has chances: %s", raw)
	}
}

func TestGetAreaGlance_GivenValuesThatCantBeWorkedOut_ThenNullNeverZero(t *testing.T) {
	today := sampleToday()
	today.Next24h, today.Next3d, today.Next7d, today.Next14d = nil, nil, nil, nil
	app, id := newGlanceTestApp(t, &stubLocationService{fp: testPoint()}, &stubTodayService{today: today},
		&stubAvalancheService{err: avalanche.ErrNoZone})
	app.snowDepthService = &stubSnowDepthService{err: errors.New("snotel down")}
	w := areasRequest(app, http.MethodGet, "/areas/"+id+"/glance", tokenFor("uid-1"), "")
	raw := w.Body.String()
	for _, want := range []string{
		`"next24h":null`, `"next3d":null`, `"next7d":null`,
		`"today":null`, `"tomorrow":null`, `"problems":[]`, `"station":null`,
	} {
		if !strings.Contains(raw, want) {
			t.Errorf("body lacks %s:\n%s", want, raw)
		}
	}
	if strings.Contains(raw, "next14d") {
		t.Errorf("body has a 14-day period with too few models:\n%s", raw)
	}

	// A point that can't be looked up has no elevation either.
	app, id = newGlanceTestApp(t, &stubLocationService{err: errors.New("usgs down")}, &stubTodayService{today: today},
		&stubAvalancheService{err: avalanche.ErrNoZone})
	if w := areasRequest(app, http.MethodGet, "/areas/"+id+"/glance", tokenFor("uid-1"), ""); !strings.Contains(w.Body.String(), `"elevationFeet":null`) {
		t.Errorf("body = %s", w.Body)
	}
}

func TestGetAreaGlance_GivenABritishColumbiaStationIsNearest_ThenTheNearestSnotelStation(t *testing.T) {
	app, id := newGlanceTestApp(t, &stubLocationService{fp: testPoint()}, &stubTodayService{today: sampleToday()},
		&stubAvalancheService{err: avalanche.ErrNoZone})
	depth := 30.0
	app.snowDepthService = &stubSnowDepthService{stations: []snowpack.StationReadings{
		{Station: snowpack.Station{Name: "St. Leon Creek", Network: snowpack.NetworkBC, DistanceMiles: 2.4}, Date: "2026-12-29", DepthIn: &depth},
		{Station: snowpack.Station{Name: "Border Ridge", Network: snowpack.NetworkSNOTEL, DistanceMiles: 9.1}, Date: "2026-12-29", DepthIn: &depth},
	}}
	raw := areasRequest(app, http.MethodGet, "/areas/"+id+"/glance", tokenFor("uid-1"), "").Body.String()
	if !strings.Contains(raw, `"station":{"name":"Border Ridge"`) {
		t.Errorf("body = %s, want Border Ridge, not the British Columbia station", raw)
	}

	// Only a British Columbia station: no station on the glance.
	app.snowDepthService = &stubSnowDepthService{stations: []snowpack.StationReadings{
		{Station: snowpack.Station{Name: "St. Leon Creek", Network: snowpack.NetworkBC, DistanceMiles: 2.4}, Date: "2026-12-29", DepthIn: &depth},
	}}
	raw = areasRequest(app, http.MethodGet, "/areas/"+id+"/glance", tokenFor("uid-1"), "").Body.String()
	if !strings.Contains(raw, `"station":null`) {
		t.Errorf("body = %s, want no station", raw)
	}
}

func TestGetAreaGlance_GivenThreeNearerBritishColumbiaStations_ThenTheSnotelStationStillShows(t *testing.T) {
	app, id := newGlanceTestApp(t, &stubLocationService{fp: testPoint()}, &stubTodayService{today: sampleToday()},
		&stubAvalancheService{err: avalanche.ErrNoZone})
	depth := 30.0
	bc := func(name string, miles float64) snowpack.StationReadings {
		return snowpack.StationReadings{Station: snowpack.Station{Name: name, Network: snowpack.NetworkBC, DistanceMiles: miles}, Date: "2026-12-29", DepthIn: &depth}
	}
	app.snowDepthService = &stubSnowDepthService{
		// The merged list, capped at 3: the SNOTEL station 9 miles away was cut.
		stations: []snowpack.StationReadings{bc("BC 2", 2), bc("BC 4", 4), bc("BC 6", 6)},
		snotelStations: []snowpack.StationReadings{
			{Station: snowpack.Station{Name: "Border Ridge", Network: snowpack.NetworkSNOTEL, DistanceMiles: 9}, Date: "2026-12-29", DepthIn: &depth},
		},
	}
	raw := areasRequest(app, http.MethodGet, "/areas/"+id+"/glance", tokenFor("uid-1"), "").Body.String()
	if !strings.Contains(raw, `"station":{"name":"Border Ridge"`) {
		t.Errorf("body = %s, want Border Ridge", raw)
	}
}

func TestGetAreaGlance_GivenAnAreaWithTwoElevations_ThenEachElevationsSnowFromOneTodayCall(t *testing.T) {
	today := sampleToday()
	today.AtElevations = []weather.ElevationToday{{Feet: 11800, Today: weather.Today{
		Next24h: &weather.SnowRange{Low: 2, High: 4, Models: 7}, Next3d: &weather.SnowRange{Low: 5, High: 11, Models: 7},
		Next7d:  &weather.SnowRange{Low: 8, High: 17, Average: 12.4, LikelyLow: 10, LikelyHigh: 14.5, Split: true, Models: 5},
		Next14d: &weather.SnowRange{Low: 12, High: 26, Average: 18.5, LikelyLow: 12, LikelyHigh: 26, Models: 3},
	}}}
	stub := &stubTodayService{today: today}
	app, id := newGlanceTestApp(t, &stubLocationService{fp: testPoint()}, stub, &stubAvalancheService{forecast: sampleAvalanche()})
	if w := areasRequest(app, http.MethodPut, "/areas/"+id+"/elevations", tokenFor("uid-1"),
		`{"elevations":[{"label":"Lake"},{"label":"Ridge","feet":11800}]}`); w.Code != http.StatusOK {
		t.Fatalf("set elevations: %d %s", w.Code, w.Body)
	}
	code, body := getGlance(t, app, id, "uid-1")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if stub.calls != 1 || len(stub.asked) != 1 || stub.asked[0] != 11800 {
		t.Errorf("today calls = %d asking %v, want one call asking 11,800 ft", stub.calls, stub.asked)
	}
	if len(body.Elevations) != 2 {
		t.Fatalf("elevations = %+v", body.Elevations)
	}
	own, ridge := body.Elevations[0], body.Elevations[1]
	if own.Label != "Lake" || own.Next7d == nil || own.Next7d.High != 14 {
		t.Errorf("own = %+v, want the glance's own ranges", own)
	}
	if !own.Default || ridge.Default || body.Weather.Next7d.High != 14 {
		t.Errorf("with no default set, own = %+v, ridge = %+v, weather = %+v; want the place's own", own, ridge, body.Weather)
	}
	if ridge.Label != "Ridge" || ridge.Feet != 11800 || ridge.Next24h.Low != 2 || ridge.Next7d.High != 17 {
		t.Errorf("ridge = %+v", ridge)
	}
	// The Areas table's sub-rows show these (MEDI-637).
	if want := (AreaGlanceLikelySnow{Average: 12.4, LikelyLow: 10, LikelyHigh: 14.5, ModelsSplit: true}); ridge.Next7d.AreaGlanceLikelySnow != want {
		t.Errorf("ridge 7 days = %+v, want %+v", ridge.Next7d.AreaGlanceLikelySnow, want)
	}
	if own.Next14d == nil || own.Next14d.Average != 14.5 || ridge.Next14d == nil || ridge.Next14d.Average != 18.5 || ridge.Next14d.Models != 3 {
		t.Errorf("14 days = %+v and %+v at the ridge, want each elevation's own", own.Next14d, ridge.Next14d)
	}
}

func TestGetAreaGlance_GivenTheWeatherFailed_ThenNoElevations(t *testing.T) {
	app, id := newGlanceTestApp(t, &stubLocationService{fp: testPoint()}, &stubTodayService{err: errors.New("down")},
		&stubAvalancheService{forecast: sampleAvalanche()})
	w := areasRequest(app, http.MethodGet, "/areas/"+id+"/glance", tokenFor("uid-1"), "")
	if !strings.Contains(w.Body.String(), `"elevations":[]`) {
		t.Errorf("body = %s", w.Body)
	}
}

// blockingSnowSeasonService answers the summary only once release closes.
type blockingSnowSeasonService struct {
	stubSnowSeasonService
	release chan struct{}
}

func (s *blockingSnowSeasonService) GetSnowpackSummary(lat, lon float64) (*snowpack.SnowpackSummary, error) {
	<-s.release
	return s.stubSnowSeasonService.GetSnowpackSummary(lat, lon)
}

// countingSnowSeasonService fails the test if the full season record is asked for.
type countingSnowSeasonService struct {
	stubSnowSeasonService
	seasons int
}

func (s *countingSnowSeasonService) GetSnowSeason(lat, lon float64) (*snowpack.SnowSeason, error) {
	s.seasons++
	return s.stubSnowSeasonService.GetSnowSeason(lat, lon)
}

// memorySummaryStore is a snowpack.SummaryStore in memory, shared by apps as Firestore is.
type memorySummaryStore struct {
	mu    sync.Mutex
	saved *snowpack.SavedSummary
	err   error
}

func (s *memorySummaryStore) Get(context.Context, float64, float64) (*snowpack.SavedSummary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saved, s.err
}

func (s *memorySummaryStore) Put(_ context.Context, _, _ float64, saved snowpack.SavedSummary) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err == nil {
		s.saved = &saved
	}
	return s.err
}

// newTestKeeper is a keeper on December 30 over the season service and store; nil is a store with nothing in it.
func newTestKeeper(live snowpack.SeasonService, store *memorySummaryStore) *snowpack.SummaryKeeper {
	if store == nil {
		store = &memorySummaryStore{}
	}
	return snowpack.NewSummaryKeeper(live, store, slog.New(slog.DiscardHandler),
		func() time.Time { return time.Date(2026, 12, 30, 16, 0, 0, 0, time.UTC) })
}

func TestGetAreaGlance_GivenAStationWithANormal_ThenTheSnowpackFromTheSummaryCallOnly(t *testing.T) {
	app, id := newGlanceTestApp(t, &stubLocationService{fp: testPoint()}, &stubTodayService{today: sampleToday()},
		&stubAvalancheService{forecast: sampleAvalanche()})
	svc := &countingSnowSeasonService{stubSnowSeasonService: stubSnowSeasonService{season: redMountainSeason()}}
	app.snowpackSummaries = newTestKeeper(svc, nil)
	w := areasRequest(app, http.MethodGet, "/areas/"+id+"/glance", tokenFor("uid-1"), "")
	want := `"snowpack":{"percentOfNormal":124,"percentReason":null,"waterInches":11.8,"normalInches":9.5,"percentOfPeak":47,"date":"2026-12-29","stationName":"Red Mountain Pass","distanceMiles":0.5,"source":{"name":"USDA NRCS SNOTEL","url":"https://wcc.sc.egov.usda.gov/","attribution":""}},"snowpackStatus":"ok"`
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), want) {
		t.Errorf("body = %s\nwant %s", w.Body, want)
	}
	if svc.seasons != 0 {
		t.Errorf("the full season record was asked for %d times", svc.seasons)
	}
}

func TestGetAreaGlance_GivenTooEarlyToCompare_ThenNoPercentAndTheReason(t *testing.T) {
	app, id := newGlanceTestApp(t, &stubLocationService{fp: testPoint()}, &stubTodayService{today: sampleToday()},
		&stubAvalancheService{forecast: sampleAvalanche()})
	s := redMountainSeason()
	s.Summary.PercentOfNormal, s.Summary.PercentReason, s.Summary.WaterIn, s.Summary.NormalIn = nil, snowpack.ReasonTooEarly, 0.4, 0.6
	app.snowpackSummaries = newTestKeeper(&stubSnowSeasonService{season: s}, nil)
	_, body := getGlance(t, app, id, "uid-1")
	sp := body.Snowpack
	if sp == nil || sp.PercentOfNormal != nil || sp.PercentReason == nil || *sp.PercentReason != "too_early" || sp.WaterInches != 0.4 {
		t.Errorf("snowpack = %+v", sp)
	}
}

func TestGetAreaGlance_GivenNoStationOrTheSourceFails_ThenTheReasonAndTheOtherPartsStillShow(t *testing.T) {
	for _, tc := range []struct {
		live snowpack.SeasonService // nil for an app without a season service
		want string
	}{
		{&stubSnowSeasonService{err: snowpack.ErrNoNormalStation}, "no_station"},
		{&stubSnowSeasonService{err: errors.New("snotel down")}, "failed"},
		{nil, "failed"},
	} {
		app, id := newGlanceTestApp(t, &stubLocationService{fp: testPoint()}, &stubTodayService{today: sampleToday()},
			&stubAvalancheService{forecast: sampleAvalanche()})
		if tc.live != nil {
			app.snowpackSummaries = newTestKeeper(tc.live, nil)
		}
		w := areasRequest(app, http.MethodGet, "/areas/"+id+"/glance", tokenFor("uid-1"), "")
		raw := w.Body.String()
		if want := `"snowpack":null,"snowpackStatus":"` + tc.want + `"`; w.Code != http.StatusOK || !strings.Contains(raw, want) {
			t.Errorf("%v: %d %s\nwant %s", tc.live, w.Code, raw, want)
		}
		_, body := getGlance(t, app, id, "uid-1")
		if body.Weather.Status != "ok" || body.Avalanche.Status != "rated" {
			t.Errorf("%v: weather %q, avalanche %q", tc.live, body.Weather.Status, body.Avalanche.Status)
		}
	}
}

func TestGetAreaGlance_GivenASlowOrFailedSource_ThenTheSummaryAnEarlierInstanceSaved(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	slow := &blockingSnowSeasonService{stubSnowSeasonService: stubSnowSeasonService{season: redMountainSeason()}, release: release}
	for name, tc := range map[string]struct {
		live snowpack.SeasonService
		// storeErr is what the store answers the new instance, nil when it works.
		storeErr error
		want     string
	}{
		"slow":                      {slow, nil, "ok"},
		"failed":                    {&stubSnowSeasonService{err: errors.New("snotel down")}, nil, "ok"},
		"slow, and Firestore fails": {slow, errors.New("firestore down"), "failed"},
	} {
		// An earlier instance answers live and saves.
		store := &memorySummaryStore{}
		app, id := newGlanceTestApp(t, &stubLocationService{fp: testPoint()}, &stubTodayService{today: sampleToday()},
			&stubAvalancheService{forecast: sampleAvalanche()})
		app.snowpackSummaries = newTestKeeper(&stubSnowSeasonService{season: redMountainSeason()}, store)
		if _, body := getGlance(t, app, id, "uid-1"); body.SnowpackStatus != "ok" || store.saved == nil {
			t.Fatalf("%s: the earlier instance: %q, saved %v", name, body.SnowpackStatus, store.saved)
		}
		store.err = tc.storeErr

		// A new instance has nothing in memory.
		app.snowpackSummaries = newTestKeeper(tc.live, store)
		app.glanceSnowpackWait = 200 * time.Millisecond
		start := time.Now()
		code, body := getGlance(t, app, id, "uid-1")
		if code != http.StatusOK || body.SnowpackStatus != tc.want || body.Weather.Status != "ok" || body.Avalanche.Status != "rated" {
			t.Errorf("%s: status %d, glance = %+v; want snowpack %s", name, code, body, tc.want)
		}
		if sp := body.Snowpack; (tc.want == "ok") != (sp != nil) || sp != nil && (*sp.PercentOfNormal != 124 || sp.Date != "2026-12-29") {
			t.Errorf("%s: snowpack = %+v", name, sp)
		}
		if elapsed := time.Since(start); elapsed > 2*time.Second {
			t.Errorf("%s: the glance took %v waiting for the snowpack", name, elapsed)
		}
	}
}

func TestGetAreaGlance_GivenAnExpiredForecast_ThenTheDayItWasPublishedInItsZone(t *testing.T) {
	expired := sampleAvalanche()
	expired.Expired = true
	// 9 PM on Monday in Denver, already Tuesday in UTC.
	expired.PublishedTime = time.Date(2026, 12, 29, 4, 0, 0, 0, time.UTC)
	expired.TimeZone = "America/Denver"
	app, id := newGlanceTestApp(t, &stubLocationService{fp: testPoint()}, &stubTodayService{today: sampleToday()}, &stubAvalancheService{forecast: expired})
	_, body := getGlance(t, app, id, "uid-1")
	if body.Avalanche.Status != "expired" || body.Avalanche.IssuedDate != "2026-12-28" {
		t.Errorf("avalanche = %+v, want expired with issuedDate 2026-12-28", body.Avalanche)
	}
	// No zone known: no day, rather than a day in the wrong zone.
	expired.TimeZone = ""
	_, body = getGlance(t, app, id, "uid-1")
	if body.Avalanche.IssuedDate != "" {
		t.Errorf("issuedDate = %q, want none", body.Avalanche.IssuedDate)
	}
}

// goodSnowToday is sampleToday with 3 days that meet the good-snow rule.
func goodSnowToday() *weather.Today {
	today := sampleToday()
	today.GoodSnow = &weather.GoodSnowInputs{AverageInches: 9.2, SnowRatio: 14, PeakGustMph: 18, FreezingLevelFt: 7000, ElevationFt: 10318, LastDay: time.Friday}
	return today
}

func TestGetAreaGlance_GivenGoodSnow_ThenTheReasonOnlyWhenTheDangerIsKnownAndBelowHigh(t *testing.T) {
	const low = avalanche.DangerLow
	// A US forecast published at 07:00 on the glance's day in Denver, with every band of both days rated.
	forecast := func(today, tomorrow avalanche.DangerLevel, notices ...avalanche.Notice) *stubAvalancheService {
		f := sampleAvalanche()
		f.PublishedTime = time.Date(2026, 12, 26, 14, 0, 0, 0, time.UTC)
		f.ExpiresTime = f.PublishedTime.Add(24 * time.Hour)
		f.DangerRatings = []avalanche.DangerRating{{ValidDay: "current", Upper: low, Middle: low, Lower: today}, {ValidDay: "tomorrow", Upper: tomorrow, Middle: low, Lower: low}}
		f.Notices = notices
		return &stubAvalancheService{forecast: f}
	}
	publishedYesterday := forecast(low, low)
	publishedYesterday.forecast.PublishedTime = publishedYesterday.forecast.PublishedTime.AddDate(0, 0, -1)
	publishedYesterday.forecast.ExpiresTime = publishedYesterday.forecast.ExpiresTime.AddDate(0, 0, -1)
	// Published at 17:00 on the glance's day, so its first rating is for the day after and today's is gone.
	publishedThisEvening := forecast(avalanche.DangerConsiderable, low)
	publishedThisEvening.forecast.PublishedTime = time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	publishedThisEvening.forecast.ExpiresTime = publishedThisEvening.forecast.PublishedTime.Add(24 * time.Hour)
	partlyRated := forecast(low, low)
	partlyRated.forecast.DangerRatings = []avalanche.DangerRating{{ValidDay: "current", Lower: low}, {ValidDay: "tomorrow", Lower: low}}
	const reason = `"goodSnow":{"reason":"9″ of dry snow by Friday, light wind","averageInches":9.2,"lastDay":"Friday"}`
	for _, tc := range []struct {
		name      string
		today     *stubTodayService
		avalanche *stubAvalancheService
		good      bool
		rowDanger string
	}{
		{"danger below High", &stubTodayService{today: goodSnowToday()}, forecast(avalanche.DangerModerate, avalanche.DangerConsiderable), true, `"rowDanger":3`},
		{"High today", &stubTodayService{today: goodSnowToday()}, forecast(avalanche.DangerHigh, avalanche.DangerLow), false, `"rowDanger":4`},
		{"Extreme tomorrow", &stubTodayService{today: goodSnowToday()}, forecast(avalanche.DangerLow, avalanche.DangerExtreme), false, `"rowDanger":5`},
		{"a warning", &stubTodayService{today: goodSnowToday()}, forecast(avalanche.DangerLow, avalanche.DangerLow, avalanche.Notice{Kind: avalanche.NoticeWarning}), false, `"rowDanger":1`},
		{"yesterday morning's forecast, not yet expired", &stubTodayService{today: goodSnowToday()}, publishedYesterday, false, `"rowDanger":1`},
		{"this evening's forecast, for the next two days", &stubTodayService{today: goodSnowToday()}, publishedThisEvening, false, `"rowDanger":3`},
		{"only below treeline rated", &stubTodayService{today: goodSnowToday()}, partlyRated, false, `"rowDanger":1`},
		{"no danger known", &stubTodayService{today: goodSnowToday()}, &stubAvalancheService{err: avalanche.ErrNoZone}, false, ""},
		{"the weather doesn't meet it", &stubTodayService{today: sampleToday()}, forecast(avalanche.DangerLow, avalanche.DangerLow), false, `"rowDanger":1`},
		{"no weather", &stubTodayService{err: errors.New("open-meteo down")}, forecast(avalanche.DangerLow, avalanche.DangerLow), false, `"rowDanger":1`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, id := newGlanceTestApp(t, &stubLocationService{fp: testPoint()}, tc.today, tc.avalanche)
			raw := areasRequest(app, http.MethodGet, "/areas/"+id+"/glance", tokenFor("uid-1"), "").Body.String()
			if tc.good != strings.Contains(raw, reason) || tc.good != strings.Contains(raw, "goodSnow") {
				t.Errorf("good snow should be %v: %s", tc.good, raw)
			}
			if !strings.Contains(raw, tc.rowDanger) || (tc.rowDanger == "") == strings.Contains(raw, "rowDanger") {
				t.Errorf("body lacks %q: %s", tc.rowDanger, raw)
			}
		})
	}
}

// US ratings say only "current" and "tomorrow". A forecast can still be valid when its "current" day is not
// today, so the answer names each rating for the day it is now. The email's table has the same cases (cmd/digest).
func TestGetAreaGlance_GivenAnUndatedForecastFromAnotherDay_ThenItsRatingsAreOnTheirOwnDays(t *testing.T) {
	low, high := &AreaGlanceBands{Above: new(int), Near: new(int), Below: new(int)}, &AreaGlanceBands{Above: new(int), Near: new(int), Below: new(int)}
	for _, b := range []*int{low.Above, low.Near, low.Below} {
		*b = 1
	}
	for _, b := range []*int{high.Above, high.Near, high.Below} {
		*b = 4
	}
	denver, err := time.LoadLocation("America/Denver")
	if err != nil {
		t.Fatal(err)
	}
	at := func(day, hour int) time.Time { return time.Date(2026, 12, day, hour, 0, 0, 0, denver) }
	for _, tc := range []struct {
		name                    string
		published, expires, now time.Time
		today, tomorrow         *AreaGlanceBands
		day                     string
		level                   int
	}{
		{"on its day", at(25, 7), at(26, 7), at(25, 9), low, high, "today", 1},
		{"a morning forecast the next day", at(25, 7), at(26, 7), at(26, 6), high, nil, "today", 4},
		{"an evening forecast on its evening", at(25, 17), at(26, 17), at(25, 18), nil, low, "tomorrow", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := sampleAvalanche()
			f.PublishedTime, f.ExpiresTime = tc.published, tc.expires
			f.DangerRatings = []avalanche.DangerRating{{ValidDay: "current", Upper: 1, Middle: 1, Lower: 1}, {ValidDay: "tomorrow", Upper: 4, Middle: 4, Lower: 4}}
			f.Problems = []avalanche.AvalancheProblem{{Name: "Wind Slab", Rank: 1}}
			app, id := newGlanceTestApp(t, &stubLocationService{fp: testPoint()}, &stubTodayService{err: errors.New("open-meteo down")}, &stubAvalancheService{forecast: f})
			app.timezones, app.glanceNow = denverTimezone{}, func() time.Time { return tc.now }
			_, body := getGlance(t, app, id, "uid-1")
			a := body.Avalanche
			if !reflect.DeepEqual(a.Today, tc.today) || !reflect.DeepEqual(a.Tomorrow, tc.tomorrow) || a.Day != tc.day || a.Level == nil || *a.Level != tc.level {
				t.Errorf("avalanche = %+v (today %+v, tomorrow %+v), want level %d %s", a, a.Today, a.Tomorrow, tc.level, tc.day)
			}
			if !reflect.DeepEqual(a.Problems, []string{"Wind Slab"}) {
				t.Errorf("problems = %v, want them on every day the forecast covers", a.Problems)
			}
		})
	}
}

// savedDays is the forecasts Medi saved, with one day's danger or none.
type savedDays struct{ day *avalanche.SavedDay }

func (s savedDays) DangerOn(string, float64, float64, time.Time, time.Time) (*avalanche.SavedDay, error) {
	return s.day, nil
}

// eveningAt1815 is the avalanche service at 18:15 in Denver on 2026-12-31, when it is already January 1 in UTC.
// CAIC published at 16:30 for January 1, and BTAC that morning for the day itself.
func eveningAt1815(center string, saved *avalanche.SavedDay) (avalanche.Service, func() time.Time) {
	now := func() time.Time { return time.Date(2027, 1, 1, 1, 15, 0, 0, time.UTC) }
	f := &avalanche.AvalancheForecast{Center: avalanche.AvalancheCenter{Id: center, Name: center}, Kind: avalanche.KindForecast,
		Source:        avalanche.Source{Name: avalanche.AvalancheOrgName},
		DangerRatings: []avalanche.DangerRating{{ValidDay: "current", Upper: 2, Middle: 2, Lower: 1}, {ValidDay: "tomorrow", Upper: 1, Middle: 1, Lower: 1}}}
	f.PublishedTime, f.ExpiresTime = time.Date(2026, 12, 31, 23, 30, 0, 0, time.UTC), time.Date(2027, 1, 1, 23, 30, 0, 0, time.UTC)
	if center == "BTAC" {
		f.PublishedTime, f.ExpiresTime = time.Date(2026, 12, 31, 13, 51, 0, 0, time.UTC), time.Date(2027, 1, 1, 7, 0, 0, 0, time.UTC)
	}
	return avalanche.KeepToday(&stubAvalancheService{forecast: f}, savedDays{saved}, denverTimezone{}, slog.New(slog.DiscardHandler), now), now
}

// savedThisMorning is December 31 in the forecast CAIC replaced at 16:30.
func savedThisMorning() *avalanche.SavedDay {
	return &avalanche.SavedDay{Danger: avalanche.DangerRating{Date: "2026-12-31", Upper: 4, Middle: 3, Lower: 2}, ExpiresAt: time.Date(2026, 12, 31, 23, 30, 0, 0, time.UTC)}
}

func TestGetAreaGlance_GivenTheEvening_ThenTodaysDangerStays(t *testing.T) {
	for _, tc := range []struct {
		name, center string
		saved        *avalanche.SavedDay
		today        string
		day          string
		row          int
		ended        *AreaGlanceEndedToday
	}{
		{"Colorado, with this morning's saved", "CAIC", savedThisMorning(), "[4 3 2]", "today", 4, &AreaGlanceEndedToday{EndedAt: "2026-12-31T16:30:00-07:00", Until: "2027-01-01T00:00:00-07:00"}},
		{"Colorado, with none saved", "CAIC", nil, "none", "tomorrow", 2, nil},
		{"Wyoming, whose forecast is still today's", "BTAC", savedThisMorning(), "[2 2 1]", "today", 2, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, id := newGlanceTestApp(t, &stubLocationService{fp: testPoint()}, &stubTodayService{err: errors.New("open-meteo down")}, nil)
			app.avalancheService, app.glanceNow = eveningAt1815(tc.center, tc.saved)
			app.timezones = denverTimezone{}
			_, body := getGlance(t, app, id, "uid-1")
			a := body.Avalanche
			today := "none"
			if a.Today != nil {
				today = fmt.Sprint([]int{*a.Today.Above, *a.Today.Near, *a.Today.Below})
			}
			if today != tc.today || a.Tomorrow == nil || a.Day != tc.day || body.RowDanger == nil || *body.RowDanger != tc.row {
				t.Errorf("today %s on %q, tomorrow %+v, row %v; want %s on %q, row %d", today, a.Day, a.Tomorrow, body.RowDanger, tc.today, tc.day, tc.row)
			}
			if !reflect.DeepEqual(a.EndedToday, tc.ended) {
				t.Errorf("endedToday = %+v, want %+v", a.EndedToday, tc.ended)
			}
		})
	}
}

func TestGetAreaGlance_GivenAThaw_ThenItsDayAndWhetherPrecipitationFalls(t *testing.T) {
	today := sampleToday()
	today.Thaw = &weather.ThawNote{At: time.Date(2026, 12, 31, 14, 0, 0, 0, time.UTC), Precipitation: true}
	app, id := newGlanceTestApp(t, &stubLocationService{fp: testPoint()}, &stubTodayService{today: today}, &stubAvalancheService{forecast: sampleAvalanche()})
	raw := areasRequest(app, http.MethodGet, "/areas/"+id+"/glance", tokenFor("uid-1"), "").Body.String()
	if want := `"thawNote":{"date":"2026-12-31","precipitation":true,"text":"Rain possible Thu afternoon"}`; !strings.Contains(raw, want) {
		t.Errorf("body = %s, want %s", raw, want)
	}
	today.Thaw = nil
	raw = areasRequest(app, http.MethodGet, "/areas/"+id+"/glance", tokenFor("uid-1"), "").Body.String()
	if strings.Contains(raw, "thawNote") {
		t.Errorf("body = %s, want no thawNote", raw)
	}
}

// twoElevationToday is sampleToday at 10,318 ft with a thaw, and other values at 11,800 ft: more snow, good
// snow by Saturday and no thaw.
func twoElevationToday() *weather.Today {
	today := sampleToday()
	today.Thaw = &weather.ThawNote{At: time.Date(2026, 12, 27, 14, 0, 0, 0, time.UTC)}
	today.AtElevations = []weather.ElevationToday{{Feet: 11800, Today: weather.Today{
		Date: today.Date, TimeZone: today.TimeZone, FetchedAt: today.FetchedAt, GustMph: today.GustMph,
		Snow:    &weather.SnowRange{Low: 2, High: 5, Average: 3.5, LikelyLow: 3, LikelyHigh: 4, Models: 7},
		Next24h: &weather.SnowRange{Low: 3, High: 6, Average: 4.5, Models: 7}, Next3d: &weather.SnowRange{Low: 7, High: 12, Average: 9.6, Models: 7},
		Next7d:   &weather.SnowRange{Low: 8, High: 17, Average: 12.4, LikelyLow: 10, LikelyHigh: 14.5, Models: 5},
		GoodSnow: &weather.GoodSnowInputs{AverageInches: 9.6, SnowRatio: 14, PeakGustMph: 18, FreezingLevelFt: 11000, ElevationFt: 11800, LastDay: time.Saturday},
	}}}
	return today
}

func TestGetAreaGlance_GivenADefaultElevation_ThenItsValuesAreTheMainOnesAndOnlyItIsMarked(t *testing.T) {
	stub := &stubTodayService{today: twoElevationToday()}
	app, id := newGlanceTestApp(t, &stubLocationService{fp: testPoint()}, stub, &stubAvalancheService{forecast: goodSnowDays()})
	if w := areasRequest(app, http.MethodPut, "/areas/"+id+"/elevations", tokenFor("uid-1"),
		`{"elevations":[{"label":"Lake"},{"label":"Too high","feet":15900},{"label":"Ridge","feet":11800}]}`); w.Code != http.StatusOK {
		t.Fatalf("set elevations: %d %s", w.Code, w.Body)
	}
	for _, c := range []struct {
		name, body, marked string
		week, today        float64
		goodSnow, thaw     bool
	}{
		{"none set", "", "Lake", 0, 1.4, false, true},
		{"the ridge", `{"defaultElevationFeet":11800}`, "Ridge", 12.4, 3.5, true, false},
		// 15,900 ft fits the area's place at 10,000 ft but the weather has nothing for it.
		{"out of range", `{"defaultElevationFeet":15900}`, "Lake", 0, 1.4, false, true},
		{"back to the own", `{"defaultElevationFeet":10000}`, "Lake", 0, 1.4, false, true},
	} {
		if c.body != "" {
			if w := areasRequest(app, http.MethodPatch, "/areas/"+id, tokenFor("uid-1"), c.body); w.Code != http.StatusOK {
				t.Fatalf("%s: %d %s", c.name, w.Code, w.Body)
			}
		}
		before := stub.calls
		_, body := getGlance(t, app, id, "uid-1")
		if stub.calls != before+1 {
			t.Errorf("%s: %d weather reads, want one", c.name, stub.calls-before)
		}
		var marked []string
		for _, e := range body.Elevations {
			if e.Default {
				marked = append(marked, e.Label)
				if !reflect.DeepEqual(e.Next7d, body.Weather.Next7d) || !reflect.DeepEqual(e.Next24h, body.Weather.Next24h) || !reflect.DeepEqual(e.Next3d, body.Weather.Next3d) || !reflect.DeepEqual(e.Next14d, body.Weather.Next14d) {
					t.Errorf("%s: %+v isn't the main weather %+v", c.name, e, body.Weather)
				}
			}
		}
		if len(marked) != 1 || marked[0] != c.marked || len(body.Elevations) != 2 {
			t.Errorf("%s: marked %v of %+v, want %s", c.name, marked, body.Elevations, c.marked)
		}
		if body.Weather.Next7d.Average != c.week || body.Weather.Snow.Average != c.today || *body.Weather.GustMph != 34 {
			t.Errorf("%s: weather = %+v", c.name, body.Weather)
		}
		if (body.GoodSnow != nil) != c.goodSnow || (body.ThawNote != nil) != c.thaw {
			t.Errorf("%s: good snow %+v, thaw %+v", c.name, body.GoodSnow, body.ThawNote)
		}
	}
}

// goodSnowDays is a forecast for the glance's day and the next, below High on every band.
func goodSnowDays() *avalanche.AvalancheForecast {
	const low = avalanche.DangerLow
	f := sampleAvalanche()
	f.PublishedTime = time.Date(2026, 12, 26, 14, 0, 0, 0, time.UTC)
	f.ExpiresTime = f.PublishedTime.Add(24 * time.Hour)
	f.DangerRatings = []avalanche.DangerRating{{ValidDay: "current", Upper: low, Middle: low, Lower: low}, {ValidDay: "tomorrow", Upper: low, Middle: low, Lower: low}}
	return f
}

func TestGetAreaGlance_GivenAnAreaWhoseElevationIsNotKnown_ThenThePointsOwnElevationIsTheDefault(t *testing.T) {
	app, store := newAreasTestApp(t)
	app.areasService = areas.NewService(store, officialAreaPlaces{list: app.officialPlaces}, areaLocator{locations: downLocator{}}, nil)
	store.Users["uid-1"] = map[string]areas.Area{
		"A0000000000000000001": {ID: "A0000000000000000001", Name: "Old area", Latitude: 39, Longitude: -107, CreatedAt: meNow},
	}
	app.locationService, app.todayService = &stubLocationService{fp: testPoint()}, &stubTodayService{today: sampleToday()}
	app.avalancheService, app.snowDepthService = &stubAvalancheService{forecast: sampleAvalanche()}, &stubSnowDepthService{}
	_, body := getGlance(t, app, "A0000000000000000001", "uid-1")
	if len(body.Elevations) != 1 || !body.Elevations[0].Default || body.Elevations[0].Feet != 10318 {
		t.Errorf("elevations = %+v, want the point's own as the default", body.Elevations)
	}
}

func TestGetAreaGlance_GivenTheNextDays_ThenEachDaysRangesAtTheDefaultElevation(t *testing.T) {
	from := 270
	stub := &stubTodayService{today: twoElevationToday()}
	stub.today.Days = []weather.GlanceDay{{Date: "2026-12-26", HighF: &weather.LikelyRange{Average: 31, LikelyLow: 30, LikelyHigh: 32}}}
	stub.today.AtElevations[0].Days = []weather.GlanceDay{
		{
			Date: "2026-12-26", HighF: &weather.LikelyRange{Average: 24.5, LikelyLow: 22, LikelyHigh: 27.5},
			LowF: &weather.LikelyRange{Average: 0, LikelyLow: -3, LikelyHigh: 2},
			Sky:  &weather.DaySky{Word: weather.SkyPartlyCloudy, Agree: 5, Models: 7},
			Gust: &weather.DayGust{
				LikelyRange: weather.LikelyRange{Average: 34, LikelyLow: 28, LikelyHigh: 41},
				PeaksAt:     time.Date(2026, 12, 26, 14, 0, 0, 0, time.FixedZone("", -7*3600)), WindFromDeg: &from,
			},
			WindMph:    &weather.LikelyRange{Average: 12, LikelyLow: 9, LikelyHigh: 15},
			FreezingFt: &weather.LikelyRange{Average: 7400, LikelyLow: 6800, LikelyHigh: 8000},
		},
		{Date: "2026-12-27", Gust: &weather.DayGust{PeaksAt: time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)}},
		{Date: "2026-12-28"},
	}
	app, id := newGlanceTestApp(t, &stubLocationService{fp: testPoint()}, stub, &stubAvalancheService{forecast: sampleAvalanche()})
	for _, request := range []struct{ method, path, body string }{
		{http.MethodPut, "/elevations", `{"elevations":[{"label":"Lake"},{"label":"Ridge","feet":11800}]}`},
		{http.MethodPatch, "", `{"defaultElevationFeet":11800}`},
	} {
		if w := areasRequest(app, request.method, "/areas/"+id+request.path, tokenFor("uid-1"), request.body); w.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", request.method, request.path, w.Code, w.Body)
		}
	}
	raw := areasRequest(app, http.MethodGet, "/areas/"+id+"/glance", tokenFor("uid-1"), "").Body.String()
	want := `"days":[{"date":"2026-12-26",` +
		`"high":{"average":24.5,"likelyLow":22,"likelyHigh":27.5},"low":{"average":0,"likelyLow":-3,"likelyHigh":2},` +
		`"sky":{"word":"Partly cloudy","agree":5,"models":7},` +
		`"gust":{"average":34,"likelyLow":28,"likelyHigh":41,"peaksAt":"2026-12-26T14:00:00-07:00","windFromDeg":270},` +
		`"wind":{"average":12,"likelyLow":9,"likelyHigh":15},"freezing":{"average":7400,"likelyLow":6800,"likelyHigh":8000}},` +
		// A calm gust from a model is 0; a value no model has is left out.
		`{"date":"2026-12-27","gust":{"average":0,"likelyLow":0,"likelyHigh":0,"peaksAt":"2026-12-27T00:00:00Z"}},` +
		`{"date":"2026-12-28"}]`
	if !strings.Contains(raw, want) {
		t.Errorf("body lacks %s:\n%s", want, raw)
	}
	if stub.calls != 1 {
		t.Errorf("today service calls = %d, want 1", stub.calls)
	}

	stub.err = errors.New("open-meteo down")
	raw = areasRequest(app, http.MethodGet, "/areas/"+id+"/glance", tokenFor("uid-1"), "").Body.String()
	if strings.Contains(raw, `"days"`) {
		t.Errorf("body = %s, want no days when the weather failed", raw)
	}
}

// countedCanada is Avalanche Canada's made-up reports, and how often they were asked for.
type countedCanada struct {
	avcanlogtest.Samples
	asked int
}

func (c *countedCanada) GetSubmissions(fromDate, toDate string) (avcan.SubmissionList, error) {
	c.asked++
	return c.Samples.GetSubmissions(fromDate, toDate)
}

func TestGetAreaGlance_GivenStoredReports_ThenTheWeeksAvalanchesWithNoRequestToTheirSource(t *testing.T) {
	app, id := newGlanceTestApp(t, &stubLocationService{fp: testPoint()}, &stubTodayService{today: sampleToday()}, &stubAvalancheService{forecast: sampleAvalanche()})
	recent := func(id string) string {
		t.Helper()
		var body struct {
			RecentAvalanches json.RawMessage `json:"recentAvalanches"`
		}
		w := areasRequest(app, http.MethodGet, "/areas/"+id+"/glance", tokenFor("uid-1"), "")
		if err := json.Unmarshal(w.Body.Bytes(), &body); w.Code != http.StatusOK || err != nil {
			t.Fatalf("status = %d, %v: %s", w.Code, err, w.Body)
		}
		return string(body.RecentAvalanches)
	}
	w := areasRequest(app, http.MethodPost, "/areas", tokenFor("uid-1"), `{"name":"Rogers Pass","latitude":51.3014,"longitude":-117.52}`)
	rogers := decodeArea(t, w).ID

	canada := &countedCanada{Samples: avcanlogtest.Samples{Now: activityNow}}
	log := newTestAvalancheLog(canada, app.logger)
	app.avalancheLog = log
	// Nothing was ever read: nobody can say, and the glance asks nobody.
	if got := recent(rogers); got != "null" || canada.asked != 0 {
		t.Errorf("nothing stored: %s after %d requests, want null after none", got, canada.asked)
	}
	if _, err := log.Near(t.Context(), 51.3, -117.52, 7, avalanchelog.Access{}); err != nil {
		t.Fatal(err)
	}
	asked := canada.asked
	const sources = `"sources":[{"name":"Avalanche Canada Mountain Information Network","url":"https://avalanche.ca/min"}]}`
	if got, want := recent(rogers), `{"count":2,"largestSize":2.5,`+sources; got != want {
		t.Errorf("near Rogers Pass: %s, want %s", got, want)
	}
	if got, want := recent(id), `{"count":0,"largestSize":null,`+sources; got != want {
		t.Errorf("with none nearby: %s, want %s", got, want)
	}
	if canada.asked != asked {
		t.Errorf("the glance asked Avalanche Canada %d times", canada.asked-asked)
	}

	app.avalancheLog = stubAvalancheLog{err: errors.New("firestore answered 503")}
	if got := recent(rogers); got != "null" {
		t.Errorf("a store that can't be read: %s, want null and the rest of the glance", got)
	}
}

// Every account gets the same glance, so one that may read CAIC's records gets none of them here either.
func TestGetAreaGlance_GivenACAICReader_ThenItsRecordsAreNotCounted(t *testing.T) {
	app, _ := newCAICTestApp(t, &memoryInvites{emails: []string{"owner@example.com"}}, "owner@example.com")
	if near := activityBody(t, callAs(app, "owner@example.com", http.MethodGet, "/avalanche/activity"+colorado, "")); near.Summary.Avalanches != 2 {
		t.Fatalf("the activity route gives the reader %d avalanches, want 2", near.Summary.Avalanches)
	}
	got := app.glanceAvalanches(t.Context(), areas.Area{Latitude: 39.8, Longitude: -105.78})
	if got == nil || got.Count != 0 || len(got.Sources) != 1 || strings.Contains(got.Sources[0].Name, "Colorado") {
		t.Errorf("recentAvalanches = %+v, want none and Avalanche Canada's credit alone", got)
	}
}
