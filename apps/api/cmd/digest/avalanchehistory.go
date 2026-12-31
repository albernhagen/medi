package main

import (
	"context"
	"log/slog"
	"time"

	"medi/internal/avalanchehistory"
	"medi/internal/avalanchehistory/firestorehistory"
	"medi/internal/avalanchehistory/sources"
	"medi/internal/providers/avcan"
	"medi/internal/providers/nac"
)

// avalancheHistoryTimeout bounds saving the day's avalanche forecasts (MEDI-674), inside the digest's own
// 9 minutes. A first run makes up to 150 calls, 0.3 seconds apart.
const avalancheHistoryTimeout = 3 * time.Minute

// avalancheBackfillTimeout bounds the backfill at the end of the step (MEDI-680), inside the 3 minutes. Its
// 10 calls are a second apart.
const avalancheBackfillTimeout = time.Minute

// avalancheHistoryStep saves every zone's avalanche forecast as issued (MEDI-674, ADR-0246). Every run
// saves: it reads only the forecasts that are not stored yet. Then it fills in some of the season's earlier
// Canadian days, until none is left (MEDI-680, ADR-0286).
type avalancheHistoryStep struct {
	service *avalanchehistory.Service
	// canadaBackfill is nil when there is none to run.
	canadaBackfill *avalanchehistory.Backfill
	logger         *slog.Logger
}

func (a avalancheHistoryStep) run(ctx context.Context) {
	r, err := a.service.Run(ctx)
	if err != nil {
		a.logger.Error("avalanche history: the run stopped early; the next one goes on", "error", err)
	}
	a.logger.Info("avalanche history: ran", "stored", r.Stored, "already_stored", r.AlreadyStored,
		"not_stored", r.NotStored, "centers_failed", r.CentersFailed, "products_failed", r.ProductsFailed,
		"tiles_stored", r.TilesStored, "maps_failed", r.MapsFailed,
		"sources_failed", r.SourcesFailed, "sources_blocked", r.Blocked, "calls", r.Calls, "cap_reached", r.CapReached)
	switch {
	case a.canadaBackfill == nil:
	case ctx.Err() != nil:
		a.logger.Warn("avalanche backfill: the step's time is up; skipping it this run")
	case r.CanadaFailed:
		// The backfill's last day is the day before its first run, so today's forecasts must be saved first.
		a.logger.Warn("avalanche backfill: Avalanche Canada could not be read in this run; skipping it")
	default:
		a.runBackfill(ctx)
	}
}

func (a avalancheHistoryStep) runBackfill(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, avalancheBackfillTimeout)
	defer cancel()
	r, err := a.canadaBackfill.Run(ctx)
	if err != nil {
		a.logger.Error("avalanche backfill: stopped early; the next run starts at the same day", "country", "CA", "error", err)
	}
	a.logger.Info("avalanche backfill: ran", "country", "CA", "finished", r.Finished, "days", r.Days, "empty_days", r.EmptyDays,
		"next_day", r.NextDay, "last_day", r.LastDay, "stored", r.Stored, "already_stored", r.AlreadyStored, "not_stored", r.NotStored, "calls", r.Calls)
}

// openAvalancheHistory builds the step over avalanche.org, Avalanche Canada and Firestore, or over the
// recorded samples and their date with -avalanche-samples.
func openAvalancheHistory(s settings, a adapters) avalancheHistoryStep {
	var us sources.NAC = nac.NewClient(s.logger, s.userAgent)
	var canada sources.AvCan = avcan.NewClient(s.logger, s.userAgent)
	var opts, backfillOpts avalanchehistory.Options
	if s.avalancheSamples {
		us, canada = sources.Recorded{}, sources.Recorded{}
		// No host is called, so there is nothing to wait between.
		opts = avalanchehistory.Options{Pause: time.Nanosecond, Now: func() time.Time { return sources.SampleTime }}
		backfillOpts = opts
	}
	store := firestorehistory.New(a.client, time.Now)
	return avalancheHistoryStep{
		service:        avalanchehistory.NewService(sources.NewCanada(canada), sources.NewUS(us), store, s.logger, opts),
		canadaBackfill: avalanchehistory.NewBackfill("CA", sources.NewCanada(canada), store, s.logger, backfillOpts),
		logger:         s.logger,
	}
}
