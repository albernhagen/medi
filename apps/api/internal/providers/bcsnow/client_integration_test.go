//go:build integration

package bcsnow

import (
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"medi/internal/benchmark"
	"medi/internal/livetest"
)

func TestMain(m *testing.M) { livetest.Main(m) }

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

// TestDailySeason_Integration checks that the depth, water and temperature files start on October 1, so a
// station's whole season can be shown by day (MEDI-682). Water and temperature are checked on 2A06P, Mount
// Revelstoke. The province's depth file has no depth for that station, so depth is checked on 1A01P, Yellowhead
// Lake (MEDI-894).
func TestDailySeason_Integration(t *testing.T) {
	c := NewClient(slog.New(slog.NewTextHandler(os.Stderr, nil)), "medi-integration-test")
	revelstoke, err := c.DailySeason("2A06P")
	if err != nil {
		t.Fatal(err)
	}
	yellowhead, err := c.DailySeason("1A01P")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("2A06P: %d days, water from %s, temperature from %s; 1A01P: %d days, depth from %s",
		len(revelstoke.Days), revelstoke.WaterFrom, revelstoke.TempFrom, len(yellowhead.Days), yellowhead.DepthFrom)
	for _, from := range []string{yellowhead.DepthFrom, revelstoke.WaterFrom, revelstoke.TempFrom} {
		if !strings.HasSuffix(from, "-10-01") {
			t.Errorf("a file starts on %q, want October 1", from)
		}
	}
}

// TestWaterBetween_Integration reads Rogers Pass from the real files, the 71 MB precipitation archive included
// (41 seconds on 2026-12-31), and checks that days came back with both values.
func TestWaterBetween_Integration(t *testing.T) {
	c := NewClient(slog.New(slog.NewTextHandler(os.Stderr, nil)), "medi-integration-test")
	yesterday := time.Now().UTC().AddDate(0, 0, -1)
	season := time.Date(yesterday.Year(), time.October, 1, 0, 0, 0, 0, time.UTC)
	if yesterday.Before(season) {
		season = season.AddDate(-1, 0, 0)
	}
	// January of the season before this one is always in the archives.
	january := time.Date(season.Year(), time.January, 1, 0, 0, 0, 0, time.UTC)
	for _, r := range []struct {
		name     string
		from, to time.Time
	}{
		{"this season", season, yesterday},
		{"last season's January", january, january.AddDate(0, 0, 30)},
		{"across October 1", season.AddDate(0, 0, -30), yesterday},
	} {
		days, err := c.WaterBetween(benchmark.RogersPassStationID, r.from.Format(dateLayout), r.to.Format(dateLayout))
		if err != nil {
			t.Fatalf("%s: %v", r.name, err)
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
		t.Logf("%s: %d days, %d with snow water, %d with precipitation", r.name, len(days), water, precip)
		if want := int(r.to.Sub(r.from).Hours()/24) + 1; len(days) != want {
			t.Errorf("%s: %d days, want %d", r.name, len(days), want)
		}
		if water == 0 || precip == 0 {
			t.Errorf("%s: %d days with snow water and %d with precipitation, want some of each", r.name, water, precip)
		}
	}
}
