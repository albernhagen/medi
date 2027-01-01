package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"medi/internal/avalanche"
	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/avcanlog"
	"medi/internal/avalanchelog/caiclog"
	"medi/internal/avalanchelog/memorylog"
	"medi/internal/config"
	"medi/internal/firestorerest"
	"medi/internal/forecastscore"
	"medi/internal/forecastscore/sources"
	"medi/internal/location"
	"medi/internal/prodlogs"
	"medi/internal/providers/absnow"
	"medi/internal/providers/anthropic"
	"medi/internal/providers/avcan"
	"medi/internal/providers/bcsnow"
	"medi/internal/providers/caic"
	"medi/internal/providers/cloudlogging"
	"medi/internal/providers/gemini"
	"medi/internal/providers/nac"
	"medi/internal/providers/openmeteo"
	"medi/internal/providers/photon"
	"medi/internal/providers/snotel"
	"medi/internal/providers/youtube"
	"medi/internal/snowpack"
	"medi/internal/summary"
	"medi/internal/summary/summarytest"
	"medi/internal/timezone"
	"medi/internal/types"
	"medi/internal/videoforecast"
	"medi/internal/videosummary"
	"medi/internal/weather"
)

// These tests run Medi's own services, built as production builds them, with the tool behind them. Those read
// the real clock, and so does the tool here: each check must hold on any day of the year. What depends on the
// season is checked with fixed dates in stations_test.go.

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

var testConfig = &config.Config{
	App:       config.AppConfig{UserAgent: userAgent, ForecastDays: 14},
	OpenMeteo: config.OpenMeteoConfig{DailyCap: 8000, CacheTTL: time.Hour, StaleTTL: time.Hour},
}

// mustNotMissAny fails the test when anything it asked for had no stand-in.
func mustNotMissAny(t *testing.T) {
	t.Helper()
	before := readLog(t).Unmocked
	t.Cleanup(func() {
		for what, n := range readLog(t).Unmocked {
			if n > before[what] {
				t.Errorf("no stand-in for %s", what)
			}
		}
	})
}

func budget() *openmeteo.DailyBudget { return openmeteo.NewDailyBudget(8000, time.Now, quiet) }

func timezones(t *testing.T) timezone.Service {
	t.Helper()
	tz, err := timezone.NewService()
	if err != nil {
		t.Fatal(err)
	}
	return tz
}

// seeded are the test account's four areas.
var seeded = []struct {
	name     string
	lat, lon float64
	country  string
	office   string
	danger   avalanche.DangerLevel
}{
	{"Red Mountain Pass", 37.8986, -107.7123, "us", "GJT", avalanche.DangerConsiderable},
	{"Berthoud Pass", 39.7982, -105.7770, "us", "BOU", avalanche.DangerConsiderable},
	{"Snoqualmie Pass", 47.4240, -121.4130, "us", "SEW", avalanche.DangerHigh},
	{"Rogers Pass", 51.3009, -117.5195, "ca", "", avalanche.DangerConsiderable},
}

