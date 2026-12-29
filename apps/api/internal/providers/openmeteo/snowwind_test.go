package openmeteo

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"
)

// snowWindBody has the live shape of the small request (checked 2026-12-26): one column per variable and
// model, and AIFS with no gusts, all nulls with the unit "undefined".
const snowWindBody = `{"latitude":47.42,"longitude":-121.41,"timezone":"America/Los_Angeles","elevation":921,
"hourly_units":{"time":"iso8601","snowfall_gem_seamless":"inch","wind_gusts_10m_gem_seamless":"mp/h",
"snowfall_ecmwf_aifs025_single":"inch","wind_gusts_10m_ecmwf_aifs025_single":"undefined"},
"hourly":{"time":["2026-12-26T00:00","2026-12-26T01:00"],
"snowfall_gem_seamless":[0.1,0.2],"wind_gusts_10m_gem_seamless":[20.5,31.2],
"snowfall_ecmwf_aifs025_single":[0.3,0.0],"wind_gusts_10m_ecmwf_aifs025_single":[null,null]}}`

func TestGetSnowWind_GivenTheLiveShape_ThenItAsksForHourlySnowGustsWaterAndTemperatureAndDecodesTheColumns(t *testing.T) {
	var query url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.Query()
		_, _ = w.Write([]byte(snowWindBody))
	}))
	defer srv.Close()
	c := NewClient(discardLogger(), "medi-test")
	c.baseURL = srv.URL

	resp, err := c.GetSnowWind(47.42, -121.41, 921, "America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	if got := query.Get("hourly"); got != "snowfall,wind_gusts_10m,precipitation,temperature_2m" {
		t.Errorf("hourly = %q", got)
	}
	if query.Has("daily") {
		t.Errorf("daily = %q, want none: daily sums don't match the hours for every model", query.Get("daily"))
	}
	if got := query.Get("models"); got != "gem_seamless,ecmwf_ifs,gfs_seamless,ncep_nbm_conus,ecmwf_aifs025_single" {
		t.Errorf("models = %q", got)
	}
	if query.Get("forecast_days") != "2" || query.Get("elevation") != "921.000000" || query.Get("precipitation_unit") != "inch" || query.Get("wind_speed_unit") != "mph" {
		t.Errorf("query = %v", query)
	}
	h := resp.Hourly
	if len(h.Time) != 2 || *h.SnowfallGemSeamless[1] != 0.2 || *h.WindGusts10MGemSeamless[1] != 31.2 {
		t.Errorf("hourly = %+v", h)
	}
	if len(h.WindGusts10MEcmwfAifs025Single) != 2 || h.WindGusts10MEcmwfAifs025Single[0] != nil {
		t.Errorf("AIFS gusts = %v, want two nulls", h.WindGusts10MEcmwfAifs025Single)
	}
}

func TestSnowWindRequestCost_IsTwoWeightedCalls(t *testing.T) {
	if got := SnowWindRequestCost(); got != 2 {
		t.Errorf("cost = %v, want 2", got)
	}
}

type fakeSnowWind struct {
	mu    sync.Mutex
	calls int
}

func (f *fakeSnowWind) GetSnowWindRaw(latitude, longitude, elevationMeters float64, timezone string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	return fmt.Appendf(nil, `{"latitude":%v,"timezone":%q}`, latitude, timezone), nil
}

func TestSnowWindCache_GivenTwoAsksInThreeHours_ThenOneCallThatSpendsTwo(t *testing.T) {
	clock := newFakeClock(cacheStart)
	budget := NewDailyBudget(8000, clock.Now, discardLogger())
	fetcher := &fakeSnowWind{}
	c := NewSnowWindCachingClient(fetcher, budget, CacheOptions{Now: clock.Now}, discardLogger())

	if _, err := c.GetSnowWind(39.11, -107.65, 3000, "America/Denver"); err != nil {
		t.Fatal(err)
	}
	clock.Advance(2*time.Hour + 59*time.Minute)
	if _, err := c.GetSnowWind(39.111, -107.65, 3000, "America/Denver"); err != nil {
		t.Fatal(err)
	}
	if fetcher.calls != 1 || budget.Used() != 2 {
		t.Errorf("calls = %d, used = %v; want 1 and 2", fetcher.calls, budget.Used())
	}
	clock.Advance(2 * time.Minute)
	_, _ = c.GetSnowWind(39.11, -107.65, 3000, "America/Denver")
	if fetcher.calls != 2 || budget.Used() != 4 {
		t.Errorf("after the cache time: calls = %d, used = %v; want 2 and 4", fetcher.calls, budget.Used())
	}
}

func TestSnowWindCache_GivenTheDailyCapIsUsedUp_ThenADailyLimitErrorAndNoCall(t *testing.T) {
	clock := newFakeClock(cacheStart)
	budget := NewDailyBudget(0, clock.Now, discardLogger())
	fetcher := &fakeSnowWind{}
	c := NewSnowWindCachingClient(fetcher, budget, CacheOptions{Now: clock.Now}, discardLogger())

	_, err := c.GetSnowWind(39.11, -107.65, 3000, "America/Denver")
	if _, ok := err.(*DailyLimitError); !ok || fetcher.calls != 0 {
		t.Errorf("err = %v, calls = %d; want a DailyLimitError and no call", err, fetcher.calls)
	}
}

func TestCached_GivenAForecastInTheCache_ThenItIsReturnedWithoutACallOrSpending(t *testing.T) {
	c, fetcher, clock, budget := newTestCache(t, 8000, CacheOptions{})
	if got := c.Cached(39.11, -107.65, 3000, 16, "America/Denver"); got != nil {
		t.Fatalf("empty cache gave %+v", got)
	}
	first, err := get(c, 39.11)
	if err != nil {
		t.Fatal(err)
	}
	used := budget.Used()
	clock.Advance(2*time.Hour + 30*time.Minute)
	if got := c.Cached(39.111, -107.65, 3000, 16, "America/Denver"); got != first {
		t.Errorf("Cached = %v, want the first answer", got)
	}
	if got := c.Cached(39.11, -107.65, 3000, 2, "America/Denver"); got != nil {
		t.Errorf("another day count gave %+v", got)
	}
	clock.Advance(31 * time.Minute)
	if got := c.Cached(39.11, -107.65, 3000, 16, "America/Denver"); got != nil {
		t.Errorf("after the cache time: Cached = %+v, want nil", got)
	}
	if got := c.CachedStale(39.11, -107.65, 3000, 16, "America/Denver"); got != first {
		t.Errorf("CachedStale = %v, want the first answer", got)
	}
	if fetcher.Calls() != 1 || budget.Used() != used {
		t.Errorf("calls = %d, used = %v; want 1 and %v", fetcher.Calls(), budget.Used(), used)
	}
}
