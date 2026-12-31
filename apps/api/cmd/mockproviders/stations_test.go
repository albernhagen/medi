package main

import (
	"encoding/csv"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"medi/internal/mockseason"
	"medi/internal/providers/absnow"
	"medi/internal/providers/bcsnow"
	"medi/internal/snowpack"
)

func day(year int, month time.Month, date int) time.Time {
	return time.Date(year, month, date, 0, 0, 0, 0, time.UTC)
}

func TestAStationsSnowBuildsThroughWinterAndMeltsBySummer(t *testing.T) {
	for _, s := range append(append([]station{}, snotelStationList...), bcStationList...) {
		days := s.between(day(2025, time.October, 1), day(2026, time.September, 30), day(2026, time.December, 1))
		if len(days) != 365 {
			t.Fatalf("%s: %d days, want 365", s.name, len(days))
		}
		october, january, april, august := days[5].wteq, days[100].wteq, days[195].wteq, days[320].wteq
		if october != 0 || january <= 0 || april <= january || august != 0 {
			t.Errorf("%s: snow water in October %v, January %v, April %v, August %v", s.name, october, january, april, august)
		}
	}
}

// The page asks for one day in several ranges. Each must give the same reading.
func TestADaysReadingDoesNotDependOnTheRangeAskedFor(t *testing.T) {
	s, today := snotelStationList[0], day(2026, time.December, 31)
	whole := s.between(day(2024, time.October, 1), today, today)
	for _, begin := range []time.Time{day(2025, time.February, 10), day(2025, time.October, 1), day(2026, time.December, 30)} {
		for _, end := range []time.Time{day(2026, time.December, 30), today, today.AddDate(0, 0, 5)} {
			part := s.between(begin, end, today)
			from := int(begin.Sub(whole[0].date).Hours() / 24)
			if len(part) == 0 || part[len(part)-1].date.After(today) {
				t.Fatalf("%v to %v: %d days", begin, end, len(part))
			}
			for i := range part {
				if part[i] != whole[from+i] {
					t.Fatalf("%v to %v: %+v, want %+v", begin, end, part[i], whole[from+i])
				}
			}
		}
	}
}

// Every British Columbia file has a row for each hour or day up to now, on the first day of a season, in a leap
// year and at a season's end.
func TestBritishColumbiasFilesReachTheirLastRowOnAnyDay(t *testing.T) {
	for _, now := range []time.Time{
		time.Date(2027, time.October, 1, 0, 5, 0, 0, time.UTC),
		time.Date(2028, time.February, 29, 15, 0, 0, 0, time.UTC),
		time.Date(2028, time.September, 30, 23, 30, 0, 0, time.UTC),
	} {
		p, err := newProxy(theProxy.recorded, func() time.Time { return now })
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.close)
		season := mockseason.SeasonStart(day(now.Year(), now.Month(), now.Day()))
		for name, file := range bcFiles {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.SetPathValue("file", name)
			w := httptest.NewRecorder()
			p.bcReadings(w, r)
			rows, err := csv.NewReader(w.Body).ReadAll()
			if err != nil || len(rows) < 2 {
				t.Fatalf("%v %s: %d rows, %v", now, name, len(rows), err)
			}
			want := now.Truncate(time.Hour)
			if !file.hourly {
				want = day(now.Year(), now.Month(), now.Day())
			}
			if file.pastSeasons > 0 {
				want = season.AddDate(0, 0, -1)
				if file.hourly {
					want = season.Add(-time.Hour)
				}
			}
			if got := rows[len(rows)-1][0]; got != want.Format("2006-01-02 15:04") {
				t.Errorf("%v %s: the last row is %s, want %v", now, name, got, want)
			}
		}
	}
}

// The stations of the two areas with a stored history measure the same winter: the dry spell, the storm cycle and
// the thaw day.
func TestTheStationsMeasureTheStoredSeason(t *testing.T) {
	for _, s := range []station{snotelStationList[0], bcStationList[0]} {
		days := s.between(day(2026, time.October, 1), day(2026, time.December, 31), day(2026, time.December, 31))
		on := func(month time.Month, date int) reading {
			return days[int(day(2026, month, date).Sub(days[0].date).Hours()/24)]
		}
		if before, after := on(time.November, 13), on(time.December, 7); after.snwd > before.snwd || after.wteq != before.wteq {
			t.Errorf("%s: snow fell in the dry spell: %+v, then %+v", s.name, before, after)
		}
		fell := 0.0
		for date := 9; date <= 11; date++ {
			fell += on(time.December, date).snwd - on(time.December, date-1).snwd
		}
		if fell < 15 || fell > 40 {
			t.Errorf("%s: %v inches of snow in the storm's 3 days", s.name, fell)
		}
		for date := 8; date <= 31; date++ {
			if high := on(time.December, date).tmax; (high > 32) != (date == 20) {
				t.Errorf("%s: a high of %v on December %d", s.name, high, date)
			}
		}
	}
}

// GET /history's station part, through the real clients: every day of the stored season has a reading, on any day of
// the year. British Columbia has only the snow water of the seasons before this one.
func TestTheStationsHaveEveryDayOfTheStoredSeason(t *testing.T) {
	mustNotMissAny(t)
	bc := bcsnow.NewClient(quiet, userAgent)
	stations := snowpack.NewHistoryService(snowpack.NewService(quiet, userAgent, bc), bc, absnow.NewClient(quiet, userAgent), noStationWater{}, quiet, userAgent)
	// The day before yesterday is over in every station's time zone.
	end := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, -2)
	from := mockseason.SeasonStart(end.AddDate(0, 0, -84))
	for i, want := range []string{"713", "2A34P"} {
		area := mockseason.Areas[i]
		for first := from; !first.After(end); first = first.AddDate(0, 0, 250) {
			last := first.AddDate(0, 0, 249)
			if last.After(end) {
				last = end
			}
			got, err := stations.GetStationHistory(area.Latitude, area.Longitude, first.Format(time.DateOnly), last.Format(time.DateOnly))
			if err != nil || got.Station.ID != want {
				t.Fatalf("%s: %+v, %v", area.Name, got, err)
			}
			for _, d := range got.Days {
				if d.WaterIn == nil {
					t.Errorf("%s has no reading on %s", area.Name, d.Date)
				}
			}
		}
	}
}
