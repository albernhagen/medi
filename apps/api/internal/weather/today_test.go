package weather

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"medi/internal/providers/openmeteo"
	"medi/internal/types"
	"os"
	"reflect"
	"testing"
	"time"
)

type fixedTimezone string

func (z fixedTimezone) GetTimezone(float64, float64) (string, error) { return string(z), nil }

type fakeForecastCache struct {
	fresh, stale *openmeteo.ForecastAPIResponse
	days         int
	timezone     string
}

func (f *fakeForecastCache) Cached(_, _, _ float64, days int, tz string) *openmeteo.ForecastAPIResponse {
	f.days, f.timezone = days, tz
	return f.fresh
}

func (f *fakeForecastCache) CachedStale(_, _, _ float64, _ int, _ string) *openmeteo.ForecastAPIResponse {
	return f.stale
}

// fakeFetcher stands in for the glance's own caching client: memory, the saved answers, then a call.
type fakeFetcher struct {
	resp  *openmeteo.ForecastAPIResponse
	err   error
	calls int
}

func (f *fakeFetcher) GetForecast(_, _, _ float64, _ int, _ string) (*openmeteo.ForecastAPIResponse, error) {
	f.calls++
	return f.resp, f.err
}

// hours is n hourly values, each v.
func hours(n int, v float64) []*float64 {
	out := make([]*float64, n)
	for i := range out {
		x := v
		out[i] = &x
	}
	return out
}

// snowWindAnswer is a two-day answer in Denver from midnight on 2026-12-26: GEM 0.1 in an hour (2.4 in
// today) with 30 mph gusts, ECMWF 0.05 (1.2 in) with 40 mph, GFS 0.2 (4.8 in) for only half of today,
// NBM all nulls and AIFS 0.1 (2.4 in) with no gusts, as live.
func snowWindAnswer() *openmeteo.ForecastAPIResponse {
	r := &openmeteo.ForecastAPIResponse{Timezone: "America/Denver", FetchedAt: time.Date(2026, 12, 26, 15, 0, 0, 0, time.UTC)}
	start := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 48; i++ {
		r.Hourly.Time = append(r.Hourly.Time, start.Add(time.Duration(i)*time.Hour).Format("2006-01-02T15:04"))
	}
	h := &r.Hourly
	h.SnowfallGemSeamless, h.WindGusts10MGemSeamless = hours(48, 0.1), hours(48, 30)
	h.SnowfallEcmwfIfs, h.WindGusts10MEcmwfIfs = hours(48, 0.05), hours(48, 40)
	h.SnowfallGfsSeamless, h.WindGusts10MGfsSeamless = hours(48, 0.2), hours(48, 50)
	for i := 12; i < 24; i++ {
		h.SnowfallGfsSeamless[i] = nil
	}
	h.SnowfallNcepNbmConus, h.WindGusts10MNcepNbmConus = make([]*float64, 48), make([]*float64, 48)
	h.SnowfallEcmwfAifs025Single, h.WindGusts10MEcmwfAifs025Single = hours(48, 0.1), make([]*float64, 48)
	// Tomorrow's hours must not count.
	*h.WindGusts10MGemSeamless[30] = 90
	return r
}

// withUpperAir gives r an upper-air answer with no hours, as a saved forecast whose three calls all worked.
func withUpperAir(r *openmeteo.ForecastAPIResponse) *openmeteo.ForecastAPIResponse {
	r.UpperAir = &openmeteo.UpperAirAPIResponse{}
	return r
}

var todayNow = time.Date(2026, 12, 26, 18, 0, 0, 0, time.UTC) // 11:00 in Denver

func newTestToday(cache *fakeForecastCache, fetcher *fakeFetcher) TodayService {
	return NewTodayServiceWithProviders(cache, fetcher, fixedTimezone("America/Denver"), 16,
		slog.New(slog.NewTextHandler(io.Discard, nil)), func() time.Time { return todayNow })
}

var todayPoint = types.ForecastPoint{Coordinates: types.Coords{Latitude: 39.1, Longitude: -107.6}}

func TestGetToday_GivenNothingInThePagesCache_ThenTheGlancesForecastIsAddedUpPerModelLeavingOutPartialDays(t *testing.T) {
	small := &fakeFetcher{resp: snowWindAnswer()}
	cache := &fakeForecastCache{}
	today, err := newTestToday(cache, small).GetToday(todayPoint)
	if err != nil {
		t.Fatal(err)
	}
	if small.calls != 1 {
		t.Errorf("calls = %d, want the glance's forecast once", small.calls)
	}
	if cache.days != 16 || cache.timezone != "America/Denver" {
		t.Errorf("cache read with %d days in %q, want the forecast's 16 in the point's zone", cache.days, cache.timezone)
	}
	// GEM 2.4, ECMWF 1.2, AIFS 2.4 (average 2.0) of Open-Meteo's 7:1 snow; GFS is partial and NBM has nothing. With no
	// temperature every hour's ratio is 12 (ADR-0109).
	k := DefaultSnowRatio / OpenMeteoSnowRatio
	if today.Snow == nil || !near(today.Snow.Low, 1.2*k) || !near(today.Snow.Average, 2.0*k) || !near(today.Snow.High, 2.4*k) {
		t.Errorf("snow = %+v, want %v, %v, %v", today.Snow, 1.2*k, 2.0*k, 2.4*k)
	}
	// GEM 30 and ECMWF 40; AIFS has no gusts, GFS is partial, tomorrow's 90 doesn't count.
	if today.GustMph == nil || *today.GustMph != 35 {
		t.Errorf("gust = %v, want 35", today.GustMph)
	}
	if today.Date != "2026-12-26" || today.TimeZone != "America/Denver" || !today.FetchedAt.Equal(snowWindAnswer().FetchedAt) {
		t.Errorf("today = %+v", today)
	}
}

