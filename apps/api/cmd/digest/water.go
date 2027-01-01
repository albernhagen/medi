package main

import (
	"context"
	"log/slog"
	"time"

	"medi/internal/areas"
	"medi/internal/digest"
	"medi/internal/measuredwater"
	"medi/internal/types"
)

// waterTimeout bounds the measured water step (MEDI-344), which runs after the emails. With the digest's
// own 9 minutes it keeps a run under the job's 10.
const waterTimeout = 45 * time.Second

// maxAWDBCalls is the highest -awdb-cap allows.
const maxAWDBCalls = 50

// nightly runs the digest, then the alert check (MEDI-587), then records the measured SNOTEL water near the saved areas (MEDI-344,
// ADR-0148), Alberta's snow water (MEDI-496), the water history backfill (MEDI-356) and the avalanche
// forecasts (MEDI-674), then records how the digest ended (MEDI-609). These steps never change the report or
// the exit code: their failures are logged only. A run with nobody due for an email skips them all but the
// record, so it asks no forecast, Open-Meteo or avalanche source (MEDI-780), except in digest.CollectionHour,
// so that no day goes without them.
type nightly struct {
	digest runner
	// alerts is nil when the step is off. It runs first: people wait for it (MEDI-587).
	alerts func(ctx context.Context)
	// water is nil when the step is off.
	water func(ctx context.Context)
	// snowWater is nil when the step is off. It runs after the water step (MEDI-496).
	snowWater func(ctx context.Context)
	// backfill is nil when the step is off (MEDI-356).
	backfill func(ctx context.Context)
	// avalanche is nil when the step is off. It runs after the other steps, so it takes no time from them (MEDI-674).
	avalanche func(ctx context.Context)
	// record keeps whether the digest worked, for the Admin page. It runs last, also when time is up. Nil in
	// some tests.
	record func(ctx context.Context, worked bool)
	// now is read only when nobody is due.
	now    func() time.Time
	logger *slog.Logger
}

func (n nightly) Run(ctx context.Context) (digest.Report, error) {
	report, err := n.digest.Run(ctx)
	if err == nil && report.NobodyDue() && !digest.CollectionHour(n.now()) {
		n.logger.Info("digest: nobody is due for an email now; skipping the steps after it", "invited", report.Invited)
	} else {
		n.step(ctx, "alerts", n.alerts, alertsTimeout)
		n.step(ctx, "measured water", n.water, waterTimeout)
		n.step(ctx, "snow water", n.snowWater, snowWaterTimeout)
		n.step(ctx, "water history backfill", n.backfill, backfillTimeout)
		n.step(ctx, "avalanche history", n.avalanche, avalancheHistoryTimeout)
	}
	if n.record != nil {
		n.record(ctx, worked(report, err))
	}
	return report, err
}

// step runs fn with its own time limit, unless it is off or the run's time is up.
func (n nightly) step(ctx context.Context, name string, fn func(context.Context), limit time.Duration) {
	if fn == nil {
		return
	}
	if ctx.Err() != nil {
		n.logger.Warn(name + ": the run's time is up; skipping it this run")
		return
	}
	sctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	fn(sctx)
}

// waterStep reads every invited person's saved areas and runs the measured water service once a day.
type waterStep struct {
	service  *measuredwater.Service
	runs     measuredwater.RunLog
	invites  digest.Invites
	accounts digest.Accounts
	areas    areaLister
	now      func() time.Time
	logger   *slog.Logger
}

func (w waterStep) run(ctx context.Context) {
	report, skipped, err := w.service.Nightly(ctx, digest.Day(w.now()), w.runs, w.list)
	switch {
	case err != nil:
		w.logger.Error("measured water: the run stopped", "error", err)
	case skipped:
		w.logger.Info("measured water: already recorded today")
	default:
		w.logger.Info("measured water: recorded", "areas", report.Areas, "stations", report.Stations,
			"unmatched", report.Unmatched, "no_elevation", report.NoElevation, "not_looked_up", report.NotLookedUp,
			"people_left_out", report.PeopleLeftOut, "complete", report.Complete(), "awdb_calls", report.Calls,
			"days_written", report.Written, "stations_skipped", report.Skipped, "cap_reached", report.CapReached,
			"bc_stations", report.BCStations, "bc_list_failed", report.BCListFailed)
	}
}

// list reads the saved areas of every invited person. A person whose areas can't be read is logged and left
// out; the rest still count. leftOut is how many people were left out, so the run is not marked done for the
// day and the next run reads them again.
func (w waterStep) list(ctx context.Context) (out []measuredwater.Area, leftOut int, err error) {
	return listSavedAreas(ctx, w.invites, w.accounts, w.areas, w.logger, "measured water")
}

// listSavedAreas reads the saved areas of every invited person, for a step named step in the log. A person
// whose account or areas can't be read is logged and counted in leftOut; the rest still count.
func listSavedAreas(ctx context.Context, invites digest.Invites, accounts digest.Accounts, saved areaLister,
	logger *slog.Logger, step string) (out []measuredwater.Area, leftOut int, err error) {
	emails, err := invites.List(ctx)
	if err != nil {
		return nil, 0, err
	}
	if len(emails) > digest.MaxRecipients {
		return nil, 0, digest.ErrTooManyRecipients
	}
	for _, email := range emails {
		ids, err := accounts.UserIDs(ctx, email)
		if err != nil {
			leftOut++
			logger.Warn(step+": could not look up an account; its areas are left out", "recipient", digest.RecipientID(email), "error", err)
			continue
		}
		failed := false
		for _, id := range ids {
			list, err := saved.List(ctx, id)
			if err != nil {
				failed = true
				logger.Warn(step+": could not read saved areas; they are left out", "recipient", digest.RecipientID(email), "error", err)
				continue
			}
			for _, a := range list {
				out = append(out, measuredwater.Area{Latitude: a.Latitude, Longitude: a.Longitude})
			}
		}
		if failed {
			leftOut++
		}
	}
	return out, leftOut, nil
}

// pointElevations adapts the location service's point lookup, the ADR-0061 elevation lookup (USGS, then
// Open-Meteo within the shared budget), to measuredwater.Elevations. The digest's forecasts use the same
// service, so a point they looked up costs no second call.
type pointElevations struct {
	locate func(lat, lon float64) (*types.ForecastPoint, error)
}

func (p pointElevations) ElevationFeet(ctx context.Context, lat, lon float64) (float64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	point, err := p.locate(lat, lon)
	if err != nil {
		return 0, err
	}
	return point.Elevation.Feet, nil
}

var _ areaLister = areasList(nil)

// areasList lets a test hand areas in without a store.
type areasList func(ctx context.Context, userID string) ([]areas.Area, error)

func (f areasList) List(ctx context.Context, userID string) ([]areas.Area, error) {
	return f(ctx, userID)
}
