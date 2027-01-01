package openmeteo

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

// fakeFetcher stands in for the Open-Meteo client. It counts calls and returns err when set.
type fakeFetcher struct {
	mu      sync.Mutex
	calls   int
	err     error
	release chan struct{} // when set, each call waits on it, so tests can hold calls open
	lastLat float64
}

func (f *fakeFetcher) GetForecastRaw(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) ([]byte, error) {
	f.mu.Lock()
	f.calls++
	f.lastLat = latitude
	err := f.err
	release := f.release
	f.mu.Unlock()
	if release != nil {
		<-release
	}
	if err != nil {
		return nil, err
	}
	return fmt.Appendf(nil, `{"latitude":%v,"timezone":%q}`, latitude, timezone), nil
}

func (f *fakeFetcher) Calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func (f *fakeFetcher) SetErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

var cacheStart = time.Date(2026, 12, 24, 15, 0, 0, 0, time.UTC)

func newTestCache(t *testing.T, cap float64, opts CacheOptions) (*CachingClient, *fakeFetcher, *fakeClock, *DailyBudget) {
	t.Helper()
	clock := newFakeClock(cacheStart)
	fetcher := &fakeFetcher{}
	budget := NewDailyBudget(cap, clock.Now, discardLogger())
	opts.Now = clock.Now
	return NewCachingClient(fetcher, budget, opts, discardLogger()), fetcher, clock, budget
}

func get(c *CachingClient, lat float64) (*ForecastAPIResponse, error) {
	return c.GetForecast(lat, -107.65, 3000, 16, "America/Denver")
}

// forecastCost is what one cached 16-day forecast spends: 25 variables x 5 models / 10 x 16/14.
var forecastCost = ForecastRequestCost(16)

func TestCacheReusesAForecastForThreeHoursByDefault(t *testing.T) {
	c, fetcher, clock, budget := newTestCache(t, 8000, CacheOptions{})

	first, err := get(c, 39.11)
	if err != nil {
		t.Fatal(err)
	}
	clock.Advance(2*time.Hour + 59*time.Minute)
	second, err := get(c, 39.111) // rounds to the same point
	if err != nil {
		t.Fatal(err)
	}
	if fetcher.Calls() != 1 {
		t.Errorf("Open-Meteo calls = %d, want 1", fetcher.Calls())
	}
	if second != first || !second.FetchedAt.Equal(cacheStart) {
		t.Errorf("second answer fetched at %v, want the first, fetched at %v", second.FetchedAt, cacheStart)
	}
	if budget.Used() != forecastCost {
		t.Errorf("weighted calls = %v, want %v: a cache hit costs nothing", budget.Used(), forecastCost)
	}

	clock.Advance(time.Minute)
	if _, err := get(c, 39.11); err != nil {
		t.Fatal(err)
	}
	if fetcher.Calls() != 2 {
		t.Errorf("Open-Meteo calls after 3 hours = %d, want 2", fetcher.Calls())
	}
}

func TestCacheKeysOnPointDaysAndTimezone(t *testing.T) {
	c, fetcher, _, _ := newTestCache(t, 8000, CacheOptions{})
	calls := []func() (*ForecastAPIResponse, error){
		func() (*ForecastAPIResponse, error) { return c.GetForecast(39.11, -107.65, 3000, 16, "America/Denver") },
		func() (*ForecastAPIResponse, error) { return c.GetForecast(39.12, -107.65, 3000, 16, "America/Denver") },
		func() (*ForecastAPIResponse, error) { return c.GetForecast(39.11, -107.66, 3000, 16, "America/Denver") },
		func() (*ForecastAPIResponse, error) { return c.GetForecast(39.11, -107.65, 3001, 16, "America/Denver") },
		func() (*ForecastAPIResponse, error) { return c.GetForecast(39.11, -107.65, 3000, 7, "America/Denver") },
		func() (*ForecastAPIResponse, error) { return c.GetForecast(39.11, -107.65, 3000, 16, "GMT") },
	}
	for i, call := range calls {
		if _, err := call(); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	if fetcher.Calls() != len(calls) {
		t.Errorf("Open-Meteo calls = %d, want %d: each request differs in one key part", fetcher.Calls(), len(calls))
	}
}

func TestCacheSendsTheRoundedPoint(t *testing.T) {
	c, fetcher, _, _ := newTestCache(t, 8000, CacheOptions{})
	if _, err := get(c, 39.1149); err != nil {
		t.Fatal(err)
	}
	if fetcher.lastLat != 39.11 {
		t.Errorf("latitude sent = %v, want 39.11", fetcher.lastLat)
	}
}

func TestCacheMakesOneCallForRequestsThatArriveTogether(t *testing.T) {
	c, fetcher, _, _ := newTestCache(t, 8000, CacheOptions{})
	fetcher.release = make(chan struct{})

	const n = 10
	var wg sync.WaitGroup
	results := make([]*ForecastAPIResponse, n)
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i], errs[i] = get(c, 39.11)
		}(i)
	}
	// Wait until the first call is in flight, then let it finish.
	for fetcher.Calls() == 0 {
		time.Sleep(time.Millisecond)
	}
	// Give the others a moment to reach the in-flight call. The test holds either way: one that arrives
	// after the call finishes finds the answer in the cache.
	time.Sleep(20 * time.Millisecond)
	close(fetcher.release)
	wg.Wait()

	if fetcher.Calls() != 1 {
		t.Errorf("Open-Meteo calls = %d, want 1", fetcher.Calls())
	}
	for i := 0; i < n; i++ {
		if errs[i] != nil || results[i] != results[0] {
			t.Errorf("request %d: err %v, shared answer %v", i, errs[i], results[i] == results[0])
		}
	}
}

