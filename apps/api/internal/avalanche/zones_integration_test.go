//go:build integration

package avalanche

import (
	"log/slog"
	"os"
	"testing"
)

// TestZonesService_Integration asks the real avalanche.org and Avalanche Canada for their zones.
func TestZonesService_Integration(t *testing.T) {
	s := NewZonesService(slog.New(slog.NewTextHandler(os.Stderr, nil)), "medi-integration-test")
	m, err := s.GetZones()
	if err != nil {
		t.Fatal(err)
	}
	count, rated := map[string]int{}, map[string]int{}
	for _, z := range m.Zones {
		count[z.Source]++
		if z.Danger.Rated() {
			rated[z.Source]++
		}
		if z.ID == "" || z.Center == "" || z.Zone == "" || len(z.Polygons) == 0 {
			t.Errorf("zone is missing a field: %s %q %q", z.Source, z.ID, z.Zone)
		}
	}
	for _, src := range m.Sources {
		t.Logf("%s (%s): %d zones, %d rated, failed %v, stale %v", src.Name, src.URL, count[src.ID], rated[src.ID], src.Failed, src.Stale)
		if src.Failed || src.Stale {
			t.Errorf("source %s did not answer", src.ID)
		}
	}
	if count[ZoneSourceAvalancheOrg] < 50 || count[ZoneSourceAvalancheCanada] < 15 {
		t.Errorf("zones by source = %v", count)
	}
}
