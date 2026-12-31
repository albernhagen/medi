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

// avalancheHistoryStep saves every zone's avalanche forecast as issued (MEDI-674, ADR-0246). Every run
// saves: it reads only the forecasts that are not stored yet.
type avalancheHistoryStep struct {
	service *avalanchehistory.Service
	logger  *slog.Logger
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
}

// openAvalancheHistory builds the step over avalanche.org, Avalanche Canada and Firestore, or over the
// recorded samples and their date with -avalanche-samples.
func openAvalancheHistory(s settings, a adapters) avalancheHistoryStep {
	var us sources.NAC = nac.NewClient(s.logger, s.userAgent)
	var canada sources.AvCan = avcan.NewClient(s.logger, s.userAgent)
	var opts avalanchehistory.Options
	if s.avalancheSamples {
		us, canada = sources.Recorded{}, sources.Recorded{}
		// No host is called, so there is nothing to wait between.
		opts = avalanchehistory.Options{Pause: time.Nanosecond, Now: func() time.Time { return sources.SampleTime }}
	}
	return avalancheHistoryStep{service: avalanchehistory.NewService(sources.NewCanada(canada), sources.NewUS(us),
		firestorehistory.New(a.client, time.Now), s.logger, opts), logger: s.logger}
}
