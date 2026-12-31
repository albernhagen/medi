package main

import (
	"errors"
	"fmt"
	"log/slog"
	"time"

	"medi/internal/config"
	"medi/internal/providers/openmeteo"
	"medi/internal/timezone"
	"medi/internal/types"
	"medi/internal/weather"
)

// errNotSaved means the run holds no forecast for the point, so none can be worked out from it.
var errNotSaved = errors.New("no saved forecast for the point")

// atHeight is one point's forecast and glance at feet. weather.ErrElevationOutOfRange means feet is too far
// from the point's own elevation.
type atHeight func(feet float64) (*weather.Forecast, *weather.Today, error)

// heights works points' weather out at other elevations (MEDI-652, ADR-0264), from the forecast the run read
// for each point's own.
type heights struct {
	cfg    *config.Config
	cache  weather.CachedForecastProvider
	tz     timezone.Service
	now    func() time.Time
	logger *slog.Logger
}

// hold takes the point's saved forecast out of the cache now and works every height out from it later. The
// cache keeps fewer points than a run reads, so the answer may be gone from it by the next person's email.
// Both services read only the held answer, so a height can't spend an Open-Meteo call.
func (h heights) hold(point types.ForecastPoint) atHeight {
	lat, lon := point.Coordinates.Latitude, point.Coordinates.Longitude
	tz, err := h.tz.GetTimezone(lat, lon)
	if err != nil {
		return func(float64) (*weather.Forecast, *weather.Today, error) {
			return nil, nil, fmt.Errorf("find the point's time zone: %w", err)
		}
	}
	held := heldAnswer{h.cache.CachedStale(lat, lon, point.Elevation.Meters, h.cfg.App.ForecastDays, tz)}
	return func(feet float64) (*weather.Forecast, *weather.Today, error) {
		if held.answer == nil {
			return nil, nil, errNotSaved
		}
		forecast, err := weather.NewWeatherServiceWithClock(held, nil, h.tz, h.cfg, h.logger, h.now).GetForecastAtElevation(point, feet)
		if err != nil {
			return nil, nil, err
		}
		today, err := weather.NewTodayServiceWithProviders(held, held, h.tz, h.cfg.App.ForecastDays, h.logger, h.now).GetToday(point, feet)
		if err != nil {
			return nil, nil, err
		}
		at := today.AtElevation(feet)
		if at == nil {
			return nil, nil, weather.ErrElevationOutOfRange
		}
		return forecast, at, nil
	}
}

// glance is the point's area glance from the forecast the run read for its weather lines, as it is: also when
// its air aloft is missing, which the today service would ask for again. Otherwise one email could show two
// snow amounts for the same day (ADR-0278). With no such forecast it asks fetch.
func (h heights) glance(point types.ForecastPoint, fetch weather.TodayService) (*weather.Today, error) {
	lat, lon := point.Coordinates.Latitude, point.Coordinates.Longitude
	tz, err := h.tz.GetTimezone(lat, lon)
	if err != nil {
		return nil, fmt.Errorf("find the point's time zone: %w", err)
	}
	held := heldAnswer{h.cache.Cached(lat, lon, point.Elevation.Meters, h.cfg.App.ForecastDays, tz)}
	if held.answer == nil {
		return fetch.GetToday(point)
	}
	return weather.NewTodayServiceWithProviders(held, held, h.tz, h.cfg.App.ForecastDays, h.logger, h.now).GetToday(point)
}

// heldAnswer gives one point's forecast to the weather services, whatever they ask for.
type heldAnswer struct {
	answer *openmeteo.ForecastAPIResponse
}

func (a heldAnswer) GetForecast(_, _, _ float64, _ int, _ string) (*openmeteo.ForecastAPIResponse, error) {
	return a.answer, nil
}

func (a heldAnswer) Cached(_, _, _ float64, _ int, _ string) *openmeteo.ForecastAPIResponse {
	return a.answer
}

func (a heldAnswer) CachedStale(_, _, _ float64, _ int, _ string) *openmeteo.ForecastAPIResponse {
	return a.answer
}
