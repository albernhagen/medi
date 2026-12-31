package main

import (
	"context"
	"log/slog"
	"time"

	"medi/internal/providers/absnow"
	"medi/internal/snowpack"
	"medi/internal/snowpack/firestorestationwater"
)

// snowWaterTimeout bounds saving Alberta's snow water (MEDI-496), inside the digest's own 9 minutes.
const snowWaterTimeout = 30 * time.Second

// snowWaterStep saves the last days of snow water at every Alberta station, for the season chart
// (MEDI-496, ADR-0204). It reads no saved area, so any place near a station works. Every run saves: a rerun
// writes only the days with a newer reading.
type snowWaterStep struct {
	source snowpack.RecentReadings
	store  snowpack.StationWaterStore
	now    func() time.Time
	logger *slog.Logger
}

func (w snowWaterStep) run(ctx context.Context) {
	r, err := snowpack.SaveRecentWater(ctx, w.source, w.store, w.now(), w.logger)
	if err != nil {
		w.logger.Error("snow water: nothing was saved", "error", err)
		return
	}
	w.logger.Info("snow water: saved", "stations", r.Stations, "days_saved", r.DaysSaved,
		"stations_failed", r.Failed, "stations_left", r.Left)
}

// openSnowWater builds the step over Alberta's stations and Firestore.
func openSnowWater(s settings, a adapters) snowWaterStep {
	return snowWaterStep{source: absnow.NewClient(s.logger, s.userAgent), store: firestorestationwater.New(a.client, time.Now),
		now: time.Now, logger: s.logger}
}