func TestTheForecastPagesSourcesAnswerForEverySeededArea(t *testing.T) {
	mustNotMissAny(t)
	tz := timezones(t)
	shared := budget()
	locations := location.NewLocationService(quiet, userAgent, tz, shared)
	forecasts, err := weather.NewWeatherService(testConfig, quiet, shared, nil)
	if err != nil {
		t.Fatal(err)
	}
	chances := weather.NewProbabilityServiceWithProvider(weather.NewEnsembleCache(testConfig, quiet, shared, nil), forecasts, weather.NoStationFits{}, quiet)
	centers := avalanche.NewAvalancheService(quiet, userAgent, tz)
	bc, ab := bcsnow.NewClient(quiet, userAgent), absnow.NewClient(quiet, userAgent)
	depths := snowpack.NewService(quiet, userAgent, bc)
	seasons := snowpack.NewSeasonService(depths, bc, ab, noStationWater{}, quiet, userAgent)
	previous := openmeteo.NewBudgetedPreviousRunsClient(openmeteo.NewClient(quiet, userAgent), shared.Share(800, "scores"))
	scores := forecastscore.NewService(sources.Stations{Depths: depths, BC: bc},
		sources.MeasuredWater{Provider: snotel.NewClient(quiet, userAgent), BC: bc}, sources.Forecasts{Provider: previous}, time.Now)

	for _, area := range seeded {
		t.Run(area.name, func(t *testing.T) {
			at, err := locations.GetForecastPoint(area.lat, area.lon)
			if err != nil {
				t.Fatal(err)
			}
			if at.Location.CountryCode != area.country || at.Elevation.Feet < 1000 {
				t.Errorf("point: %+v", at)
			}

			forecast, err := forecasts.GetForecast(*at)
			if err != nil {
				t.Fatal(err)
			}
			if len(forecast.DailyForecasts) != 14 || !forecast.HasConditions {
				t.Fatalf("%d days, conditions %v", len(forecast.DailyForecasts), forecast.HasConditions)
			}
			water := stormWater(forecast)
			if len(water) != 8 {
				t.Errorf("the storm is in %d models, want 8: %v", len(water), water)
			}
			amounts := slices.Sorted(maps.Values(water))
			if amounts[0] < 0.4 || amounts[len(amounts)-1] < amounts[0]*1.5 {
				t.Errorf("the models should forecast a storm on days 2 to 4 and differ: %v", water)
			}
			if _, late := forecast.DailyForecasts[12].HourlyForecasts[12].Temperature[weather.ModelNcepRrfsConus]; late {
				t.Error("the shortest model has a value on day 13")
			}

			odds, err := chances.GetProbabilities(*at)
			if err != nil {
				t.Fatal(err)
			}
			if len(odds.Models) != 5 {
				t.Errorf("%d ensembles, want 5", len(odds.Models))
			}
			for _, m := range append(odds.Models, odds.Combined) {
				if t12 := m.Temperature[12]; len(t12.Values) != 5 || t12.Values[4]-t12.Values[0] < 2 {
					t.Errorf("%s temperature = %+v, want a spread wide enough to draw", m.Model, t12)
				}
			}

			danger, err := centers.GetForecast(area.lat, area.lon)
			if err != nil {
				t.Fatal(err)
			}
			if danger.Expired || len(danger.DangerRatings) < 2 || danger.DangerRatings[0].Upper != area.danger || len(danger.Problems) == 0 {
				t.Errorf("avalanche forecast: %+v", danger)
			}
			if warned := slices.ContainsFunc(danger.Notices, func(n avalanche.Notice) bool { return n.Kind == avalanche.NoticeWarning }); warned != (area.danger == avalanche.DangerHigh) {
				t.Errorf("warning %v: %+v", warned, danger.Notices)
			}
			if hour := danger.PublishedTime.In(zoneOf(at.TimeZone)).Hour(); hour != issueHour {
				t.Errorf("published at hour %d local time, want %d", hour, issueHour)
			}

			discussion, err := forecasts.GetForecastDiscussion(area.lat, area.lon)
			if area.office == "" {
				if !errors.Is(err, weather.ErrNotCovered) {
					t.Errorf("NWS covers a Canadian point: %v", err)
				}
			} else if err != nil || discussion.OfficeID != area.office || !strings.Contains(discussion.Text, "Made-up") {
				t.Errorf("discussion %+v, %v", discussion, err)
			}

			stations, err := depths.GetNearbyStations(area.lat, area.lon)
			if err != nil || len(stations.Stations) == 0 || stations.Stations[0].DepthIn == nil {
				t.Errorf("stations %+v, %v", stations, err)
			}
			// The map's readings come in one batched request (MEDI-810). Red Mountain Pass has at least 5 stations.
			around, err := depths.GetMapStations(area.lat, area.lon)
			want := 1
			if area.name == "Red Mountain Pass" {
				want = 5
			}
			if err != nil || len(around.Stations) < want || around.Stations[0].DepthIn == nil {
				t.Errorf("map stations %+v, %v", around, err)
			}
			season, err := seasons.GetSnowSeason(area.lat, area.lon)
			if err != nil {
				t.Fatal(err)
			}
			if season.Summary.Station.Name == "" || len(season.PastSeasons) == 0 {
				t.Errorf("season summary %+v, %d past seasons", season.Summary, len(season.PastSeasons))
			}
			result, err := scores.Scores(area.lat, area.lon)
			if err != nil || result.Status != forecastscore.StatusOK || len(result.Scores) == 0 {
				t.Errorf("scores %+v, %v", result, err)
			}
		})
	}
}

// noStationWater is the store of Alberta days with nothing in it.
type noStationWater struct{ snowpack.StationWaterStore }

// stormWater is each model's water in inches on days 2 to 4.
func stormWater(f *weather.Forecast) map[string]float64 {
	out := map[string]float64{}
	for _, day := range f.DailyForecasts[1:4] {
		for _, hour := range day.HourlyForecasts {
			for model, p := range hour.Precipitation {
				out[model] += p.Inches
			}
		}
	}
	return out
}

