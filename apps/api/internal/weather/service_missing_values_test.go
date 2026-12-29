package weather

import (
	"encoding/json"
	"fmt"
	"math"
	"medi/internal/providers/openmeteo"
	"medi/internal/types"
	"testing"
	"time"
)

// missingValuesNow is 10:30 on the first day of the synthetic response below, so current conditions use hour 10.
var missingValuesNow = time.Date(2025, 1, 23, 10, 30, 0, 0, mustLoadLocation("America/Denver"))

func mustLoadLocation(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}

// missingValuesResponse builds a two-day Open-Meteo response the way the live API sends it:
//   - GFS has every column. Temperature is null at hour 1 and a real 0 at hour 2. Day 2 temperatures are all null.
//     Snowfall is null at hour 3, 0.5 in at hours 4 and 5, and null for all of day 2.
//   - AIFS has only 30 hours of temperature (shorter than the time list) and no other columns.
//   - Every other model has no columns at all, as for a point outside its coverage (NBM at White Pass, BC).
func missingValuesResponse(t *testing.T) *openmeteo.ForecastAPIResponse {
	t.Helper()

	const hours = 48
	times := make([]string, hours)
	for i := range times {
		day := 23 + i/24
		times[i] = fmt.Sprintf("2025-01-%02dT%02d:00", day, i%24)
	}

	column := func(fill func(i int) any) []any {
		values := make([]any, hours)
		for i := range values {
			values[i] = fill(i)
		}
		return values
	}

	temperature := column(func(i int) any {
		switch {
		case i == 1 || i >= 24:
			return nil
		case i == 2:
			return 0.0
		default:
			return float64(10 + i)
		}
	})
	snowfall := column(func(i int) any {
		switch {
		case i == 3 || i >= 24:
			return nil
		case i == 4 || i == 5:
			return 0.5
		default:
			return 0.0
		}
	})
	constant := func(v any) []any { return column(func(int) any { return v }) }

	aifsTemperature := make([]any, 30)
	for i := range aifsTemperature {
		aifsTemperature[i] = 20.0
	}

	raw := map[string]any{
		"timezone": "America/Denver",
		"hourly": map[string]any{
			"time":                                   times,
			"temperature_2m_gfs_seamless":            temperature,
			"apparent_temperature_gfs_seamless":      temperature,
			"freezing_level_height_gfs_seamless":     constant(3000.0),
			"is_day_gfs_seamless":                    constant(1),
			"weather_code_gfs_seamless":              constant(3),
			"precipitation_probability_gfs_seamless": constant(40),
			"precipitation_gfs_seamless":             snowfall,
			"cloud_cover_gfs_seamless":               constant(50),
			"cloud_cover_low_gfs_seamless":           constant(10),
			"cloud_cover_mid_gfs_seamless":           constant(20),
			"cloud_cover_high_gfs_seamless":          constant(30),
			"visibility_gfs_seamless":                constant(10000.0),
			"wind_speed_10m_gfs_seamless":            constant(5.0),
			"wind_direction_10m_gfs_seamless":        constant(270),
			"wind_gusts_10m_gfs_seamless":            constant(12.0),
			"relative_humidity_2m_gfs_seamless":      constant(60),
			"rain_gfs_seamless":                      constant(0.0),
			"showers_gfs_seamless":                   constant(0.0),
			"snowfall_gfs_seamless":                  snowfall,
			"snow_depth_gfs_seamless":                constant(2.0),
			"temperature_2m_ecmwf_aifs025_single":    aifsTemperature,
		},
		"daily": map[string]any{
			"time":                      []string{"2025-01-23", "2025-01-24"},
			"weather_code_gfs_seamless": []any{3, nil},
			"snowfall_water_equivalent_sum_gfs_seamless": []any{0.1, nil},
			"sunrise_gfs_seamless":                       []any{"2025-01-23T07:20", nil},
			"sunset_gfs_seamless":                        []any{"2025-01-23T17:20", nil},
			"wind_direction_10m_dominant_gfs_seamless":   []any{270, nil},
		},
	}

	data, err := json.Marshal(raw)
	if err != nil {
		t.Fatalf("marshal synthetic response: %v", err)
	}
	var response openmeteo.ForecastAPIResponse
	if err := json.Unmarshal(data, &response); err != nil {
		t.Fatalf("unmarshal synthetic response: %v", err)
	}
	return &response
}

