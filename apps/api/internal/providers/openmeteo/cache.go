package openmeteo

import (
	"container/list"
	"errors"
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
	// DefaultMaxCachedPoints bounds the cache. One 16-day, 7-model answer decodes to about 1 MB.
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
	next       ForecastFetcher
	budget     *DailyBudget
	ttl        time.Duration
	maxEntries int
	now        func() time.Time
	logger     *slog.Logger

	mu       sync.Mutex
	entries  map[cacheKey]*list.Element // values are *cacheEntry
	order    *list.List                 // most recently used at the front
	inflight map[cacheKey]*inflightCall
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

type cacheEntry struct {
	key  cacheKey
	resp *ForecastAPIResponse
}

type inflightCall struct {
	done chan struct{}
	resp *ForecastAPIResponse
	err  error
}

// NewCachingClient wraps next. budget is shared with every other Open-Meteo caller.
func NewCachingClient(next ForecastFetcher, budget *DailyBudget, opts CacheOptions, logger *slog.Logger) *CachingClient {
	if opts.TTL <= 0 {
		opts.TTL = DefaultCacheTTL
	}
	if opts.MaxEntries <= 0 {
		opts.MaxEntries = DefaultMaxCachedPoints
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &CachingClient{
		next:       next,
		budget:     budget,
		ttl:        opts.TTL,
		maxEntries: opts.MaxEntries,
		now:        opts.Now,
		logger:     logger.With("component", "openmeteo-cache"),
		entries:    map[cacheKey]*list.Element{},
		order:      list.New(),
		inflight:   map[cacheKey]*inflightCall{},
		failures:   map[cacheKey]pause{},
	}
}

// GetForecast returns the forecast for the point, from the cache when it has a fresh answer. The
// coordinates sent to Open-Meteo are the rounded ones in the cache key, so every request that shares an
// answer asked for the same thing. The answer's FetchedAt says when it came from Open-Meteo.
func (c *CachingClient) GetForecast(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) (*ForecastAPIResponse, error) {
	key := cacheKey{
		latE2:    int64(math.Round(latitude * 100)),
		lonE2:    int64(math.Round(longitude * 100)),
		elevM:    int64(math.Round(elevationMeters)),
		days:     forecastDays,
		timezone: timezone,
		models:   strings.Join(modelVars, ","),
	}

	c.mu.Lock()
	if e := c.lookup(key); e != nil && c.now().Sub(e.resp.FetchedAt) < c.ttl {
		c.mu.Unlock()
		return e.resp, nil
	}
	if call, ok := c.inflight[key]; ok {
		c.mu.Unlock()
		<-call.done
		return call.resp, call.err
	}
	// The error stays set if the call panics, so waiters never get a nil answer with no error.
	call := &inflightCall{done: make(chan struct{}), err: errors.New("open-meteo call did not finish")}
	c.inflight[key] = call
	c.mu.Unlock()

	defer func() {
		c.mu.Lock()
		delete(c.inflight, key)
		c.mu.Unlock()
		close(call.done)
	}()
	call.resp, call.err = c.fetch(key)
	return call.resp, call.err
}

func (c *CachingClient) fetch(key cacheKey) (*ForecastAPIResponse, error) {
	if err := c.pausedFor(key); err != nil {
		return c.fallback(key, err)
	}
	if err := c.budget.Spend(ForecastRequestCost(key.days)); err != nil {
		return c.fallback(key, err)
	}
	resp, err := c.next.GetForecast(float64(key.latE2)/100, float64(key.lonE2)/100, float64(key.elevM), key.days, key.timezone)
	if errors.Is(err, ErrUpstreamDailyLimit) {
		return c.fallback(key, c.budget.Refused())
	}
	if err == nil && resp == nil {
		err = errors.New("open-meteo returned no forecast")
	}
	if err != nil {
		c.recordFailure(key, err)
		return c.fallback(key, err)
	}
	resp.FetchedAt = c.now().UTC()

	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.failures, key)
	if el, ok := c.entries[key]; ok {
		el.Value.(*cacheEntry).resp = resp
		c.order.MoveToFront(el)
		return resp, nil
	}
	c.entries[key] = c.order.PushFront(&cacheEntry{key: key, resp: resp})
	for c.order.Len() > c.maxEntries {
		c.remove(c.order.Back())
	}
	return resp, nil
}

// pausedFor returns the last failure while it still stops calls for key, else nil.
func (c *CachingClient) pausedFor(key cacheKey) error {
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
func (c *CachingClient) recordFailure(key cacheKey, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	until := now.Add(FailurePause)
	var limited *RateLimitError
	if errors.As(err, &limited) {
		if limited.Hourly {
			until = now.Truncate(time.Hour).Add(time.Hour)
		}
		c.paused = pause{until: until, err: err}
		return
	}
	// Dropping the ended pauses here keeps the map to the points that failed in the last minute.
	for k, f := range c.failures {
		if !now.Before(f.until) {
			delete(c.failures, k)
		}
	}
	c.failures[key] = pause{until: until, err: err}
}

// fallback serves the point's last answer when it is under StaleTTL old, else returns cause.
func (c *CachingClient) fallback(key cacheKey, cause error) (*ForecastAPIResponse, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e := c.lookup(key); e != nil {
		c.logger.Warn("no new open-meteo answer; serving an older one",
			"fetched_at", e.resp.FetchedAt, "error", cause)
		return e.resp, nil
	}
	return nil, cause
}

// lookup returns the entry for key if it is under StaleTTL old, dropping it if it is older. The caller
// holds mu.
func (c *CachingClient) lookup(key cacheKey) *cacheEntry {
	el, ok := c.entries[key]
	if !ok {
		return nil
	}
	e := el.Value.(*cacheEntry)
	if c.now().Sub(e.resp.FetchedAt) >= StaleTTL {
		c.remove(el)
		return nil
	}
	c.order.MoveToFront(el)
	return e
}

func (c *CachingClient) remove(el *list.Element) {
	c.order.Remove(el)
	delete(c.entries, el.Value.(*cacheEntry).key)
}
