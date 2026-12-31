package summary

import (
	"slices"
	"strings"
	"time"

	"medi/internal/avalanche"
)

const (
	// HistoryDays is how many past days the bundle holds (MEDI-688, ADR-0308).
	HistoryDays = 7
	// MinTrendDays is how many of them must have data before the summary may speak of a trend.
	MinTrendDays = 3

	// TrendAvailable, TrendNone and TrendNoCurrent are the values of HistorySection's trends.
	TrendAvailable = "available"
	TrendNone      = "no trend is available: fewer than 3 of the days have data"
	// TrendNoCurrent is for danger only: without a rating now, past levels have nothing to be compared with.
	TrendNoCurrent = "no trend is available: there is no current danger rating, so past danger and problems are left out"
)

// HistorySource is what Medi stored about a point for past days, YYYY-MM-DD on the point's calendar, both
// ends included. It must not call an avalanche center or a weather model.
type HistorySource interface {
	RecentDays(latitude, longitude float64, from, to string) (*RecentHistory, error)
}

// RecentHistory is a source's answer. A day it leaves out has nothing stored.
type RecentHistory struct {
	// Station names the snow station the measured values come from; empty when there is none.
	Station string
	Days    []PastDay
}

// PastDay is one past day. A nil value is missing, never 0.
type PastDay struct {
	Date string
	// Avalanche is nil when no forecast is stored for the day.
	Avalanche                       *PastAvalanche
	NewSnowIn, DepthIn, LowF, HighF *float64
}

// PastAvalanche is the forecast a center issued for a past day.
type PastAvalanche struct {
	// Danger is nil when the forecast doesn't rate the day.
	Danger *avalanche.DangerRating
	// Problems are the names of the problems it listed. ProblemsUnknown means Medi stored the forecast without
	// reading them, so none here says nothing.
	Problems        []string
	ProblemsUnknown bool
}

// HistorySection is the days before the one the current avalanche forecast is for. It holds no distance to
// the station: that would differ between points that share a summary.
type HistorySection struct {
	Missing string `json:"missing,omitempty"`
	// AvalancheTrend is about danger and problems, StationTrend about snow and temperature. Each is
	// TrendAvailable or TrendNone; AvalancheTrend can also be TrendNoCurrent.
	AvalancheTrend string `json:"avalancheTrend"`
	StationTrend   string `json:"stationTrend"`
	Station        string `json:"station,omitempty"`
	// Days has HistoryDays entries, oldest first, or none when the section is missing.
	Days []HistoryDay `json:"days"`
	// ProblemRuns has one entry for each current problem; none without an avalanche trend.
	ProblemRuns []ProblemRun `json:"problemRuns"`
}

// HistoryDay is one past day. A nil value is missing, never 0.
type HistoryDay struct {
	Date string `json:"date"`
	// Danger is null when no stored forecast rates the day, never Low. Danger and Problems are null on every
	// day with TrendNoCurrent.
	Danger *HistoryDanger `json:"danger"`
	// Problems is null when no forecast is stored or its problems were never read, and empty when the forecast listed none.
	Problems []string `json:"problems"`
	// NewSnowIn, DepthIn, LowF and HighF were measured at the station.
	NewSnowIn *float64 `json:"newSnowIn"`
	DepthIn   *float64 `json:"depthIn"`
	LowF      *float64 `json:"lowF"`
	HighF     *float64 `json:"highF"`
}

// HistoryDanger is a past day's danger by elevation band.
type HistoryDanger struct {
	Upper  Band `json:"upper"`
	Middle Band `json:"middle"`
	Lower  Band `json:"lower"`
}

// ProblemRun is how long a current problem has been listed.
type ProblemRun struct {
	Name string `json:"name"`
	// FirstListed is the earliest of the section's days that lists it, or the current forecast's day.
	FirstListed string `json:"firstListed"`
	// DaysInARow counts back from the current forecast, which is day 1. A day whose problems aren't
	// known ends it: one with no stored forecast, or one stored without its problems.
	DaysInARow int `json:"daysInARow"`
	// MayBeLonger is true when Medi doesn't know the problems of the day before the run.
	MayBeLonger bool `json:"mayBeLonger"`
}

// history gathers the days before the bundle's avalanche forecast, for the exact point: rounding could move an
// area by a zone border into another zone's danger.
func (b *Builder) history(lat, lon float64, bundle *Bundle) HistorySection {
	empty := func(reason string) HistorySection {
		return HistorySection{Missing: reason, AvalancheTrend: TrendNone, StationTrend: TrendNone, Days: []HistoryDay{}, ProblemRuns: []ProblemRun{}}
	}
	if b.sources.History == nil {
		return empty(MissingNoSource)
	}
	before := forecastDay(bundle.Avalanche, bundle.Days, b.now(), bundle.TimeZone)
	dates := daysBefore(before, HistoryDays)
	h, err := b.sources.History.RecentDays(lat, lon, dates[0], dates[len(dates)-1])
	if err == nil && h == nil {
		err = errEmpty
	}
	if err != nil {
		return empty(missingReason(err))
	}
	if !ratesDay(bundle.Avalanche, before, bundle.Days, b.now(), bundle.TimeZone) {
		return withoutDanger(mapHistory(h, dates, before, nil))
	}
	return mapHistory(h, dates, before, bundle.Avalanche.Problems)
}

