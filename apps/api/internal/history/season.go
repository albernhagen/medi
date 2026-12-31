package history

import (
	"cmp"
	"slices"

	"medi/internal/avalanche"
)

const (
	// snowfallDays is the length of the snowfalls Season lists, and maxSnowfalls how many it lists.
	snowfallDays = 3
	maxSnowfalls = 3
	// newSnowIn is the least rise in depth that counts as new snow. Depth sensors drift by less on a dry day.
	newSnowIn = 0.5
	freezingF = 32.0
)

// Season is worked out from the days of one answer only, so it covers the range asked for.
type Season struct {
	// DangerDays is how many days had each highest-band level: index 0 is Low, 4 is Extreme. Days with no
	// rating are not counted.
	DangerDays [5]int
	// HighDays are the days at High or Extreme, oldest first.
	HighDays []DangerDate
	// Problems are the avalanche problems the forecasts listed, by first day.
	Problems []ProblemRun
	// Snowfalls are the largest falls over snowfallDays days at the station, largest first. No two share a day.
	Snowfalls []Snowfall
	// DrySpell is the longest run of days with no new snow at the station; nil when there is none.
	DrySpell *DrySpell
	// LastAboveFreezing is the last day whose high at the station was above 32 °F; empty when there is none.
	LastAboveFreezing string
}

// DangerDate is a day and its highest band's level.
type DangerDate struct {
	Date  string
	Level int
}

// ProblemRun is one avalanche problem over the range.
type ProblemRun struct {
	Type, Name string
	// FirstDay is the first day of the range it was listed.
	FirstDay string
	// CurrentDays is how many days in a row it has been listed, counted back from the last day with a
	// forecast; 0 when that forecast doesn't list it. A day with no stored forecast ends the run, but doesn't
	// make it 0. A day whose problems Medi never read (ProblemsSkipped) counts as one with no forecast.
	CurrentDays int
}

// Snowfall is the new snow at the station from one day to another, both included.
type Snowfall struct {
	From, To string
	Inches   float64
}

// DrySpell is a run of days with no new snow, both ends included.
type DrySpell struct {
	From, To string
	Days     int
}

// SeasonOf works out the figures from consecutive days, oldest first. A day with a value missing counts for
// nothing: it is never read as Low, as dry or as cold.
func SeasonOf(days []Day) Season {
	var s Season
	for _, d := range days {
		level := d.Avalanche.Highest()
		if level >= 1 && level <= len(s.DangerDays) {
			s.DangerDays[level-1]++
		}
		if level >= int(avalanche.DangerHigh) {
			s.HighDays = append(s.HighDays, DangerDate{d.Date, level})
		}
		if d.Station != nil && d.Station.HighF != nil && *d.Station.HighF > freezingF {
			s.LastAboveFreezing = d.Date
		}
	}
	s.Problems = problemRuns(days)
	s.Snowfalls = snowfalls(days)
	s.DrySpell = drySpell(days)
	return s
}

func problemRuns(days []Day) []ProblemRun {
	var out []ProblemRun
	index := map[string]int{}
	before := map[string]bool{}
	for _, d := range days {
		listed := map[string]bool{}
		if d.Avalanche != nil && !d.Avalanche.ProblemsSkipped {
			for _, p := range d.Avalanche.Problems {
				key := cmp.Or(p.Type, p.Name)
				if key == "" || listed[key] {
					continue
				}
				listed[key] = true
				i, known := index[key]
				if !known {
					i = len(out)
					index[key] = i
					out = append(out, ProblemRun{Type: p.Type, Name: p.Name, FirstDay: d.Date})
				}
				if !before[key] {
					out[i].CurrentDays = 0
				}
				out[i].CurrentDays++
			}
			for i := range out {
				if !listed[cmp.Or(out[i].Type, out[i].Name)] {
					out[i].CurrentDays = 0
				}
			}
		}
		before = listed
	}
	return out
}

// newSnow is a day's new snow at the station, nil when it is not known.
func newSnow(d Day) *float64 {
	if d.Station == nil {
		return nil
	}
	return d.Station.NewSnowIn
}

func snowfalls(days []Day) []Snowfall {
	var all []Snowfall
	for i := 0; i+snowfallDays <= len(days); i++ {
		sum, whole := 0.0, true
		for _, d := range days[i : i+snowfallDays] {
			if v := newSnow(d); v != nil {
				sum += *v
			} else {
				whole = false
			}
		}
		if whole && sum >= newSnowIn {
			all = append(all, Snowfall{From: days[i].Date, To: days[i+snowfallDays-1].Date, Inches: sum})
		}
	}
	slices.SortStableFunc(all, func(a, b Snowfall) int { return cmp.Compare(b.Inches, a.Inches) })
	var out []Snowfall
	for _, fall := range all {
		overlaps := slices.ContainsFunc(out, func(o Snowfall) bool { return fall.From <= o.To && o.From <= fall.To })
		if len(out) < maxSnowfalls && !overlaps {
			out = append(out, fall)
		}
	}
	return out
}

func drySpell(days []Day) *DrySpell {
	var longest *DrySpell
	run := DrySpell{}
	for _, d := range days {
		if v := newSnow(d); v == nil || *v >= newSnowIn {
			run = DrySpell{}
			continue
		}
		if run.Days == 0 {
			run.From = d.Date
		}
		run.To, run.Days = d.Date, run.Days+1
		if longest == nil || run.Days > longest.Days {
			found := run
			longest = &found
		}
	}
	return longest
}
