package main

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"medi/internal/alerts"
	"medi/internal/areas"
	"medi/internal/areas/firestoreareas"
	"medi/internal/digest"
	"medi/internal/providers/openmeteo"
	"medi/internal/providers/openmeteo/firestoreanswers"
	"medi/internal/types"
)

const (
	// snowForecastsTimeout bounds the step, inside the digest's own 9 minutes. What it doesn't reach, the next
	// run 15 minutes later does.
	snowForecastsTimeout = time.Minute
	// snowForecastAge is how old a saved forecast may be before the step gets a new one: the cache's own 3 hours,
	// so a morning's runs ask for each point once.
	snowForecastAge = 3 * time.Hour
)

// snowForecasts saves a forecast for every area with the snow alert on (MEDI-589, ADR-0335). The alert check
// reads only saved forecasts, and the emails save none for an area whose daily email is off or whose person
// still waits for an avalanche forecast. It looks points up through the emails' own 60 a run and spends from the
// digest's Open-Meteo total; the emails go first.
type snowForecasts struct {
	invites  digest.Invites
	accounts digest.Accounts
	areas    areaLister
	// saved is firestoreanswers.Store.LatestForecast.
	saved func(ctx context.Context, point openmeteo.RoundedPoint, since time.Time) (*openmeteo.StoredAnswer, error)
	// point looks an area's point up, at most maxPoints a run together with the emails.
	point func(ctx context.Context, a digest.Area) (*types.ForecastPoint, error)
	// fetch gets the point's forecast and saves it.
	fetch  func(types.ForecastPoint) error
	now    func() time.Time
	logger *slog.Logger
}

func openSnowForecasts(s settings, a adapters, f *forecasts) snowForecasts {
	return snowForecasts{invites: a.invites, accounts: a.accounts, areas: firestoreareas.New(a.client),
		saved: firestoreanswers.New(a.client).LatestForecast, point: f.point, fetch: f.fetch, now: time.Now, logger: s.logger}
}

func (f snowForecasts) run(ctx context.Context) {
	list, leftOut, err := listSavedAreas(ctx, f.invites, f.accounts, snowAlertAreas{f.areas}, f.logger, "snow forecasts")
	if err != nil {
		f.logger.Error("snow forecasts: could not read the saved areas", "error", err)
		return
	}
	seen := map[openmeteo.RoundedPoint]bool{}
	fetched, failed := 0, 0
	for _, a := range list {
		if ctx.Err() != nil {
			f.logger.Warn("snow forecasts: out of time; the next run goes on")
			break
		}
		at := openmeteo.RoundPoint(a.Latitude, a.Longitude)
		if seen[at] {
			continue
		}
		seen[at] = true
		got, err := f.get(ctx, at, digest.Area{Latitude: a.Latitude, Longitude: a.Longitude})
		if err != nil {
			failed++
			f.logger.Warn("snow forecasts: no new forecast for an area with the snow alert on", "error", err)
			if errors.Is(err, openmeteo.ErrDailyLimit) {
				break // the rest would be refused too
			}
		}
		if got {
			fetched++
		}
	}
	f.logger.Info("snow forecasts: ran", "points", len(seen), "fetched", fetched, "failed", failed, "people_left_out", leftOut)
}

// get fetches the area's forecast unless a recent one is saved, and says whether it did.
func (f snowForecasts) get(ctx context.Context, at openmeteo.RoundedPoint, a digest.Area) (bool, error) {
	saved, err := f.saved(ctx, at, f.now().Add(-snowForecastAge))
	if err != nil || saved != nil {
		return false, err
	}
	point, err := f.point(ctx, a)
	if err != nil {
		return false, err
	}
	if err := f.fetch(*point); err != nil {
		return false, err
	}
	return true, nil
}

// snowAlertAreas lists only the areas with the snow alert on, by email or phone.
type snowAlertAreas struct{ all areaLister }

func (s snowAlertAreas) List(ctx context.Context, userID string) ([]areas.Area, error) {
	list, err := s.all.List(ctx, userID)
	var out []areas.Area
	for _, a := range list {
		if snow := a.Alerts.Choices()[alerts.Snow]; snow.Email || snow.Phone {
			out = append(out, a)
		}
	}
	return out, err
}
