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
	// GEM 2.4, ECMWF 1.2, AIFS 2.4 of Open-Meteo's 7:1 snow; GFS is partial and NBM has nothing. With no
	// temperature every hour's ratio is 12 (ADR-0109).
	k := DefaultSnowRatio / OpenMeteoSnowRatio
	if today.Snow == nil || !near(today.Snow.Low, 1.2*k) || !near(today.Snow.Middle, 2.4*k) || !near(today.Snow.High, 2.4*k) {
		t.Errorf("snow = %+v, want %v, %v, %v", today.Snow, 1.2*k, 2.4*k, 2.4*k)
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

// coldStormAnswer is days days in Denver from midnight on 2026-12-26 with water, Open-Meteo snow and
// temperature: a cold NBM block from 06:00 to 12:00, the rest at 26°F.
func coldStormAnswer(days int) *openmeteo.ForecastAPIResponse {
	n := days * 24
	r := &openmeteo.ForecastAPIResponse{Timezone: "America/Denver"}
	for i := 0; i < n; i++ {
		r.Hourly.Time = append(r.Hourly.Time, time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC).Add(time.Duration(i)*time.Hour).Format("2006-01-02T15:04"))
	}
	for d := 0; d < days; d++ {
		r.Daily.Time = append(r.Daily.Time, time.Date(2026, 12, 26+d, 0, 0, 0, 0, time.UTC).Format(time.DateOnly))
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
	today, err := newTestToday(&fakeForecastCache{}, &fakeSnowWind{resp: coldStormAnswer(2)}).GetToday(todayPoint)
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
	want := ModelSpread{Low: minFloat(page), Middle: median(page), High: maxFloat(page)}
	if today.Snow == nil || !near(today.Snow.Low, want.Low) || !near(today.Snow.Middle, want.Middle) || !near(today.Snow.High, want.High) {
		t.Errorf("area list snow = %+v, forecast page = %+v", today.Snow, want)
	}
	// The cold block uses NBM's 1.5 / 0.09 ratio, so the totals are not Open-Meteo's 7:1.
	if near(forecast.DailyForecasts[0].TotalSnowfall[ModelGemSeamless].Inches, 0.35*24) {
		t.Error("GEM's snow is still Open-Meteo's 7:1")
	}
}