func TestAWarningOrAnAlertShowsOnlyWhereItIs(t *testing.T) {
	mustNotMissAny(t)
	us, err := weather.NewUSAlertService(testConfig, quiet)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := us.GetAlerts(37.8986, -107.7123); err != nil || len(got) != 1 {
		t.Errorf("Red Mountain Pass: %+v, %v", got, err)
	}
	if got, err := us.GetAlerts(39.7982, -105.7770); err != nil || len(got) != 0 {
		t.Errorf("Berthoud Pass: %+v, %v", got, err)
	}
	towns, err := weather.NewTownForecastService(testConfig, quiet)
	if err != nil {
		t.Fatal(err)
	}
	report, err := towns.GetTownForecast(51.3009, -117.5195)
	if err != nil || report.TownErr != nil || report.Town.Name != "Golden" || report.AlertsErr != nil || len(report.Alerts) != 1 {
		t.Errorf("Rogers Pass: %+v, %v", report, err)
	}
}

func TestTheAreasMapReportsSearchAndDiscussionAnswer(t *testing.T) {
	mustNotMissAny(t)
	zones, err := avalanche.NewZonesService(quiet, userAgent).GetZones()
	if err != nil || len(zones.Zones) < 100 {
		t.Fatalf("%v zones, %v", zones, err)
	}
	stored := avalanchelog.NewService(memorylog.New(), []avalanchelog.Source{avcanlog.New(avcan.NewClient(quiet, userAgent), time.Now)},
		avalanchelog.Options{Now: time.Now, Logger: quiet, RecentOnly: true})
	reports, err := avalanche.NewReportsService(quiet, stored, timezones(t), time.Now).GetPublicReports(51.3009, -117.5195)
	if err != nil || len(reports.Reports) != 2 {
		t.Errorf("public reports %+v, %v", reports, err)
	}
	discussion, err := avalanche.NewRegionalDiscussionService(quiet, userAgent, noSavedDiscussions{}).GetRegionalDiscussion(37.8986, -107.7123)
	if err != nil || discussion.Expired || !strings.Contains(discussion.Content, "Made-up") {
		t.Errorf("regional discussion %+v, %v", discussion, err)
	}
	search := photon.NewClient(quiet, userAgent)
	for query, name := range map[string]string{"red mountain": "Red Mountain Pass", "rogers pass": "Rogers Pass", "wyoming teton pass": "Teton Pass"} {
		if got, err := search.Search(query, 20); err != nil || len(got) == 0 || got[0].Name != name {
			t.Errorf("search %q: %+v, %v", query, got, err)
		}
	}
	if near, err := search.Near(39.7982, -105.7770, 12, 20); err != nil || len(near) != 2 || near[1].Name != "Loveland Pass" {
		t.Errorf("near Berthoud Pass: %+v, %v", near, err)
	}
}

// noSavedDiscussions keeps no copy of a Regional Discussion.
type noSavedDiscussions struct{}

func (noSavedDiscussions) Save(context.Context, []avalanche.SavedDiscussion) error { return nil }

func (noSavedDiscussions) Get(context.Context, string, string) (avalanche.SavedDiscussion, bool, error) {
	return avalanche.SavedDiscussion{}, false, nil
}

// The API's own client, decoder and backfill run against both of the made-up answer's shapes.
func TestTheAvalancheLogFillsFromTheStandInInBothShapes(t *testing.T) {
	mustNotMissAny(t)
	client := avcan.NewClient(quiet, userAgent)
	stored := avalanchelog.NewService(memorylog.New(), []avalanchelog.Source{avcanlog.New(client, time.Now)},
		avalanchelog.Options{Now: time.Now, Logger: quiet})
	found, err := stored.Near(t.Context(), 51.3009, -117.5195, 30, avalanchelog.Access{})
	if err != nil || len(found.Reports) != 4 || avalanchelog.Summarise(found.Reports).Avalanches != 3 || found.Credits[0].Status != avalanchelog.StatusOK {
		t.Fatalf("%+v, %v", found, err)
	}
	if newest, oldest := found.Reports[0], found.Reports[3]; newest.Title != "Sample: storm slab on the ridge" || oldest.Title != "Sample: older report with an avalanche" {
		t.Errorf("newest %q, oldest %q", newest.Title, oldest.Title)
	}
	if got, err := client.GetSubmissions("2026-01-01", "2026-01-31"); err != nil || len(got.Items) != 0 {
		t.Errorf("31 days without a sample: %+v, %v", got, err)
	}
	if _, err := client.GetSubmissions("2026-01-01", "2026-02-01"); err == nil {
		t.Error("32 days were answered; Avalanche Canada refuses them")
	}
}

