package openmeteo

import (
	"container/list"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultCacheTTL is how long a forecast answer is reused before Open-Meteo is called again. Most
	// models run every 6 hours, so a 3-hour-old answer is rarely out of date (ADR-0115).
	DefaultCacheTTL = 3 * time.Hour
	// DefaultEnsembleCacheTTL is the same for an ensemble answer.
	DefaultEnsembleCacheTTL = 6 * time.Hour
	// DefaultStaleTTL is how old an answer may be and still be served when no call can be made: the daily
	// limit stops it, or it fails.
	DefaultStaleTTL = 12 * time.Hour
	// FailurePause is how long a failed call stops new calls: for that point, or for every point when
	// Open-Meteo answered with its minute limit. Failed calls spend the budget too, so without a pause a
	// client that retries in a loop would use up the day's calls.
	FailurePause = time.Minute
	// DefaultMaxCachedPoints bounds the memory cache. A decoded ensemble answer is several MB, and the
	// API runs in 512 MB; Firestore keeps the rest (ADR-0115).
	DefaultMaxCachedPoints = 20
	// storeKeyVersion starts every Store key. Change it when the request changes in a way the key does
	// not show, such as its units, so no old answer is read.
	storeKeyVersion = "v1"
)

// ForecastFetcher is the forecast call CachingClient wraps (request 1, every model's values): the raw body,
// so it can be saved unchanged. *Client implements it.
type ForecastFetcher interface {
	GetForecastRaw(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) ([]byte, error)
}

// ConditionsFetcher is the conditions call (request 2, one value set for the point). A ForecastFetcher
// that also implements it, as *Client does, gets its conditions added to every forecast.
type ConditionsFetcher interface {
	GetConditionsRaw(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) ([]byte, error)
}

// CacheOptions configures a caching client. Zero values take the defaults above; a nil Now is time.Now
// and a nil Store keeps answers in memory only.
type CacheOptions struct {
	TTL        time.Duration
	StaleTTL   time.Duration
	MaxEntries int
	Now        func() time.Time
	Store      Store
}

// CachingClient sits in front of Client. It reuses a point's answer for the cache time, from memory or
// else from the Store, makes one call for requests for the same point that arrive together, and spends
// from a DailyBudget before every call. When the budget stops a call, or a call fails, it serves the
// point's last answer if that is under the stale time old, else returns the error: a *DailyLimitError
// for the daily limit. After a failure it makes no new call for FailurePause.
//
// Answers are shared between callers: treat them as read-only.
//
// GetForecast makes the forecast request and then, when next is also a ConditionsFetcher, the conditions
// request, and when it is an UpperAirFetcher, the upper-air request, each with its own cache entry, stored
// answer and cost from the same budget. When only one of those two fails, the forecast is still returned,
// without it (MEDI-275, ADR-0278).
type CachingClient struct {
	*pointCache[ForecastAPIResponse]
	conditions     *pointCache[ConditionsAPIResponse]
	next           ForecastFetcher
	conditionsNext ConditionsFetcher // nil when next has no conditions call
	upperAir       *pointCache[UpperAirAPIResponse]
	upperAirNext   UpperAirFetcher // nil when next has no upper-air call
}

// pointCache holds the cache, the one-call-per-point rule, the failure pauses and the budget check that
// every caching client shares. T is the decoded answer; stamp returns a pointer to its FetchedAt field.
// A copy shares the answers and the pauses, and may have its own budget (spendingFrom).
type pointCache[T any] struct {
	*pointAnswers[T]
	budget     *DailyBudget
	ttl        time.Duration
	staleTTL   time.Duration
	maxEntries int
	now        func() time.Time
	logger     *slog.Logger
	store      Store
	stamp      func(*T) *time.Time
	what       string // names the answer in errors and Store keys, such as "forecast"
}

// pointAnswers is what a pointCache remembers.
type pointAnswers[T any] struct {
	mu       sync.Mutex
	entries  map[cacheKey]*list.Element // values are *cacheEntry[T]
	order    *list.List                 // most recently used at the front
	inflight map[cacheKey]*inflightCall[T]
	failures map[cacheKey]pause // points whose last call failed
	paused   pause              // set for every point by a minute or hour 429
}

// pause holds the error to answer with until a time.
type pause struct {
	until time.Time
	err   error
}

type cacheKey struct {
	latE2, lonE2 int64 // degrees × 100, rounded (about 1.1 km)
	elevM        int64 // meters, rounded
	days         int
	timezone     string
	variables    string
	models       string
}