func mapMissingValues(t *testing.T) *Forecast {
	t.Helper()
	forecast, err := mapForecastAPIResponseToForecast(types.ForecastPoint{}, ModelGfsSeamless, missingValuesResponse(t), missingValuesNow)
	if err != nil {
		t.Fatalf("mapForecastAPIResponseToForecast returned error: %v", err)
	}
	if len(forecast.DailyForecasts) != 2 {
		t.Fatalf("DailyForecasts has %d days, want 2", len(forecast.DailyForecasts))
	}
	if got := len(forecast.DailyForecasts[0].HourlyForecasts); got != 24 {
		t.Fatalf("day 1 has %d hourly forecasts, want 24", got)
	}
	if got := len(forecast.DailyForecasts[1].HourlyForecasts); got != 24 {
		t.Fatalf("day 2 has %d hourly forecasts, want 24", got)
	}
	return forecast
}

func TestMapForecast_NullHourIsLeftOut(t *testing.T) {
	forecast := mapMissingValues(t)
	hour1 := forecast.DailyForecasts[0].HourlyForecasts[1]

	if temp, ok := hour1.Temperature[ModelGfsSeamless]; ok {
		t.Errorf("hour 1 GFS temperature = %v°F, want no value for a null", temp.Fahrenheit)
	}
	if temp, ok := hour1.ApparentTemperature[ModelGfsSeamless]; ok {
		t.Errorf("hour 1 GFS apparent temperature = %v°F, want no value for a null", temp.Fahrenheit)
	}
	if snow, ok := forecast.DailyForecasts[0].HourlyForecasts[3].Snowfall[ModelGfsSeamless]; ok {
		t.Errorf("hour 3 GFS snowfall = %v in, want no value for a null", snow.Inches)
	}
	// Values present in the same hour still come through.
	if _, ok := hour1.Wind[ModelGfsSeamless]; !ok {
		t.Error("hour 1 GFS wind missing, want it kept")
	}
}

func TestMapForecast_RealZeroIsReported(t *testing.T) {
	forecast := mapMissingValues(t)
	temp, ok := forecast.DailyForecasts[0].HourlyForecasts[2].Temperature[ModelGfsSeamless]
	if !ok {
		t.Fatal("hour 2 GFS temperature missing, want a real 0°F")
	}
	if temp.Fahrenheit != 0 {
		t.Errorf("hour 2 GFS temperature = %v°F, want 0", temp.Fahrenheit)
	}
	snow, ok := forecast.DailyForecasts[0].HourlyForecasts[0].Snowfall[ModelGfsSeamless]
	if !ok || snow.Inches != 0 {
		t.Errorf("hour 0 GFS snowfall = %v (present %v), want a real 0", snow.Inches, ok)
	}
}

func TestMapForecast_ModelWithNoValuesIsLeftOut(t *testing.T) {
	forecast := mapMissingValues(t)
	absent := []string{ModelGemSeamless, ModelEcmwIfs, ModelNcepNbmConus}

	cc := forecast.CurrentConditions
	if _, ok := cc.Temperature[ModelGfsSeamless]; !ok {
		t.Error("current GFS temperature missing")
	}
	for _, model := range absent {
		if _, ok := cc.Temperature[model]; ok {
			t.Errorf("current temperature has model %s, want it left out", model)
		}
		if _, ok := cc.Wind[model]; ok {
			t.Errorf("current wind has model %s, want it left out", model)
		}
		if _, ok := cc.Weather[model]; ok {
			t.Errorf("current weather has model %s, want it left out", model)
		}
		day := forecast.DailyForecasts[0]
		if _, ok := day.TotalSnowfall[model]; ok {
			t.Errorf("day 1 total snowfall has model %s, want it left out", model)
		}
		if _, ok := day.Sunrise[model]; ok {
			t.Errorf("day 1 sunrise has model %s, want it left out", model)
		}
		if _, ok := day.HourlyForecasts[0].IsDay[model]; ok {
			t.Errorf("hour 0 is-day has model %s, want it left out", model)
		}
	}
}

func TestMapForecast_ShortColumnStopsAtItsEnd(t *testing.T) {
	forecast := mapMissingValues(t)
	day1 := forecast.DailyForecasts[0]
	day2 := forecast.DailyForecasts[1]

	if _, ok := day1.HourlyForecasts[10].Temperature[ModelEcmwfAifs025Single]; !ok {
		t.Error("hour 10 AIFS temperature missing, want 20°F")
	}
	if _, ok := day2.HourlyForecasts[5].Temperature[ModelEcmwfAifs025Single]; !ok {
		t.Error("hour 29 AIFS temperature missing, want 20°F")
	}
	if temp, ok := day2.HourlyForecasts[6].Temperature[ModelEcmwfAifs025Single]; ok {
		t.Errorf("hour 30 AIFS temperature = %v°F, want no value past the end of the column", temp.Fahrenheit)
	}
	if _, ok := day1.HourlyForecasts[0].Wind[ModelEcmwfAifs025Single]; ok {
		t.Error("hour 0 AIFS wind present, want it left out with no wind columns")
	}
}

