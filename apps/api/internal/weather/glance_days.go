package weather

import (
	"math"
	"time"

	"medi/internal/providers/openmeteo"
)

// The glance's days (MEDI-640, ADR-0269): today, tomorrow and the day after, each with its temperature, sky,
// wind and freezing level as a likely range across the models in consensus.
const (
	glanceDayCount = 3
	// Daytime is from 06:00 to 18:00, as on the forecast page's day cards.
	daytimeFromHour = 6
	daytimeToHour   = 18
	// skyWetHours is how many daytime hours of snow or rain name the day's sky.
	skyWetHours = 3
)

// LikelyRange is the mean of the models' values and their 25th and 75th percentile, or the lowest and
// highest with fewer than 4 models.
type LikelyRange struct {
	Average    float64
	LikelyLow  float64
	LikelyHigh float64
}

// newLikelyRange is the likely range over the models' values, or nil for none.
func newLikelyRange(values []float64) *LikelyRange {
	if len(values) == 0 {
		return nil
	}
	r := &LikelyRange{Average: mean(values), LikelyLow: minFloat(values), LikelyHigh: maxFloat(values)}
	if len(values) >= likelyMinModels {
		r.LikelyLow, r.LikelyHigh = percentile(values, likelyLowShare), percentile(values, likelyHighShare)
	}
	return r
}

// SkyWord is a day's sky in the words of the forecast page's day cards.
type SkyWord string

const (
	SkySnow         SkyWord = "Snow"
	SkyRain         SkyWord = "Rain"
	SkyCloudy       SkyWord = "Cloudy"
	SkyPartlyCloudy SkyWord = "Partly cloudy"
	SkySunny        SkyWord = "Sunny"
)

// skyOrder is which word wins a tie, first to last.
var skyOrder = []SkyWord{SkySnow, SkyRain, SkyCloudy, SkyPartlyCloudy, SkySunny}

// GlanceDay is one local day at the glance's elevation. A value is nil when no model has every hour it is
// worked out from.
type GlanceDay struct {
	// Date is YYYY-MM-DD in the place's time zone.
	Date string
	// HighF and LowF are over the whole day.
	HighF *LikelyRange
	LowF  *LikelyRange
	Sky   *DaySky
	Gust  *DayGust
	// WindMph is each model's average sustained wind in the daytime.
	WindMph *LikelyRange
	// FreezingFt is each model's highest freezing level in the daytime, in feet above sea level.
	FreezingFt *LikelyRange
}

// DaySky is the daytime sky word most models have.
type DaySky struct {
	Word SkyWord
	// Agree is how many of the Models models with a word have this one.
	Agree  int
	Models int
}

// DayGust is the day's strongest gust in mph.
type DayGust struct {
	LikelyRange
	// PeaksAt is the start of the hour with the highest average gust across the same models.
	PeaksAt time.Time
	// WindFromDeg is the mean direction the wind comes from in that hour, in those models; nil when none has
	// a direction or they cancel out.
	WindFromDeg *int
}

// glanceDays works the days out from the answer's columns for the models in consensus. now is in the place's
// time zone.
func glanceDays(resp *openmeteo.ForecastAPIResponse, columns []modelColumns, now time.Time) []GlanceDay {
	starts := rowStarts(resp, now.Location())
	days := make([]GlanceDay, glanceDayCount)
	for n := range days {
		midnight := time.Date(now.Year(), now.Month(), now.Day()+n, 0, 0, 0, 0, now.Location())
		days[n] = glanceDay(columns, starts, midnight)
	}
	return days
}

// rowStarts is when each row of the answer starts, zero for a time that doesn't parse. Open-Meteo gives a
// whole answer one UTC offset, so after a clock change its times are an hour off the local clock (ADR-0249).
// Reading them at that offset gives a clock-change day its own 23 or 25 hours.
func rowStarts(resp *openmeteo.ForecastAPIResponse, location *time.Location) []time.Time {
	offset := time.FixedZone("", resp.UtcOffsetSeconds)
	starts := make([]time.Time, len(resp.Hourly.Time))
	for i, t := range resp.Hourly.Time {
		if at, err := time.ParseInLocation("2006-01-02T15:04", t, offset); err == nil {
			starts[i] = at.In(location)
		}
	}
	return starts
}

// localDayRows are the rows of the local day starting at midnight, or nil when the answer doesn't hold the
// whole day. An answer fetched on a 25-hour day after its clock change starts at that day's second hour, so
// 24 rows to the day's end are enough.
func localDayRows(starts []time.Time, midnight time.Time) []int {
	next := midnight.AddDate(0, 0, 1)
	var idx []int
	for i, t := range starts {
		if !t.Before(midnight) && t.Before(next) {
			idx = append(idx, i)
		}
	}
	if len(idx) < min(dayHours(midnight), 24) || !starts[idx[len(idx)-1]].Equal(next.Add(-time.Hour)) {
		return nil
	}
	return idx
}

