package weather

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"medi/internal/config"
	"medi/internal/providers/openmeteo"
	"medi/internal/timezone"
	"medi/internal/types"
	"sort"
	"time"
)

// CachedForecastProvider reads the full forecast cache without calling Open-Meteo.
// *openmeteo.CachingClient implements it; the arguments are GetForecast's.
type CachedForecastProvider interface {
	// Cached returns the point's forecast when it is under the cache time old, else nil.
	Cached(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) *openmeteo.ForecastAPIResponse
	// CachedStale returns the point's forecast when it is under the cache's stale time old, else nil.
	CachedStale(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) *openmeteo.ForecastAPIResponse
}

// SnowWindProvider makes the small request: hourly snowfall and gusts only, for openmeteo.SnowWindDays
// days. *openmeteo.SnowWindCachingClient implements it, spending from the shared daily budget.
type SnowWindProvider interface {
	GetSnowWind(latitude, longitude, elevationMeters float64, timezone string) (*openmeteo.ForecastAPIResponse, error)
}

// TodayService gives today's snow and strongest gust at a point, for a saved area's line on the dashboard
// (MEDI-135). ErrDailyLimit (errors.Is with openmeteo.ErrDailyLimit) means the day's calls are used up and
// nothing recent is cached.
type TodayService interface {
	GetToday(point types.ForecastPoint) (*Today, error)
}

// ModelSpread is the low, middle (median) and high of the models' values.
type ModelSpread struct {
	Low    float64
	Middle float64
	High   float64
}

// Today is the day's snowfall and gusts in the point's time zone, across the models.
type Today struct {
	// Date is today, YYYY-MM-DD in TimeZone.
	Date     string
	TimeZone string
	// FetchedAt is when the data came from Open-Meteo.
	FetchedAt time.Time
	// FromForecast is true when the cached full forecast was used, false for the small request.
	FromForecast bool
	// Snow is the day's snowfall in inches across the models that have the whole day, nil when none has.
	Snow *ModelSpread
	// GustMph is the middle of those models' strongest gusts, nil when none has gusts.
	GustMph *float64
}

// NoSnow is the forecast page's rule: the high rounds to 0.0 inches. False when no model has the day.
func (t Today) NoSnow() bool {
	return t.Snow != nil && math.Round(t.Snow.High*10) == 0
}

// ModelsDisagree is the forecast page's rule: the high is more than twice the low and over 1 inch above it.
func (t Today) ModelsDisagree() bool {
	return t.Snow != nil && t.Snow.High-t.Snow.Low > 1 && t.Snow.High > t.Snow.Low*2
}

type todayService struct {
	forecasts       CachedForecastProvider
	snowWind        SnowWindProvider
	timezoneService timezone.Service
	forecastDays    int
	logger          *slog.Logger
	now             func() time.Time
}

// NewTodayService builds the service over the forecast cache the weather service uses, so a forecast
// already fetched for the page costs nothing here. budget is the shared daily budget; store saves the
// small request's answers too (nil keeps them in memory only).
func NewTodayService(cfg *config.Config, logger *slog.Logger, budget *openmeteo.DailyBudget, forecasts *openmeteo.CachingClient, store openmeteo.Store) (TodayService, error) {
	tzSvc, err := timezone.NewService()
	if err != nil {
		return nil, fmt.Errorf("failed to create timezone service: %w", err)
	}
	snowWind := openmeteo.NewSnowWindCachingClient(
		openmeteo.NewClient(logger, cfg.App.UserAgent),
		budget,
		openmeteo.CacheOptions{TTL: cfg.OpenMeteo.CacheTTL, StaleTTL: cfg.OpenMeteo.StaleTTL, Store: store},
		logger,
	)
	return NewTodayServiceWithProviders(forecasts, snowWind, tzSvc, cfg.App.ForecastDays, logger, time.Now), nil
}