func TestGivenUSGSFailing_ThenOpenMeteosElevationStandsIn(t *testing.T) {
	mustNotMissAny(t)
	post(t, "/_mock/fail?host=epqs.nationalmap.gov&status=503", http.StatusOK)
	t.Cleanup(func() { post(t, "/_mock/fail?host=epqs.nationalmap.gov&status=0", http.StatusOK) })
	at, err := location.NewLocationService(quiet, userAgent, timezones(t), budget()).GetForecastPoint(39.7982, -105.7770)
	if err != nil || at.ElevationSource != types.ElevationSourceOpenMeteo || at.Elevation.Feet < 11000 {
		t.Errorf("%+v, %v", at, err)
	}
}

func TestEveryAlbertaStationHasItsOwnFile(t *testing.T) {
	mustNotMissAny(t)
	client := absnow.NewClient(quiet, userAgent)
	stations, err := client.Stations()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range stations {
		if days, err := client.RecentReadings(t.Context(), s.ID); err != nil || len(days) < 4 {
			t.Errorf("%s: %+v, %v", s.ID, days, err)
		}
	}
}

// The avalanche history's nightly step and its US backfill read these two when they run without the samples.
func TestACentersPastProductsCanBeListedAndReadByID(t *testing.T) {
	mustNotMissAny(t)
	client := nac.NewClient(quiet, userAgent)
	// Days gone by in every zone, whatever the hour: a forecast for each of the center's 10 zones and 8 days.
	last := time.Now().UTC().AddDate(0, 0, -2)
	products, err := client.GetProducts(t.Context(), "NWAC", last.AddDate(0, 0, -7).Format(time.DateOnly), last.Format(time.DateOnly))
	if err != nil || len(products) != 80 {
		t.Fatalf("%d products, %v", len(products), err)
	}
	ids := map[int]bool{}
	for _, p := range products {
		ids[p.Id] = true
	}
	if len(ids) != 80 {
		t.Errorf("%d distinct IDs, want 80", len(ids))
	}
	for _, listed := range []nac.Product{products[0], products[79]} {
		one, err := client.GetProductByID(t.Context(), listed.Id)
		if err != nil || one.Id != listed.Id || !one.PublishedTime.Equal(listed.PublishedTime) || len(one.ForecastAvalancheProblems) == 0 {
			t.Errorf("%+v, %v; want the forecast of %s", one, err, listed.PublishedTime)
		}
	}
	now := time.Now().UTC()
	if future, err := client.GetProducts(t.Context(), "NWAC", now.AddDate(0, 0, 1).Format(time.DateOnly), now.AddDate(0, 0, 3).Format(time.DateOnly)); err != nil || len(future) != 0 {
		t.Errorf("days to come gave %d products, %v", len(future), err)
	}
}

// At every hour of a day, the digest must find each area's forecast ready: it asks for one in force at noon in
// Denver, published by then.
func TestTheDigestFindsTheForecastReadyAtAnyHour(t *testing.T) {
	denver := zoneOf("America/Denver")
	for hour := range 24 {
		now := time.Date(2027, 1, 5, hour, 30, 0, 0, denver)
		for _, zone := range []string{"America/Denver", "America/Los_Angeles", "America/Vancouver", "America/Edmonton", "America/Anchorage"} {
			at := issued(now, zoneOf(zone))
			noon := time.Date(2027, 1, 5, 12, 0, 0, 0, denver)
			if at.After(noon) || !at.Add(forecastLife).After(noon) || at.After(now) || !at.Add(forecastLife).After(now) {
				t.Errorf("at %v a forecast in %s is issued %v", now, zone, at)
			}
		}
	}
}

func claude() *anthropic.Client {
	return anthropic.NewClient(quiet, anthropic.Options{APIKey: "made-up-key", Counter: &summarytest.Counter{}, UserAgent: userAgent})
}

func TestClaudesConditionsSummaryPassesMedisChecks(t *testing.T) {
	mustNotMissAny(t)
	written, err := summary.NewWriter(claude(), time.Now).Write(t.Context(), summarytest.Bundle("a"))
	if err != nil || !strings.Contains(written.Conditions.Summary, "Made-up") {
		t.Errorf("%+v, %v", written, err)
	}
}

