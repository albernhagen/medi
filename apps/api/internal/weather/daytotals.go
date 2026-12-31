package weather

import (
	"strings"
	"time"

	"medi/internal/providers/openmeteo"
)

// DayTotals is one local date's water and snow from each model, in inches, for the record forecasts are
// scored from (MEDI-343).
type DayTotals struct {
	// Date is YYYY-MM-DD in the answer's time zone.
	Date string
	// Water and Snow are keyed by model. Snow is the depth the forecast page shows (ADR-0109).
	Water map[string]float64
	Snow  map[string]float64
	// SnowWater is the part of Water that falls as snow (splitWater); Snow over it is the day's snow ratio.
	SnowWater map[string]float64
}

// DailyWaterAndSnow adds up each model's hours by local date, in date order, with the snow ratios the
// forecast page uses. A model is in a day's map only when it has a value for every hour of that day: a
// total over part of a day is too low to score, and a missing one is never 0.
func DailyWaterAndSnow(resp *openmeteo.ForecastAPIResponse) []DayTotals {
	hours := map[string][]int{}
	var dates []string
	for i, t := range resp.Hourly.Time {
		// The times are local to the point already.
		local, err := time.Parse("2006-01-02T15:04", t)
		if err != nil {
			continue
		}
		date := local.Format(time.DateOnly)
		if _, seen := hours[date]; !seen {
			dates = append(dates, date)
		}
		hours[date] = append(hours[date], i)
	}
	columns, _, _ := snowColumns(resp)
	days := make([]DayTotals, 0, len(dates))
	for _, date := range dates {
		day := DayTotals{Date: date, Water: map[string]float64{}, Snow: map[string]float64{}, SnowWater: map[string]float64{}}
		for _, c := range columns {
			if values, ok := covered(c.hourly.precipitation, hours[date]); ok {
				day.Water[c.model] = sum(values)
			}
			if values, ok := covered(c.hourly.snowfall, hours[date]); ok {
				day.Snow[c.model] = sum(values)
			}
			if inches, _, ok := daySplitWater(c, hours[date]); ok {
				day.SnowWater[c.model] = inches
			}
		}
		days = append(days, day)
	}
	return days
}

// daySplitWater is the model's snow water and rain water over the hours, and false when any hour lacks a
// value it needs.
func daySplitWater(c modelColumns, hours []int) (snow, rain float64, ok bool) {
	for _, i := range hours {
		s, r, ok := splitWater(modelInfo(c.model).OwnSnowfall, c.hourly, i)
		if !ok {
			return 0, 0, false
		}
		snow, rain = snow+s, rain+r
	}
	return snow, rain, len(hours) > 0
}

// DayWeather is one model's wind, temperature, rain and freezing level over one local date (MEDI-675). A
// field is nil when a column it needs lacks any hour of the date, so it is never 0 for a missing value.
type DayWeather struct {
	// GustMph is the strongest gust, and WindMph the mean of the hourly wind speeds.
	GustMph *float64
	WindMph *float64
	// WindFromDeg is where the wind comes from, in degrees, at the hour of the strongest gust. Without a
	// GustMph it is at the hour of the strongest wind speed: AIFS and AIGFS send no gusts.
	WindFromDeg *int
	// LowF and HighF are at the answer's elevation.
	LowF  *float64
	HighF *float64
	// RainIn is the water that falls as rain, split as the forecast page does (splitWater).
	RainIn *float64
	// FreezingLowFt and FreezingHighFt are the lowest and highest freezing level, in feet above sea level.
	FreezingLowFt  *float64
	FreezingHighFt *float64
}

// WeatherOn is each model's DayWeather on a local date, YYYY-MM-DD. A model with no value for it has no key.
func WeatherOn(resp *openmeteo.ForecastAPIResponse, date string) map[string]DayWeather {
	var hours []int
	for i, t := range resp.Hourly.Time {
		if strings.HasPrefix(t, date+"T") {
			hours = append(hours, i)
		}
	}
	out := map[string]DayWeather{}
	for _, c := range columnsByModel(resp) {
		if w := dayWeather(c, hours); w != (DayWeather{}) {
			out[c.model] = w
		}
	}
	return out
}

func dayWeather(c modelColumns, hours []int) DayWeather {
	var w DayWeather
	h := c.hourly
	strongest := -1 // the hour WindFromDeg is for
	if speeds, ok := covered(h.windSpeed, hours); ok {
		w.WindMph = pointer(mean(speeds))
		strongest = highestAt(h.windSpeed, hours)
	}
	if gusts, ok := covered(h.windGusts, hours); ok {
		w.GustMph = pointer(maxFloat(gusts))
		strongest = highestAt(h.windGusts, hours)
	}
	if _, ok := covered(h.windDirection, hours); ok && strongest >= 0 {
		w.WindFromDeg = pointer(*h.windDirection[strongest])
	}
	if temperatures, ok := covered(h.temperature, hours); ok {
		w.LowF, w.HighF = pointer(minFloat(temperatures)), pointer(maxFloat(temperatures))
	}
	if _, rain, ok := daySplitWater(c, hours); ok {
		w.RainIn = &rain
	}
	if levels, ok := covered(h.freezingLevelHeight, hours); ok {
		w.FreezingLowFt, w.FreezingHighFt = pointer(minFloat(levels)), pointer(maxFloat(levels))
	}
	return w
}

func pointer[T any](v T) *T { return &v }
