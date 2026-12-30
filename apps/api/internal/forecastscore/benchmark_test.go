package forecastscore

import (
	"errors"
	"testing"
)

type scorerFunc func(lat, lon float64) (Result, error)

func (f scorerFunc) Scores(lat, lon float64) (Result, error) { return f(lat, lon) }

func TestBenchmark_ScoresEverySiteInOrderAndKeepsEachSitesError(t *testing.T) {
	sites := []BenchmarkSite{
		{ID: "a", Name: "A", Latitude: 1, Longitude: 2},
		{ID: "b", Name: "B", Latitude: 3, Longitude: 4},
		{ID: "c", Name: "C", Latitude: 5, Longitude: 6},
	}
	cause := errors.New("down")
	var asked []float64
	got := Benchmark(scorerFunc(func(lat, lon float64) (Result, error) {
		asked = append(asked, lat, lon)
		if lat == 3 {
			return Result{}, cause
		}
		return Result{Status: StatusOK}, nil
	}), sites)

	if len(asked) != 6 || asked[0] != 1 || asked[1] != 2 || asked[4] != 5 || asked[5] != 6 {
		t.Errorf("asked %v, want each site's point in order", asked)
	}
	if len(got) != 3 || got[0].Site.ID != "a" || got[1].Site.ID != "b" || got[2].Site.ID != "c" {
		t.Fatalf("got %+v", got)
	}
	if got[0].Err != nil || got[2].Err != nil || !errors.Is(got[1].Err, cause) {
		t.Errorf("errors = %v, %v, %v; want only b's", got[0].Err, got[1].Err, got[2].Err)
	}
	if got[2].Result.Status != StatusOK {
		t.Errorf("c = %+v, want scored after b failed", got[2].Result)
	}
}

// A benchmark site goes through the same Service as a saved area: a day with no measurement is left out of
// every total, not counted as 0, and a site with no measured days has no scored days.
func TestService_GivenABenchmarkSiteWithMissingMeasurements_ThenThoseDaysAreLeftOut(t *testing.T) {
	window := Window(fixedNow(), nil)
	measured := map[string]float64{}
	forecast := map[string]float64{}
	for i, d := range window {
		forecast[d] = 0.5
		// Every third day has no measurement.
		if i%3 != 0 {
			measured[d] = 0.4
		}
	}
	svc := NewService(fakeStations{st: Station{Triplet: "BC:2A99P"}}, &fakeMeasured{daily: measured},
		&fakeForecast{forecasts: []ModelForecast{{Model: "gfs_seamless", DaysAhead: 1, Daily: forecast}}}, fixedNow)

	got := Benchmark(svc, BenchmarkSites)
	if len(got) != len(BenchmarkSites) || got[0].Err != nil {
		t.Fatalf("got %+v", got)
	}
	s := got[0].Result.Scores[0]
	if s.Days != 40 || !near(s.MeasuredInches, 16) || !near(s.ForecastInches, 20) {
		t.Errorf("score = %+v, want 40 days, 16 in measured and 20 in forecast", s.Score)
	}
	if !got[0].Result.Scored() {
		t.Error("Scored() = false, want true")
	}
}

func TestResult_Scored_GivenNoCountedDays_ThenFalse(t *testing.T) {
	if (Result{Status: StatusOK, Scores: []ModelScore{{Model: "gfs_seamless"}, {Model: "ecmwf_ifs"}}}).Scored() {
		t.Error("no counted days: want false")
	}
	if (Result{Status: StatusNoStation}).Scored() {
		t.Error("no station: want false")
	}
}