// newCacheKey rounds the point the way every cached request is sent. variables names every variable the
// request asks for, so two requests for different variables never share an answer.
func newCacheKey(latitude, longitude, elevationMeters float64, days int, timezone, variables string, models []string) cacheKey {
	point := RoundPoint(latitude, longitude)
	return cacheKey{
		latE2:     point.LatE2,
		lonE2:     point.LonE2,
		elevM:     int64(math.Round(elevationMeters)),
		days:      days,
		timezone:  timezone,
		variables: variables,
		models:    strings.Join(models, ","),
	}
}

// requestVariables names a request's variables for a cache key.
func requestVariables(hourly, daily []string) string {
	return "hourly=" + strings.Join(hourly, ",") + ";daily=" + strings.Join(daily, ",")
}

// storeKey is the whole request as one string: what kind of answer, the rounded point, the days, the
// time zone, every variable and every model. A Store adapter hashes it for a document ID.
func (k cacheKey) storeKey(what string) string {
	return fmt.Sprintf("%selev=%d|days=%d|tz=%s|%s|models=%s",
		RoundedPoint{LatE2: k.latE2, LonE2: k.lonE2}.storeKeyPrefix(what), k.elevM, k.days, k.timezone, k.variables, k.models)
}

type cacheEntry[T any] struct {
	key  cacheKey
	resp *T
}

type inflightCall[T any] struct {
	budget *DailyBudget // the one it spends from
	done   chan struct{}
	resp   *T
	err    error
}

// NewCachingClient wraps next. budget is shared with every other Open-Meteo caller.
func NewCachingClient(next ForecastFetcher, budget *DailyBudget, opts CacheOptions, logger *slog.Logger) *CachingClient {
	c := &CachingClient{
		pointCache: newPointCache(budget, opts, logger.With("component", "openmeteo-cache"), forecastAnswer,
			func(r *ForecastAPIResponse) *time.Time { return &r.FetchedAt }),
		conditions: newPointCache(budget, opts, logger.With("component", "openmeteo-conditions-cache"), "conditions",
			func(r *ConditionsAPIResponse) *time.Time { return &r.FetchedAt }),
		upperAir: newPointCache(budget, opts, logger.With("component", "openmeteo-upper-air-cache"), upperAirAnswer,
			func(r *UpperAirAPIResponse) *time.Time { return &r.FetchedAt }),
		next: next,
	}
	c.conditionsNext, _ = next.(ConditionsFetcher)
	c.upperAirNext, _ = next.(UpperAirFetcher)
	return c
}

