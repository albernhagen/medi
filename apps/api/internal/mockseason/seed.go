package mockseason

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"medi/internal/avalanchehistory"
	"medi/internal/forecastcheck"
	"medi/internal/summary"
)

// Stores are what GET /history reads its days from.
type Stores struct {
	Avalanches avalanchehistory.Store
	Forecasts  forecastcheck.Store
	Summaries  summary.Store
}

// Seed stores every area's days up to now. It adds what is missing and changes nothing that is there, so a second
// run is harmless. It writes at most 450 days an area (storyDays and a year).
func Seed(ctx context.Context, s Stores, now time.Time) error {
	var steps sync.WaitGroup
	var mu sync.Mutex
	var failed error
	for _, a := range Areas {
		days, err := a.days(now)
		if err != nil {
			return fmt.Errorf("%s: %w", a.Name, err)
		}
		// Side by side, because each step writes one document after another.
		for what, step := range map[string]func(context.Context, Stores, []time.Time) error{
			"avalanche forecasts": a.seedAvalanches, "weather forecasts": a.seedForecasts, "summaries": a.seedSummaries,
		} {
			steps.Go(func() {
				if err := step(ctx, s, days); err != nil {
					mu.Lock()
					defer mu.Unlock()
					failed = errors.Join(failed, fmt.Errorf("store the %s of %s: %w", what, a.Name, err))
				}
			})
		}
	}
	steps.Wait()
	return failed
}

func (a Area) seedAvalanches(ctx context.Context, s Stores, days []time.Time) error {
	ids := make([]string, len(days))
	for i, day := range days {
		ids[i] = a.tile(day).ID()
	}
	stored, err := s.Avalanches.StoredTiles(ctx, ids)
	if err != nil {
		return err
	}
	var tiles []avalanchehistory.MapTile
	for i, day := range days {
		if !stored[ids[i]] {
			tiles = append(tiles, a.tile(day))
		}
	}
	if err := s.Avalanches.CreateTiles(ctx, tiles); err != nil {
		return err
	}
	for _, day := range days {
		if missing(day) {
			continue
		}
		if _, err := s.Avalanches.Create(ctx, a.avalanche(day)); err != nil {
			return err
		}
	}
	return nil
}

func (a Area) seedForecasts(ctx context.Context, s Stores, days []time.Time) error {
	for _, day := range days {
		if _, err := s.Forecasts.Create(ctx, a.forecast(day)); err != nil {
			return err
		}
	}
	return nil
}

func (a Area) seedSummaries(ctx context.Context, s Stores, days []time.Time) error {
	kept, err := s.Summaries.DatedDays(ctx, a.point(), days[0].Format(time.DateOnly), days[len(days)-1].Format(time.DateOnly))
	if err != nil {
		return err
	}
	has := map[string]bool{}
	for _, date := range kept {
		has[date] = true
	}
	for _, day := range days {
		if missing(day) || has[day.Format(time.DateOnly)] {
			continue
		}
		if err := s.Summaries.PutDated(ctx, a.point(), a.summary(day)); err != nil {
			return err
		}
	}
	return nil
}
