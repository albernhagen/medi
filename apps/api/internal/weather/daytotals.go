package weather

import (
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
			if inches, ok := daySnowWater(c, hours[date]); ok {
				day.SnowWater[c.model] = inches
			}
		}
		days = append(days, day)
	}
	return days
}

// daySnowWater is the model's snow water over the hours, and false when any hour lacks a value it needs.
func daySnowWater(c modelColumns, hours []int) (float64, bool) {
	total := 0.0
	for _, i := range hours {
		snow, _, ok := splitWater(modelInfo(c.model).OwnSnowfall, c.hourly, i)
		if !ok {
			return 0, false
		}
		total += snow
	}
	return total, true
}