func newPointCache[T any](budget *DailyBudget, opts CacheOptions, logger *slog.Logger, what string, stamp func(*T) *time.Time) *pointCache[T] {
	if opts.TTL <= 0 {
		opts.TTL = DefaultCacheTTL
	}
	if opts.StaleTTL < opts.TTL {
		opts.StaleTTL = max(DefaultStaleTTL, opts.TTL)
	}
	if opts.MaxEntries <= 0 {
		opts.MaxEntries = DefaultMaxCachedPoints
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &pointCache[T]{
		budget:     budget,
		ttl:        opts.TTL,
		staleTTL:   opts.StaleTTL,
		maxEntries: opts.MaxEntries,
		now:        opts.Now,
		logger:     logger,
		store:      opts.Store,
		stamp:      stamp,
		what:       what,
		pointAnswers: &pointAnswers[T]{
			entries:  map[cacheKey]*list.Element{},
			order:    list.New(),
			inflight: map[cacheKey]*inflightCall[T]{},
			failures: map[cacheKey]pause{},
		},
	}
}

// SpendingFrom returns a client over the same answers, in memory and in the Store, that spends its calls from
// budget. Whatever either client fetches, the other reuses; a call one budget refuses never stops the other.
func (c *CachingClient) SpendingFrom(budget *DailyBudget) *CachingClient {
	out := *c
	out.pointCache = c.spendingFrom(budget)
	out.conditions = c.conditions.spendingFrom(budget)
	out.upperAir = c.upperAir.spendingFrom(budget)
	return &out
}

func (c *pointCache[T]) spendingFrom(budget *DailyBudget) *pointCache[T] {
	out := *c
	out.budget = budget
	return &out
}

// Budget returns the daily budget this cache spends from, so a caller can check which share it was given.
func (c *pointCache[T]) Budget() *DailyBudget { return c.budget }

// StaleTTL returns how old an answer may be and still be served when no call can be made.
func (c *pointCache[T]) StaleTTL() time.Duration { return c.staleTTL }

// forecastKey is GetForecast's cache key.
func forecastKey(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) cacheKey {
	return newCacheKey(latitude, longitude, elevationMeters, forecastDays, timezone, requestVariables(hourlyVars, nil), modelVars)
}

// conditionsKey is the conditions request's cache key: the same point, no models.
func conditionsKey(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) cacheKey {
	return newCacheKey(latitude, longitude, elevationMeters, forecastDays, timezone,
		requestVariables(conditionsHourlyVars, conditionsDailyVars), nil)
}

// GetForecast returns the forecast for the point, from the cache when it has a fresh answer. The
// coordinates sent to Open-Meteo are the rounded ones in the cache key, so every request that shares an
// answer asked for the same thing. The answer's FetchedAt says when it came from Open-Meteo.
//
// With a ConditionsFetcher or an UpperAirFetcher, the answer is a copy of the cached one with Conditions or
// UpperAir set from that request, or nil when it failed: the forecast does not depend on it.
func (c *CachingClient) GetForecast(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) (*ForecastAPIResponse, error) {
	key := forecastKey(latitude, longitude, elevationMeters, forecastDays, timezone)
	lat, lon := float64(key.latE2)/100, float64(key.lonE2)/100
	forecast, err := c.get(key, ForecastRequestCost(key.days), func() ([]byte, error) {
		body, err := c.next.GetForecastRaw(lat, lon, float64(key.elevM), key.days, key.timezone)
		if err == nil {
			logModelsWithoutValues(c.logger, body, lat, lon)
		}
		return body, err
	})
	if err != nil || c.conditionsNext == nil && c.upperAirNext == nil {
		return forecast, err
	}
	// A shallow copy: the cached answer is shared and never changed. The two smaller requests go out together,
	// so a slow one holds the forecast up once, not twice.
	out := *forecast
	var wg sync.WaitGroup
	if c.conditionsNext != nil {
		wg.Go(func() {
			ckey := conditionsKey(latitude, longitude, elevationMeters, forecastDays, timezone)
			conditions, err := c.conditions.get(ckey, ConditionsRequestCost(ckey.days), func() ([]byte, error) {
				return c.conditionsNext.GetConditionsRaw(lat, lon, float64(ckey.elevM), ckey.days, ckey.timezone)
			})
			if err != nil {
				c.logger.Warn("no conditions for the point; the forecast is sent without them", "error", err)
				return
			}
			out.Conditions = conditions
		})
	}
	if c.upperAirNext != nil {
		wg.Go(func() {
			ukey := upperAirKey(latitude, longitude, elevationMeters, forecastDays, timezone)
			upperAir, err := c.upperAir.get(ukey, UpperAirRequestCost(ukey.days), func() ([]byte, error) {
				return c.upperAirNext.GetUpperAirRaw(lat, lon, float64(ukey.elevM), ukey.days, ukey.timezone)
			})
			if err != nil {
				c.logger.Warn("no upper air for the point; its snow ratios come from the surface temperature alone", "error", err)
				return
			}
			out.UpperAir = upperAir
		})
	}
	wg.Wait()
	return &out, nil
}

// Cached returns the point's forecast when the memory cache holds a fresh one, else nil, with the upper air
// memory holds for it, so its snow is the same as GetForecast's. It never calls Open-Meteo, reads the Store
// or spends from the budget. The arguments are GetForecast's.
func (c *CachingClient) Cached(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) *ForecastAPIResponse {
	key := forecastKey(latitude, longitude, elevationMeters, forecastDays, timezone)
	return c.withCachedUpperAir(c.peek(key, func(r *ForecastAPIResponse) bool { return c.fresh(key, r) }),
		latitude, longitude, elevationMeters, forecastDays, timezone)
}

// CachedStale is Cached for an answer up to the stale time old: what GetForecast serves when no call can
// be made.
func (c *CachingClient) CachedStale(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) *ForecastAPIResponse {
	return c.withCachedUpperAir(c.peek(forecastKey(latitude, longitude, elevationMeters, forecastDays, timezone),
		func(*ForecastAPIResponse) bool { return true }),
		latitude, longitude, elevationMeters, forecastDays, timezone)
}

// withCachedUpperAir is a copy of forecast with the upper air in memory for the same request, up to the
// stale time old, or forecast itself when either is missing.
func (c *CachingClient) withCachedUpperAir(forecast *ForecastAPIResponse, latitude, longitude, elevationMeters float64, forecastDays int, timezone string) *ForecastAPIResponse {
	upperAir := c.upperAir.peek(upperAirKey(latitude, longitude, elevationMeters, forecastDays, timezone),
		func(*UpperAirAPIResponse) bool { return true })
	if forecast == nil || upperAir == nil {
		return forecast
	}
	out := *forecast
	out.UpperAir = upperAir
	return &out
}

// peek returns key's answer when it is under the stale time old and ok accepts it, else nil, with no call.
func (c *pointCache[T]) peek(key cacheKey, ok func(*T) bool) *T {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e := c.lookup(key); e != nil && ok(e.resp) {
		return e.resp
	}
	return nil
}

// get returns key's fresh answer from memory, or waits for a load already under way, or loads it: from
// the Store, else by spending cost and calling. A load that spends from another budget and ends with no fresh
// answer, perhaps only because that budget is used up, is not the last word: this one then loads for itself.
func (c *pointCache[T]) get(key cacheKey, cost float64, call func() ([]byte, error)) (*T, error) {
	// The error stays set if the call panics, so waiters never get a nil answer with no error.
	running := &inflightCall[T]{budget: c.budget, done: make(chan struct{}), err: errors.New("open-meteo call did not finish")}
	for {
		c.mu.Lock()
		if e := c.lookup(key); e != nil && c.fresh(key, e.resp) {
			c.mu.Unlock()
			return e.resp, nil
		}
		waiting, ok := c.inflight[key]
		if !ok {
			c.inflight[key] = running
			c.mu.Unlock()
			break
		}
		c.mu.Unlock()
		<-waiting.done
		if waiting.budget == c.budget || waiting.err == nil && c.fresh(key, waiting.resp) {
			return waiting.resp, waiting.err
		}
	}

	defer func() {
		c.mu.Lock()
		delete(c.inflight, key)
		c.mu.Unlock()
		close(running.done)
	}()
	if resp := c.readStore(key); resp != nil && c.fresh(key, resp) {
		running.resp, running.err = resp, nil
		return resp, nil
	}
	running.resp, running.err = c.fetch(key, cost, call)
	return running.resp, running.err
}

// fresh reports whether resp is under the cache time old and was fetched on the point's current day. An
// answer starts at the local midnight before its fetch, so one from yesterday would show yesterday first.
func (c *pointCache[T]) fresh(key cacheKey, resp *T) bool {
	now, fetched := c.now(), *c.stamp(resp)
	if now.Sub(fetched) >= c.ttl {
		return false
	}
	zone, err := time.LoadLocation(key.timezone)
	if err != nil {
		return true // the age still bounds it
	}
	return now.In(zone).Format(time.DateOnly) == fetched.In(zone).Format(time.DateOnly)
}

func (c *pointCache[T]) fetch(key cacheKey, cost float64, call func() ([]byte, error)) (*T, error) {
	if err := c.pausedFor(key); err != nil {
		return c.fallback(key, err)
	}
	if err := c.budget.Spend(cost); err != nil {
		return c.fallback(key, err)
	}
	body, err := call()
	if errors.Is(err, ErrUpstreamDailyLimit) {
		return c.fallback(key, c.budget.Refused())
	}
	var resp *T
	if err == nil {
		resp, err = c.decode(body)
	}
	if err != nil {
		c.recordFailure(key, err)
		return c.fallback(key, err)
	}
	fetchedAt := c.now().UTC()
	*c.stamp(resp) = fetchedAt

	c.mu.Lock()
	delete(c.failures, key)
	c.remember(key, resp)
	c.mu.Unlock()
	c.writeStore(key, StoredAnswer{Body: body, FetchedAt: fetchedAt})
	return resp, nil
}

// decode reads an Open-Meteo body into T.
func (c *pointCache[T]) decode(body []byte) (*T, error) {
	if len(body) == 0 {
		return nil, fmt.Errorf("open-meteo returned no %s", c.what)
	}
	resp := new(T)
	if err := json.Unmarshal(body, resp); err != nil {
		return nil, fmt.Errorf("failed to decode %s response: %w", c.what, err)
	}
	return resp, nil
}

// readStore returns the Store's answer for key when it is under the stale time old, and keeps it in
// memory unless memory has a newer one. A Store that fails, is slow or holds a bad answer gives nil; it
// is logged and never fails the request.
func (c *pointCache[T]) readStore(key cacheKey) *T {
	if c.store == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), StoreReadTimeout)
	defer cancel()
	saved, err := c.store.Get(ctx, key.storeKey(c.what))
	if err != nil {
		c.logger.Warn("could not read a saved open-meteo answer", "answer", c.what, "error", err)
		return nil
	}
	if saved == nil {
		return nil
	}
	if age := c.now().Sub(saved.FetchedAt); age >= c.staleTTL || age < -time.Minute {
		return nil
	}
	resp, err := c.decode(saved.Body)
	if err != nil {
		c.logger.Warn("a saved open-meteo answer does not decode", "answer", c.what, "error", err)
		return nil
	}
	*c.stamp(resp) = saved.FetchedAt.UTC()

	c.mu.Lock()
	defer c.mu.Unlock()
	if e := c.lookup(key); e != nil && !c.stamp(e.resp).Before(*c.stamp(resp)) {
		return e.resp
	}
	c.remember(key, resp)
	return resp
}

