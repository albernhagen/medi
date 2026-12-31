package openmeteo

import (
	"errors"
	"math"
	"testing"
)

const upperAirBody = `{"hourly":{"time":["2026-12-24T08:00"],"temperature_700hPa":[12.5],"wind_speed_700hPa":[40]}}`

// upperAirFetcher is fakeFetcher with the upper-air call too, which can fail on its own.
type upperAirFetcher struct {
	fakeFetcher
	upperAirCalls int
	upperAirErr   error
}

func (f *upperAirFetcher) GetUpperAirRaw(_, _, _ float64, _ int, _ string) ([]byte, error) {
	f.upperAirCalls++
	return []byte(upperAirBody), f.upperAirErr
}

func newUpperAirCache(cap float64, store Store) (*CachingClient, *upperAirFetcher, *DailyBudget) {
	clock := newFakeClock(cacheStart)
	fetcher := &upperAirFetcher{}
	budget := NewDailyBudget(cap, clock.Now, discardLogger())
	return NewCachingClient(fetcher, budget, CacheOptions{Now: clock.Now, Store: store}, discardLogger()), fetcher, budget
}

func TestClient_UpperAirRequestAsksOneModelForFiveLevelsAndCostsOne(t *testing.T) {
	q := queryOf(t, func(c *Client) { _, _ = c.GetUpperAirRaw(1, 2, 3, 14, "GMT") })
	if got := q.Get("models"); got != "gfs_global" {
		t.Errorf("models = %q, want the model the snow ratio was fitted with", got)
	}
	wantHourly := "temperature_850hPa,wind_speed_850hPa,temperature_800hPa,wind_speed_800hPa,temperature_750hPa,wind_speed_750hPa,temperature_700hPa,wind_speed_700hPa,temperature_650hPa,wind_speed_650hPa"
	if got := q.Get("hourly"); got != wantHourly {
		t.Errorf("hourly = %q, want %q", got, wantHourly)
	}
	if q.Get("temperature_unit") != "fahrenheit" || q.Get("wind_speed_unit") != "mph" {
		t.Errorf("units = %q, %q; want fahrenheit and mph", q.Get("temperature_unit"), q.Get("wind_speed_unit"))
	}
	if got := UpperAirRequestCost(14); got != 1 {
		t.Errorf("UpperAirRequestCost(14) = %v, want 1", got)
	}
	if got := UpperAirRequestCost(16); got > 2 {
		t.Errorf("UpperAirRequestCost(16) = %v, want at most 2 for Open-Meteo's longest forecast", got)
	}
}

func TestGetForecast_GivenTheUpperAirRequest_ThenItSpendsOneMoreFromTheSharedBudgetAndIsReused(t *testing.T) {
	c, fetcher, budget := newUpperAirCache(8000, nil)
	resp, err := c.GetForecast(39.11, -107.65, 3000, 14, "America/Denver")
	if err != nil {
		t.Fatal(err)
	}
	if resp.UpperAir == nil {
		t.Fatal("no upper air on the forecast")
	}
	temperature, wind := resp.UpperAir.Level(700)
	if len(temperature) != 1 || *temperature[0] != 12.5 || len(wind) != 1 || *wind[0] != 40 {
		t.Errorf("700 hPa = %v, %v; want 12.5 and 40", temperature, wind)
	}
	if got := budget.Used(); math.Abs(got-9) > 1e-9 {
		t.Errorf("weighted calls = %v, want 8 + 1", got)
	}
	if _, err := c.GetForecast(39.11, -107.65, 3000, 14, "America/Denver"); err != nil || fetcher.upperAirCalls != 1 {
		t.Errorf("err = %v, upper-air calls = %d; want the first answer reused", err, fetcher.upperAirCalls)
	}
	// The glance and the digest read the forecast this way: their snow must be the page's.
	for name, cached := range map[string]*ForecastAPIResponse{
		"Cached":      c.Cached(39.11, -107.65, 3000, 14, "America/Denver"),
		"CachedStale": c.CachedStale(39.11, -107.65, 3000, 14, "America/Denver"),
	} {
		if cached == nil || cached.UpperAir != resp.UpperAir {
			t.Errorf("%s = %+v, want the forecast with its upper air", name, cached)
		}
	}
}

func TestGetForecast_GivenTheUpperAirRequestFailsOrIsOverTheCap_ThenTheForecastIsStillReturned(t *testing.T) {
	failing, fetcher, _ := newUpperAirCache(8000, nil)
	fetcher.upperAirErr = errors.New("open-meteo returned 500")
	capped, cappedFetcher, _ := newUpperAirCache(8.5, nil) // room for the forecast's 8 only
	for name, c := range map[string]*CachingClient{"fails": failing, "over the cap": capped} {
		resp, err := c.GetForecast(39.11, -107.65, 3000, 14, "America/Denver")
		if err != nil || resp == nil || resp.UpperAir != nil {
			t.Errorf("%s: answer = %+v, err = %v; want the forecast with no upper air", name, resp, err)
		}
	}
	if cappedFetcher.upperAirCalls != 0 {
		t.Error("the upper-air call was made past the daily cap")
	}
}

func TestUpperAirKey_IsTheKeyTheCacheSavedTheAnswerUnder(t *testing.T) {
	store := newMemoryStore()
	c, _, _ := newUpperAirCache(8000, store)
	if _, err := c.GetForecast(37.8986, -107.7123, 3399.6, 14, "America/Denver"); err != nil {
		t.Fatal(err)
	}
	// Open-Meteo echoes the elevation and time zone asked for, and sends 24 hours a day.
	forecast := &ForecastAPIResponse{Elevation: 3400, Timezone: "America/Denver"}
	forecast.Hourly.Time = make([]string, 14*24)
	saved, err := store.Get(t.Context(), RoundPoint(37.8986, -107.7123).UpperAirKey(forecast))
	if err != nil || saved == nil {
		t.Fatalf("saved = %v, err = %v; want the upper air saved beside the forecast", saved, err)
	}
	resp, err := DecodeUpperAir(*saved)
	if err != nil || !resp.FetchedAt.Equal(cacheStart) {
		t.Fatalf("upper air = %+v, err = %v", resp, err)
	}
	if temperature, _ := resp.Level(700); len(temperature) != 1 {
		t.Errorf("700 hPa temperature = %v, want one hour", temperature)
	}
	if _, err := DecodeUpperAir(StoredAnswer{Body: []byte("not json")}); err == nil {
		t.Error("a bad body decoded")
	}
}
