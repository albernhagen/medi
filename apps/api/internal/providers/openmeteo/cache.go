package openmeteo

import (
	"container/list"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultCacheTTL is how long a point's answer is reused before Open-Meteo is called again.
	DefaultCacheTTL = time.Hour
	// StaleTTL is how old an answer may be and still be served when the daily limit stops a call.
	StaleTTL = 6 * time.Hour
	// FailurePause is how long a failed call stops new calls: for that point, or for every point when
	// Open-Meteo answered with its minute limit. Failed calls spend the budget too, so without a pause a
	// client that retries in a loop would use up the day's calls.
	FailurePause = time.Minute
	// DefaultMaxCachedPoints bounds the cache. One 16-day, 5-model answer decodes to under 1 MB.
	DefaultMaxCachedPoints = 100
)

// ForecastFetcher is the forecast call CachingClient wraps. *Client implements it, and so does
// CachingClient, so the weather service sees the same port either way.
type ForecastFetcher interface {
	GetForecast(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) (*ForecastAPIResponse, error)
}

// CacheOptions configures a CachingClient. Zero values take the defaults above; a nil Now is time.Now.
type CacheOptions struct {
	TTL        time.Duration
	MaxEntries int
	Now        func() time.Time
}

// CachingClient sits in front of Client. It reuses a point's answer for the cache time, makes one call
// for requests for the same point that arrive together, and spends from a DailyBudget before every call.
// When the budget stops a call, or a call fails, it serves the point's last answer if that is under
// StaleTTL old, else returns the error: a *DailyLimitError for the daily limit. After a failure it makes
// no new call for FailurePause.
//
// Answers are shared between callers: treat them as read-only.
type CachingClient struct {
	*pointCache[ForecastAPIResponse]
	next ForecastFetcher
}

// pointCache holds the cache, the one-call-per-point rule, the failure pauses and the budget check that
// CachingClient and EnsembleCachingClient share. T is the decoded answer; stamp returns a pointer to its
// FetchedAt field.
type pointCache[T any] struct {
	budget     *DailyBudget
	ttl        time.Duration
	maxEntries int
	now        func() time.Time
	logger     *slog.Logger
	stamp      func(*T) *time.Time
	what       string // names the answer in errors, such as "forecast"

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
	models       string
}

// newCacheKey rounds the point the way every cached request is sent.
func newCacheKey(latitude, longitude, elevationMeters float64, days int, timezone string, models []string) cacheKey {
	return cacheKey{
		latE2:    int64(math.Round(latitude * 100)),
		lonE2:    int64(math.Round(longitude * 100)),
		elevM:    int64(math.Round(elevationMeters)),
		days:     days,
		timezone: timezone,
		models:   strings.Join(models, ","),
	}
}

type cacheEntry[T any] struct {
	key  cacheKey
	resp *T
}

type inflightCall[T any] struct {
	done chan struct{}
	resp *T
	err  error
}

// NewCachingClient wraps next. budget is shared with every other Open-Meteo caller.
func NewCachingClient(next ForecastFetcher, budget *DailyBudget, opts CacheOptions, logger *slog.Logger) *CachingClient {
	return &CachingClient{
		pointCache: newPointCache(budget, opts, logger.With("component", "openmeteo-cache"), "forecast",
			func(r *ForecastAPIResponse) *time.Time { return &r.FetchedAt }),
		next: next,
	}
}

func newPointCache[T any](budget *DailyBudget, opts CacheOptions, logger *slog.Logger, what string, stamp func(*T) *time.Time) *pointCache[T] {
	if opts.TTL <= 0 {
		opts.TTL = DefaultCacheTTL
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
		maxEntries: opts.MaxEntries,
		now:        opts.Now,
		logger:     logger,
		stamp:      stamp,
		what:       what,
		entries:    map[cacheKey]*list.Element{},
		order:      list.New(),
		inflight:   map[cacheKey]*inflightCall[T]{},
		failures:   map[cacheKey]pause{},
	}
}

// Budget returns the daily budget this cache spends from, so a caller can check which share it was given.
func (c *pointCache[T]) Budget() *DailyBudget { return c.budget }