func glanceDay(columns []modelColumns, starts []time.Time, midnight time.Time) GlanceDay {
	day := GlanceDay{Date: midnight.Format(time.DateOnly)}
	idx := localDayRows(starts, midnight)
	var daytime []int
	for _, i := range idx {
		if h := starts[i].Hour(); h >= daytimeFromHour && h < daytimeToHour {
			daytime = append(daytime, i)
		}
	}
	var highs, lows, winds, freezing []float64
	var skies []SkyWord
	for _, c := range columns {
		if values, ok := covered(c.hourly.temperature, idx); ok {
			highs, lows = append(highs, maxFloat(values)), append(lows, minFloat(values))
		}
		if values, ok := covered(c.hourly.windSpeed, daytime); ok {
			winds = append(winds, mean(values))
		}
		if values, ok := covered(c.hourly.freezingLevelHeight, daytime); ok {
			freezing = append(freezing, maxFloat(values))
		}
		if word, ok := modelSky(c, daytime); ok {
			skies = append(skies, word)
		}
	}
	day.HighF, day.LowF = newLikelyRange(highs), newLikelyRange(lows)
	day.WindMph, day.FreezingFt = newLikelyRange(winds), newLikelyRange(freezing)
	if len(skies) > 0 {
		word, agree := mostCommonSky(skies)
		day.Sky = &DaySky{Word: word, Agree: agree, Models: len(skies)}
	}
	day.Gust = dayGust(columns, starts, idx)
	return day
}

// dayGust is the range of the models' strongest gusts over idx, with the hour their average is highest; nil
// when no model has a gust for every hour.
func dayGust(columns []modelColumns, starts []time.Time, idx []int) *DayGust {
	var peaks []float64
	var directions [][]*int
	totals := make([]float64, len(idx))
	for _, c := range columns {
		values, ok := covered(c.hourly.windGusts, idx)
		if !ok {
			continue
		}
		peaks = append(peaks, maxFloat(values))
		directions = append(directions, c.hourly.windDirection)
		for k, v := range values {
			totals[k] += v
		}
	}
	if len(peaks) == 0 {
		return nil
	}
	peak := 0
	for k, total := range totals {
		if total > totals[peak] {
			peak = k
		}
	}
	gust := &DayGust{LikelyRange: *newLikelyRange(peaks), PeaksAt: starts[idx[peak]]}
	var degrees []int
	for _, column := range directions {
		if d, ok := valueAt(column, idx[peak]); ok {
			degrees = append(degrees, d)
		}
	}
	if d, ok := meanDirection(degrees); ok {
		gust.WindFromDeg = &d
	}
	return gust
}

// modelSky is one model's sky word over the daytime hours, by the day cards' rule: snow or rain when that
// falls in at least skyWetHours of them (snow wins a tie), else the cloud seen most, a shorter wet spell
// counting as cloudy. False when an hour lacks its cloud cover, or the water and what splits it into snow and
// rain.
func modelSky(c modelColumns, daytime []int) (SkyWord, bool) {
	cover, ok := covered(c.hourly.cloudCover, daytime)
	if !ok {
		return "", false
	}
	var snowy, rainy int
	words := make([]SkyWord, len(daytime))
	for k, i := range daytime {
		snow, rain, ok := splitWater(modelInfo(c.model).OwnSnowfall, c.hourly, i)
		switch {
		case !ok:
			return "", false
		case snow+rain < thawWetInches:
			words[k] = cloudWord(cover[k])
		default:
			words[k] = SkyCloudy
			if snow >= rain {
				snowy++
			} else {
				rainy++
			}
		}
	}
	if max(snowy, rainy) >= skyWetHours {
		if snowy >= rainy {
			return SkySnow, true
		}
		return SkyRain, true
	}
	word, _ := mostCommonSky(words)
	return word, true
}

// cloudWord names a cloud cover in percent, in eighths of the sky as the forecast page's weather row does: 0
// to 2 is sunny, 3 to 5 partly cloudy, more is cloudy.
func cloudWord(percent int) SkyWord {
	switch eighths := math.Round(float64(percent) / 12.5); {
	case eighths <= 2:
		return SkySunny
	case eighths <= 5:
		return SkyPartlyCloudy
	}
	return SkyCloudy
}

// mostCommonSky is the word seen most and how often; a tie goes to the first in skyOrder.
func mostCommonSky(words []SkyWord) (SkyWord, int) {
	counts := map[SkyWord]int{}
	for _, w := range words {
		counts[w]++
	}
	best := skyOrder[0]
	for _, w := range skyOrder {
		if counts[w] > counts[best] {
			best = w
		}
	}
	return best, counts[best]
}
