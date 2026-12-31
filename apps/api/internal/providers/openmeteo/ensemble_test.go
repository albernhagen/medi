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
	mu       sync.Mutex
	calls    int
	requests []string
	err      error
}

func (f *fakeEnsembleFetcher) GetEnsembleRaw(request EnsembleRequest, latitude, longitude, elevationMeters float64, forecastDays int, timezone string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.requests = append(f.requests, request.Name)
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
		"snowfall_ncep_gefs_seamless":[0.1,0.2],
		"snowfall_member02_ncep_gefs_seamless":[0.5,null],
		"snowfall_member01_ncep_gefs_seamless":[0.3,0.4],
		"snowfall_ecmwf_ifs025_ensemble":[9,9],
		"snowfall_member01_ecmwf_aifs025_ensemble":[7,7],
		"wind_gusts_10m_member01_ncep_gefs_seamless":[10,12]}}`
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
	if got := resp.Members(EnsembleWindGusts, EnsembleKeyGFS); len(got) != 1 || got[1] == nil {
		t.Errorf("GFS gust members = %v, want member 1 only", got)
	}
	// The ECMWF and ECMWF AI keys differ by one letter: neither picks up the other's columns.
	if got := resp.Members(EnsembleSnowfall, EnsembleKeyECMWF); len(got) != 1 || *got[0][0] != 9 {
		t.Errorf("ECMWF snowfall members = %v, want the control only", got)
	}
	if got := resp.Members(EnsembleSnowfall, EnsembleKeyECMWFAI); len(got) != 1 || *got[1][0] != 7 {
		t.Errorf("ECMWF AI snowfall members = %v, want member 1 only", got)
	}
}

func TestGetEnsemble_WhenCalled_ThenEachRequestAsksForItsOwnVariablesAndModelsFor14DaysInUSUnits(t *testing.T) {
	cases := []struct {
		request        EnsembleRequest
		hourly, models string
	}{
		{EnsembleWithGusts, "snowfall,precipitation,temperature_2m,wind_gusts_10m", "gfs_seamless,ecmwf_ifs025"},
		{EnsembleWithoutGusts, "snowfall,precipitation,temperature_2m", "gem_global,ecmwf_aifs025,ncep_aigefs025"},
	}
	for _, tc := range cases {
		var got url.Values
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got = r.URL.Query()
			_, _ = w.Write([]byte(`{"timezone":"America/Denver","hourly":{"time":[]}}`))
		}))
		c := NewClient(discardLogger(), "medi-test")
		c.ensembleURL = srv.URL

		if _, err := c.GetEnsemble(tc.request, 39.12, -107.66, 3145, EnsembleForecastDays, "America/Denver"); err != nil {
			t.Fatal(err)
		}
		srv.Close()
		want := map[string]string{
			"hourly":             tc.hourly,
			"models":             tc.models,
			"forecast_days":      "14",
			"timezone":           "America/Denver",
			"wind_speed_unit":    "mph",
			"precipitation_unit": "inch",
			"temperature_unit":   "fahrenheit",
		}
		for k, v := range want {
			if got.Get(k) != v {
				t.Errorf("%s: %s = %q, want %q", tc.request.Name, k, got.Get(k), v)
			}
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

	_, err := c.GetEnsemble(EnsembleWithGusts, 39.12, -107.66, 3145, 14, "America/Denver")
	if !errors.Is(err, ErrUpstreamDailyLimit) {
		t.Errorf("err = %v, want ErrUpstreamDailyLimit", err)
	}
}

func TestEnsembleRequestCost_CountsEveryMemberColumnAnd14DaysAsOne(t *testing.T) {
	// 4 variables × 82 member columns / 10 = 32.8, and 3 × 103 / 10 = 30.9. 14 days count as 1.
	if got := EnsembleWithGusts.Cost(14); math.Abs(got-32.8) > 1e-9 {
		t.Errorf("with gusts cost = %v, want 32.8", got)
	}
	if got := EnsembleWithoutGusts.Cost(14); math.Abs(got-30.9) > 1e-9 {
		t.Errorf("without gusts cost = %v, want 30.9", got)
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
	_, err := ensembles.GetEnsemble(EnsembleWithGusts, 39.12, -107.66, 3145, 14, "America/Denver")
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
		resp, err := ensembles.GetEnsemble(EnsembleWithGusts, 39.123, -107.66, 3145, 14, "America/Denver")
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
	if budget.Used() != EnsembleWithGusts.Cost(14) {
		t.Errorf("weighted calls = %v, want %v", budget.Used(), EnsembleWithGusts.Cost(14))
	}
	clock.Advance(time.Minute) // now 6 hours after the call
	if _, err := ensembles.GetEnsemble(EnsembleWithGusts, 39.123, -107.66, 3145, 14, "America/Denver"); err != nil {
		t.Fatal(err)
	}
	if ensembleHost.Calls() != 2 {
		t.Errorf("ensemble calls after 6 hours = %d, want 2", ensembleHost.Calls())
	}
}

func TestEnsembleCache_GivenBothRequests_ThenEachHasItsOwnEntryAndCountsItsOwnCost(t *testing.T) {
	_, _, clock, budget := newTestCache(t, 8000, CacheOptions{})
	ensembleHost := &fakeEnsembleFetcher{}
	ensembles := NewEnsembleCachingClient(ensembleHost, budget, CacheOptions{Now: clock.Now}, discardLogger())

	clock.Set(time.Date(2026, 12, 24, 8, 0, 0, 0, time.UTC))
	for range 2 {
		for _, request := range EnsembleRequests {
			if _, err := ensembles.GetEnsemble(request, 39.12, -107.66, 3145, 14, "America/Denver"); err != nil {
				t.Fatal(err)
			}
		}
	}
	if fmt.Sprint(ensembleHost.requests) != "[with-gusts without-gusts]" {
		t.Errorf("requests = %v, want each once", ensembleHost.requests)
	}
	if got := budget.Used(); math.Abs(got-63.7) > 1e-9 {
		t.Errorf("weighted calls = %v, want 32.8 + 30.9 = 63.7", got)
	}
}
