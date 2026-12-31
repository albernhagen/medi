package weather

import (
	"encoding/json"
	"math"
	"medi/internal/providers/openmeteo"
	"medi/internal/types"
	"os"
	"testing"
)

func TestMapForecast_PartialDayIsMarked(t *testing.T) {
	forecast := mapMissingValues(t)
	day1, day2 := forecast.DailyForecasts[0], forecast.DailyForecasts[1]

	// GFS has single missing hours on day 1, and whole missing columns but no partial ones on day 2.
	if !day1.PartialDay[ModelGfsSeamless] {
		t.Error("day 1 GFS has gaps, want it marked partial")
	}
	if day2.PartialDay[ModelGfsSeamless] {
		t.Error("day 2 GFS has no partly filled column, want it not marked")
	}
	// AIFS's temperatures cover all of day 1 and 6 hours of day 2.
	if day1.PartialDay[ModelEcmwfAifs025Single] {
		t.Error("day 1 AIFS is complete, want it not marked")
	}
	if !day2.PartialDay[ModelEcmwfAifs025Single] {
		t.Error("day 2 AIFS stops after 6 hours, want it marked partial")
	}
	if _, ok := day1.PartialDay[ModelGemSeamless]; ok {
		t.Error("GEM has no values, want no partial mark")
	}
}

func TestMapForecast_SnowAndRainWater(t *testing.T) {
	inch := func(v float64) []*float64 { return []*float64{&v} }
	tests := []struct {
		name               string
		model              string
		h                  hourlyColumns
		wantSnow, wantRain float64
		wantOK             bool
	}{
		// 2027-01-02 at Red Mountain Pass, about 20°F: ECMWF had 0.58 in of water, 4.06 in of Open-Meteo
		// snowfall and 0.12 in of showers that the page drew as rain. Showers are not read any more.
		{"cold ECMWF hour is all snow", ModelEcmwIfs,
			hourlyColumns{precipitation: inch(0.58), sevenToOneSnowfall: inch(4.06), rain: inch(0)}, 0.58, 0, true},
		{"mixed GFS hour", ModelGfsSeamless,
			hourlyColumns{precipitation: inch(0.3), sevenToOneSnowfall: inch(0.7)}, 0.1, 0.2, true},
		{"rain never below 0", ModelIconSeamless,
			hourlyColumns{precipitation: inch(0.1), sevenToOneSnowfall: inch(1.4)}, 0.2, 0, true},
		{"RRFS uses its rain", ModelNcepRrfsConus,
			hourlyColumns{precipitation: inch(0.3), rain: inch(0.1), sevenToOneSnowfall: inch(5)}, 0.2, 0.1, true},
		{"NBM snow never below 0", ModelNcepNbmConus,
			hourlyColumns{precipitation: inch(0.1), rain: inch(0.2)}, 0, 0.2, true},
		{"no water", ModelGfsSeamless, hourlyColumns{sevenToOneSnowfall: inch(1)}, 0, 0, false},
		{"NBM without rain", ModelNcepNbmConus, hourlyColumns{precipitation: inch(0.1)}, 0, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hf := mapHourlyForecast([]modelColumns{{model: tt.model, hourly: tt.h}}, 0, missingValuesNow)
			snow, snowOK := hf.SnowWater[tt.model]
			rain, rainOK := hf.RainWater[tt.model]
			if snowOK != tt.wantOK || rainOK != tt.wantOK ||
				math.Abs(snow.Inches-tt.wantSnow) > 1e-9 || math.Abs(rain.Inches-tt.wantRain) > 1e-9 {
				t.Errorf("snow water %v (present %v), rain water %v (present %v); want %v and %v (present %v)",
					snow.Inches, snowOK, rain.Inches, rainOK, tt.wantSnow, tt.wantRain, tt.wantOK)
			}
		})
	}
}

// The recorded Grand Mesa sample, extended by hand to the eight models (MEDI-275): every model maps from
// its own columns, and a model with no value at an hour is left out.
func TestMapForecast_RecordedSampleMapsEveryModelFromItsOwnColumns(t *testing.T) {
	data, err := os.ReadFile("testdata/openmeteo_forecast_response.json")
	if err != nil {
		t.Fatal(err)
	}
	var raw struct {
		Hourly map[string]json.RawMessage `json:"hourly"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	var response openmeteo.ForecastAPIResponse
	if err := json.Unmarshal(data, &response); err != nil {
		t.Fatal(err)
	}
	forecast, err := mapForecastAPIResponseToForecast(types.ForecastPoint{}, ModelGfsSeamless, &response, snapshotNow)
	if err != nil {
		t.Fatal(err)
	}

	hour0 := forecast.DailyForecasts[0].HourlyForecasts[0]
	if len(hour0.Temperature) != 8 {
		t.Errorf("hour 0 has temperatures for %d models (%v), want 8", len(hour0.Temperature), hour0.Temperature.Models())
	}
	suffix := map[string]string{
		ModelNcepNbmConus:       "ncep_nbm_conus",
		ModelEcmwIfs:            "ecmwf_ifs",
		ModelEcmwfAifs025Single: "ecmwf_aifs025_single",
		ModelGfsSeamless:        "gfs_seamless",
		ModelNcepAigfs025:       "ncep_aigfs025",
		ModelGemSeamless:        "gem_seamless",
		ModelIconSeamless:       "icon_seamless",
		ModelNcepRrfsConus:      "ncep_rrfs_conus",
	}
	for model, s := range suffix {
		var column []*float64
		if err := json.Unmarshal(raw.Hourly["temperature_2m_"+s], &column); err != nil || len(column) == 0 {
			t.Fatalf("%s: sample temperature column: %v", model, err)
		}
		want := column[0]
		got, ok := hour0.Temperature[model]
		if want == nil || !ok || got.Fahrenheit != *want {
			t.Errorf("hour 0 %s temperature = %v (present %v), want %v from its own column", model, got.Fahrenheit, ok, want)
		}
	}
	// RRFS has 90 hours: nothing on day 5.
	if _, ok := forecast.DailyForecasts[4].HourlyForecasts[0].Temperature[ModelNcepRrfsConus]; ok {
		t.Error("RRFS temperature on day 5, want none past its 90 hours")
	}
}
