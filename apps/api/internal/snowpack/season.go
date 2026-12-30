package snowpack

import (
	"math"
	"sort"
	"time"
)

// seasonOf is the season a day is in, named by the year it ends in: October 1 starts the next one.
func seasonOf(d time.Time) int {
	if d.Month() >= time.October {
		return d.Year() + 1
	}
	return d.Year()
}

// seasonStart is the season's October 1.
func seasonStart(season int) time.Time {
	return time.Date(season-1, time.October, 1, 0, 0, 0, 0, time.UTC)
}

// seasonLength is how many days the season has: 365, or 366 when its February has 29 days.
func seasonLength(season int) int {
	return int(seasonStart(season+1).Sub(seasonStart(season)).Hours() / 24)
}

// statKey is the day of the year the statistics are kept by. February 29 uses February 28's.
func statKey(d time.Time) string {
	if d.Month() == time.February && d.Day() == 29 {
		return "02-28"
	}
	return d.Format("01-02")
}

// buildSeason computes the season history from a station's whole record, as of its today. Values after today,
// below 0 or not finite, and with a date that does not parse, are dropped. The normal is the median of the
// seasons ending 1991 through 2020, or of every past season when allYears is true. Values are shown rounded
// to a tenth of an inch.
func buildSeason(values []WaterValue, today time.Time, allYears bool) seasonHistory {
	todayDate := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	current := seasonOf(todayDate)

	thisSeason := map[string]float64{}
	// pastByDay holds every past season's value for a day of the year; normalByDay only the normal period's.
	pastByDay := map[string][]float64{}
	normalByDay := map[string][]float64{}
	// past holds each past season's values by date.
	past := map[int]map[string]float64{}
	for _, v := range values {
		if math.IsNaN(v.WaterIn) || math.IsInf(v.WaterIn, 0) || v.WaterIn < 0 {
			continue
		}
		d, err := time.Parse(dateLayout, v.Date)
		if err != nil || d.After(todayDate) {
			continue
		}
		date := d.Format(dateLayout)
		season := seasonOf(d)
		if season == current {
			thisSeason[date] = v.WaterIn
			continue
		}
		if past[season] == nil {
			past[season] = map[string]float64{}
		}
		past[season][date] = v.WaterIn
	}
	// Statistics are gathered after de-duplicating dates, so a repeated date counts once.
	for season, days := range past {
		for date, w := range days {
			d, _ := time.Parse(dateLayout, date)
			if d.Month() == time.February && d.Day() == 29 {
				continue
			}
			key := d.Format("01-02")
			pastByDay[key] = append(pastByDay[key], w)
			if allYears || (season >= normalFirstSeason && season <= normalLastSeason) {
				normalByDay[key] = append(normalByDay[key], w)
			}
		}
	}

	start := seasonStart(current)
	days := make([]SeasonDay, seasonLength(current))
	for i := range days {
		d := start.AddDate(0, 0, i)
		date := d.Format(dateLayout)
		day := SeasonDay{Date: date}
		if w, ok := thisSeason[date]; ok {
			day.WaterIn = rounded(w)
		}
		key := statKey(d)
		if n := normalByDay[key]; len(n) >= MinBandSeasons {
			day.NormalIn = rounded(quantile(n, 0.5))
		}
		if p := pastByDay[key]; len(p) >= MinBandSeasons {
			day.P10In = rounded(quantile(p, 0.1))
			day.P90In = rounded(quantile(p, 0.9))
			day.MinIn = rounded(quantile(p, 0))
			day.MaxIn = rounded(quantile(p, 1))
		}
		days[i] = day
	}
	return seasonHistory{season: current, days: days, past: pastSeasons(past)}
}

// pastSeasons lists the RecentSeasons newest past seasons, and the seasons with the highest and lowest peak
// on record, newest first. A season with under MinSeasonValues values is left out.
func pastSeasons(past map[int]map[string]float64) []PastSeason {
	var full []PastSeason
	for season, values := range past {
		if len(values) < MinSeasonValues {
			continue
		}
		start := seasonStart(season)
		ps := PastSeason{Season: season, Start: start.Format(dateLayout), WaterIn: make([]*float64, seasonLength(season)), PeakIn: -1}
		for i := range ps.WaterIn {
			date := start.AddDate(0, 0, i).Format(dateLayout)
			if w, ok := values[date]; ok {
				ps.WaterIn[i] = rounded(w)
				if w > ps.PeakIn {
					ps.PeakIn, ps.PeakDate = w, date
				}
			}
		}
		ps.PeakIn = *rounded(ps.PeakIn)
		full = append(full, ps)
	}
	if len(full) == 0 {
		return []PastSeason{}
	}
	// Newest first; on a tie in peak the newer season is the one named.
	sort.Slice(full, func(i, j int) bool { return full[i].Season > full[j].Season })
	hi, lo := 0, 0
	for i, ps := range full {
		full[i].Recent = i < RecentSeasons
		if ps.PeakIn > full[hi].PeakIn {
			hi = i
		}
		if ps.PeakIn < full[lo].PeakIn {
			lo = i
		}
	}
	full[hi].HighestPeak = true
	full[lo].LowestPeak = true
	out := []PastSeason{}
	for _, ps := range full {
		if ps.Recent || ps.HighestPeak || ps.LowestPeak {
			out = append(out, ps)
		}
	}
	return out
}

// quantile is the q-th quantile of values, 0 to 1, by linear interpolation between the closest ranks. values
// must not be empty; it is sorted in place.
func quantile(values []float64, q float64) float64 {
	sort.Float64s(values)
	pos := q * float64(len(values)-1)
	lo := int(math.Floor(pos))
	hi := int(math.Ceil(pos))
	return values[lo] + (values[hi]-values[lo])*(pos-float64(lo))
}

// rounded rounds to a tenth of an inch, the source's precision.
func rounded(v float64) *float64 {
	r := math.Round(v*10) / 10
	return &r
}