// withoutDanger leaves the past danger and problems out, so an old level can't stand in for a missing one.
func withoutDanger(s HistorySection) HistorySection {
	s.AvalancheTrend = TrendNoCurrent
	for i := range s.Days {
		s.Days[i].Danger, s.Days[i].Problems = nil, nil
	}
	return s
}

// ratesDay is whether the avalanche forecast is in force at now and rates a band on day. Unlike CurrentDanger
// it takes an evening forecast's rating for tomorrow, when day is tomorrow.
func ratesDay(av AvalancheSection, day string, days []string, now time.Time, zone string) bool {
	return inForce(av, now) && slices.ContainsFunc(av.DangerRatings, func(d DangerDay) bool {
		return max(d.Upper.Level, d.Middle.Level, d.Lower.Level) > 0 && ratingDay(av, d, days, now, zone) == day
	})
}

// forecastDay is the day the current avalanche forecast is for: today, or tomorrow for one a center issued this
// evening for the next day, as Colorado does. Without a forecast it is today.
func forecastDay(av AvalancheSection, days []string, now time.Time, zone string) string {
	if len(av.DangerRatings) == 0 {
		return days[0]
	}
	if ratingDay(av, av.DangerRatings[0], days, now, zone) == days[1] {
		return days[1]
	}
	return days[0]
}

// ratingDay is the date a rating is for. It is empty for an undated one that is for neither today nor tomorrow,
// or whose day can't be worked out.
func ratingDay(av AvalancheSection, d DangerDay, days []string, now time.Time, zone string) string {
	if d.Date != "" || av.PublishedAt == nil || av.ExpiresAt == nil {
		return d.Date
	}
	word, _ := avalanche.UndatedDay(d.ValidDay, *av.PublishedAt, *av.ExpiresAt, now, zone)
	switch word {
	case "current":
		return days[0]
	case "tomorrow":
		return days[1]
	}
	return ""
}

// daysBefore is the n days before day, oldest first.
func daysBefore(day string, n int) []string {
	d, _ := time.Parse(time.DateOnly, day) // the bundle's own day, always a date
	out := make([]string, n)
	for i := range out {
		out[i] = d.AddDate(0, 0, i-n).Format(time.DateOnly)
	}
	return out
}

// mapHistory puts the source's days in the bundle's shape, one for each of dates.
func mapHistory(h *RecentHistory, dates []string, before string, current []Problem) HistorySection {
	s := HistorySection{AvalancheTrend: TrendNone, StationTrend: TrendNone, Station: label(h.Station), ProblemRuns: []ProblemRun{}}
	byDate := map[string]PastDay{}
	for _, d := range h.Days {
		byDate[d.Date] = d
	}
	rated, measured := 0, 0
	for _, date := range dates {
		past := byDate[date]
		day := HistoryDay{Date: date, NewSnowIn: past.NewSnowIn, DepthIn: past.DepthIn, LowF: past.LowF, HighF: past.HighF}
		if past.NewSnowIn != nil || past.DepthIn != nil || past.LowF != nil || past.HighF != nil {
			measured++
		}
		if av := past.Avalanche; av != nil {
			if !av.ProblemsUnknown {
				day.Problems = labels(av.Problems, MaxProblems)
			}
			if d := av.Danger; d != nil {
				day.Danger = &HistoryDanger{Upper: band(d.Upper, d.UpperDetail), Middle: band(d.Middle, d.MiddleDetail), Lower: band(d.Lower, d.LowerDetail)}
				if max(day.Danger.Upper.Level, day.Danger.Middle.Level, day.Danger.Lower.Level) > 0 {
					rated++
				}
			}
		}
		s.Days = append(s.Days, day)
	}
	if measured >= MinTrendDays {
		s.StationTrend = TrendAvailable
	}
	if rated < MinTrendDays {
		return s
	}
	s.AvalancheTrend = TrendAvailable
	for _, p := range current {
		same := func(r ProblemRun) bool { return r.Name == p.Name }
		if p.Name != "" && !slices.ContainsFunc(s.ProblemRuns, same) {
			s.ProblemRuns = append(s.ProblemRuns, problemRun(p.Name, byDate, dates, before))
		}
	}
	return s
}

// problemRun counts back from the current forecast, which lists the problem and is for the day after dates.
func problemRun(name string, byDate map[string]PastDay, dates []string, before string) ProblemRun {
	run := ProblemRun{Name: name, FirstListed: before, DaysInARow: 1, MayBeLonger: true}
	inRun := true
	for _, date := range slices.Backward(dates) {
		av := byDate[date].Avalanche
		if av != nil && slices.ContainsFunc(av.Problems, func(p string) bool { return strings.EqualFold(label(p), name) }) {
			run.FirstListed = date
			if inRun {
				run.DaysInARow++
			}
			continue
		}
		if inRun {
			inRun, run.MayBeLonger = false, av == nil || av.ProblemsUnknown
		}
	}
	return run
}
