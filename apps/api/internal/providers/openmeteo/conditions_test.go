package openmeteo

import (
	"errors"
	"math"
	"testing"
)

// conditionsFetcher is fakeFetcher with the conditions call too, which can fail on its own.
type conditionsFetcher struct {
	fakeFetcher
	conditionsCalls int
	conditionsErr   error
}

func (f *conditionsFetcher) GetConditionsRaw(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) ([]byte, error) {
	f.conditionsCalls++
	if f.conditionsErr != nil {
		return nil, f.conditionsErr
	}
	return []byte(`{"timezone":"America/Denver","hourly":{"time":["2026-12-24T08:00"],"apparent_temperature":[12.5]},"daily":{"time":["2026-12-24"],"sunrise":["2026-12-24T07:20"]}}`), nil
}

func newConditionsCache(t *testing.T) (*CachingClient, *conditionsFetcher, *DailyBudget) {
	t.Helper()
	clock := newFakeClock(cacheStart)
	fetcher := &conditionsFetcher{}
	budget := NewDailyBudget(8000, clock.Now, discardLogger())
	return NewCachingClient(fetcher, budget, CacheOptions{Now: clock.Now}, discardLogger()), fetcher, budget
}

func TestGetForecast_GivenBothRequests_ThenItSpendsEightPlusOnePointOneAndAddsTheConditions(t *testing.T) {
	c, fetcher, budget := newConditionsCache(t)

	resp, err := c.GetForecast(39.11, -107.65, 3000, 14, "America/Denver")
	if err != nil {
		t.Fatal(err)
	}
	if resp.Conditions == nil || *resp.Conditions.Hourly.ApparentTemperature[0] != 12.5 {
		t.Fatalf("conditions = %+v, want the conditions answer", resp.Conditions)
	}
	if got := budget.Used(); math.Abs(got-9.1) > 1e-9 {
		t.Errorf("weighted calls = %v, want 8.0 + 1.1", got)
	}

	// A second call is served from both caches.
	if _, err := c.GetForecast(39.11, -107.65, 3000, 14, "America/Denver"); err != nil {
		t.Fatal(err)
	}
	if fetcher.Calls() != 1 || fetcher.conditionsCalls != 1 {
		t.Errorf("calls = %d forecast, %d conditions; want 1 each", fetcher.Calls(), fetcher.conditionsCalls)
	}
	// The cached forecast is never changed: each answer is a copy.
	if cached := c.Cached(39.11, -107.65, 3000, 14, "America/Denver"); cached == nil || cached.Conditions != nil {
		t.Error("the cached forecast holds the conditions, want them only on the copy")
	}
}

func TestGetForecast_GivenTheConditionsRequestFails_ThenTheForecastIsStillReturned(t *testing.T) {
	c, fetcher, _ := newConditionsCache(t)
	fetcher.conditionsErr = errors.New("open-meteo returned 500")

	resp, err := c.GetForecast(39.11, -107.65, 3000, 14, "America/Denver")
	if err != nil {
		t.Fatalf("GetForecast: %v, want the forecast without conditions", err)
	}
	if resp == nil || resp.Conditions != nil {
		t.Errorf("answer = %+v, want the forecast with no conditions", resp)
	}
}

func TestGetForecast_GivenTheForecastRequestFails_ThenTheConditionsAreNotFetched(t *testing.T) {
	c, fetcher, _ := newConditionsCache(t)
	fetcher.SetErr(errors.New("open-meteo returned 500"))

	if _, err := c.GetForecast(39.11, -107.65, 3000, 14, "America/Denver"); err == nil {
		t.Fatal("GetForecast returned no error")
	}
	if fetcher.conditionsCalls != 0 {
		t.Errorf("conditions calls = %d, want none without a forecast", fetcher.conditionsCalls)
	}
}
