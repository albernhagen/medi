package mockseason

import (
	"math"
	"slices"
	"strconv"
	"time"

	"medi/internal/avalanchehistory"
	"medi/internal/forecastcheck"
	"medi/internal/providers/openmeteo"
	"medi/internal/summary"
	"medi/internal/weather"
)

const (
	// issueHour is the local hour a day's forecasts come out, and forecastLife how long an avalanche forecast
	// holds; cmd/mockproviders dates its own the same way.
	issueHour    = 4
	forecastLife = 36 * time.Hour
	// zoneHalfWidth is half the side of an area's zone, a square in degrees. It keeps each zone inside one map tile.
	zoneHalfWidth = 0.09
	feetPerMetre  = 3.28084
)

// Area is one place with a made-up history. It is also one of the test account's saved areas (cmd/mockseed).
type Area struct {
	Name                string
	Latitude, Longitude float64
	feet                float64
	timeZone            string
	country             string
	center              avalanchehistory.Record
}

// Areas are one US and one Canadian area. Their zone IDs are made up, so no recorded forecast that the digest
// stores from its samples can show as theirs.
var Areas = []Area{
	{Name: "Red Mountain Pass", Latitude: 37.8986, Longitude: -107.7123, feet: 11018, timeZone: "America/Denver", country: "US",
		center: avalanchehistory.Record{CenterID: "CAIC", CenterName: "Colorado Avalanche Information Center", ZoneID: "mock-red-mountain-pass",
			ZoneName: "Red Mountain Pass (made up)", SourceURL: "https://avalanche.state.co.us/"}},
	{Name: "Rogers Pass", Latitude: 51.3009, Longitude: -117.5195, feet: 4364, timeZone: "America/Vancouver", country: "CA",
		center: avalanchehistory.Record{CenterID: "parks-glacier", CenterName: "Parks Canada", ZoneID: "mock-rogers-pass",
			ZoneName: "Rogers Pass (made up)", SourceURL: "https://avalanche.ca/"}},
}

// missingDays are the days with no avalanche record and no summary: November 24 and 25, and December 2. The zone
// map has them.
var missingDays = []int{54, 55, 62}

func missing(day time.Time) bool { return slices.Contains(missingDays, seasonDay(day)) }

// days are the area's days at now, oldest first: from October 1, 2026 on a run in the winter of 2026, to the last
// day whose forecasts are out. Until December 24 the season before is there too, so that the whole story always is.
func (a Area) days(now time.Time) ([]time.Time, error) {
	loc, err := time.LoadLocation(a.timeZone)
	if err != nil {
		return nil, err
	}
	local := now.In(loc).Add(-issueHour * time.Hour)
	last := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
	var out []time.Time
	for day := SeasonStart(last.AddDate(0, 0, -storyDays)); !day.After(last); day = day.AddDate(0, 0, 1) {
		out = append(out, day)
	}
	return out, nil
}

// issued is when the day's forecasts come out.
func (a Area) issued(day time.Time) time.Time {
	loc, err := time.LoadLocation(a.timeZone)
	if err != nil {
		loc = time.UTC // days has refused it already
	}
	return time.Date(day.Year(), day.Month(), day.Day(), issueHour, 0, 0, 0, loc).UTC()
}

// tile is the day's zone map: the area's own zone and nothing else.
func (a Area) tile(day time.Time) avalanchehistory.MapTile {
	west, east, south, north := a.Longitude-zoneHalfWidth, a.Longitude+zoneHalfWidth, a.Latitude-zoneHalfWidth, a.Latitude+zoneHalfWidth
	return avalanchehistory.MapTile{Country: a.country, South: int(math.Floor(a.Latitude)), West: int(math.Floor(a.Longitude)),
		Day: day.Format(time.DateOnly), Zones: []avalanchehistory.MapZone{{CenterID: a.center.CenterID, ZoneID: a.center.ZoneID,
			Outline: avalanchehistory.Outline{{{{west, south}, {east, south}, {east, north}, {west, north}}}}}}}
}

// dangerOn is a day's highest level, 1 to 5, or 0 when the center gives no rating yet.
func (a Area) dangerOn(day time.Time) int {
	n := seasonDay(day)
	if i, ok := stormDay(day); ok {
		return storm[i].danger
	}
	fresh := Water(a.Latitude, a.Longitude, day) > 0 || Water(a.Latitude, a.Longitude, day.AddDate(0, 0, -1)) > 0
	switch {
	case a.country == "CA" && n < earlySeasonDays:
		return 0
	case n < stormFrom && fresh:
		return 2
	case n < stormFrom:
		return 1
	case fresh || n == thawDay:
		return 3
	}
	return 2
}

