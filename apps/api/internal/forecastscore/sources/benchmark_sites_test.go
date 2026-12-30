package sources

import (
	"testing"

	"medi/internal/forecastscore"
	"medi/internal/measuredwater"
)

// The benchmark page scores the same places the nightly job records: the two lists must hold the same
// points in the same order, so a site added to one is not left out of the other.
func TestBenchmarkSites_MatchTheNightlyJobsSites(t *testing.T) {
	scored, recorded := forecastscore.BenchmarkSites, measuredwater.BenchmarkSites
	if len(scored) != len(recorded) {
		t.Fatalf("%d scored sites, %d recorded", len(scored), len(recorded))
	}
	ids := map[string]bool{}
	for i, s := range scored {
		r := recorded[i]
		if s.Latitude != r.Latitude || s.Longitude != r.Longitude {
			t.Errorf("site %d: scored at %v, %v; recorded at %v, %v", i, s.Latitude, s.Longitude, r.Latitude, r.Longitude)
		}
		if s.ID == "" || s.Name == "" || ids[s.ID] {
			t.Errorf("site %d: id %q, name %q: want a unique id and a name", i, s.ID, s.Name)
		}
		ids[s.ID] = true
	}
}
