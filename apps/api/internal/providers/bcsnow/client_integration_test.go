//go:build integration

package bcsnow

import (
	"log/slog"
	"os"
	"testing"
	"time"

	"medi/internal/benchmark"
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

// TestWaterBetween_Integration reads Glacier NP Rogers Pass Lower from the live files, across the start of
// this water year. It is the first check of the precipitation archive's name, size and shape (R-MEDI-366).
func TestWaterBetween_Integration(t *testing.T) {
	c := NewClient(slog.New(slog.NewTextHandler(os.Stderr, nil)), "medi-integration-test")
	yesterday := time.Now().UTC().AddDate(0, 0, -1)
	yearStart := time.Date(yesterday.Year(), time.October, 1, 0, 0, 0, 0, time.UTC)
	if yesterday.Before(yearStart) {
		yearStart = yearStart.AddDate(-1, 0, 0)
	}
	check := func(name string, from, to time.Time) {
		t.Helper()
		days, err := c.WaterBetween(benchmark.RogersPassStationID, from.Format(dateLayout), to.Format(dateLayout))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			return
		}
		if want := int(to.Sub(from).Hours()/24) + 1; len(days) != want {
			t.Errorf("%s: got %d days, want %d", name, len(days), want)
		}
		water, precip := 0, 0
		for _, d := range days {
			if d.WaterIn != nil {
				water++
			}
			if d.PrecipIn != nil {
				precip++
			}
		}
		t.Logf("%s: %d days, %d with snow water, %d with precipitation", name, len(days), water, precip)
		if water == 0 || precip == 0 {
			t.Errorf("%s: want at least one day of each value", name)
		}
	}
	check("this season", yearStart, yesterday)
	check("last January", time.Date(yearStart.Year(), time.January, 1, 0, 0, 0, 0, time.UTC),
		time.Date(yearStart.Year(), time.January, 31, 0, 0, 0, 0, time.UTC))
	check("across October 1", yearStart.AddDate(0, 0, -30), yesterday)
}
