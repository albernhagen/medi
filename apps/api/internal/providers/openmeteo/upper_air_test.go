package openmeteo

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"reflect"
	"strings"
	"testing"
)

// upperAirFetcher is fakeFetcher with the upper-air call too, which can fail on its own.
type upperAirFetcher struct {
	fakeFetcher
	upperAirCalls int
	upperAirErr   error
}

func (f *upperAirFetcher) GetUpperAirRaw(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) ([]byte, error) {
	f.upperAirCalls++
	if f.upperAirErr != nil {
		return nil, f.upperAirErr
	}
	return []byte(`{"hourly":{"time":["2026-12-24T08:00"],"temperature_700hPa":[7.5],"wind_speed_700hPa":[null]}}`), nil
}

func newUpperAirCache(t *testing.T, limit float64, store Store) (*CachingClient, *upperAirFetcher, *DailyBudget) {
	t.Helper()
	clock := newFakeClock(cacheStart)
	fetcher := &upperAirFetcher{}
	budget := NewDailyBudget(limit, clock.Now, discardLogger())
	return NewCachingClient(fetcher, budget, CacheOptions{Now: clock.Now, Store: store}, discardLogger()), fetcher, budget
}

func TestClient_UpperAirRequestAsksOneModelForTwelveVariablesAndCostsUnderTwo(t *testing.T) {
	q := queryOf(t, func(c *Client) { _, _ = c.GetUpperAirRaw(1, 2, 3, 14, "GMT") })
	if got := q.Get("models"); got != "gfs_global" {
		t.Errorf("models = %q, want gfs_global, the fit's model", got)
	}
	want := "temperature_925hPa,temperature_850hPa,temperature_800hPa,temperature_750hPa,temperature_700hPa,temperature_650hPa," +
		"wind_speed_925hPa,wind_speed_850hPa,wind_speed_800hPa,wind_speed_750hPa,wind_speed_700hPa,wind_speed_650hPa"
	if got := q.Get("hourly"); got != want {
		t.Errorf("hourly = %q, want %q", got, want)
	}
	if q.Has("daily") || q.Get("temperature_unit") != "fahrenheit" || q.Get("wind_speed_unit") != "mph" || q.Get("elevation") != "3.000000" {
		t.Errorf("query = %v, want no daily variables, °F, mph and the point's elevation", q)
	}
	if got := UpperAirRequestCost(14); math.Abs(got-1.2) > 1e-9 {
		t.Errorf("UpperAirRequestCost(14) = %v, want 1.2", got)
	}
	// The shared count in Firestore rounds each call up; 16 days is the most Open-Meteo gives.
	if got := math.Ceil(UpperAirRequestCost(16)); got > 2 {
		t.Errorf("16 days count %v, want at most 2", got)
	}
}

func TestUpperAirResponse_HasAColumnForEveryVariableAskedFor(t *testing.T) {
	tags := map[string]bool{}
	hourly := reflect.TypeOf(UpperAirAPIResponse{}.Hourly)
	for i := range hourly.NumField() {
		tags[hourly.Field(i).Tag.Get("json")] = true
	}
	for _, v := range upperAirHourlyVars {
		if !tags[v] {
			t.Errorf("no column for %s", v)
		}
	}
	if len(tags) != len(upperAirHourlyVars)+1 {
		t.Errorf("%d columns, want the time and %d variables", len(tags), len(upperAirHourlyVars))
	}
}

func TestGetForecast_GivenTheUpperAirCall_ThenItIsAddedCachedAndSpentFromTheSameBudget(t *testing.T) {
	c, fetcher, budget := newUpperAirCache(t, 8000, nil)
	for range 2 {
		resp, err := c.GetForecast(39.11, -107.65, 3000, 14, "America/Denver")
		if err != nil {
			t.Fatal(err)
		}
		h := resp.UpperAir
		if h == nil || *h.Hourly.Temperature700hPa[0] != 7.5 || h.Hourly.WindSpeed700hPa[0] != nil || h.FetchedAt.IsZero() {
			t.Fatalf("upper air = %+v, want the answer with its null and fetch time", h)
		}
	}
	if fetcher.Calls() != 1 || fetcher.upperAirCalls != 1 {
		t.Errorf("calls = %d forecast, %d upper air; want 1 each", fetcher.Calls(), fetcher.upperAirCalls)
	}
	if got := budget.Used(); math.Abs(got-9.2) > 1e-9 {
		t.Errorf("weighted calls = %v, want 8.0 + 1.2", got)
	}
	for name, cached := range map[string]*ForecastAPIResponse{
		"Cached":      c.Cached(39.11, -107.65, 3000, 14, "America/Denver"),
		"CachedStale": c.CachedStale(39.11, -107.65, 3000, 14, "America/Denver"),
	} {
		if cached == nil || cached.UpperAir == nil {
			t.Errorf("%s = %+v, want the forecast with its upper air", name, cached)
		}
	}
}