// NewTodayServiceWithProviders is NewTodayService with every dependency given. forecastDays must be the
// weather service's, so the cache is read under the same key. A nil now is time.Now.
func NewTodayServiceWithProviders(forecasts CachedForecastProvider, snowWind SnowWindProvider, tz timezone.Service, forecastDays int, logger *slog.Logger, now func() time.Time) TodayService {
	if now == nil {
		now = time.Now
	}
	return &todayService{
		forecasts:       forecasts,
		snowWind:        snowWind,
		timezoneService: tz,
		forecastDays:    forecastDays,
		logger:          logger.With("component", "today-service"),
		now:             now,
	}
}

// GetToday uses the full forecast when it is cached and fresh. Otherwise it makes the small request, which
// costs openmeteo.SnowWindRequestCost. When that can't be made, a full forecast up to the stale time old is used.
func (s *todayService) GetToday(point types.ForecastPoint) (*Today, error) {
	lat, lon, elev := point.Coordinates.Latitude, point.Coordinates.Longitude, point.Elevation.Meters
	tz, err := s.timezoneService.GetTimezone(lat, lon)
	if err != nil {
		return nil, fmt.Errorf("failed to determine timezone: %w", err)
	}
	if full := s.forecasts.Cached(lat, lon, elev, s.forecastDays, tz); full != nil {
		return todayFrom(full, true, s.now())
	}
	small, err := s.snowWind.GetSnowWind(lat, lon, elev, tz)
	if err != nil {
		if stale := s.forecasts.CachedStale(lat, lon, elev, s.forecastDays, tz); stale != nil {
			return todayFrom(stale, true, s.now())
		}
		if errors.Is(err, openmeteo.ErrDailyLimit) {
			s.logger.Warn("open-meteo daily limit reached", "error", err)
		} else {
			s.logger.Error("failed to get snow and wind", "error", err)
		}
		return nil, fmt.Errorf("failed to get snow and wind: %w", err)
	}
	return todayFrom(small, false, s.now())
}

// todayFrom adds up today's hours in the answer's time zone with the code the full forecast uses for a day
// (mapDailyForecast), so the dashboard and the forecast page agree. A model whose day is partial is left
// out, as on the forecast page. Open-Meteo's own daily sums are never used: for some models they don't
// match the hours.
func todayFrom(resp *openmeteo.ForecastAPIResponse, fromForecast bool, now time.Time) (*Today, error) {
	location, err := time.LoadLocation(resp.Timezone)
	if err != nil {
		return nil, fmt.Errorf("failed to load timezone location %s: %w", resp.Timezone, err)
	}
	date := now.In(location).Format(time.DateOnly)
	var hours []int
	for i, t := range resp.Hourly.Time {
		parsed, err := time.ParseInLocation("2006-01-02T15:04", t, location)
		if err == nil && parsed.Format(time.DateOnly) == date {
			hours = append(hours, i)
		}
	}
	if len(hours) == 0 {
		return nil, fmt.Errorf("the answer has no hours for %s", date)
	}

	// Snow from water at the same hourly ratios as the forecast page (ADR-0109). The small request asks
	// for the water and temperature too, so both answers give the same ratios.
	columns, _, _ := snowColumns(resp)
	day := mapDailyForecast(columns, hours)
	var snow, gusts []float64
	// Only models in consensus, as on the forecast page: AIGFS is left out of every spread (ADR-0123).
	for _, m := range AllModels {
		if !m.InConsensus || day.PartialDay[m.ID] {
			continue
		}
		if p, ok := day.TotalSnowfall[m.ID]; ok {
			snow = append(snow, p.Inches)
		}
		if g, ok := day.MaxWindGusts[m.ID]; ok && g.Mph >= 0 {
			gusts = append(gusts, g.Mph)
		}
	}

	today := &Today{Date: date, TimeZone: resp.Timezone, FetchedAt: resp.FetchedAt, FromForecast: fromForecast}
	if len(snow) > 0 {
		today.Snow = &ModelSpread{Low: minFloat(snow), Middle: median(snow), High: maxFloat(snow)}
	}
	if len(gusts) > 0 {
		g := median(gusts)
		today.GustMph = &g
	}
	return today, nil
}

// median is the middle value, or the mean of the two middle ones. values must not be empty.
func median(values []float64) float64 {
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	mid := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[mid]
	}
	return (sorted[mid-1] + sorted[mid]) / 2
}