func TestGetToday_GivenTheFullForecastIsCached_ThenNoOpenMeteoCall(t *testing.T) {
	small := &fakeFetcher{err: errors.New("must not be called")}
	today, err := newTestToday(&fakeForecastCache{fresh: withUpperAir(snowWindAnswer())}, small).GetToday(todayPoint)
	if err != nil {
		t.Fatal(err)
	}
	if small.calls != 0 || today.Snow == nil {
		t.Errorf("calls = %d, today = %+v", small.calls, today)
	}
}

func TestGetToday_GivenTheDailyLimit_ThenAStaleForecastOrTheDailyLimitError(t *testing.T) {
	limit := &openmeteo.DailyLimitError{ResetAt: time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)}
	today, err := newTestToday(&fakeForecastCache{stale: snowWindAnswer()}, &fakeFetcher{err: limit}).GetToday(todayPoint)
	if err != nil || today == nil {
		t.Errorf("with a stale forecast: today = %+v, err = %v", today, err)
	}
	_, err = newTestToday(&fakeForecastCache{}, &fakeFetcher{err: limit}).GetToday(todayPoint)
	if !errors.Is(err, openmeteo.ErrDailyLimit) {
		t.Errorf("err = %v, want ErrDailyLimit", err)
	}
}

func TestGetToday_GivenLateEveningInUTC_ThenTodayIsThePointsDate(t *testing.T) {
	// 03:00 UTC on the 27th is 20:00 on the 26th in Denver.
	svc := NewTodayServiceWithProviders(&fakeForecastCache{}, &fakeFetcher{resp: snowWindAnswer()}, fixedTimezone("America/Denver"), 16,
		slog.New(slog.NewTextHandler(io.Discard, nil)), func() time.Time { return time.Date(2026, 12, 27, 3, 0, 0, 0, time.UTC) })
	today, err := svc.GetToday(todayPoint)
	if err != nil || today.Date != "2026-12-26" {
		t.Errorf("today = %+v, err = %v", today, err)
	}
}

func TestGetToday_GivenNoModelHasValues_ThenNoSnowOrGustButNotNoSnow(t *testing.T) {
	r := snowWindAnswer()
	h := &r.Hourly
	empty := make([]*float64, 48)
	h.SnowfallGemSeamless, h.SnowfallEcmwfIfs, h.SnowfallGfsSeamless, h.SnowfallEcmwfAifs025Single = empty, empty, empty, empty
	h.WindGusts10MGemSeamless, h.WindGusts10MEcmwfIfs, h.WindGusts10MGfsSeamless = empty, empty, empty
	today, err := newTestToday(&fakeForecastCache{}, &fakeFetcher{resp: r}).GetToday(todayPoint)
	if err != nil {
		t.Fatal(err)
	}
	if today.Snow != nil || today.GustMph != nil || today.NoSnow() {
		t.Errorf("today = %+v, noSnow = %v", today, today.NoSnow())
	}
}

func TestToday_NoSnowAndModelsDisagree_FollowTheForecastPagesRules(t *testing.T) {
	for _, tc := range []struct {
		low, high        float64
		noSnow, disagree bool
	}{
		{0, 0.04, true, false},
		{0, 0.05, false, false},
		{0.5, 3, false, true},
		{0.5, 1.4, false, false}, // under 1 inch apart
		{2, 3.5, false, false},   // not more than twice
	} {
		t.Run(fmt.Sprint(tc.low, "-", tc.high), func(t *testing.T) {
			today := Today{Snow: &SnowRange{Low: tc.low, High: tc.high}}
			if today.NoSnow() != tc.noSnow || today.ModelsDisagree() != tc.disagree {
				t.Errorf("noSnow = %v, disagree = %v", today.NoSnow(), today.ModelsDisagree())
			}
		})
	}
}

// coldStormAnswer is days days in Denver from midnight on 2026-12-26 with water, Open-Meteo snow and
// temperature: a cold NBM block from 06:00 to 12:00, the rest at 26°F.
func coldStormAnswer(days int) *openmeteo.ForecastAPIResponse {
	n := days * 24
	r := &openmeteo.ForecastAPIResponse{Timezone: "America/Denver"}
	for i := 0; i < n; i++ {
		r.Hourly.Time = append(r.Hourly.Time, time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC).Add(time.Duration(i)*time.Hour).Format("2006-01-02T15:04"))
	}
	h := &r.Hourly
	h.SnowfallGemSeamless, h.PrecipitationGemSeamless, h.Temperature2MGemSeamless = hours(n, 0.35), hours(n, 0.05), hours(n, 26)
	h.SnowfallEcmwfIfs, h.PrecipitationEcmwfIfs, h.Temperature2MEcmwfIfs = hours(n, 0.7), hours(n, 0.1), hours(n, 26)
	h.SnowfallNcepNbmConus, h.PrecipitationNcepNbmConus, h.Temperature2MNcepNbmConus = hours(n, 0), hours(n, 0), hours(n, 26)
	for i := 6; i < 12; i++ {
		*h.SnowfallNcepNbmConus[i], *h.PrecipitationNcepNbmConus[i], *h.Temperature2MNcepNbmConus[i] = 1.5, 0.09, 15
	}
	return r
}