func TestMapForecast_DailyValuesUseHoursPresent(t *testing.T) {
	forecast := mapMissingValues(t)
	day1 := forecast.DailyForecasts[0]
	day2 := forecast.DailyForecasts[1]

	// Day 1 GFS temperatures: 10+i for hours 0 and 3..23, null at hour 1, 0 at hour 2.
	high, ok := day1.HighTemperature[ModelGfsSeamless]
	if !ok || high.Fahrenheit != 33 {
		t.Errorf("day 1 GFS high = %v (present %v), want 33°F", high.Fahrenheit, ok)
	}
	low, ok := day1.LowTemperature[ModelGfsSeamless]
	if !ok || low.Fahrenheit != 0 {
		t.Errorf("day 1 GFS low = %v (present %v), want 0°F", low.Fahrenheit, ok)
	}
	// Open-Meteo's 0.5 in at hours 4 and 5 is 7:1 snow, turned into snow at each hour's ratio (ADR-0109).
	want := 0.5 / OpenMeteoSnowRatio * (day1.HourlyForecasts[4].SnowRatio + day1.HourlyForecasts[5].SnowRatio)
	total, ok := day1.TotalSnowfall[ModelGfsSeamless]
	if !ok || math.Abs(total.Inches-want) > 1e-9 {
		t.Errorf("day 1 GFS total snowfall = %v (present %v), want %v in", total.Inches, ok, want)
	}

	// Day 2 GFS temperature and snowfall are all null: no value, not 0 or -1.
	if high, ok := day2.HighTemperature[ModelGfsSeamless]; ok {
		t.Errorf("day 2 GFS high = %v°F, want no value", high.Fahrenheit)
	}
	if low, ok := day2.LowTemperature[ModelGfsSeamless]; ok {
		t.Errorf("day 2 GFS low = %v°F, want no value", low.Fahrenheit)
	}
	if total, ok := day2.TotalSnowfall[ModelGfsSeamless]; ok {
		t.Errorf("day 2 GFS total snowfall = %v in, want no value", total.Inches)
	}
	// Day 2 daily columns from Open-Meteo are null too.
	if _, ok := day2.Weather[ModelGfsSeamless]; ok {
		t.Error("day 2 GFS weather present, want no value for a null")
	}
	if _, ok := day2.Sunrise[ModelGfsSeamless]; ok {
		t.Error("day 2 GFS sunrise present, want no value for a null")
	}
	// Wind is present every hour on day 2, so its daily max is still computed.
	if wind, ok := day2.MaxWindSpeed[ModelGfsSeamless]; !ok || wind.Mph != 5 {
		t.Errorf("day 2 GFS max wind = %v (present %v), want 5 mph", wind.Mph, ok)
	}
	// AIFS day 2 has temperatures for hours 24..29 only.
	if high, ok := day2.HighTemperature[ModelEcmwfAifs025Single]; !ok || high.Fahrenheit != 20 {
		t.Errorf("day 2 AIFS high = %v (present %v), want 20°F from the hours present", high.Fahrenheit, ok)
	}
}

func TestMapForecast_NoHoursDoesNotPanic(t *testing.T) {
	apiResponse := &openmeteo.ForecastAPIResponse{Timezone: "America/Denver"}
	apiResponse.Daily.Time = []string{"2025-01-23"}

	forecast, err := mapForecastAPIResponseToForecast(types.ForecastPoint{}, ModelGfsSeamless, apiResponse, missingValuesNow)
	if err != nil {
		t.Fatalf("mapForecastAPIResponseToForecast returned error: %v", err)
	}
	if n := len(forecast.CurrentConditions.Temperature); n != 0 {
		t.Errorf("current temperature has %d models, want 0", n)
	}
	if len(forecast.DailyForecasts) != 1 {
		t.Fatalf("DailyForecasts has %d days, want 1", len(forecast.DailyForecasts))
	}
	if n := len(forecast.DailyForecasts[0].TotalSnowfall); n != 0 {
		t.Errorf("day 1 total snowfall has %d models, want 0", n)
	}
}