// memory keeps transcripts and video summaries, as Firestore does for the job and the page.
type memory struct {
	transcripts []videoforecast.Transcript
	summaries   map[string]videosummary.Summary
}

func (m *memory) Has(_ context.Context, id string) (bool, error) {
	return slices.ContainsFunc(m.transcripts, func(t videoforecast.Transcript) bool { return t.Video.ID == id }), nil
}
func (m *memory) Put(_ context.Context, t videoforecast.Transcript) error {
	m.transcripts = append(m.transcripts, t)
	return nil
}
func (m *memory) TakeAttempt(context.Context, string, int) (int, error) { return 1, nil }
func (m *memory) Newest(context.Context) (videoforecast.Transcript, bool, error) {
	if len(m.transcripts) == 0 {
		return videoforecast.Transcript{}, false, nil
	}
	return m.transcripts[len(m.transcripts)-1], true, nil
}

type summaryStore struct{ *memory }

func (s summaryStore) Get(_ context.Context, key string) (videosummary.Summary, bool, error) {
	got, ok := s.summaries[key]
	return got, ok, nil
}
func (s summaryStore) Put(_ context.Context, v videosummary.Summary) error {
	s.summaries[videosummary.Key(v.VideoID, v.Place)] = v
	return nil
}
func (s summaryStore) OfVideo(_ context.Context, videoID string) ([]videosummary.Summary, error) {
	var out []videosummary.Summary
	for _, v := range s.summaries {
		if v.VideoID == videoID {
			out = append(out, v)
		}
	}
	return out, nil
}
func (summaryStore) Covered(context.Context, string) (string, error)   { return "", nil }
func (summaryStore) MarkCovered(context.Context, string, string) error { return nil }

