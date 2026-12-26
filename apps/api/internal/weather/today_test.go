package weather

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"medi/internal/providers/openmeteo"
	"medi/internal/types"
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

type fakeSnowWind struct {
	resp  *openmeteo.ForecastAPIResponse
	err   error
	calls int
}

func (f *fakeSnowWind) GetSnowWind(_, _, _ float64, _ string) (*openmeteo.ForecastAPIResponse, error) {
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

var todayNow = time.Date(2026, 12, 26, 18, 0, 0, 0, time.UTC) // 11:00 in Denver

func newTestToday(cache *fakeForecastCache, small *fakeSnowWind) TodayService {
	return NewTodayServiceWithProviders(cache, small, fixedTimezone("America/Denver"), 16,
		slog.New(slog.NewTextHandler(io.Discard, nil)), func() time.Time { return todayNow })
}

var todayPoint = types.ForecastPoint{Coordinates: types.Coords{Latitude: 39.1, Longitude: -107.6}}

func TestGetToday_GivenNoCachedForecast_ThenTheSmallRequestIsAddedUpPerModelLeavingOutPartialDays(t *testing.T) {
	small := &fakeSnowWind{resp: snowWindAnswer()}
	cache := &fakeForecastCache{}
	today, err := newTestToday(cache, small).GetToday(todayPoint)
	if err != nil {
		t.Fatal(err)
	}
	if small.calls != 1 || today.FromForecast {
		t.Errorf("calls = %d, fromForecast = %v; want the small request", small.calls, today.FromForecast)
	}
	if cache.days != 16 || cache.timezone != "America/Denver" {
		t.Errorf("cache read with %d days in %q, want the forecast's 16 in the point's zone", cache.days, cache.timezone)
	}
	// GEM 2.4, ECMWF 1.2, AIFS 2.4; GFS is partial and NBM has nothing.
	if today.Snow == nil || !near(today.Snow.Low, 1.2) || !near(today.Snow.Middle, 2.4) || !near(today.Snow.High, 2.4) {
		t.Errorf("snow = %+v, want 1.2, 2.4, 2.4", today.Snow)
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
	small := &fakeSnowWind{err: errors.New("must not be called")}
	today, err := newTestToday(&fakeForecastCache{fresh: snowWindAnswer()}, small).GetToday(todayPoint)
	if err != nil {
		t.Fatal(err)
	}
	if small.calls != 0 || !today.FromForecast || today.Snow == nil {
		t.Errorf("calls = %d, today = %+v", small.calls, today)
	}
}

func TestGetToday_GivenTheDailyLimit_ThenAStaleForecastOrTheDailyLimitError(t *testing.T) {
	limit := &openmeteo.DailyLimitError{ResetAt: time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)}
	today, err := newTestToday(&fakeForecastCache{stale: snowWindAnswer()}, &fakeSnowWind{err: limit}).GetToday(todayPoint)
	if err != nil || !today.FromForecast {
		t.Errorf("with a stale forecast: today = %+v, err = %v", today, err)
	}
	_, err = newTestToday(&fakeForecastCache{}, &fakeSnowWind{err: limit}).GetToday(todayPoint)
	if !errors.Is(err, openmeteo.ErrDailyLimit) {
		t.Errorf("err = %v, want ErrDailyLimit", err)
	}
}

func TestGetToday_GivenLateEveningInUTC_ThenTodayIsThePointsDate(t *testing.T) {
	// 03:00 UTC on the 27th is 20:00 on the 26th in Denver.
	svc := NewTodayServiceWithProviders(&fakeForecastCache{}, &fakeSnowWind{resp: snowWindAnswer()}, fixedTimezone("America/Denver"), 16,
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
	today, err := newTestToday(&fakeForecastCache{}, &fakeSnowWind{resp: r}).GetToday(todayPoint)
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
			today := Today{Snow: &ModelSpread{Low: tc.low, Middle: tc.low, High: tc.high}}
			if today.NoSnow() != tc.noSnow || today.ModelsDisagree() != tc.disagree {
				t.Errorf("noSnow = %v, disagree = %v", today.NoSnow(), today.ModelsDisagree())
			}
		})
	}
}