func (a Area) dangerDay(day time.Time) avalanchehistory.DangerDay {
	words := []string{"earlyseason", "low", "moderate", "considerable", "high", "extreme"}
	band := func(level int) avalanchehistory.Band {
		given := strconv.Itoa(level)
		if a.country == "CA" {
			given = words[level]
		}
		return avalanchehistory.Band{Level: level, Given: given}
	}
	level := a.dangerOn(day)
	return avalanchehistory.DangerDay{Date: day.Format(time.DateOnly), Overall: level,
		Upper: band(level), Middle: band(level), Lower: band(max(level-1, min(level, 1)))}
}

// problem is one avalanche problem, with the code each country's source uses.
type problem struct {
	us, canada, name, likelihood string
	sizes, locations             []string
}

var (
	stormSlab = problem{"2", "stormslab", "Storm Slab", "likely", []string{"1.5", "3.0"},
		[]string{"north upper", "northeast upper", "east upper", "southeast upper", "north middle", "northeast middle", "east middle"}}
	windSlab = problem{"3", "windslab", "Wind Slab", "possible", []string{"1.0", "2.0"},
		[]string{"north upper", "northeast upper", "east upper"}}
	persistentSlab = problem{"4", "persistentslab", "Persistent Slab", "possible", []string{"1.5", "2.5"},
		[]string{"northwest upper", "north upper", "northeast upper", "north middle", "northeast middle"}}
	looseWet = problem{"6", "loosewet", "Loose Wet", "likely", []string{"1.0", "1.5"},
		[]string{"south upper", "southwest upper", "south middle", "southwest middle", "south lower"}}
)

func (a Area) problems(day time.Time) []avalanchehistory.Problem {
	var listed []problem
	_, inStorm := stormDay(day)
	switch level := a.dangerOn(day); {
	case inStorm:
		listed = append(listed, stormSlab)
	case seasonDay(day) == thawDay:
		listed = append(listed, looseWet)
	case level == 3 || (level == 2 && seasonDay(day) < stormFrom):
		listed = append(listed, windSlab)
	}
	if seasonDay(day) >= stormFrom {
		listed = append(listed, persistentSlab)
	}
	var out []avalanchehistory.Problem
	for i, p := range listed {
		code := p.us
		if a.country == "CA" {
			code = p.canada
		}
		out = append(out, avalanchehistory.Problem{Type: code, Name: p.name, Rank: i + 1, Likelihood: p.likelihood, Sizes: p.sizes, Locations: p.locations})
	}
	return out
}

// headline is the day in a sentence, for the forecast's bottom line and the summary.
func (a Area) headline(day time.Time) string {
	level := a.dangerOn(day)
	switch n := seasonDay(day); {
	case level == 0:
		return "It is early in the season, so there is no danger rating yet."
	case level == 4:
		return "Heavy snow and wind built large slabs, and big avalanches are likely."
	case n == thawDay:
		return "It is above freezing, so sunny slopes shed wet snow."
	case n >= stormFrom && level == 3:
		return "New snow sits on a weak layer from the dry spell."
	case n >= stormFrom:
		return "The weak layer from the dry spell is still there on shaded slopes."
	case n >= dryFrom:
		return "It has been dry, and the old snow is turning weak."
	}
	return "The snow is thin and mostly settled."
}

// avalanche is the day's forecast, as the digest would have stored it.
func (a Area) avalanche(day time.Time) avalanchehistory.Record {
	r := a.center
	r.Country, r.TimeZone, r.ValidDay = a.country, a.timeZone, day.Format(time.DateOnly)
	r.ProductID = r.ZoneID + "-" + r.ValidDay
	r.IssuedAt = a.issued(day)
	r.ValidFrom, r.ValidUntil = r.IssuedAt, r.IssuedAt.Add(forecastLife)
	// The US gives two days and Canada three.
	ahead := 2
	if a.country == "CA" {
		ahead = 3
	}
	for i := range ahead {
		r.Danger = append(r.Danger, a.dangerDay(day.AddDate(0, 0, i)))
	}
	r.Problems = a.problems(day)
	r.BottomLine = "<p>Made-up forecast for testing. " + a.headline(day) + "</p>"
	return r
}

