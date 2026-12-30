package main

import (
	"context"
	"fmt"
	"time"

	"medi/internal/digest/firestorebackfill"
	"medi/internal/forecastcheck/firestorerecords"
	"medi/internal/measuredwater/firestorewater"
	"medi/internal/waterfactor"
)

// models are the forecast's models in the page's order. A stored factor and the backfilled history use
// Open-Meteo's name; the daily forecast records use Medi's own ID.
var models = []struct{ name, recordID string }{
	{"ncep_nbm_conus", "NcepNbmConus"},
	{"ecmwf_ifs", "EcmwIfs"},
	{"ecmwf_aifs025_single", "EcmwfAifs025Single"},
	{"gfs_seamless", "GfsSeamless"},
	{"ncep_aigfs025", "NcepAigfs025"},
	{"gem_seamless", "GemSeamless"},
	{"icon_seamless", "IconSeamless"},
	{"ncep_rrfs_conus", "NcepRrfsConus"},
}

func modelNames() []string {
	names := make([]string, len(models))
	for i, m := range models {
		names[i] = m.name
	}
	return names
}

// storedHistory adapts the three Firestore collections of daily water to waterfactor.History. Every call it
// makes is a read.
type storedHistory struct {
	measured *firestorewater.Store
	records  *firestorerecords.Store
	backfill *firestorebackfill.Store
}

var _ waterfactor.History = storedHistory{}

func (h storedHistory) MeasuredWater(ctx context.Context, station string, dates []string) (map[string]float64, error) {
	return h.measured.Water(ctx, station, dates)
}

// ForecastWater takes a model's value for a date from the forecast record made LeadDays before it. Where
// there is none, it takes the backfilled history's: the records started late, and the history covers only
// the days before a point was first backfilled.
func (h storedHistory) ForecastWater(ctx context.Context, p waterfactor.Point, dates []string) (map[string]map[string]float64, error) {
	issued := make([]string, len(dates))
	for i, d := range dates {
		day, err := time.Parse(time.DateOnly, d)
		if err != nil {
			return nil, err
		}
		issued[i] = day.AddDate(0, 0, -waterfactor.LeadDays).Format(time.DateOnly)
	}
	records, err := h.records.WaterAhead(ctx, p.LatE2, p.LonE2, issued, waterfactor.LeadDays)
	if err != nil {
		return nil, fmt.Errorf("daily forecast records: %w", err)
	}
	history, err := h.backfill.WaterAhead(ctx, fmt.Sprintf("%d_%d", p.LatE2, p.LonE2), waterfactor.LeadDays)
	if err != nil {
		return nil, fmt.Errorf("backfilled history: %w", err)
	}
	out := make(map[string]map[string]float64, len(models))
	for _, m := range models {
		days := map[string]float64{}
		for i, d := range dates {
			if v, ok := records[issued[i]][m.recordID]; ok {
				days[d] = v
			} else if v, ok := history[m.name][d]; ok {
				days[d] = v
			}
		}
		out[m.name] = days
	}
	return out, nil
}
