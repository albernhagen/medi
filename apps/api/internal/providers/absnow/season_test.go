package absnow

import (
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"medi/internal/snowpack"
)

// noSNOTEL is a SNOTEL side with no station, so the answer comes from Alberta.
type noSNOTEL struct{}

func (noSNOTEL) ListStations() ([]snowpack.Station, error) { return nil, nil }
func (noSNOTEL) RecentWater(snowpack.Station, string, string) (snowpack.RecentWater, error) {
	return snowpack.RecentWater{}, errors.New("no SNOTEL station")
}
func (noSNOTEL) WaterRecord(snowpack.Station, string) (snowpack.WaterRecord, error) {
	return snowpack.WaterRecord{}, errors.New("no SNOTEL station")
}

// TestGetSnowSeason_NearBanffAnswersFromSunshineVillage runs the season service on this adapter, the real
// data file and the sample file: the ticket's hand-check of December 29, 2026, 179 mm against a median of
// 257.7 mm over 38 years, 69%.
func TestGetSnowSeason_NearBanffAnswersFromSunshineVillage(t *testing.T) {
	src := newSource(t)
	now := sampleNow
	svc := snowpack.NewSeasonServiceWithNetworks(noSNOTEL{}, noSNOTEL{}, nil, testClient(src, &now), nil,
		slog.New(slog.DiscardHandler), func() time.Time { return now })
	got, err := svc.GetSnowSeason(banffLat, banffLon)
	if err != nil {
		t.Fatal(err)
	}
	sum := got.Summary
	if sum.Station.ID != "05BB803" || sum.Station.Network != snowpack.NetworkAB || sum.Station.Name != "Sunshine Village" {
		t.Fatalf("station = %+v, want Sunshine Village", sum.Station)
	}
	if sum.Date != "2026-12-29" || sum.PercentOfNormal == nil || *sum.PercentOfNormal != 69 {
		t.Errorf("summary = %s, %v in against %v in, %v%%; want 2026-12-29 at 69%%", sum.Date, sum.WaterIn, sum.NormalIn, sum.PercentOfNormal)
	}
	if sum.WaterIn != 7.0 || sum.NormalIn != 10.1 {
		t.Errorf("water %v in against %v in, want 7.0 (179 mm) against 10.1 (257.7 mm)", sum.WaterIn, sum.NormalIn)
	}
	if sum.Normal.Years == nil || *sum.Normal.Years != 38 || sum.Normal.Period != "all years on record" {
		t.Errorf("normal = %+v, want all years on record, 38 years", sum.Normal)
	}
	if !strings.Contains(sum.Source.Name, "Government of Alberta") || !strings.Contains(sum.Source.Name, "CanSWE") {
		t.Errorf("source = %q, want the Government of Alberta and CanSWE credited", sum.Source.Name)
	}
	if got.Season != 2027 {
		t.Errorf("season = %d, want 2027 (2026-27)", got.Season)
	}
	// Only the last 5 days are published: earlier days of this season, and December 27 with no reading, are
	// missing, never 0. The normal is still there for every day.
	for _, d := range got.Days {
		switch d.Date {
		case "2026-12-01", "2026-12-24", "2026-12-27", "2026-12-30":
			if d.WaterIn != nil {
				t.Errorf("%s water = %v, want missing", d.Date, *d.WaterIn)
			}
			if d.NormalIn == nil {
				t.Errorf("%s has no normal", d.Date)
			}
		case "2026-12-29":
			if d.WaterIn == nil || *d.WaterIn != 7.0 {
				t.Errorf("Dec 29 water = %v, want 7.0", d.WaterIn)
			}
		}
	}
	// Past seasons stop at 2024-25: the data file has no 2025-26.
	for _, ps := range got.PastSeasons {
		if ps.Season > 2025 {
			t.Errorf("past season %d, want none after 2025", ps.Season)
		}
	}
	if len(got.PastSeasons) == 0 || got.PastSeasons[0].Season != 2025 {
		t.Errorf("newest past season = %+v, want 2025", got.PastSeasons)
	}
}
