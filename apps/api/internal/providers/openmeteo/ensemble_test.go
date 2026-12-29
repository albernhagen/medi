package openmeteo

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"
)

// fakeEnsembleFetcher stands in for the Open-Meteo client's ensemble call and counts calls.
type fakeEnsembleFetcher struct {
	mu    sync.Mutex
	calls int
	err   error
}

func (f *fakeEnsembleFetcher) GetEnsembleRaw(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return fmt.Appendf(nil, `{"latitude":%v,"timezone":%q,"hourly":{"time":[]}}`, latitude, timezone), nil
}

func (f *fakeEnsembleFetcher) Calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func TestEnsembleHourly_GivenMemberKeys_WhenDecoded_ThenMembersAreFoundByKeyPattern(t *testing.T) {
	body := `{"timezone":"America/Denver","hourly":{
		"time":["2026-12-25T00:00","2026-12-25T01:00"],
		"snowfall_ncep_gefs025":[0.1,0.2],
		"snowfall_member02_ncep_gefs025":[0.5,null],
		"snowfall_member01_ncep_gefs025":[0.3,0.4],
		"snowfall_ecmwf_ifs025_ensemble":[9,9],
		"wind_speed_10m_member01_ncep_gefs025":[10,12]}}`
	var resp EnsembleAPIResponse
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Hourly.Time) != 2 {
		t.Fatalf("times = %v", resp.Hourly.Time)
	}
	gfs := resp.Members(EnsembleSnowfall, EnsembleKeyGFS)
	if len(gfs) != 3 {
		t.Fatalf("GFS snowfall members = %d, want control plus 2", len(gfs))
	}
	if *gfs[0][0] != 0.1 || *gfs[1][0] != 0.3 || *gfs[2][0] != 0.5 {
		t.Errorf("members out of place: control %v, 1 %v, 2 %v", *gfs[0][0], *gfs[1][0], *gfs[2][0])
	}
	if gfs[2][1] != nil {
		t.Errorf("a null decoded as %v, want nil", *gfs[2][1])
	}
	if got := resp.Members(EnsembleSnowfall, EnsembleKeyGEM); len(got) != 0 {
		t.Errorf("GEM has %d members, want none", len(got))
	}
	if got := resp.Members(EnsembleWindSpeed, EnsembleKeyGFS); len(got) != 1 || got[1] == nil {
		t.Errorf("GFS wind members = %v, want member 1 only", got)
	}
}

func TestGetEnsemble_WhenCalled_ThenAsksForFourVariablesFromThreeModelsInUSUnits(t *testing.T) {
	var got url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.Query()
		_, _ = w.Write([]byte(`{"timezone":"America/Denver","hourly":{"time":[]}}`))
	}))
	defer srv.Close()
	c := NewClient(discardLogger(), "medi-test")
	c.ensembleURL = srv.URL

	if _, err := c.GetEnsemble(39.12, -107.66, 3145, EnsembleForecastDays, "America/Denver"); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"hourly":             "snowfall,precipitation,wind_speed_10m,wind_gusts_10m",
		"models":             "gfs025,ecmwf_ifs025,gem_global",
		"forecast_days":      "7",
		"timezone":           "America/Denver",
		"wind_speed_unit":    "mph",
		"precipitation_unit": "inch",
	}
	for k, v := range want {
		if got.Get(k) != v {
			t.Errorf("%s = %q, want %q", k, got.Get(k), v)
		}
	}
}

func TestGetEnsemble_GivenDailyLimit429_WhenCalled_ThenReturnsUpstreamDailyLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":true,"reason":"Daily API request limit exceeded. Please try again tomorrow."}`))
	}))
	defer srv.Close()
	c := NewClient(discardLogger(), "medi-test")
	c.ensembleURL = srv.URL

	_, err := c.GetEnsemble(39.12, -107.66, 3145, 7, "America/Denver")
	if !errors.Is(err, ErrUpstreamDailyLimit) {
		t.Errorf("err = %v, want ErrUpstreamDailyLimit", err)
	}
}

func TestEnsembleRequestCost_CountsEveryMemberColumn(t *testing.T) {
	// 4 variables × 103 member columns / 10 = 41.2, and 7 days count as 14: what Open-Meteo charged.
	if got := EnsembleRequestCost(7); math.Abs(got-41.2) > 0.01 {
		t.Errorf("cost = %v, want 41.2", got)
	}
}

func TestEnsembleCache_GivenSharedCapReachedByForecasts_WhenCalled_ThenDoesNotCallTheEnsembleHost(t *testing.T) {
	forecasts, _, clock, budget := newTestCache(t, 2*forecastCost, CacheOptions{})
	ensembleHost := &fakeEnsembleFetcher{}
	ensembles := NewEnsembleCachingClient(ensembleHost, budget, CacheOptions{Now: clock.Now}, discardLogger())

	// Two forecast calls use the whole cap.
	for _, lat := range []float64{39.11, 39.21} {
		if _, err := get(forecasts, lat); err != nil {
			t.Fatal(err)
		}
	}
	_, err := ensembles.GetEnsemble(39.12, -107.66, 3145, 7, "America/Denver")
	if !errors.Is(err, ErrDailyLimit) {
		t.Fatalf("err = %v, want ErrDailyLimit", err)
	}
	if ensembleHost.Calls() != 0 {
		t.Errorf("ensemble calls = %d, want 0", ensembleHost.Calls())
	}
}

func TestEnsembleCache_WhenCalledTwiceWithinSixHours_ThenSpendsOnceFromTheSharedBudget(t *testing.T) {
	_, _, clock, budget := newTestCache(t, 8000, CacheOptions{})
	ensembleHost := &fakeEnsembleFetcher{}
	ensembles := NewEnsembleCachingClient(ensembleHost, budget, CacheOptions{Now: clock.Now}, discardLogger())

	clock.Set(time.Date(2026, 12, 24, 8, 0, 0, 0, time.UTC)) // the test stays inside one UTC and one Denver day
	for i := 0; i < 2; i++ {
		if i > 0 {
			clock.Advance(5*time.Hour + 59*time.Minute)
		}
		resp, err := ensembles.GetEnsemble(39.123, -107.66, 3145, 7, "America/Denver")
		if err != nil {
			t.Fatal(err)
		}
		if resp.FetchedAt.IsZero() {
			t.Error("FetchedAt not set")
		}
	}
	if ensembleHost.Calls() != 1 {
		t.Errorf("ensemble calls = %d, want 1", ensembleHost.Calls())
	}
	if budget.Used() != EnsembleRequestCost(7) {
		t.Errorf("weighted calls = %v, want %v", budget.Used(), EnsembleRequestCost(7))
	}
	clock.Advance(time.Minute) // now 6 hours after the call
	if _, err := ensembles.GetEnsemble(39.123, -107.66, 3145, 7, "America/Denver"); err != nil {
		t.Fatal(err)
	}
	if ensembleHost.Calls() != 2 {
		t.Errorf("ensemble calls after 6 hours = %d, want 2", ensembleHost.Calls())
	}
}