func TestGetForecast_GivenTheUpperAirRequestFailsOrIsRefused_ThenTheForecastIsStillReturned(t *testing.T) {
	failing, fetcher, _ := newUpperAirCache(t, 8000, nil)
	fetcher.upperAirErr = errors.New("open-meteo returned 500")
	capped, cappedFetcher, _ := newUpperAirCache(t, 8.5, nil) // room for the forecast only
	for name, c := range map[string]*CachingClient{"failed": failing, "over the cap": capped} {
		resp, err := c.GetForecast(39.11, -107.65, 3000, 14, "America/Denver")
		if err != nil || resp == nil || resp.UpperAir != nil {
			t.Errorf("%s: %+v, %v; want the forecast with no upper air", name, resp, err)
		}
	}
	if cappedFetcher.upperAirCalls != 0 {
		t.Errorf("%d upper-air calls past the cap, want none", cappedFetcher.upperAirCalls)
	}
}

func TestLogUpperAirWithoutValues_NamesTheVariablesWithNone(t *testing.T) {
	h := &recordingHandler{}
	all := map[string][]any{}
	for _, v := range upperAirHourlyVars {
		all[v] = []any{nil, 1}
	}
	warnings := func() int {
		body, err := json.Marshal(map[string]any{"hourly": all})
		if err != nil {
			t.Fatal(err)
		}
		logUpperAirWithoutValues(slog.New(h), body, 1, 2)
		return len(h.atLevel(slog.LevelWarn))
	}
	if n := warnings(); n != 0 {
		t.Fatalf("%d warnings for a whole answer, want none", n)
	}
	delete(all, "temperature_850hPa")
	all["wind_speed_700hPa"] = []any{nil, nil}
	if n := warnings(); n != 1 {
		t.Fatalf("%d warnings, want 1", n)
	}
	if got := attr(h.atLevel(slog.LevelWarn)[0], "variables"); got != "temperature_850hPa,wind_speed_700hPa" {
		t.Errorf("warning names %q", got)
	}
}

// mapStore is a Store in memory.
type mapStore map[string]StoredAnswer

func (s mapStore) Get(_ context.Context, key string) (*StoredAnswer, error) {
	if a, ok := s[key]; ok {
		return &a, nil
	}
	return nil, nil
}

func (s mapStore) Put(_ context.Context, key string, a StoredAnswer) error {
	s[key] = a
	return nil
}

func TestUpperAirStoreKey_IsTheKeyTheCacheSavesUnder(t *testing.T) {
	store := mapStore{}
	c, _, _ := newUpperAirCache(t, 8000, store)
	if _, err := c.GetForecast(39.114, -107.652, 3000.4, 14, "America/Denver"); err != nil {
		t.Fatal(err)
	}
	forecast := &ForecastAPIResponse{Elevation: 3000, Timezone: "America/Denver"}
	forecast.Hourly.Time = make([]string, 14*24)
	key := UpperAirStoreKey(RoundPoint(39.114, -107.652), forecast)
	saved, ok := store[key]
	if !ok {
		t.Fatalf("nothing saved under %q", key)
	}
	if strings.HasPrefix(key, RoundPoint(39.114, -107.652).ForecastKeyPrefix()) {
		t.Error("the upper air's key reads as a forecast's")
	}
	resp, err := DecodeUpperAir(saved)
	if err != nil || !resp.FetchedAt.Equal(cacheStart) || *resp.Hourly.Temperature700hPa[0] != 7.5 {
		t.Errorf("decoded = %+v, %v", resp, err)
	}
	var syntax *json.SyntaxError
	if _, err := DecodeUpperAir(StoredAnswer{Body: []byte("{")}); !errors.As(err, &syntax) {
		t.Errorf("a broken answer gave %v, want an error", err)
	}
}