// writeStore saves a new answer. A failure is logged; the answer is still served.
func (c *pointCache[T]) writeStore(key cacheKey, answer StoredAnswer) {
	if c.store == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), StoreWriteTimeout)
	defer cancel()
	if err := c.store.Put(ctx, key.storeKey(c.what), answer); err != nil {
		c.logger.Warn("could not save the open-meteo answer", "answer", c.what, "error", err)
	}
}

// remember puts resp in memory as key's answer, dropping the least recently used past maxEntries. The
// caller holds mu.
func (c *pointCache[T]) remember(key cacheKey, resp *T) {
	if el, ok := c.entries[key]; ok {
		el.Value.(*cacheEntry[T]).resp = resp
		c.order.MoveToFront(el)
		return
	}
	c.entries[key] = c.order.PushFront(&cacheEntry[T]{key: key, resp: resp})
	for c.order.Len() > c.maxEntries {
		c.remove(c.order.Back())
	}
}

// pausedFor returns the last failure while it still stops calls for key, else nil.
func (c *pointCache[T]) pausedFor(key cacheKey) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if now.Before(c.paused.until) {
		return c.paused.err
	}
	if f, ok := c.failures[key]; ok && now.Before(f.until) {
		return f.err
	}
	return nil
}

// recordFailure stops new calls for FailurePause: for every point after a 429, which is about Medi's
// address and not the point, else for this point. An hour 429 stops them until the next hour starts.
func (c *pointCache[T]) recordFailure(key cacheKey, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if p, ok := rateLimitPause(now, err); ok {
		c.paused = p
		return
	}
	// Dropping the ended pauses here keeps the map to the points that failed in the last minute.
	for k, f := range c.failures {
		if !now.Before(f.until) {
			delete(c.failures, k)
		}
	}
	c.failures[key] = pause{until: now.Add(FailurePause), err: err}
}