func TestGetToday_GivenTheSameSampleData_ThenTheAreaListAndTheForecastPageGiveTheSameSnow(t *testing.T) {
	today, err := newTestToday(&fakeForecastCache{}, &fakeFetcher{resp: coldStormAnswer(2)}).GetToday(todayPoint)
	if err != nil {
		t.Fatal(err)
	}
	forecast, err := mapForecastAPIResponseToForecast(todayPoint, ModelGfsSeamless, coldStormAnswer(16), todayNow)
	if err != nil {
		t.Fatal(err)
	}
	var page []float64
	for _, m := range AllModels {
		if p, ok := forecast.DailyForecasts[0].TotalSnowfall[m.ID]; ok {
			page = append(page, p.Inches)
		}
	}
	want := SnowRange{Low: minFloat(page), Average: mean(page), High: maxFloat(page)}
	if today.Snow == nil || !near(today.Snow.Low, want.Low) || !near(today.Snow.Average, want.Average) || !near(today.Snow.High, want.High) {
		t.Errorf("area list snow = %+v, forecast page = %+v", today.Snow, want)
	}
	// The cold block uses NBM's 1.5 / 0.09 ratio, so the totals are not Open-Meteo's 7:1.
	if near(forecast.DailyForecasts[0].TotalSnowfall[ModelGemSeamless].Inches, 0.35*24) {
		t.Error("GEM's snow is still Open-Meteo's 7:1")
	}
}

// windowAnswer is 8 days in Denver from midnight on 2026-12-26, with no temperature (every ratio 12): GEM
// 0.1 in an hour of Open-Meteo snow for all 8 days, ECMWF 0.05 for the first 4 days only, GFS 0.2 with one
// hour missing tomorrow, AIGFS 1.0 (never in a range) and NBM nothing.
func windowAnswer() *openmeteo.ForecastAPIResponse {
	const n = 8 * 24
	r := &openmeteo.ForecastAPIResponse{Timezone: "America/Denver", FetchedAt: time.Date(2026, 12, 26, 15, 0, 0, 0, time.UTC)}
	start := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	for i := 0; i < n; i++ {
		r.Hourly.Time = append(r.Hourly.Time, start.Add(time.Duration(i)*time.Hour).Format("2006-01-02T15:04"))
	}
	h := &r.Hourly
	h.SnowfallGemSeamless, h.WindGusts10MGemSeamless = hours(n, 0.1), hours(n, 30)
	h.SnowfallEcmwfIfs, h.WindGusts10MEcmwfIfs = append(hours(96, 0.05), make([]*float64, n-96)...), hours(n, 40)
	h.SnowfallGfsSeamless = hours(n, 0.2)
	h.SnowfallGfsSeamless[30] = nil
	h.SnowfallNcepAigfs025, h.WindGusts10MNcepAigfs025 = hours(n, 1.0), hours(n, 99)
	return r
}

func TestGetToday_GivenModelsThatStopPartway_ThenEachWindowCountsOnlyTheModelsThatCoverIt(t *testing.T) {
	today, err := newTestToday(&fakeForecastCache{}, &fakeFetcher{resp: windowAnswer()}).GetToday(todayPoint)
	if err != nil {
		t.Fatal(err)
	}
	k := DefaultSnowRatio / OpenMeteoSnowRatio
	for _, tc := range []struct {
		name      string
		got       *SnowRange
		low, high float64
		models    int
	}{
		// From 11:00 on the 26th. GFS misses an hour tomorrow, so it is out of every window; ECMWF stops
		// after 4 days, so it is out of the 7 days; AIGFS is never in a range.
		{"24 hours", today.Next24h, 24 * 0.05 * k, 24 * 0.1 * k, 2},
		{"3 days", today.Next3d, 72 * 0.05 * k, 72 * 0.1 * k, 2},
		{"7 days", today.Next7d, 168 * 0.1 * k, 168 * 0.1 * k, 1},
	} {
		if tc.got == nil || !near(tc.got.Low, tc.low) || !near(tc.got.High, tc.high) || tc.got.Models != tc.models {
			t.Errorf("%s = %+v, want %v to %v from %d models", tc.name, tc.got, tc.low, tc.high, tc.models)
		}
	}
}

func TestGetToday_GivenTheAnswerEndsBeforeAWindow_ThenThatWindowIsNil(t *testing.T) {
	today, err := newTestToday(&fakeForecastCache{}, &fakeFetcher{resp: snowWindAnswer()}).GetToday(todayPoint)
	if err != nil {
		t.Fatal(err)
	}
	// Two days of hours: the next 24 hours fit, 3 and 7 days don't.
	if today.Next24h == nil || today.Next3d != nil || today.Next7d != nil {
		t.Errorf("24h = %+v, 3d = %+v, 7d = %+v", today.Next24h, today.Next3d, today.Next7d)
	}
}