func TestCacheDoesNotCallPastTheDailyCap(t *testing.T) {
	// The cap allows two forecasts and not a third.
	c, fetcher, _, budget := newTestCache(t, 2.5*forecastCost, CacheOptions{})
	for _, lat := range []float64{39.11, 39.21} {
		if _, err := get(c, lat); err != nil {
			t.Fatal(err)
		}
	}
	_, err := get(c, 39.31)
	var limitErr *DailyLimitError
	if !errors.As(err, &limitErr) {
		t.Fatalf("err = %v, want a *DailyLimitError", err)
	}
	if fetcher.Calls() != 2 {
		t.Errorf("Open-Meteo calls = %d, want 2", fetcher.Calls())
	}
	if budget.Used() != 2*forecastCost {
		t.Errorf("weighted calls = %v, want %v", budget.Used(), 2*forecastCost)
	}
}

func TestCacheServesAnAnswerUnderTwelveHoursOldWhenCapped(t *testing.T) {
	c, fetcher, clock, _ := newTestCache(t, forecastCost, CacheOptions{})
	start := time.Date(2026, 12, 24, 6, 0, 0, 0, time.UTC) // the test stays inside one UTC day
	clock.Set(start)
	if _, err := get(c, 39.11); err != nil {
		t.Fatal(err)
	}

	clock.Advance(11*time.Hour + 59*time.Minute)
	resp, err := get(c, 39.11)
	if err != nil {
		t.Fatalf("err = %v, want the older answer", err)
	}
	if !resp.FetchedAt.Equal(start) {
		t.Errorf("FetchedAt = %v, want %v", resp.FetchedAt, start)
	}
	if fetcher.Calls() != 1 {
		t.Errorf("Open-Meteo calls = %d, want 1", fetcher.Calls())
	}

	clock.Advance(time.Minute) // now 12 hours old
	if _, err := get(c, 39.11); !errors.Is(err, ErrDailyLimit) {
		t.Errorf("err = %v, want ErrDailyLimit once the answer is 12 hours old", err)
	}
}

func TestCacheDailyLimitErrorIsDistinctFromAFailure(t *testing.T) {
	c, fetcher, _, _ := newTestCache(t, 8000, CacheOptions{})
	fetcher.SetErr(fmt.Errorf("fetch returned status 500: oops"))
	_, err := get(c, 39.11)
	if err == nil || errors.Is(err, ErrDailyLimit) {
		t.Errorf("err = %v, want a plain failure that is not ErrDailyLimit", err)
	}
}

func TestCacheStopsCallingAfterADailyLimit429(t *testing.T) {
	c, fetcher, clock, _ := newTestCache(t, 8000, CacheOptions{})
	fetcher.SetErr(fmt.Errorf("%w: body", ErrUpstreamDailyLimit))

	_, err := get(c, 39.11)
	var limitErr *DailyLimitError
	if !errors.As(err, &limitErr) || !limitErr.Refused {
		t.Fatalf("err = %v, want a *DailyLimitError with Refused set", err)
	}

	fetcher.SetErr(nil)
	clock.Set(time.Date(2026, 12, 24, 23, 59, 0, 0, time.UTC))
	if _, err := get(c, 39.21); !errors.Is(err, ErrDailyLimit) {
		t.Errorf("err = %v, want ErrDailyLimit until midnight UTC", err)
	}
	if fetcher.Calls() != 1 {
		t.Errorf("Open-Meteo calls = %d, want 1: none after the 429", fetcher.Calls())
	}

	clock.Set(time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC))
	if _, err := get(c, 39.21); err != nil {
		t.Errorf("after midnight UTC: %v", err)
	}
	if fetcher.Calls() != 2 {
		t.Errorf("Open-Meteo calls = %d, want 2 after the reset", fetcher.Calls())
	}
}

