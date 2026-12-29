package openmeteo

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// memoryStore is a Store in memory, shared by caches that stand in for separate processes.
type memoryStore struct {
	mu        sync.Mutex
	answers   map[string]StoredAnswer
	err       error           // when set, every Get and Put fails with it
	deadlines []time.Duration // time left on each call's context, from the real clock
	gets      int
	puts      int
}

func newMemoryStore() *memoryStore { return &memoryStore{answers: map[string]StoredAnswer{}} }

func (s *memoryStore) record(ctx context.Context) {
	if d, ok := ctx.Deadline(); ok {
		s.deadlines = append(s.deadlines, time.Until(d))
	} else {
		s.deadlines = append(s.deadlines, -1)
	}
}

func (s *memoryStore) Get(ctx context.Context, key string) (*StoredAnswer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gets++
	s.record(ctx)
	if s.err != nil {
		return nil, s.err
	}
	a, ok := s.answers[key]
	if !ok {
		return nil, nil
	}
	return &a, nil
}

func (s *memoryStore) Put(ctx context.Context, key string, answer StoredAnswer) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.puts++
	s.record(ctx)
	if s.err != nil {
		return s.err
	}
	s.answers[key] = answer
	return nil
}

func (s *memoryStore) keys() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for k := range s.answers {
		out = append(out, k)
	}
	return out
}

// process is one API instance or digest run: its own memory cache, budget and Open-Meteo client, over
// a shared store and clock.
func process(clock *fakeClock, store Store) (*CachingClient, *fakeFetcher, *DailyBudget) {
	fetcher := &fakeFetcher{}
	budget := NewDailyBudget(8000, clock.Now, discardLogger())
	return NewCachingClient(fetcher, budget, CacheOptions{Now: clock.Now, Store: store}, discardLogger()), fetcher, budget
}

func TestStore_GivenAnAnswerSavedByAnotherProcess_WhenFresh_ThenItIsReusedWithoutACall(t *testing.T) {
	clock := newFakeClock(cacheStart)
	store := newMemoryStore()
	first, firstHost, _ := process(clock, store)
	if _, err := get(first, 39.11); err != nil {
		t.Fatal(err)
	}

	// The API restarts, or the digest asks: a new process with an empty memory.
	clock.Advance(2*time.Hour + 59*time.Minute)
	second, secondHost, secondBudget := process(clock, store)
	resp, err := get(second, 39.111)
	if err != nil {
		t.Fatal(err)
	}
	if firstHost.Calls()+secondHost.Calls() != 1 {
		t.Errorf("Open-Meteo calls = %d, want 1 across both processes", firstHost.Calls()+secondHost.Calls())
	}
	if !resp.FetchedAt.Equal(cacheStart) || resp.Latitude != 39.11 {
		t.Errorf("answer = %v at %v, want the saved one fetched at %v", resp.Latitude, resp.FetchedAt, cacheStart)
	}
	if secondBudget.Used() != 0 {
		t.Errorf("weighted calls = %v, want 0: a saved answer costs nothing", secondBudget.Used())
	}
	if got := second.Cached(39.11, -107.65, 3000, 16, "America/Denver"); got != resp {
		t.Error("the saved answer was not kept in memory")
	}
}

func TestStore_GivenASavedAnswerPastTheCacheTime_ThenANewCallReplacesIt(t *testing.T) {
	clock := newFakeClock(cacheStart)
	store := newMemoryStore()
	first, _, _ := process(clock, store)
	if _, err := get(first, 39.11); err != nil {
		t.Fatal(err)
	}
	clock.Advance(3 * time.Hour)
	second, host, _ := process(clock, store)
	resp, err := get(second, 39.11)
	if err != nil {
		t.Fatal(err)
	}
	if host.Calls() != 1 || !resp.FetchedAt.Equal(clock.Now()) {
		t.Errorf("calls = %d, fetched at %v; want a new call at %v", host.Calls(), resp.FetchedAt, clock.Now())
	}
	if saved := store.answers[forecastKey(39.11, -107.65, 3000, 16, "America/Denver").storeKey("forecast")]; !saved.FetchedAt.Equal(clock.Now()) {
		t.Errorf("saved answer fetched at %v, want the new one", saved.FetchedAt)
	}
}

