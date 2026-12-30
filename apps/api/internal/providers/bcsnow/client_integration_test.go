//go:build integration

package bcsnow

import (
	"log/slog"
	"os"
	"testing"
)

// TestClient_Integration asks the real British Columbia source and logs what came back, to check the
// samples in testdata still match the live shape.
func TestClient_Integration(t *testing.T) {
	c := NewClient(slog.New(slog.NewTextHandler(os.Stderr, nil)), "medi-integration-test")
	stations, err := c.Stations()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d active stations; first %+v", len(stations), stations[0])
	readings, err := c.Readings()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("readings for %d stations, fetched %v", len(readings.Stations), readings.FetchedAt)
	days, err := c.DailyWater(stations[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d days of water for %s", len(days), stations[0].ID)
	// Mount Revelstoke: 371 mm against a median of 549.5 mm on 2026-12-28, 32 years (MEDI-474).
	history, err := c.WaterHistory("2A06P")
	if err != nil {
		t.Fatal(err)
	}
	if len(history) > 0 {
		t.Logf("%d days of record for 2A06P, %s to %s", len(history), history[0].Date, history[len(history)-1].Date)
	}
}
