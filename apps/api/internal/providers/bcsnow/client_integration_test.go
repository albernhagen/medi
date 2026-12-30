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
}
