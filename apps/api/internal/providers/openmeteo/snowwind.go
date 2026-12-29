package openmeteo

import (
	"log/slog"
	"time"
)

// SnowWindFetcher is the raw small snow and wind call SnowWindCachingClient wraps. *Client implements it.
type SnowWindFetcher interface {
	GetSnowWindRaw(latitude, longitude, elevationMeters float64, timezone string) ([]byte, error)
}

// SnowWindCachingClient is CachingClient for the small snow and wind request (MEDI-135): the same cache
// time, stale answers, failure pauses and shared DailyBudget, in a cache of its own.
type SnowWindCachingClient struct {
	*pointCache[ForecastAPIResponse]
	next SnowWindFetcher
}

// NewSnowWindCachingClient wraps next. budget is shared with every other Open-Meteo caller.
func NewSnowWindCachingClient(next SnowWindFetcher, budget *DailyBudget, opts CacheOptions, logger *slog.Logger) *SnowWindCachingClient {
	return &SnowWindCachingClient{
		pointCache: newPointCache(budget, opts, logger.With("component", "openmeteo-snow-wind-cache"), "snowwind",
			func(r *ForecastAPIResponse) *time.Time { return &r.FetchedAt }),
		next: next,
	}
}

// GetSnowWind returns the point's snow and wind, from the cache when it has a fresh answer, else from one
// call that spends SnowWindRequestCost. Like GetForecast, it sends the rounded point of the cache key.
func (c *SnowWindCachingClient) GetSnowWind(latitude, longitude, elevationMeters float64, timezone string) (*ForecastAPIResponse, error) {
	key := newCacheKey(latitude, longitude, elevationMeters, SnowWindDays, timezone, requestVariables(snowWindHourlyVars, nil), snowWindModelVars)
	return c.get(key, SnowWindRequestCost(), func() ([]byte, error) {
		return c.next.GetSnowWindRaw(float64(key.latE2)/100, float64(key.lonE2)/100, float64(key.elevM), key.timezone)
	})
}
