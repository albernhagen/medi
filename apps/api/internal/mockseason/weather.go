// Package mockseason is the made-up winter of the made-up data stack (MEDI-686, docs/features/mock-season.md): the
// past weather that cmd/mockproviders serves as station readings and past forecasts, and the stored history that
// cmd/mockseed writes for one US and one Canadian area. Both come from the same rules, so they agree.
//
// Everything follows from the place and the date, so the same day is the same on every start. It is a test tool:
// the production image has neither command and nothing in Medi's own code imports this package.
package mockseason

import (
	"fmt"
	"hash/fnv"
	"math"
	"time"
)

// The season's events, in days after October 1.
const (
	// earlySeasonDays is how long Canada has no rating yet: to November 12.
	earlySeasonDays = 43
	// The dry spell runs from November 14 to December 7, the day before the storm.
	dryFrom = 44
	// stormFrom is December 8. The persistent slab is listed from then on.
	stormFrom = 68
	// thawDay is December 20, the one winter day above freezing.
	thawDay = 80
	// storyDays is how many days it takes for all of it to have happened.
	storyDays = 84
)

// storm is each day of the storm cycle, December 8 to 13: its water in inches at an average place, and the danger.
var storm = []struct {
	water  float64
	danger int
}{{0.3, 3}, {0.8, 4}, {1.2, 4}, {1.0, 4}, {0.5, 3}, {0.2, 3}}

// Share is a fixed number from 0 up to 1 made from the parts.
func Share(parts ...any) float64 {
	h := fnv.New64a()
	_, _ = fmt.Fprint(h, parts...)
	// FNV's low bits vary the most between short inputs.
	return float64(h.Sum64()%10007) / 10007
}

// Wetness is how much a point gets of every storm, 0.8 to 1.2.
func Wetness(lat, lon float64) float64 {
	return 0.8 + 0.4*Share("wet", math.Round(lat*10), math.Round(lon*10))
}

// SeasonStart is October 1 on or before a day. Days here are midnight UTC.
func SeasonStart(day time.Time) time.Time {
	start := time.Date(day.Year(), time.October, 1, 0, 0, 0, 0, time.UTC)
	if start.After(day) {
		start = start.AddDate(-1, 0, 0)
	}
	return start
}

// seasonDay counts days from October 1, which is 0.
func seasonDay(day time.Time) int { return int(day.Sub(SeasonStart(day)).Hours() / 24) }

// stormDay is the day's place in storm; ok is false on any other day.
func stormDay(day time.Time) (i int, ok bool) {
	i = seasonDay(day) - stormFrom
	return i, i >= 0 && i < len(storm)
}

// Water is the water that fell at a point on a past day, in inches: a storm every week, but for the season's dry
// spell and its storm cycle.
func Water(lat, lon float64, day time.Time) float64 {
	if i, ok := stormDay(day); ok {
		return storm[i].water * Wetness(lat, lon)
	}
	if n := seasonDay(day); n >= dryFrom && n < stormFrom {
		return 0
	}
	number := day.Unix() / (24 * 60 * 60)
	if number%7 > 1 {
		return 0
	}
	return (0.25 + 0.35*Share("day", number)) * Wetness(lat, lon)
}

// Temperatures are a day's high and low in degrees F: coldest in mid January, colder uphill and to the north.
func Temperatures(lat, feet float64, day time.Time) (high, low float64) {
	mean := 34 - feet*0.0012 - (lat-38)*0.7 + 22*(1-math.Cos(2*math.Pi*float64(day.YearDay()-15)/365))/2
	if seasonDay(day) == thawDay {
		mean += 12
	}
	return mean + 8, mean - 9
}

// SnowRatio is the inches of snow an inch of water makes at a temperature in degrees F.
func SnowRatio(tempF float64) float64 { return math.Min(18, math.Max(8, 8+(32-tempF)*0.5)) }
