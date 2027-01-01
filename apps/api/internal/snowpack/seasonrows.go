package snowpack

import (
	"errors"
	"fmt"
	"time"
)

// ErrInvalidSeasonRange means the dates are not YYYY-MM-DD, are out of order or are not in the season.
var ErrInvalidSeasonRange = errors.New("the range must be two dates in order, YYYY-MM-DD, in this season")

// SeasonRows is some of a season's days, with the past seasons lined up to them, as the forecast page's season
// chart draws them (MEDI-833).
type SeasonRows struct {
	Days []SeasonDay
	// Past has one entry per season of PastSeasons, in that order: its water on the calendar day of each of
	// Days, nil when missing. February 29 is nil in a season without one.
	Past [][]*float64
}

// Weekly returns every seventh day from October 1, and the newest day with a reading.
func (s *SnowSeason) Weekly() SeasonRows {
	days := s.chartDays()
	newest := -1
	for i, d := range days {
		if d.WaterIn != nil {
			newest = i
		}
	}
	return s.rows(days, func(i int) bool { return i%7 == 0 || i == newest })
}

// Daily returns every day from from to to, both YYYY-MM-DD and included, or ErrInvalidSeasonRange.
func (s *SnowSeason) Daily(from, to string) (SeasonRows, error) {
	days := s.chartDays()
	first, last := -1, -1
	for i, d := range days {
		if d.Date == from {
			first = i
		}
		if d.Date == to {
			last = i
		}
	}
	if first < 0 || last < first {
		start := seasonStart(s.Season)
		return SeasonRows{}, fmt.Errorf("%w, %s to %s", ErrInvalidSeasonRange, start.Format(dateLayout),
			seasonStart(s.Season+1).AddDate(0, 0, -1).Format(dateLayout))
	}
	return s.rows(days, func(i int) bool { return i >= first && i <= last }), nil
}

// chartDays is Days with the summary's figures on the summary's day. The summary is kept for an hour and the
// history for six, so the summary can be a day ahead. The web's chart does the same (seasonChart in
// apps/web/app/forecast/season-snowpack.ts).
func (s *SnowSeason) chartDays() []SeasonDay {
	days := append([]SeasonDay{}, s.Days...)
	for i := range days {
		if days[i].Date == s.Summary.Date {
			water, normal := s.Summary.WaterIn, s.Summary.NormalIn
			days[i].WaterIn, days[i].NormalIn = &water, &normal
		}
	}
	return days
}

func (s *SnowSeason) rows(days []SeasonDay, keep func(i int) bool) SeasonRows {
	out := SeasonRows{Days: []SeasonDay{}, Past: make([][]*float64, len(s.PastSeasons))}
	for i, d := range days {
		if !keep(i) {
			continue
		}
		out.Days = append(out.Days, d)
		for j, past := range s.PastSeasons {
			out.Past[j] = append(out.Past[j], past.waterOn(d.Date))
		}
	}
	return out
}

// waterOn is the past season's water on the calendar day of date, a day of another season.
func (p PastSeason) waterOn(date string) *float64 {
	d, err := time.Parse(dateLayout, date)
	if err != nil {
		return nil
	}
	start := seasonStart(p.Season)
	year := p.Season
	if d.Month() >= time.October {
		year = p.Season - 1
	}
	same := time.Date(year, d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
	if same.Month() != d.Month() {
		return nil // February 29 in a season without one.
	}
	if i := int(same.Sub(start).Hours() / 24); i < len(p.WaterIn) {
		return p.WaterIn[i]
	}
	return nil
}