func TestCacheServesAnOlderAnswerAfterA429(t *testing.T) {
	c, fetcher, clock, _ := newTestCache(t, 8000, CacheOptions{})
	if _, err := get(c, 39.11); err != nil {
		t.Fatal(err)
	}
	clock.Advance(4 * time.Hour)
	fetcher.SetErr(fmt.Errorf("%w: body", ErrUpstreamDailyLimit))
	resp, err := get(c, 39.11)
	if err != nil || !resp.FetchedAt.Equal(cacheStart) {
		t.Errorf("got %v, %v; want the answer fetched at %v", resp, err, cacheStart)
	}
}

func TestCacheBoundsTheNumberOfPoints(t *testing.T) {
	c, fetcher, _, _ := newTestCache(t, 8000, CacheOptions{MaxEntries: 2})
	for _, lat := range []float64{39.11, 39.21, 39.31} {
		if _, err := get(c, lat); err != nil {
			t.Fatal(err)
		}
	}
	if len(c.entries) != 2 || c.order.Len() != 2 {
		t.Errorf("cached points = %d, want 2", len(c.entries))
	}
	if _, err := get(c, 39.31); err != nil { // newest is kept
		t.Fatal(err)
	}
	if fetcher.Calls() != 3 {
		t.Errorf("Open-Meteo calls = %d, want 3: the newest point is still cached", fetcher.Calls())
	}
	if _, err := get(c, 39.11); err != nil { // oldest was dropped
		t.Fatal(err)
	}
	if fetcher.Calls() != 4 {
		t.Errorf("Open-Meteo calls = %d, want 4: the oldest point was dropped", fetcher.Calls())
	}
}

func TestCacheUsesTheConfiguredTTL(t *testing.T) {
	c, fetcher, clock, _ := newTestCache(t, 8000, CacheOptions{TTL: 10 * time.Minute})
	if _, err := get(c, 39.11); err != nil {
		t.Fatal(err)
	}
	clock.Advance(10 * time.Minute)
	if _, err := get(c, 39.11); err != nil {
		t.Fatal(err)
	}
	if fetcher.Calls() != 2 {
		t.Errorf("Open-Meteo calls = %d, want 2 after the 10-minute cache time", fetcher.Calls())
	}
}

// Claude's client (SpendingFrom) shares the page's answers and has its own budget.
func TestSpendingFrom_GivenOneClientsAnswer_ThenTheOtherReusesItAndEachPaysForItsOwnCalls(t *testing.T) {
	page, fetcher, _, budget := newTestCache(t, 8000, CacheOptions{})
	share := budget.Share(2*forecastCost, "mcp")
	claude := page.SpendingFrom(share)
	if _, err := get(page, 39.11); err != nil {
		t.Fatal(err)
	}
	if _, err := get(claude, 39.11); err != nil || fetcher.Calls() != 1 || share.Used() != 0 {
		t.Errorf("the page's answer: err %v, %d calls, %v spent; want it reused at no cost", err, fetcher.Calls(), share.Used())
	}
	if _, err := get(claude, 39.21); err != nil || share.Used() != forecastCost {
		t.Errorf("a new point: err %v, share used %v, want %v", err, share.Used(), forecastCost)
	}
	if _, err := get(page, 39.21); err != nil || fetcher.Calls() != 2 || budget.Used() != 2*forecastCost {
		t.Errorf("the page then: err %v, %d calls, %v spent; want Claude's answer reused", err, fetcher.Calls(), budget.Used())
	}
	if page.Budget() != budget || claude.Budget() != share {
		t.Error("a client has the other's budget")
	}
}

// blockingTotal is a slow daily count that then refuses.
type blockingTotal struct{ asked, release chan struct{} }

func (b *blockingTotal) Spend(context.Context, string, float64, float64) error {
	close(b.asked)
	<-b.release
	return ErrDailyLimit
}

func TestSpendingFrom_GivenThePageWaitsForACallTheShareRefuses_ThenThePageMakesItsOwn(t *testing.T) {
	page, fetcher, _, budget := newTestCache(t, 8000, CacheOptions{})
	total := &blockingTotal{asked: make(chan struct{}), release: make(chan struct{})}
	claude := page.SpendingFrom(budget.Share(1000, "mcp").WithSharedTotal(total))

	var wg sync.WaitGroup
	var claudeErr, pageErr error
	wg.Go(func() { _, claudeErr = get(claude, 39.11) })
	<-total.asked
	wg.Go(func() { _, pageErr = get(page, 39.11) })
	// Give the page a moment to reach the load under way. The test holds either way.
	time.Sleep(20 * time.Millisecond)
	close(total.release)
	wg.Wait()
	if !errors.Is(claudeErr, ErrDailyLimit) {
		t.Errorf("Claude's err = %v, want the daily limit", claudeErr)
	}
	if pageErr != nil || fetcher.Calls() != 1 || budget.Used() != forecastCost {
		t.Errorf("the page: err %v, %d calls, %v spent; want its own call", pageErr, fetcher.Calls(), budget.Used())
	}
}