// GetForecast returns the forecast for the point, from the cache when it has a fresh answer. The
// coordinates sent to Open-Meteo are the rounded ones in the cache key, so every request that shares an
// answer asked for the same thing. The answer's FetchedAt says when it came from Open-Meteo.
func (c *CachingClient) GetForecast(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) (*ForecastAPIResponse, error) {
	key := newCacheKey(latitude, longitude, elevationMeters, forecastDays, timezone, modelVars)
	return c.get(key, ForecastRequestCost(key.days), func() (*ForecastAPIResponse, error) {
		return c.next.GetForecast(float64(key.latE2)/100, float64(key.lonE2)/100, float64(key.elevM), key.days, key.timezone)
	})
}

// Cached returns the point's forecast when the cache holds one under the cache time old, else nil. It
// never calls Open-Meteo or spends from the budget. The arguments are GetForecast's.
func (c *CachingClient) Cached(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) *ForecastAPIResponse {
	return c.peek(newCacheKey(latitude, longitude, elevationMeters, forecastDays, timezone, modelVars), c.ttl)
}

// CachedStale is Cached for an answer up to StaleTTL old: what GetForecast serves when no call can be made.
func (c *CachingClient) CachedStale(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) *ForecastAPIResponse {
	return c.peek(newCacheKey(latitude, longitude, elevationMeters, forecastDays, timezone, modelVars), StaleTTL)
}

// peek returns key's answer when it is under maxAge old, else nil, with no call.
func (c *pointCache[T]) peek(key cacheKey, maxAge time.Duration) *T {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e := c.lookup(key); e != nil && c.now().Sub(*c.stamp(e.resp)) < maxAge {
		return e.resp
	}
	return nil
}

// get returns key's fresh answer, or waits for a call already under way, or spends cost and calls.
func (c *pointCache[T]) get(key cacheKey, cost float64, call func() (*T, error)) (*T, error) {
	c.mu.Lock()
	if e := c.lookup(key); e != nil && c.now().Sub(*c.stamp(e.resp)) < c.ttl {
		c.mu.Unlock()
		return e.resp, nil
	}
	if waiting, ok := c.inflight[key]; ok {
		c.mu.Unlock()
		<-waiting.done
		return waiting.resp, waiting.err
	}
	// The error stays set if the call panics, so waiters never get a nil answer with no error.
	running := &inflightCall[T]{done: make(chan struct{}), err: errors.New("open-meteo call did not finish")}
	c.inflight[key] = running
	c.mu.Unlock()

	defer func() {
		c.mu.Lock()
		delete(c.inflight, key)
		c.mu.Unlock()
		close(running.done)
	}()
	running.resp, running.err = c.fetch(key, cost, call)
	return running.resp, running.err
}

func (c *pointCache[T]) fetch(key cacheKey, cost float64, call func() (*T, error)) (*T, error) {
	if err := c.pausedFor(key); err != nil {
		return c.fallback(key, err)
	}
	if err := c.budget.Spend(cost); err != nil {
		return c.fallback(key, err)
	}
	resp, err := call()
	if errors.Is(err, ErrUpstreamDailyLimit) {
		return c.fallback(key, c.budget.Refused())
	}
	if err == nil && resp == nil {
		err = fmt.Errorf("open-meteo returned no %s", c.what)
	}
	if err != nil {
		c.recordFailure(key, err)
		return c.fallback(key, err)
	}
	*c.stamp(resp) = c.now().UTC()

	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.failures, key)
	if el, ok := c.entries[key]; ok {
		el.Value.(*cacheEntry[T]).resp = resp
		c.order.MoveToFront(el)
		return resp, nil
	}
	c.entries[key] = c.order.PushFront(&cacheEntry[T]{key: key, resp: resp})
	for c.order.Len() > c.maxEntries {
		c.remove(c.order.Back())
	}
	return resp, nil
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

// fallback serves the point's last answer when it is under StaleTTL old, else returns cause.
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

// lookup returns the entry for key if it is under StaleTTL old, dropping it if it is older. The caller
// holds mu.
func (c *pointCache[T]) lookup(key cacheKey) *cacheEntry[T] {
	el, ok := c.entries[key]
	if !ok {
		return nil
	}
	e := el.Value.(*cacheEntry[T])
	if c.now().Sub(*c.stamp(e.resp)) >= StaleTTL {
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
