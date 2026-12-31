package snowpack

import (
	"errors"
	"testing"
	"time"
)

// rowsSeason is a season whose water on each day is the day's number from October 1 up to measured days, with
// past seasons whose water is the day's number plus 100.
func rowsSeason(season, measured int, past ...int) *SnowSeason {
	s := &SnowSeason{Season: season}
	for i := range seasonLength(season) {
		d := SeasonDay{Date: seasonStart(season).AddDate(0, 0, i).Format(dateLayout)}
		if i < measured {
			d.WaterIn = f64(float64(i))
		}
		s.Days = append(s.Days, d)
	}
	for _, p := range past {
		ps := PastSeason{Season: p}
		for i := range seasonLength(p) {
			ps.WaterIn = append(ps.WaterIn, f64(float64(100+i)))
		}
		s.PastSeasons = append(s.PastSeasons, ps)
	}
	return s
}

func TestWeekly_EverySeventhDayAndTheNewestReadingWithTheSummarysFigures(t *testing.T) {
	s := rowsSeason(2027, 90, 2026)
	// The summary is a day ahead of the history, as on the site for up to 6 hours.
	s.Summary = SnowpackSummary{Date: "2026-12-30", WaterIn: 11.8, NormalIn: 9.5}
	got := s.Weekly()
	if len(got.Days) != 54 || got.Days[0].Date != "2026-10-01" || got.Days[1].Date != "2026-10-08" {
		t.Fatalf("%d days, from %s, then %s", len(got.Days), got.Days[0].Date, got.Days[1].Date)
	}
	newest := got.Days[13]
	if newest.Date != "2026-12-30" || !eq(newest.WaterIn, 11.8) || !eq(newest.NormalIn, 9.5) || !eq(got.Past[0][13], 190) {
		t.Errorf("the newest day = %+v, past %v", newest, deref(got.Past[0][13]))
	}
	if got.Days[14].Date != "2026-12-31" || got.Days[14].WaterIn != nil {
		t.Errorf("the next week = %+v, want December 31 with no water", got.Days[14])
	}
	if s.Days[90].WaterIn != nil {
		t.Error("the cached season was changed")
	}
}

// The web lines past seasons up by calendar date (alignPast in season-snowpack.ts): March 1 meets March 1.
func TestDaily_PastSeasonsLineUpByCalendarDateAcrossLeapYears(t *testing.T) {
	leap := rowsSeason(2028, 0, 2027, 2024)
	got, err := leap.Daily("2028-02-28", "2028-03-01")
	if err != nil || len(got.Days) != 3 {
		t.Fatalf("%+v, %v", got, err)
	}
	if !eq(got.Past[0][0], 250) || got.Past[0][1] != nil || !eq(got.Past[0][2], 251) {
		t.Errorf("a season with no February 29 = %v %v %v", deref(got.Past[0][0]), deref(got.Past[0][1]), deref(got.Past[0][2]))
	}
	if !eq(got.Past[1][0], 250) || !eq(got.Past[1][1], 251) || !eq(got.Past[1][2], 252) {
		t.Errorf("a season with one = %v %v %v", deref(got.Past[1][0]), deref(got.Past[1][1]), deref(got.Past[1][2]))
	}
	got, err = rowsSeason(2027, 0, 2024).Daily("2027-02-28", "2027-03-01")
	if err != nil || len(got.Days) != 2 || !eq(got.Past[0][0], 250) || !eq(got.Past[0][1], 252) {
		t.Errorf("in a season with no February 29 = %+v, %v", got, err)
	}
}

func TestDaily_RefusesARangeOutsideTheSeasonOrBackwards(t *testing.T) {
	s := rowsSeason(2027, 0)
	for _, r := range [][2]string{{"2026-09-30", "2026-10-02"}, {"2027-09-30", "2027-10-01"}, {"2026-12-02", "2026-12-01"}, {"December", "2026-12-01"}} {
		if _, err := s.Daily(r[0], r[1]); !errors.Is(err, ErrInvalidSeasonRange) {
			t.Errorf("%v: %v, want ErrInvalidSeasonRange", r, err)
		}
	}
	if got, err := s.Daily("2026-10-01", "2027-09-30"); err != nil || len(got.Days) != 365 {
		t.Errorf("the whole season: %d days, %v", len(got.Days), err)
	}
}

func TestSummaryReadingAt_TheMidnightThatEndsASNOTELDayAndUnknownElsewhere(t *testing.T) {
	zone := time.FixedZone("UTC-8", -8*3600)
	fetched := time.Date(2026, 12, 30, 15, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		network, date string
		want          time.Time
	}{
		"SNOTEL yesterday": {NetworkSNOTEL, "2026-12-29", time.Date(2026, 12, 30, 8, 0, 0, 0, time.UTC)},
		"SNOTEL today":     {NetworkSNOTEL, "2026-12-30", time.Time{}},
		"British Columbia": {NetworkBC, "2026-12-29", time.Time{}},
		"Alberta":          {NetworkAB, "2026-12-29", time.Time{}},
	} {
		sum := SnowpackSummary{Station: Station{Network: c.network, timeZone: zone}, Date: c.date, FetchedAt: fetched}
		if got := sum.ReadingAt(); !got.Equal(c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
