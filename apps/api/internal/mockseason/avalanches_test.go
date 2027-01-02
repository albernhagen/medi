package mockseason

import (
	"testing"
	"time"

	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/memorylog"
)

// The next ticket's map shows both kinds of answer from the same stack.
func TestSeedMap_GivesTheMapSinglePointsAndGroups(t *testing.T) {
	store, now := memorylog.New(), noon(2026, time.December, 31)
	for range 2 {
		if err := SeedMap(t.Context(), store, now); err != nil {
			t.Fatal(err)
		}
	}
	count := map[string]map[int]int{}
	for source := range slopes {
		count[source] = map[int]int{}
		for _, season := range []int{2025, 2026} {
			entries, _, err := store.Season(t.Context(), source, season, avalanchelog.Access{CAIC: true})
			if err != nil {
				t.Fatal(err)
			}
			count[source][season] = len(entries)
		}
		if count[source][2025] <= avalanchelog.MaxFeatures || count[source][2026] == 0 || count[source][2026] > avalanchelog.MaxFeatures/2 {
			t.Errorf("%s has %v avalanches a season; want last season's grouped and this one's not", source, count[source])
		}
	}
	for _, r := range slides(now) {
		for _, kept := range [][2]float64{{51.3009, -117.5195}, {50.1, -122.95}, {39.7982, -105.7770}} {
			if avalanchelog.DistanceKm(kept[0], kept[1], r.Latitude, r.Longitude) <= avalanchelog.RadiusKm {
				t.Fatalf("%s is within 50 km of %v", r.SourceID, kept)
			}
		}
		if r.ObservedOn > "2026-12-23" {
			t.Fatalf("%s is in the days that a collection reads again", r.SourceID)
		}
	}
	if state, _ := store.State(t.Context(), avalanchelog.CAIC); state.CollectedAt.IsZero() || now.Sub(state.CollectedAt) <= avalanchelog.FreshFor {
		t.Errorf("CAIC's state is %+v; want it read, but stale", state)
	}
}
