package main

import (
	"errors"
	"log/slog"
	"time"

	"medi/internal/config"
	"medi/internal/providers/openmeteo"
	"medi/internal/timezone"
	"medi/internal/types"
	"medi/internal/weather"
)

// errNotSaved means no forecast for the point is in this run's memory, so none can be worked out from it.
var errNotSaved = errors.New("no saved forecast for the point")

// savedOnly answers a point's forecast from this run's memory and never calls Open-Meteo.
type savedOnly struct {
	cache weather.CachedForecastProvider
}

func (s savedOnly) GetForecast(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) (*openmeteo.ForecastAPIResponse, error) {
	if saved := s.cache.CachedStale(latitude, longitude, elevationMeters, forecastDays, timezone); saved != nil {
		return saved, nil
	}
	return nil, errNotSaved
}

// heights works a point's weather out at another elevation (MEDI-652, ADR-0264), from the forecast the run
// has just read for the point's own. Both services read savedOnly, so it can't spend an Open-Meteo call.
type heights struct {
	days  weather.Service
	today weather.TodayService
}

func newHeights(cfg *config.Config, cache weather.CachedForecastProvider, tz timezone.Service, now func() time.Time, logger *slog.Logger) heights {
	saved := savedOnly{cache: cache}
	return heights{
		days:  weather.NewWeatherServiceWithClock(saved, nil, tz, cfg, logger, now),
		today: weather.NewTodayServiceWithProviders(cache, saved, tz, cfg.App.ForecastDays, logger, now),
	}
}

// at is the point's forecast and glance at feet. weather.ErrElevationOutOfRange means feet is too far from
// the point's own elevation.
func (h heights) at(point types.ForecastPoint, feet float64) (*weather.Forecast, *weather.Today, error) {
	forecast, err := h.days.GetForecastAtElevation(point, feet)
	if err != nil {
		return nil, nil, err
	}
	today, err := h.today.GetToday(point, feet)
	if err != nil {
		return nil, nil, err
	}
	at := today.AtElevation(feet)
	if at == nil {
		return nil, nil, weather.ErrElevationOutOfRange
	}
	return forecast, at, nil
}