// twoWeekAnswer is the saved forecast's 14 days in Denver from midnight on 2026-12-26, with no temperature (every
// ratio 12) and, as live, models that stop early: ECMWF 0.05 in an hour of Open-Meteo snow, AIFS 0.1 and GFS 0.15
// for all 14 days, GEM 0.02 for 10 days, ICON 0.01 for 174 hours, and AIGFS 1.0 (never in a range) for all 14.
func twoWeekAnswer() *openmeteo.ForecastAPIResponse {
	const n = 14 * 24
	r := &openmeteo.ForecastAPIResponse{Timezone: "America/Denver", FetchedAt: time.Date(2026, 12, 26, 15, 0, 0, 0, time.UTC)}
	start := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	for i := 0; i < n; i++ {
		r.Hourly.Time = append(r.Hourly.Time, start.Add(time.Duration(i)*time.Hour).Format("2006-01-02T15:04"))
	}
	until := func(hour int, v float64) []*float64 { return append(hours(hour, v), make([]*float64, n-hour)...) }
	h := &r.Hourly
	h.SnowfallEcmwfIfs, h.SnowfallEcmwfAifs025Single, h.SnowfallGfsSeamless = hours(n, 0.05), hours(n, 0.1), hours(n, 0.15)
	h.SnowfallGemSeamless, h.SnowfallIconSeamless = until(240, 0.02), until(174, 0.01)
	h.SnowfallNcepAigfs025 = hours(n, 1.0)
	return r
}

func TestGetToday_GivenModelsThatStopBeforeDay14_ThenThe14DaysCountOnlyTheModelsThatReachIt(t *testing.T) {
	fetcher := &fakeFetcher{resp: twoWeekAnswer()}
	today, err := newTestToday(&fakeForecastCache{}, fetcher).GetToday(todayPoint)
	if err != nil {
		t.Fatal(err)
	}
	// From 11:00 on the 26th to the end of January 8: 13 hours today and 13 whole days.
	k := (13 + 13*24) * DefaultSnowRatio / OpenMeteoSnowRatio
	r := today.Next14d
	if r == nil || r.Models != 3 || !near(r.Average, 0.1*k) || !near(r.LikelyLow, 0.05*k) || !near(r.LikelyHigh, 0.15*k) {
		t.Errorf("14 days = %+v, want %v, likely %v to %v from ECMWF, AIFS and GFS", r, 0.1*k, 0.05*k, 0.15*k)
	}
	if today.Next7d == nil || today.Next7d.Models != 4 {
		t.Errorf("7 days = %+v, want GEM too, and no ICON", today.Next7d)
	}
	if fetcher.calls != 1 {
		t.Errorf("calls = %d, want only the forecast the glance already asks for", fetcher.calls)
	}
}

func TestGetToday_GivenModelsReachingDay14_ThenTwoAreNeededForThe14Days(t *testing.T) {
	last := len(twoWeekAnswer().Hourly.Time) - 1
	for _, tc := range []struct {
		name   string
		change func(*openmeteo.ForecastAPIResponse)
		models int // 0 for no 14-day period
	}{
		{"one stops an hour early", func(r *openmeteo.ForecastAPIResponse) { r.Hourly.SnowfallGfsSeamless[last] = nil }, 2},
		{"two stop an hour early", func(r *openmeteo.ForecastAPIResponse) {
			r.Hourly.SnowfallGfsSeamless[last], r.Hourly.SnowfallEcmwfIfs[last] = nil, nil
		}, 0},
		{"an hour missing before now", func(r *openmeteo.ForecastAPIResponse) { r.Hourly.SnowfallGfsSeamless[3] = nil }, 3},
		{"an hour missing on day 9", func(r *openmeteo.ForecastAPIResponse) { r.Hourly.SnowfallGfsSeamless[200] = nil }, 2},
		{"the whole answer stops an hour early", func(r *openmeteo.ForecastAPIResponse) { r.Hourly.Time = r.Hourly.Time[:last] }, 0},
		{"the answer runs to day 16", func(r *openmeteo.ForecastAPIResponse) {
			for _, day := range []string{"2027-01-09", "2027-01-10"} {
				r.Hourly.Time = append(r.Hourly.Time, dayTimes(day)...)
			}
		}, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := twoWeekAnswer()
			tc.change(r)
			today, err := newTestToday(&fakeForecastCache{}, &fakeFetcher{resp: r}).GetToday(todayPoint)
			if err != nil {
				t.Fatal(err)
			}
			if got := today.Next14d; (got == nil) != (tc.models == 0) || (got != nil && got.Models != tc.models) {
				t.Errorf("14 days = %+v, want %d models", got, tc.models)
			}
		})
	}
}

// A forecast saved in the evening is still used after midnight, when its first day is yesterday.
func TestGetToday_GivenAForecastSavedBeforeMidnight_ThenThe14DaysStillRunToItsLastDay(t *testing.T) {
	now := time.Date(2026, 12, 27, 8, 0, 0, 0, time.UTC) // 01:00 on the 27th in Denver
	today, err := TodayFromAnswer(twoWeekAnswer(), now)
	if err != nil {
		t.Fatal(err)
	}
	k := (23 + 12*24) * DefaultSnowRatio / OpenMeteoSnowRatio
	if r := today.Next14d; r == nil || r.Models != 3 || !near(r.Average, 0.1*k) {
		t.Errorf("14 days = %+v, want %v from 3 models", r, 0.1*k)
	}
}