func TestStore_GivenACallFails_ThenASavedAnswerUnderTwelveHoursOldIsServedWithItsFetchTime(t *testing.T) {
	clock := newFakeClock(time.Date(2026, 12, 24, 6, 0, 0, 0, time.UTC))
	saved := clock.Now()
	store := newMemoryStore()
	first, _, _ := process(clock, store)
	if _, err := get(first, 39.11); err != nil {
		t.Fatal(err)
	}

	clock.Advance(11*time.Hour + 59*time.Minute)
	second, host, _ := process(clock, store)
	host.SetErr(errors.New("fetch returned status 502"))
	resp, err := get(second, 39.11)
	if err != nil || !resp.FetchedAt.Equal(saved) {
		t.Fatalf("got %v, %v; want the saved answer fetched at %v", resp, err, saved)
	}

	clock.Advance(time.Minute) // 12 hours old
	third, host, _ := process(clock, store)
	host.SetErr(errors.New("fetch returned status 502"))
	if _, err := get(third, 39.11); err == nil {
		t.Error("err = nil, want the failure once the saved answer is 12 hours old")
	}
}

func TestStore_GivenTheDailyCapIsUsedUp_ThenTheSavedAnswerIsServed(t *testing.T) {
	clock := newFakeClock(time.Date(2026, 12, 24, 6, 0, 0, 0, time.UTC))
	store := newMemoryStore()
	first, _, _ := process(clock, store)
	if _, err := get(first, 39.11); err != nil {
		t.Fatal(err)
	}
	clock.Advance(5 * time.Hour)
	host := &fakeFetcher{}
	capped := NewCachingClient(host, NewDailyBudget(0, clock.Now, discardLogger()), CacheOptions{Now: clock.Now, Store: store}, discardLogger())
	resp, err := get(capped, 39.11)
	if err != nil || host.Calls() != 0 {
		t.Fatalf("got %v, %v after %d calls; want the saved answer and no call", resp, err, host.Calls())
	}
}

func TestStore_GivenTheStoreFails_ThenTheForecastIsStillAnsweredWithinTheTimeouts(t *testing.T) {
	clock := newFakeClock(cacheStart)
	store := newMemoryStore()
	store.err = errors.New("firestore answered 503")
	c, host, _ := process(clock, store)

	resp, err := get(c, 39.11)
	if err != nil || resp == nil {
		t.Fatalf("got %v, %v; want an answer from Open-Meteo", resp, err)
	}
	if host.Calls() != 1 || store.gets != 1 || store.puts != 1 {
		t.Errorf("calls = %d, gets = %d, puts = %d; want 1 each", host.Calls(), store.gets, store.puts)
	}
	var total time.Duration
	for i, left := range store.deadlines {
		if left <= 0 || left > time.Second {
			t.Errorf("store call %d had %v left, want a deadline of at most 1s", i, left)
		}
		total += left
	}
	if total > 2*time.Second {
		t.Errorf("store calls could take %v together, want at most 2s", total)
	}
}

func TestStore_GivenAMemoryHit_ThenTheStoreIsNotRead(t *testing.T) {
	clock := newFakeClock(cacheStart)
	store := newMemoryStore()
	c, _, _ := process(clock, store)
	for range 3 {
		if _, err := get(c, 39.11); err != nil {
			t.Fatal(err)
		}
	}
	if store.gets != 1 || store.puts != 1 {
		t.Errorf("gets = %d, puts = %d; want 1 and 1", store.gets, store.puts)
	}
}

func TestStore_GivenARequestForOtherDays_ThenTheOldAnswerIsNotRead(t *testing.T) {
	clock := newFakeClock(cacheStart)
	store := newMemoryStore()
	first, _, _ := process(clock, store)
	if _, err := first.GetForecast(39.11, -107.65, 3000, 7, "America/Denver"); err != nil {
		t.Fatal(err)
	}
	second, host, _ := process(clock, store)
	if _, err := second.GetForecast(39.11, -107.65, 3000, 16, "America/Denver"); err != nil {
		t.Fatal(err)
	}
	if host.Calls() != 1 || len(store.keys()) != 2 {
		t.Errorf("calls = %d, saved answers = %d; want a new call and two answers", host.Calls(), len(store.keys()))
	}
}

