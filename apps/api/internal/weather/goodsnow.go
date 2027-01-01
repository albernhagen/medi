package weather

import (
	"fmt"
	"math"
	"time"
)

// The good-snow rule (MEDI-636): when a saved area's next 3 days are worth pointing out. These are starting
// values, kept together here so they are easy to tune. The freezing level must also stay below the
// elevation the glance is for.
const (
	// goodSnowMinInches is the least average snow over the next 3 days.
	goodSnowMinInches = 6.0
	// goodSnowMinRatio is the least inches of snow per inch of water: 12:1 or drier.
	goodSnowMinRatio = 12.0
	// goodSnowGustLimitMph is the peak gust the 3 days must stay under.
	goodSnowGustLimitMph = 25.0
	// goodSnowDangerLimit is the avalanche danger (4 is High) today and tomorrow must both be below.
	goodSnowDangerLimit = 4
)

// thawWetInches is the models' average water in an hour from which precipitation counts as falling.
const thawWetInches = 0.01

// GoodSnowInputs is what the good-snow rule reads about the next 3 days, from the current hour.
type GoodSnowInputs struct {
	// AverageInches is the average of the models' snow.
	AverageInches float64
	// SnowRatio is the models' snow over the water that falls as snow, to hundredths.
	SnowRatio float64
	// PeakGustMph is the middle of the models' highest gusts.
	PeakGustMph float64
	// FreezingLevelFt is the highest hour's freezing level, each hour the middle of the models.
	FreezingLevelFt float64
	// ElevationFt is the elevation the glance is for: the area's own, or another it follows (MEDI-652).
	ElevationFt float64
	// LastDay is the weekday the 3 days end on.
	LastDay time.Weekday
}

// AvalancheDanger is the highest danger today and tomorrow, 1 (Low) to 5 (Extreme) or 0 when not known, and
// whether an avalanche warning is in effect.
type AvalancheDanger struct {
	Today    int
	Tomorrow int
	Warning  bool
}

// belowHigh is whether both days are known and below High. Unknown danger is never taken as low, and a
// warning means High or Extreme even when the ratings are from before it.
func (d AvalancheDanger) belowHigh() bool {
	known := d.Today > 0 && d.Tomorrow > 0
	return known && !d.Warning && max(d.Today, d.Tomorrow) < goodSnowDangerLimit
}

// GoodSnowReason is one short sentence on why the next 3 days are good snow, or "" when any part of the rule
// isn't met or isn't known. With a reason, t.GoodSnow holds its snow and its day.
func (t Today) GoodSnowReason(danger AvalancheDanger) string {
	in := t.GoodSnow
	if in == nil || !danger.belowHigh() ||
		in.AverageInches < goodSnowMinInches ||
		in.SnowRatio < goodSnowMinRatio ||
		in.PeakGustMph >= goodSnowGustLimitMph ||
		in.FreezingLevelFt >= in.ElevationFt {
		return ""
	}
	return fmt.Sprintf("%.0f″ of dry snow by %s, light wind", math.Round(in.AverageInches), in.LastDay)
}

// goodSnowInputs reads the rule's numbers over idx, or nil when any can't be worked out. Every hour needs a
// freezing level, since one missing hour could be the warm one.
func goodSnowInputs(columns []modelColumns, starts map[int]time.Time, idx []int, elevationFt float64) *GoodSnowInputs {
	snow, gust := snowRange(columns, idx), peakGust(columns, idx)
	ratio, ok := snowRatioOver(columns, idx)
	if snow == nil || gust == nil || !ok {
		return nil
	}
	highest := math.Inf(-1)
	for _, i := range idx {
		level, ok := freezingLevelAt(columns, i)
		if !ok {
			return nil
		}
		highest = max(highest, level)
	}
	return &GoodSnowInputs{
		AverageInches: snow.Average, SnowRatio: ratio, PeakGustMph: *gust,
		FreezingLevelFt: highest, ElevationFt: elevationFt, LastDay: starts[idx[len(idx)-1]].Weekday(),
	}
}

// snowRatioOver is the models' snow over their snow water across idx, as SnowType works a day's out: from
// the models with both for every hour, to hundredths. False when no snow water falls.
func snowRatioOver(columns []modelColumns, idx []int) (float64, bool) {
	var snow, water float64
	for _, c := range columns {
		values, ok := covered(c.hourly.snowfall, idx)
		var modelWater float64
		for _, i := range idx {
			w, _, split := splitWater(modelInfo(c.model).OwnSnowfall, c.hourly, i)
			ok = ok && split
			modelWater += w
		}
		if ok {
			snow, water = snow+sum(values), water+modelWater
		}
	}
	if water <= 0 {
		return 0, false
	}
	return math.Round(snow/water*100) / 100, true
}

// freezingLevelAt is the middle of the models' freezing levels at hour i, in feet; false when none has one.
func freezingLevelAt(columns []modelColumns, i int) (float64, bool) {
	var levels []float64
	for _, c := range columns {
		if v, ok := valueAt(c.hourly.freezingLevelHeight, i); ok {
			levels = append(levels, v)
		}
	}
	if len(levels) == 0 {
		return 0, false
	}
	return median(levels), true
}

// ThawNote says when the freezing level is above the elevation the glance is for.
type ThawNote struct {
	// At is the hour the note names, in the place's time zone: the day's first with precipitation, else its
	// first above the place.
	At time.Time
	// Precipitation is true when precipitation falls that day while the freezing level is above the place.
	Precipitation bool
}

// Date is the note's day, YYYY-MM-DD.
func (n ThawNote) Date() string { return n.At.Format(time.DateOnly) }

// Text is the note in a few words, such as "Rain possible Thu afternoon" or "Thaw early Fri".
func (n ThawNote) Text() string {
	what := "Thaw"
	if n.Precipitation {
		what = "Rain possible"
	}
	day := n.At.Format("Mon")
	switch hour := n.At.Hour(); {
	case hour < 6:
		return what + " early " + day
	case hour < 12:
		return what + " " + day + " morning"
	case hour < 18:
		return what + " " + day + " afternoon"
	}
	return what + " " + day + " evening"
}

// thawNote is the first day in idx with an hour whose freezing level is above elevationFt, or nil when there
// is none.
func thawNote(columns []modelColumns, starts map[int]time.Time, idx []int, elevationFt float64) *ThawNote {
	var note *ThawNote
	for _, i := range idx {
		level, ok := freezingLevelAt(columns, i)
		if !ok || level <= elevationFt {
			continue
		}
		at := ThawNote{At: starts[i], Precipitation: wetAt(columns, i)}
		if note != nil && at.Date() != note.Date() {
			break
		}
		if at.Precipitation {
			return &at
		}
		if note == nil {
			note = &at
		}
	}
	return note
}

// wetAt is whether precipitation falls at hour i: the models' average water is thawWetInches or more.
func wetAt(columns []modelColumns, i int) bool {
	var water []float64
	for _, c := range columns {
		if v, ok := valueAt(c.hourly.precipitation, i); ok {
			water = append(water, v)
		}
	}
	return len(water) > 0 && mean(water) >= thawWetInches
}