// rateLimitPause returns how long a minute or hour 429 stops calls: FailurePause, or until the next hour
// starts. ok is false for any other error.
func rateLimitPause(now time.Time, err error) (p pause, ok bool) {
	var limited *RateLimitError
	if !errors.As(err, &limited) {
		return pause{}, false
	}
	until := now.Add(FailurePause)
	if limited.Hourly {
		until = now.Truncate(time.Hour).Add(time.Hour)
	}
	return pause{until: until, err: err}, true
}

// fallback serves the point's last answer when it is under the stale time old, else returns cause. An
// answer the Store held is in memory by now, so this finds it too.
func (c *pointCache[T]) fallback(key cacheKey, cause error) (*T, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e := c.lookup(key); e != nil {
		c.logger.Warn("no new open-meteo answer; serving an older one",
			"fetched_at", *c.stamp(e.resp), "answer", c.what, "error", cause)
		return e.resp, nil
	}
	return nil, cause
}

// lookup returns the entry for key if it is under the stale time old, dropping it if it is older. The
// caller holds mu.
func (c *pointCache[T]) lookup(key cacheKey) *cacheEntry[T] {
	el, ok := c.entries[key]
	if !ok {
		return nil
	}
	e := el.Value.(*cacheEntry[T])
	if c.now().Sub(*c.stamp(e.resp)) >= c.staleTTL {
		c.remove(el)
		return nil
	}
	c.order.MoveToFront(el)
	return e
}

func (c *pointCache[T]) remove(el *list.Element) {
	c.order.Remove(el)
	delete(c.entries, el.Value.(*cacheEntry[T]).key)
}