func TestStoreKey_GivenAChangedModelVariableOrDay_ThenTheKeyChanges(t *testing.T) {
	base := newCacheKey(39.11, -107.65, 3000, 14, "America/Denver", requestVariables(hourlyVars, nil), modelVars)
	keys := map[string]string{
		"base":          base.storeKey("forecast"),
		"days":          newCacheKey(39.11, -107.65, 3000, 16, "America/Denver", requestVariables(hourlyVars, nil), modelVars).storeKey("forecast"),
		"models":        newCacheKey(39.11, -107.65, 3000, 14, "America/Denver", requestVariables(hourlyVars, nil), modelVars[:4]).storeKey("forecast"),
		"hourly":        newCacheKey(39.11, -107.65, 3000, 14, "America/Denver", requestVariables(hourlyVars[:9], nil), modelVars).storeKey("forecast"),
		"daily":         newCacheKey(39.11, -107.65, 3000, 14, "America/Denver", requestVariables(hourlyVars, []string{"sunrise"}), modelVars).storeKey("forecast"),
		"time zone":     newCacheKey(39.11, -107.65, 3000, 14, "GMT", requestVariables(hourlyVars, nil), modelVars).storeKey("forecast"),
		"point":         newCacheKey(39.12, -107.65, 3000, 14, "America/Denver", requestVariables(hourlyVars, nil), modelVars).storeKey("forecast"),
		"kind":          base.storeKey("ensemble"),
		"conditions":    conditionsKey(39.11, -107.65, 3000, 14, "America/Denver").storeKey("conditions"),
		"small request": newCacheKey(39.11, -107.65, 3000, SnowWindDays, "America/Denver", requestVariables(snowWindHourlyVars, nil), snowWindModelVars).storeKey("snowwind"),
	}
	seen := map[string]string{}
	for name, key := range keys {
		if other, ok := seen[key]; ok {
			t.Errorf("%s and %s share the key %q", name, other, key)
		}
		seen[key] = name
	}
	for _, part := range append(append([]string{}, hourlyVars...), modelVars...) {
		if !strings.Contains(keys["base"], part) {
			t.Errorf("key %q does not name %s", keys["base"], part)
		}
	}
}

func TestEnsembleAndSnowWindCaches_UseTheStoreToo(t *testing.T) {
	clock := newFakeClock(cacheStart)
	store := newMemoryStore()
	budget := NewDailyBudget(8000, clock.Now, discardLogger())
	opts := CacheOptions{Now: clock.Now, Store: store}

	ensembleHost, snowHost := &fakeEnsembleFetcher{}, &fakeSnowWind{}
	for range 2 { // two processes
		ensembles := NewEnsembleCachingClient(ensembleHost, budget, opts, discardLogger())
		snow := NewSnowWindCachingClient(snowHost, budget, opts, discardLogger())
		if _, err := ensembles.GetEnsemble(EnsembleWithGusts, 39.11, -107.65, 3000, 14, "America/Denver"); err != nil {
			t.Fatal(err)
		}
		if _, err := snow.GetSnowWind(39.11, -107.65, 3000, "America/Denver"); err != nil {
			t.Fatal(err)
		}
	}
	if ensembleHost.Calls() != 1 || snowHost.calls != 1 {
		t.Errorf("ensemble calls = %d, snow calls = %d; want 1 each", ensembleHost.Calls(), snowHost.calls)
	}
}

func TestStore_GivenAnAnswerFromBeforeThePointsMidnight_ThenANewCallIsMadeAndItIsStillTheFallback(t *testing.T) {
	// 23:00 on the 24th in Denver: the answer's first day is the 24th.
	clock := newFakeClock(time.Date(2026, 12, 25, 6, 0, 0, 0, time.UTC))
	store := newMemoryStore()
	c, host, _ := process(clock, store)
	if _, err := get(c, 39.11); err != nil {
		t.Fatal(err)
	}

	clock.Advance(59 * time.Minute) // still the 24th
	if _, err := get(c, 39.11); err != nil || host.Calls() != 1 {
		t.Fatalf("before midnight: calls = %d, err = %v, want 1 call", host.Calls(), err)
	}
	clock.Advance(2 * time.Minute) // 00:01 on the 25th, 61 minutes old
	if c.Cached(39.11, -107.65, 3000, 16, "America/Denver") != nil {
		t.Error("Cached returned yesterday's answer as fresh")
	}
	if c.CachedStale(39.11, -107.65, 3000, 16, "America/Denver") == nil {
		t.Error("yesterday's answer is no longer the fallback")
	}
	restarted, restartedHost, _ := process(clock, store)
	if _, err := get(restarted, 39.11); err != nil || restartedHost.Calls() != 1 {
		t.Errorf("after midnight: calls = %d, err = %v, want a new call", restartedHost.Calls(), err)
	}
}
