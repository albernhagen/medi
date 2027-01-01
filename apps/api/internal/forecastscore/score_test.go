package forecastscore

import (
	"errors"
	"math"
	"testing"
	"time"
)

// days returns n dates from 2026-11-01.
func days(n int) []string {
	start := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	out := make([]string, n)
	for i := range out {
		out[i] = start.AddDate(0, 0, i).Format(dateLayout)
	}
	return out
}

// series maps each date to f(i).
func series(dates []string, f func(i int) float64) map[string]float64 {
	out := map[string]float64{}
	for i, d := range dates {
		out[d] = f(i)
	}
	return out
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestScoreDays_GivenEnoughDaysAndWater_ThenRatioAndCorrelation(t *testing.T) {
	dates := days(20)
	measured := series(dates, func(i int) float64 { return float64(i%4) * 0.1 })
	forecast := series(dates, func(i int) float64 { return float64(i%4) * 0.2 })

	s := ScoreDays(dates, measured, forecast)
	if s.Days != 20 || s.Ratio == nil || !near(*s.Ratio, 2) {
		t.Fatalf("score = %+v, want 20 days and ratio 2", s)
	}
	if s.Correlation == nil || !near(*s.Correlation, 1) {
		t.Errorf("correlation = %v, want 1", s.Correlation)
	}
	if !near(s.MeasuredInches, 3) || !near(s.ForecastInches, 6) {
		t.Errorf("sums = %v, %v; want 3, 6", s.MeasuredInches, s.ForecastInches)
	}
}

func TestScoreDays_GivenFewerThan20Days_ThenWithheldWithTheDaysCounted(t *testing.T) {
	dates := days(19)
	s := ScoreDays(dates, series(dates, func(i int) float64 { return float64(i) }), series(dates, func(i int) float64 { return float64(i) }))
	if s.Days != 19 || s.Ratio != nil || s.Correlation != nil {
		t.Errorf("score = %+v, want 19 days and no ratio or correlation", s)
	}
}

func TestScoreDays_GivenLessThan1InchMeasured_ThenWithheld(t *testing.T) {
	dates := days(30)
	// 0.99 in over 30 days: just under the limit.
	measured := series(dates, func(i int) float64 {
		if i == 0 {
			return 0.99
		}
		return 0
	})
	s := ScoreDays(dates, measured, series(dates, func(int) float64 { return 0.1 }))
	if s.Days != 30 || s.Ratio != nil || s.Correlation != nil {
		t.Errorf("score = %+v, want 30 days, withheld", s)
	}

	// Exactly 1 in is enough.
	measured[dates[0]] = 1.0
	if s := ScoreDays(dates, measured, series(dates, func(int) float64 { return 0.1 })); s.Ratio == nil || !near(*s.Ratio, 3) {
		t.Errorf("at 1 in: ratio = %v, want 3", s.Ratio)
	}
}

func TestScoreDays_GivenMissingDays_ThenTheyAreLeftOutNotCountedAsZero(t *testing.T) {
	dates := days(25)
	measured := series(dates, func(int) float64 { return 0.1 })
	forecast := series(dates, func(int) float64 { return 0.1 })
	delete(measured, dates[0])      // no reading
	delete(forecast, dates[1])      // no forecast
	measured[dates[2]] = -0.1       // a bad reading
	forecast[dates[3]] = math.NaN() // a bad forecast

	s := ScoreDays(dates, measured, forecast)
	if s.Days != 21 {
		t.Errorf("days = %d, want 21", s.Days)
	}
	if s.Ratio == nil || !near(*s.Ratio, 1) {
		t.Errorf("ratio = %v, want 1: a missing day treated as 0 would change it", s.Ratio)
	}

	// Two more missing days drop it under 20: withheld.
	delete(measured, dates[4])
	delete(measured, dates[5])
	if s := ScoreDays(dates, measured, forecast); s.Days != 19 || s.Ratio != nil {
		t.Errorf("score = %+v, want 19 days, withheld", s)
	}
}

func TestScoreDays_GivenMeasuredWaterThatDoesNotVary_ThenNullCorrelationAndARatio(t *testing.T) {
	dates := days(20)
	measured := series(dates, func(int) float64 { return 0.1 })
	forecast := series(dates, func(i int) float64 { return float64(i%3) * 0.1 })
	s := ScoreDays(dates, measured, forecast)
	if s.Correlation != nil {
		t.Errorf("correlation = %v, want nil", *s.Correlation)
	}
	if s.Ratio == nil {
		t.Error("ratio = nil, want a value")
	}
	// The same when the forecast does not vary.
	if s := ScoreDays(dates, forecast, measured); s.Correlation != nil {
		t.Errorf("flat forecast: correlation = %v, want nil", *s.Correlation)
	}
}

func TestScoreDays_GivenOppositeSeries_ThenCorrelationMinus1(t *testing.T) {
	dates := days(20)
	measured := series(dates, func(i int) float64 { return float64(i%2) * 0.2 })
	forecast := series(dates, func(i int) float64 { return float64(1-i%2) * 0.2 })
	s := ScoreDays(dates, measured, forecast)
	if s.Correlation == nil || !near(*s.Correlation, -1) {
		t.Errorf("correlation = %v, want -1", s.Correlation)
	}
}

func TestWindow_Gives60DaysEndingYesterdayOnTheStationsCalendar(t *testing.T) {
	mountain := time.FixedZone("UTC-7", -7*3600)
	// 03:00 UTC on Dec 30 is still Dec 29 at the station.
	got := Window(time.Date(2026, 12, 30, 3, 0, 0, 0, time.UTC), mountain)
	if len(got) != WindowDays || got[0] != "2026-10-30" || got[len(got)-1] != "2026-12-28" {
		t.Errorf("window = %s to %s (%d days), want 2026-10-30 to 2026-12-28 (60)", got[0], got[len(got)-1], len(got))
	}
}

type fakeStations struct {
	st  Station
	err error
}

func (f fakeStations) NearestStation(float64, float64) (Station, error) { return f.st, f.err }

type fakeMeasured struct {
	daily map[string]float64
	err   error
	calls int
}

func (f *fakeMeasured) DailyWater(Station, string, string) (map[string]float64, error) {
	f.calls++
	return f.daily, f.err
}

type fakeForecast struct {
	forecasts  []ModelForecast
	err        error
	begin, end string
}

func (f *fakeForecast) PastForecasts(_ Station, begin, end string) ([]ModelForecast, error) {
	f.begin, f.end = begin, end
	return f.forecasts, f.err
}

func fixedNow() time.Time { return time.Date(2026, 12, 30, 18, 0, 0, 0, time.UTC) }

func TestService_GivenNoStationInRange_ThenNoStationStatusAndNoError(t *testing.T) {
	measured := &fakeMeasured{}
	svc := NewService(fakeStations{err: ErrNoStation}, measured, &fakeForecast{}, fixedNow)
	got, err := svc.Scores(39, -107)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if got.Status != StatusNoStation || got.Station != nil || got.Scores == nil || len(got.Scores) != 0 {
		t.Errorf("result = %+v, want no_station with an empty list", got)
	}
	if measured.calls != 0 {
		t.Errorf("measured calls = %d, want 0", measured.calls)
	}
}

func TestService_GivenAStation_ThenScoresEachModelAndDaysAheadOverTheWindowOnce(t *testing.T) {
	dates := Window(fixedNow(), nil)
	measured := &fakeMeasured{daily: series(dates, func(i int) float64 { return float64(i%3) * 0.1 })}
	forecast := &fakeForecast{forecasts: []ModelForecast{
		{Model: "gfs_seamless", DaysAhead: 1, Daily: series(dates, func(i int) float64 { return float64(i%3) * 0.15 })},
		{Model: "gfs_seamless", DaysAhead: 2, Daily: map[string]float64{dates[0]: 1}},
	}}
	st := Station{Triplet: "713:CO:SNTL", Name: "Mesa Lakes", DistanceMiles: 2.5}
	svc := NewService(fakeStations{st: st}, measured, forecast, fixedNow)

	got, err := svc.Scores(39, -107)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if got.Status != StatusOK || got.Station == nil || got.Station.Name != "Mesa Lakes" || got.From != "2026-10-31" || got.To != "2026-12-29" {
		t.Fatalf("result = %+v", got)
	}
	if forecast.begin != got.From || forecast.end != got.To {
		t.Errorf("forecast asked for %s to %s", forecast.begin, forecast.end)
	}
	if len(got.Scores) != 2 || got.Scores[0].Days != 60 || got.Scores[0].Ratio == nil || !near(*got.Scores[0].Ratio, 1.5) {
		t.Errorf("scores[0] = %+v", got.Scores[0])
	}
	if got.Scores[1].DaysAhead != 2 || got.Scores[1].Days != 1 || got.Scores[1].Ratio != nil {
		t.Errorf("scores[1] = %+v, want 1 day, withheld", got.Scores[1])
	}

	if _, err := svc.Scores(39, -107); err != nil || measured.calls != 1 {
		t.Errorf("second call: err = %v, measured calls = %d, want 1 (cached)", err, measured.calls)
	}
}

func TestService_GivenASourceFails_ThenTheErrorIsWrapped(t *testing.T) {
	cause := errors.New("daily limit")
	svc := NewService(fakeStations{st: Station{Triplet: "1:CO:SNTL"}}, &fakeMeasured{}, &fakeForecast{err: cause}, fixedNow)
	if _, err := svc.Scores(39, -107); !errors.Is(err, cause) {
		t.Errorf("err = %v, want it to wrap the cause", err)
	}
	other := errors.New("stations down")
	svc = NewService(fakeStations{err: other}, &fakeMeasured{}, &fakeForecast{}, fixedNow)
	if _, err := svc.Scores(39, -107); !errors.Is(err, other) {
		t.Errorf("err = %v, want it to wrap the station error", err)
	}
}

func TestWithForecasts_GivenTheFirstServicesScores_ThenReusedAndItsOwnRefusalStaysItsOwn(t *testing.T) {
	dates := Window(fixedNow(), nil)
	water := series(dates, func(i int) float64 { return float64(i%3) * 0.1 })
	site := NewService(fakeStations{st: Station{Triplet: "713:CO:SNTL"}}, &fakeMeasured{daily: water},
		&fakeForecast{forecasts: []ModelForecast{{Model: "gfs_seamless", DaysAhead: 1, Daily: water}}}, fixedNow)
	refused := errors.New("the share is used up")
	other := site.WithForecasts(&fakeForecast{err: refused})

	if _, err := other.Scores(39, -107); !errors.Is(err, refused) {
		t.Fatalf("err = %v, want the refusal", err)
	}
	if _, err := site.Scores(39, -107); err != nil {
		t.Fatalf("the first service got the other's refusal: %v", err)
	}
	// Now the first service has them, and nothing needs to be asked.
	got, err := other.Scores(39, -107)
	if err != nil || len(got.Scores) != 1 || got.Scores[0].Days != 60 || got.To != "2026-12-29" {
		t.Errorf("got %+v, %v; want the first service's scores", got, err)
	}
}