// runVideoJob does what the video job does, then what the page and the email read: the block for an area, or
// nil when it is left out.
func runVideoJob(t *testing.T) (videoforecast.Result, *videosummary.Shown, error) {
	t.Helper()
	store := &memory{summaries: map[string]videosummary.Summary{}}
	transcriber, err := gemini.NewClient(quiet, gemini.Options{APIKey: "made-up-key", UserAgent: userAgent})
	if err != nil {
		t.Fatal(err)
	}
	job := videoforecast.NewService(youtube.NewClient("made-up-key", userAgent, ""), transcriber, store, time.Now)
	result, err := job.Refresh(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	summaries := videosummary.NewService(store, summaryStore{store}, videosummary.NewWriter(claude(), quiet), time.Now)
	shown, err := summaries.Get(t.Context(), videosummary.Place{County: "San Juan County", State: "Colorado", Country: "US"})
	return result, shown, err
}

func TestGivenTheNewVideo_ThenEveryLineOfItsSummaryShows(t *testing.T) {
	mustNotMissAny(t)
	result, shown, err := runVideoJob(t)
	if err != nil || result.Outcome != videoforecast.Stored || shown == nil {
		t.Fatalf("%+v, %+v, %v", result, shown, err)
	}
	// A line that fails one of Medi's checks is dropped, so an empty one means the answer is wrong.
	if shown.Takeaway == "" || len(shown.Storms) != 1 || shown.Amounts == "" || shown.DependsOn == "" || shown.Changed == "" || shown.WindAndTemperature == "" || shown.RestOfState == "" {
		t.Errorf("a line was dropped: %+v", shown.Content)
	}
	if !strings.Contains(shown.Video.Title, "made up") || !strings.Contains(madeUpTranscript, "made-up transcript") {
		t.Error("the video or its transcript doesn't say it is made up")
	}
}

func TestGivenATakeawayWithAMadeUpAmount_ThenOnlyTheOtherLinesShow(t *testing.T) {
	mustNotMissAny(t)
	setVideo(t, videoBad)
	result, shown, err := runVideoJob(t)
	if err != nil || result.Outcome != videoforecast.Stored || shown == nil {
		t.Fatalf("%+v, %+v, %v", result, shown, err)
	}
	if shown.Takeaway != "" || len(shown.Storms) != 1 || shown.Amounts == "" || shown.DependsOn == "" || shown.Changed == "" || shown.WindAndTemperature == "" || shown.RestOfState == "" {
		t.Errorf("shown = %+v, want every line but the takeaway", shown.Content)
	}
}

func TestGivenNoUsableVideo_ThenTheBlockIsLeftOut(t *testing.T) {
	for scenario, want := range map[string]videoforecast.Outcome{
		videoNone: videoforecast.NoVideo,
		videoOld:  videoforecast.Stored,
	} {
		t.Run(scenario, func(t *testing.T) {
			mustNotMissAny(t)
			setVideo(t, scenario)
			result, shown, err := runVideoJob(t)
			if result.Outcome != want || shown != nil || err != nil {
				t.Errorf("outcome %q, shown %+v, error %v", result.Outcome, shown, err)
			}
			if scenario == videoOld && time.Since(result.Video.PublishedAt) <= videosummary.MaxAge {
				t.Errorf("the old video came out at %v, within %v", result.Video.PublishedAt, videosummary.MaxAge)
			}
		})
	}
}

func TestTheAvalancheLogFillsFromTheStandInForCAIC(t *testing.T) {
	mustNotMissAny(t)
	stored := avalanchelog.NewService(memorylog.New(), nil, avalanchelog.Options{Now: time.Now, Logger: quiet,
		Paged: caiclog.New(caic.NewAPIClient(quiet, userAgent), userAgent, time.Now),
		Sleep: func(context.Context, time.Duration) error { return nil }})
	found, err := stored.Near(t.Context(), 39.7982, -105.7770, 7, avalanchelog.Access{CAIC: true})
	if err != nil || len(found.Reports) != 4 || !found.Reports[0].Incident || avalanchelog.Summarise(found.Reports).Avalanches != 2 ||
		avalanchelog.WithSign(found.Reports, avalanchelog.SignCracking) != 1 || found.Credits[0].Status == avalanchelog.StatusFailed {
		t.Errorf("%+v, %v", found, err)
	}
}

func TestTheOwnersLogSearchAnswersFromTheStandIn(t *testing.T) {
	mustNotMissAny(t)
	now := time.Now()
	source := cloudlogging.NewClient("demo-medi", userAgent, firestorerest.StaticToken(cloudlogging.MadeUpToken), "")
	logs := prodlogs.NewReader(source, time.Now)
	for _, name := range prodlogs.ServiceNames() {
		// A day has 288 or 289 entries, more than one answer holds.
		got, err := logs.Read(t.Context(), prodlogs.Query{Service: name, Start: now.Add(-24 * time.Hour), End: now})
		if err != nil || len(got.Lines) != prodlogs.MaxLines || !got.Cut || got.Incomplete {
			t.Fatalf("%s: %d lines, cut %v, %v", name, len(got.Lines), got.Cut, err)
		}
		for i, line := range got.Lines {
			if i > 0 && !line.Time.Before(got.Lines[i-1].Time) {
				t.Fatalf("%s: line %d is not older than the one before", name, i)
			}
			for _, private := range []string{"example.com,", "friend1", "203.0.113", "39.8", "made-up browser", "code="} {
				if strings.Contains(line.Text, private) {
					t.Errorf("%s: %q holds %q", name, line.Text, private)
				}
			}
		}
	}
	// Two hours have 24 or 25 entries: 1 in 4 is the source's error, 1 in 8 a failed request, 1 in 4 has no level.
	got, err := logs.Read(t.Context(), prodlogs.Query{Service: "medi-api", Start: now.Add(-2 * time.Hour), End: now, MinSeverity: "error"})
	seen := map[prodlogs.Severity]int{}
	for _, line := range got.Lines {
		seen[line.Severity]++
	}
	if err != nil || got.Cut || len(seen) != 2 || seen[prodlogs.Error] < 8 || seen[prodlogs.Unknown] < 5 {
		t.Errorf("severities %v, %v", seen, err)
	}
	// Pages join up: each entry once.
	pages := map[time.Time]int{}
	search := prodlogs.Search{Service: prodlogs.Service{Name: "medi-api"}, Start: now.AddDate(0, 0, -5), End: now}
	for range 2 {
		page, err := source.Page(t.Context(), search)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range page.Entries {
			pages[e.Time]++
		}
		search.PageToken = page.Next
	}
	if len(pages) < 1440 || search.PageToken != "" || slices.Max(slices.Collect(maps.Values(pages))) != 1 {
		t.Errorf("%d entries over two pages, next %q", len(pages), search.PageToken)
	}

	_, err = prodlogs.NewReader(cloudlogging.NewClient("demo-medi", userAgent, firestorerest.StaticToken("ya29.a-real-one"), ""), time.Now).
		Read(t.Context(), prodlogs.Query{Service: "medi-api", Start: now, End: now})
	if !errors.Is(err, prodlogs.ErrNoAccess) {
		t.Errorf("another token: %v, want a refusal", err)
	}
}