// The clocks change inside the 14 days: Open-Meteo still sends 24 rows for the 25-hour and the 23-hour day.
func TestGetToday_GivenAClockChangeInThe14Days_ThenThePeriodIsStillThere(t *testing.T) {
	for _, first := range []time.Time{time.Date(2026, 10, 25, 0, 0, 0, 0, time.UTC), time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)} {
		r := twoWeekAnswer()
		r.Hourly.Time = nil
		for d := 0; d < 14; d++ {
			r.Hourly.Time = append(r.Hourly.Time, dayTimes(first.AddDate(0, 0, d).Format(time.DateOnly))...)
		}
		today, err := TodayFromAnswer(r, first.Add(18*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		if today.Next14d == nil || today.Next14d.Models != 3 {
			t.Errorf("from %s: 14 days = %+v, want 3 models", first.Format(time.DateOnly), today.Next14d)
		}
	}
}

// The recorded answer is a real one of 16 days: ECMWF, AIFS and GFS reach day 14.
func TestTodayFromAnswer_GivenTheRecordedForecast_ThenThreeModelsGiveThe14Days(t *testing.T) {
	body, err := os.ReadFile("testdata/openmeteo_forecast_response.json")
	if err != nil {
		t.Fatal(err)
	}
	var r openmeteo.ForecastAPIResponse
	if err := json.Unmarshal(body, &r); err != nil {
		t.Fatal(err)
	}
	today, err := TodayFromAnswer(&r, time.Date(2026, 2, 19, 18, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if today.Next14d == nil || today.Next14d.Models != 3 {
		t.Errorf("14 days = %+v, want 3 models", today.Next14d)
	}
}

// pageFetcher stands in for Open-Meteo behind a real caching client, counting calls.
type pageFetcher struct {
	body          []byte
	calls         int
	upperAir      []byte // the upper-air answer; nil fails the call
	upperAirCalls int
}

func (f *pageFetcher) GetUpperAirRaw(_, _, _ float64, _ int, _ string) ([]byte, error) {
	f.upperAirCalls++
	return f.upperAir, nil
}

func (f *pageFetcher) GetForecastRaw(_, _, _ float64, _ int, _ string) ([]byte, error) {
	f.calls++
	return f.body, nil
}

// savedAnswers is a Store in memory, standing in for Firestore.
type savedAnswers struct {
	answers map[string]openmeteo.StoredAnswer
}

func (s *savedAnswers) Get(_ context.Context, key string) (*openmeteo.StoredAnswer, error) {
	if a, ok := s.answers[key]; ok {
		return &a, nil
	}
	return nil, nil
}

func (s *savedAnswers) Put(_ context.Context, key string, answer openmeteo.StoredAnswer) error {
	s.answers[key] = answer
	return nil
}

func TestGetToday_GivenTheForecastIsSaved_ThenNoOpenMeteoCall(t *testing.T) {
	body, err := json.Marshal(windowAnswer())
	if err != nil {
		t.Fatal(err)
	}
	store := &savedAnswers{answers: map[string]openmeteo.StoredAnswer{}}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	clock := func() time.Time { return todayNow }
	opts := openmeteo.CacheOptions{Store: store, Now: clock}
	budget := openmeteo.NewDailyBudget(1000, clock, logger)
	// The digest or another API instance saved the point's forecast.
	upperAir := []byte(`{"hourly":{"time":[]}}`)
	other := &pageFetcher{body: body, upperAir: upperAir}
	if _, err := openmeteo.NewCachingClient(other, budget, opts, logger).GetForecast(39.1, -107.6, 0, 16, "America/Denver"); err != nil {
		t.Fatal(err)
	}

	glanceHost := &pageFetcher{body: body, upperAir: upperAir}
	glance := openmeteo.NewCachingClient(withoutConditions{glanceHost}, budget.Share(250, "glance"), opts, logger)
	svc := NewTodayServiceWithProviders(&fakeForecastCache{}, glance, fixedTimezone("America/Denver"), 16, logger, clock)
	today, err := svc.GetToday(todayPoint)
	if err != nil {
		t.Fatal(err)
	}
	if glanceHost.calls != 0 || glanceHost.upperAirCalls != 0 || today.Next7d == nil {
		t.Errorf("glance calls = %d and %d for upper air, 7 days = %+v; want the saved answers and no call",
			glanceHost.calls, glanceHost.upperAirCalls, today.Next7d)
	}
}

// The page got the forecast but not its upper air. The glance asks again, as the page does when it is next
// opened, so both show the same snow.
func TestGetToday_GivenThePagesUpperAirCallFailed_ThenTheGlanceAsksAgainAndMatchesThePage(t *testing.T) {
	answer := warmWindAnswer(3)
	body, err := json.Marshal(answer)
	if err != nil {
		t.Fatal(err)
	}
	hourly := map[string]any{"time": answer.UpperAir.Hourly.Time}
	for name, column := range answer.UpperAir.Hourly.Columns {
		hourly[name] = column
	}
	upperAir, err := json.Marshal(map[string]any{"hourly": hourly})
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	now := todayNow
	clock := func() time.Time { return now }
	opts := openmeteo.CacheOptions{Store: &savedAnswers{answers: map[string]openmeteo.StoredAnswer{}}, Now: clock}
	budget := openmeteo.NewDailyBudget(1000, clock, logger)
	pageHost, glanceHost := &pageFetcher{body: body}, &pageFetcher{body: body} // both upper-air calls fail
	page := openmeteo.NewCachingClient(withoutConditions{pageHost}, budget, opts, logger)
	glance := openmeteo.NewCachingClient(withoutConditions{glanceHost}, budget.Share(250, "glance"), opts, logger)
	svc := NewTodayServiceWithProviders(page, glance, fixedTimezone("America/Denver"), 16, logger, clock)
	snow := func() float64 {
		t.Helper()
		today, err := svc.GetToday(todayPoint)
		if err != nil || today.Next24h == nil {
			t.Fatalf("today = %+v, err = %v", today, err)
		}
		return today.Next24h.High
	}

	if _, err := page.GetForecast(39.1, -107.6, 0, 16, "America/Denver"); err != nil {
		t.Fatal(err)
	}
	// 24 hours of 0.1 in of water, at 24°F's ratio while there is no upper air.
	if got := snow(); !nearly(got, 2.4*13.4, 1e-6) {
		t.Errorf("snow = %v while the upper air fails, want %v", got, 2.4*13.4)
	}
	glanceHost.upperAir, pageHost.upperAir = upperAir, upperAir
	now = now.Add(2 * openmeteo.FailurePause)
	if got := snow(); !nearly(got, 2.4*warmWindRatio, 1e-6) {
		t.Errorf("snow = %v once the upper air works, want %v", got, 2.4*warmWindRatio)
	}
	if glanceHost.calls != 0 || glanceHost.upperAirCalls != 2 {
		t.Errorf("glance calls = %d and %d for upper air, want the saved forecast and one retry", glanceHost.calls, glanceHost.upperAirCalls)
	}
	// The page reads the upper air the glance saved.
	opened, err := page.GetForecast(39.1, -107.6, 0, 16, "America/Denver")
	if err != nil || opened.UpperAir == nil || pageHost.upperAirCalls != 1 {
		t.Errorf("page's upper air = %v after %d calls, err = %v; want the one the glance saved", opened.UpperAir, pageHost.upperAirCalls, err)
	}
	if got := snow(); !nearly(got, 2.4*warmWindRatio, 1e-6) || glanceHost.upperAirCalls != 2 {
		t.Errorf("snow = %v after %d upper-air calls, want no change and no call", got, glanceHost.upperAirCalls)
	}
}

func TestGetToday_GivenNoUpperAirAndTheGlancesFetchFails_ThenThePagesForecastIsUsed(t *testing.T) {
	fetcher := &fakeFetcher{err: &openmeteo.DailyLimitError{}}
	today, err := newTestToday(&fakeForecastCache{fresh: snowWindAnswer()}, fetcher).GetToday(todayPoint)
	if err != nil || today.Snow == nil || fetcher.calls != 1 {
		t.Errorf("today = %+v, err = %v, calls = %d; want the page's forecast after one try", today, err, fetcher.calls)
	}
}

func TestWithoutConditions_HidesTheConditionsCallAndKeepsTheUpperAir(t *testing.T) {
	var f openmeteo.ForecastFetcher = withoutConditions{openmeteo.NewClient(slog.New(slog.NewTextHandler(io.Discard, nil)), "test")}
	if _, ok := f.(openmeteo.ConditionsFetcher); ok {
		t.Error("the glance still makes the conditions call")
	}
	if _, ok := f.(openmeteo.UpperAirFetcher); !ok {
		t.Error("the glance makes no upper-air call, so its snow would differ from the forecast page's")
	}
}

func TestMean_GivenSkewedValues_ThenIsTheAverageNotTheMiddle(t *testing.T) {
	values := []float64{0.1, 0.2, 3.0}
	if got := mean(values); !near(got, 1.1) {
		t.Errorf("mean = %v, want 1.1", got)
	}
	if got := median(values); !near(got, 0.2) {
		t.Errorf("median = %v, want 0.2: temperature, wind and gusts keep it", got)
	}
}

// rainAnswer is days days of rain at 38°F from GEM and ECMWF: no snow at the place's own elevation.
func rainAnswer(days int) *openmeteo.ForecastAPIResponse {
	r := coldStormAnswer(days)
	n := days * 24
	h := &r.Hourly
	h.SnowfallGemSeamless, h.Temperature2MGemSeamless = hours(n, 0), hours(n, 38)
	h.SnowfallEcmwfIfs, h.Temperature2MEcmwfIfs = hours(n, 0), hours(n, 38)
	h.SnowfallNcepNbmConus, h.PrecipitationNcepNbmConus, h.Temperature2MNcepNbmConus = nil, nil, nil
	return r
}

func TestGetToday_GivenOtherElevations_ThenTheirSnowIsWorkedOutFromTheSameForecastWithNoMoreCalls(t *testing.T) {
	point := todayPoint
	point.Elevation = types.NewElevationFromFeet(10000)
	fetcher := &fakeFetcher{resp: rainAnswer(14)}
	today, err := newTestToday(&fakeForecastCache{}, fetcher).GetToday(point, 12000, 17000)
	if err != nil {
		t.Fatal(err)
	}
	if fetcher.calls != 1 {
		t.Errorf("calls = %d, want 1: other elevations must not fetch", fetcher.calls)
	}
	if today.Next24h == nil || today.Next24h.High != 0 {
		t.Fatalf("own 24 h = %+v, want no snow at 38°F", today.Next24h)
	}
	// 17,000 ft is more than 6,000 ft above the place's own, so it is left out.
	if len(today.AtElevations) != 1 || today.AtElevations[0].Feet != 12000 {
		t.Fatalf("at elevations = %+v, want only 12,000 ft", today.AtElevations)
	}
	up := today.AtElevations[0]
	if up.Next24h == nil || up.Next24h.Low <= 0 || up.Next7d == nil || up.Next7d.High <= up.Next24h.High {
		t.Errorf("12,000 ft = 24 h %+v, 7 days %+v: want the rain to fall as snow 2,000 ft up", up.Next24h, up.Next7d)
	} else if r := up.Next7d; r.Average < r.Low || r.Average > r.High || r.LikelyLow < r.Low || r.LikelyHigh > r.High || r.LikelyHigh <= 0 {
		t.Errorf("12,000 ft 7 days = %+v, want its own average and likely range", r)
	}
	if own, r := today.Next14d, up.Next14d; own == nil || own.High != 0 || r == nil || r.Models != 2 || r.Average <= up.Next7d.Average {
		t.Errorf("14 days = %+v, at 12,000 ft %+v; want each elevation's own", own, r)
	}
	if *fetcher.resp.Hourly.Temperature2MGemSeamless[0] != 38 {
		t.Error("the stored answer was changed")
	}
}

// Rain at 38°F at 10,000 ft with the freezing level at 11,000 ft: 2,000 ft up it is dry snow, below freezing.
func TestGetToday_GivenAnotherElevation_ThenEveryValueThatDependsOnHeightIsForIt(t *testing.T) {
	r := rainAnswer(8)
	h, n := &r.Hourly, 8*24
	h.PrecipitationGemSeamless, h.PrecipitationEcmwfIfs = hours(n, 0.02), hours(n, 0.02)
	h.WindGusts10MGemSeamless, h.WindGusts10MEcmwfIfs = hours(n, 15), hours(n, 20)
	h.FreezingLevelHeightGemSeamless, h.FreezingLevelHeightEcmwfIfs = hours(n, 11000), hours(n, 11000)
	own := todayAtTenThousandFeet(t, r)
	point := todayPoint
	point.Elevation = types.NewElevationFromFeet(10000)
	today, err := newTestToday(&fakeForecastCache{fresh: withUpperAir(r)}, &fakeFetcher{err: errors.New("must not be called")}).GetToday(point, 12000)
	if err != nil {
		t.Fatal(err)
	}
	up := today.AtElevation(12000)
	if up == nil || today.AtElevation(13000) != nil {
		t.Fatalf("at 12,000 ft = %+v, at 13,000 ft = %+v; want only the one asked for", up, today.AtElevation(13000))
	}
	today.AtElevations = nil
	if !reflect.DeepEqual(today, own) {
		t.Errorf("asking for another elevation changed the place's own: %+v, was %+v", today, own)
	}
	if own.Snow == nil || !own.NoSnow() || own.Thaw == nil || !own.Thaw.Precipitation || own.GoodSnow != nil {
		t.Fatalf("own = %+v; want rain, a thaw and no good snow", own)
	}
	if up.Snow == nil || up.NoSnow() || up.Thaw != nil {
		t.Errorf("12,000 ft: snow %+v, thaw %+v; want snow today and no thaw", up.Snow, up.Thaw)
	}
	if up.GoodSnow == nil || up.GoodSnow.ElevationFt != 12000 || !near(up.GoodSnow.AverageInches, up.Next3d.Average) {
		t.Errorf("12,000 ft good snow = %+v, 3 days %+v", up.GoodSnow, up.Next3d)
	}
	if *up.GustMph != *own.GustMph || !reflect.DeepEqual(up.FreezingToday, own.FreezingToday) || up.Date != own.Date {
		t.Errorf("12,000 ft = %+v; want the place's own gust, freezing level and day", up)
	}
}

func TestGetToday_GivenNoOtherElevations_ThenNoElevationRanges(t *testing.T) {
	today, err := newTestToday(&fakeForecastCache{}, &fakeFetcher{resp: rainAnswer(8)}).GetToday(todayPoint)
	if err != nil {
		t.Fatal(err)
	}
	if today.AtElevations != nil {
		t.Errorf("at elevations = %+v, want none", today.AtElevations)
	}
}

func TestGetToday_GivenFreezingLevels_ThenEachDayHasTheMiddleOfTheModelsLowsAndHighs(t *testing.T) {
	r := coldStormAnswer(2)
	h := &r.Hourly
	h.FreezingLevelHeightGfsSeamless, h.FreezingLevelHeightEcmwfIfs, h.FreezingLevelHeightGemSeamless = hours(48, 9000), hours(48, 8000), hours(48, 7000)
	*h.FreezingLevelHeightGfsSeamless[14], *h.FreezingLevelHeightEcmwfIfs[15] = 11000, 10000
	// GEM misses an hour tomorrow, so it is out of tomorrow only.
	h.FreezingLevelHeightGemSeamless[30] = nil
	today, err := newTestToday(&fakeForecastCache{}, &fakeFetcher{resp: r}).GetToday(todayPoint)
	if err != nil {
		t.Fatal(err)
	}
	if f := today.FreezingToday; f == nil || f.LowFt != 8000 || f.HighFt != 10000 || f.Models != 3 {
		t.Errorf("today = %+v, want 8000 to 10000 from 3 models", f)
	}
	if f := today.FreezingTomorrow; f == nil || f.LowFt != 8500 || f.HighFt != 8500 || f.Models != 2 {
		t.Errorf("tomorrow = %+v, want 8500 from 2 models", f)
	}
}

func TestGetToday_GivenNoFreezingLevelOrNoTomorrow_ThenNil(t *testing.T) {
	// One day of hours and no model with a freezing level.
	today, err := newTestToday(&fakeForecastCache{}, &fakeFetcher{resp: coldStormAnswer(1)}).GetToday(todayPoint)
	if err != nil {
		t.Fatal(err)
	}
	if today.FreezingToday != nil || today.FreezingTomorrow != nil {
		t.Errorf("today = %+v, tomorrow = %+v; want nil", today.FreezingToday, today.FreezingTomorrow)
	}
}

func TestGetToday_GivenTheForecastStopsAnHourShortOfTomorrowsEnd_ThenNoFreezingLevelForTomorrow(t *testing.T) {
	r := coldStormAnswer(2)
	h := &r.Hourly
	h.FreezingLevelHeightGfsSeamless = hours(48, 9000)
	// 47 hours: tomorrow has 23 of its 24.
	h.Time = h.Time[:47]
	today, err := newTestToday(&fakeForecastCache{}, &fakeFetcher{resp: r}).GetToday(todayPoint)
	if err != nil {
		t.Fatal(err)
	}
	if today.FreezingToday == nil || today.FreezingTomorrow != nil {
		t.Errorf("today = %+v, tomorrow = %+v; want today only", today.FreezingToday, today.FreezingTomorrow)
	}
}

func TestDayHours_GivenTheDaysTheClocksChange_ThenTheDaysOwnLength(t *testing.T) {
	denver, err := time.LoadLocation("America/Denver")
	if err != nil {
		t.Fatal(err)
	}
	for date, want := range map[string]int{"2026-12-26": 24, "2026-03-08": 23, "2026-11-01": 25} {
		midnight, _ := time.ParseInLocation(time.DateOnly, date, denver)
		if got := dayHours(midnight); got != want {
			t.Errorf("%s has %d hours, want %d", date, got, want)
		}
	}
}

func TestNewSnowRange_GivenTheModelsTotals_ThenTheAverageTheLikelyRangeAndTheSplit(t *testing.T) {
	for _, tc := range []struct {
		name   string
		totals []float64
		want   SnowRange
	}{
		{"one model", []float64{3}, SnowRange{Low: 3, High: 3, Average: 3, Median: 3, LikelyLow: 3, LikelyHigh: 3, Models: 1}},
		{"3 models give the lowest and highest", []float64{6, 2, 4}, SnowRange{Low: 2, High: 6, Average: 4, Median: 4, LikelyLow: 2, LikelyHigh: 6, Split: true, Models: 3}},
		{"4 models give the percentiles", []float64{8, 1, 4, 3}, SnowRange{Low: 1, High: 8, Average: 4, Median: 3.5, LikelyLow: 2.5, LikelyHigh: 5, Split: true, Models: 4}},
		{"5 models, on the ranks", []float64{5, 1, 4, 2, 3}, SnowRange{Low: 1, High: 5, Average: 3, Median: 3, LikelyLow: 2, LikelyHigh: 4, Split: true, Models: 5}},
		{"twice and 4 inches exactly", []float64{4, 8}, SnowRange{Low: 4, High: 8, Average: 6, Median: 6, LikelyLow: 4, LikelyHigh: 8, Split: true, Models: 2}},
		{"twice but under 4 inches apart", []float64{3, 6.5}, SnowRange{Low: 3, High: 6.5, Average: 4.75, Median: 4.75, LikelyLow: 3, LikelyHigh: 6.5, Models: 2}},
		{"4 inches apart but under twice", []float64{5, 9}, SnowRange{Low: 5, High: 9, Average: 7, Median: 7, LikelyLow: 5, LikelyHigh: 9, Models: 2}},
		{"one model has none", []float64{0, 4}, SnowRange{Low: 0, High: 4, Average: 2, Median: 2, LikelyLow: 0, LikelyHigh: 4, Split: true, Models: 2}},
		{"no snow at all", []float64{0, 0, 0, 0}, SnowRange{Models: 4}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := newSnowRange(tc.totals); got == nil || *got != tc.want {
				t.Errorf("range = %+v, want %+v", got, tc.want)
			}
		})
	}
	if got := newSnowRange(nil); got != nil {
		t.Errorf("no models: %+v, want nil", got)
	}
}
