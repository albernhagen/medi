package mockseason

import (
	"context"
	"fmt"
	"math"
	"time"

	"medi/internal/avalanchelog"
)

// slopes are where the made-up avalanches of the map ran, by source. Avalanche Canada's are more than 50 km from
// Rogers Pass and Whistler, and CAIC's from Berthoud Pass, so the made-up reports there stay the only ones.
var slopes = map[string][]struct{ lat, lon float64 }{
	avalanchelog.AvalancheCanada: {{49.45, -117.1}, {49.5, -114.9}, {51.45, -116.2}, {52.8, -119.3}},
	avalanchelog.CAIC:            {{37.85, -107.7}, {38.95, -107.0}, {39.05, -106.5}, {40.5, -105.9}},
}

const (
	// slidesADay is each source's avalanches on a day from November 15 to April 30. A whole season then has more
	// than avalanchelog.MaxFeatures from each source, and a month fewer.
	slidesADay = 4
	// restingDays are the last days without any: the API would hide Avalanche Canada's as removed, because the
	// stand-in for its site doesn't have them.
	restingDays = 8
)

// SeedMap stores this season's and last season's made-up avalanches for GET /avalanche/map, with a store that
// CAIC's readers find just too old. A later run adds the days since.
func SeedMap(ctx context.Context, store avalanchelog.Store, now time.Time) error {
	if err := store.Save(ctx, slides(now)); err != nil {
		return err
	}
	return store.UpdateState(ctx, avalanchelog.CAIC, func(state avalanchelog.State) (avalanchelog.State, bool) {
		// Collecting starts with the first read when MEDI_CAIC_COLLECT is on. When it is off, the avalanches
		// are shown as stale and not as a source that was never read.
		first := state.CollectedAt.IsZero()
		state.CollectedAt = now.Add(-31 * time.Minute)
		return state, first
	})
}

func slides(now time.Time) []avalanchelog.Report {
	pick := func(share float64, from []string) string { return from[int(share*float64(len(from)))] }
	last := now.UTC().Truncate(24*time.Hour).AddDate(0, 0, -restingDays)
	var out []avalanchelog.Report
	for day := SeasonStart(now.UTC()).AddDate(-1, 0, 0); !day.After(last); day = day.AddDate(0, 0, 1) {
		if d := seasonDay(day); d < 45 || day.Month() >= time.May && day.Month() < time.October {
			continue
		}
		for source, places := range slopes {
			for i := range slidesADay {
				date := day.Format(time.DateOnly)
				share := func(what string) float64 { return Share(what, source, date, i) }
				size := 1 + math.Floor(share("size")*share("size again")*8)/2
				out = append(out, avalanchelog.Report{
					Source: source, SourceID: fmt.Sprintf("made-up-%s-%d", date, i), URL: "https://example.com/made-up-avalanche",
					ObservedOn: date, Latitude: places[i].lat + 0.3*(share("lat")-0.5), Longitude: places[i].lon + 0.4*(share("lon")-0.5),
					Title: "Made-up avalanche", Region: "Made up", Text: "Made up for testing. No such avalanche ran.",
					Activities: []string{}, Instability: []string{}, SawAvalanche: true, CollectedAt: now,
					Avalanches: []avalanchelog.Avalanche{{
						DestructiveSize: &size,
						Trigger:         pick(share("trigger"), []string{avalanchelog.TriggerNatural, avalanchelog.TriggerNatural, avalanchelog.TriggerPerson, avalanchelog.TriggerExplosive}),
						Type:            avalanchelog.TypeSlab,
						Problem:         pick(share("problem"), []string{avalanchelog.ProblemStormSlab, avalanchelog.ProblemWindSlab, avalanchelog.ProblemPersistentSlab}),
						// Mostly on the shady side.
						Aspects:    []string{pick(share("aspect")*share("aspect again"), []string{"NE", "N", "E", "NW", "SE", "W", "S", "SW"})},
						Elevations: []string{pick(share("band"), []string{avalanchelog.AboveTreeline, avalanchelog.AboveTreeline, avalanchelog.NearTreeline, avalanchelog.BelowTreeline})},
					}},
				})
			}
		}
	}
	return out
}
