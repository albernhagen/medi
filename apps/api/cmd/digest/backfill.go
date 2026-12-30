package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"medi/internal/areas/firestoreareas"
	"medi/internal/digest"
	"medi/internal/digest/backfill"
	"medi/internal/digest/firestorebackfill"
	"medi/internal/digest/firestoreopenmeteo"
	"medi/internal/providers/openmeteo"
	"medi/internal/types"
)

// backfillCap is the most weighted Open-Meteo calls the water history backfill (MEDI-356, ADR-0182) may
// spend in a UTC day, from the digest's 1,500: about 13 points at 21.3 each. The forecasts keep the other
// 1,200, more than the 900 the email's 60 points need at about 15 each. The share's count is kept in
// Firestore, so the morning's several runs together stay under it. The API's 8,000, which pays for every
// page's forecast, is a separate count that the backfill never spends from.
const backfillCap = 300

// backfillTimeout bounds the backfill step, which runs after the measured water step. It is inside the
// digest's own 9 minutes, so a run stays under the job's 10.
const backfillTimeout = 45 * time.Second

// backfillStep reads every invited person's saved areas and backfills the points with no history.
type backfillStep struct {
	service  *backfill.Service
	invites  digest.Invites
	accounts digest.Accounts
	areas    areaLister
	now      func() time.Time
	logger   *slog.Logger
}

func (b backfillStep) run(ctx context.Context) {
	list, leftOut, err := listSavedAreas(ctx, b.invites, b.accounts, b.areas, b.logger, "water history backfill")
	if err != nil {
		b.logger.Error("water history backfill: could not read the saved areas", "error", err)
		return
	}
	locations := make([]backfill.Location, len(list))
	for i, a := range list {
		locations[i] = backfill.Location{Latitude: a.Latitude, Longitude: a.Longitude}
	}
	r := b.service.Run(ctx, b.now(), locations)
	b.logger.Info("water history backfill: ran", "points", r.Points, "already_done", r.AlreadyDone,
		"filled", r.Filled, "failed", r.Failed, "left", r.Left, "share_used_up", r.BudgetUsedUp, "people_left_out", leftOut)
}

// openBackfill builds the backfill step over Open-Meteo's previous runs, spending from its own share of
// the digest's budget, and Firestore.
func openBackfill(s settings, a adapters, budget *openmeteo.DailyBudget,
	locate func(lat, lon float64) (*types.ForecastPoint, error)) backfillStep {
	share := budget.Share(backfillCap, "backfill").WithSharedTotal(firestoreopenmeteo.NewBackfill(a.client))
	runs := openmeteo.NewBudgetedBackfillRunsClient(openmeteo.NewClient(s.logger, s.userAgent), share)
	service := backfill.NewService(backfillRuns{client: runs}, pointMeters{locate: locate},
		firestorebackfill.New(a.client, time.Now), s.logger)
	return backfillStep{service: service, invites: a.invites, accounts: a.accounts,
		areas: firestoreareas.New(a.client), now: time.Now, logger: s.logger}
}

// backfillRuns adapts the budgeted previous runs client to backfill.Runs. A used-up share or Open-Meteo's
// own daily limit becomes backfill.ErrBudgetUsedUp, which stops the run.
type backfillRuns struct {
	client openmeteo.BackfillRunsFetcher
}

func (r backfillRuns) Fetch(ctx context.Context, lat, lon, elevationMeters float64, start, end string) (*backfill.Hourly, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	got, err := r.client.GetBackfillRuns(lat, lon, elevationMeters, start, end)
	if errors.Is(err, openmeteo.ErrDailyLimit) {
		return nil, fmt.Errorf("%w: %w", backfill.ErrBudgetUsedUp, err)
	}
	if err != nil {
		return nil, err
	}
	return &backfill.Hourly{Times: got.Times, Values: got.Values}, nil
}

// pointMeters adapts the location service's point lookup to backfill.Elevations: the elevation the
// point's forecast uses.
type pointMeters struct {
	locate func(lat, lon float64) (*types.ForecastPoint, error)
}

func (p pointMeters) ElevationMeters(ctx context.Context, lat, lon float64) (float64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	point, err := p.locate(lat, lon)
	if err != nil {
		return 0, err
	}
	return point.Elevation.Meters, nil
}