// models are how the weather models differ, close to cmd/mockproviders' live forecast: water multiplies the day's,
// warmer adds degrees F, and two values are left out where the real model has none.
var models = map[string]struct {
	water, warmer           float64
	gusts, hasFreezingLevel bool
}{
	weather.ModelNcepNbmConus:       {water: 1, gusts: true},
	weather.ModelEcmwIfs:            {water: 1.15, warmer: -1, gusts: true},
	weather.ModelEcmwfAifs025Single: {water: 1.05, warmer: 1},
	weather.ModelGfsSeamless:        {water: 0.8, warmer: 2, gusts: true, hasFreezingLevel: true},
	weather.ModelNcepAigfs025:       {water: 0.9, warmer: 1},
	weather.ModelGemSeamless:        {water: 1.3, warmer: -2, gusts: true},
	weather.ModelIconSeamless:       {water: 0.7, warmer: 1, gusts: true, hasFreezingLevel: true},
	weather.ModelNcepRrfsConus:      {water: 1.4, gusts: true, hasFreezingLevel: true},
}

func hundredth(v float64) float64 { return math.Round(v*100) / 100 }

// forecast is what the models gave for the day itself that morning. It has no later days, which no page reads.
func (a Area) forecast(day time.Time) forecastcheck.Record {
	r := forecastcheck.Record{Point: openmeteo.RoundPoint(a.Latitude, a.Longitude), IssueDate: day.Format(time.DateOnly), TimeZone: a.timeZone,
		FetchedAt: a.issued(day), ElevationMeters: math.Round(a.feet / feetPerMetre), Models: map[string]forecastcheck.ModelDays{}}
	measured := Water(a.Latitude, a.Longitude, day)
	high, low := Temperatures(a.Latitude, a.feet, day)
	stormy := math.Min(1, measured/0.25)
	for id, m := range models {
		value := func(v float64) *float64 { v = hundredth(v); return &v }
		water, mean := hundredth(measured*m.water), (high+low)/2+m.warmer
		snow, rain := hundredth(water*SnowRatio(mean)), 0.0
		if mean > 34 {
			snow, rain = 0, water
		}
		// Up to 10% and 20 degrees apart from model to model.
		wind := (8 + 14*stormy + a.feet/feetPerMetre/1000*2) * (0.9 + 0.2*Share("wind", id, day.Unix()))
		from := int(230 + 40*stormy + 20*Share("from", id, day.Unix()))
		today := weather.DayWeather{WindMph: value(wind), WindFromDeg: &from, LowF: value(low + m.warmer), HighF: value(high + m.warmer), RainIn: &rain}
		if m.gusts {
			today.GustMph = value(wind * 1.7)
		}
		if m.hasFreezingLevel {
			level := func(tempF float64) *float64 { return value(math.Max(0, a.feet+(tempF-32)/0.0021)) }
			today.FreezingLowFt, today.FreezingHighFt = level(low+m.warmer), level(high+m.warmer)
		}
		r.Models[id] = forecastcheck.ModelDays{Water: map[int]float64{0: water}, Snow: map[int]float64{0: snow}, Today: today}
	}
	return r
}

// point is the area's forecast point, as a summary's input has it.
func (a Area) point() summary.Point {
	rounded := openmeteo.RoundPoint(a.Latitude, a.Longitude)
	return summary.Point{Latitude: rounded.Latitude(), Longitude: rounded.Longitude()}
}

// summary is the day's kept AI summary. No model wrote it.
func (a Area) summary(day time.Time) summary.DatedCopy {
	source := "avalanche.org"
	if a.country == "CA" {
		source = "Avalanche Canada"
	}
	date := day.Format(time.DateOnly)
	return summary.DatedCopy{
		ShareKey: summary.ShareKey(&summary.Bundle{TimeZone: a.timeZone, Point: a.point(),
			Avalanche: summary.AvalancheSection{Source: source, CenterID: a.center.CenterID, ZoneID: a.center.ZoneID}}),
		Date: date,
		Conditions: summary.Conditions{Summary: "Made-up summary for testing. " + a.headline(day), Ride: []summary.Suggestion{},
			Watch: []string{"Made up for testing: watch the wind above treeline."}, Gaps: []string{}},
		InputHash: "mock-" + date,
		MadeAt:    a.issued(day).Add(time.Hour),
	}
}
