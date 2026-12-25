package weather

import (
	"encoding/json"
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
	// NAM's temperatures cover all of day 1 and 6 hours of day 2.
	if day1.PartialDay[ModelNcepNamConus] {
		t.Error("day 1 NAM is complete, want it not marked")
	}
	if !day2.PartialDay[ModelNcepNamConus] {
		t.Error("day 2 NAM stops after 6 hours, want it marked partial")
	}
	if _, ok := day1.PartialDay[ModelGemSeamless]; ok {
		t.Error("GEM has no values, want no partial mark")
	}
}

func TestMapForecast_LiquidPrecipitation(t *testing.T) {
	inch := func(v float64) *float64 { return &v }
	tests := []struct {
		name          string
		rain, showers []*float64
		want          float64
		wantOK        bool
	}{
		{"both", []*float64{inch(0.2)}, []*float64{inch(0.1)}, 0.3, true},
		{"model never sends showers", []*float64{inch(0.2)}, []*float64{nil, nil}, 0.2, true},
		{"model has no showers column", []*float64{inch(0.2)}, nil, 0.2, true},
		{"showers missing this hour only", []*float64{inch(0.2)}, []*float64{nil, inch(0.1)}, 0, false},
		{"neither", nil, nil, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			columns := []modelColumns{{model: ModelNcepNamConus, hourly: hourlyColumns{rain: tt.rain, showers: tt.showers}}}
			got, ok := mapHourlyForecast(columns, 0, missingValuesNow).LiquidPrecipitation[ModelNcepNamConus]
			if ok != tt.wantOK || got.Inches < tt.want-1e-9 || got.Inches > tt.want+1e-9 {
				t.Errorf("hourly liquid = %v (present %v), want %v (present %v)", got.Inches, ok, tt.want, tt.wantOK)
			}
		})
	}
}

// The committed sample's NAM run ends after hour 77, partway through day 4.
func TestMapForecast_SampleNamStopsAtTheEndOfItsRun(t *testing.T) {
	data, err := os.ReadFile("testdata/openmeteo_forecast_response.json")
	if err != nil {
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

	day4, day5 := forecast.DailyForecasts[3], forecast.DailyForecasts[4]
	if _, ok := day4.HourlyForecasts[5].Temperature[ModelNcepNamConus]; !ok {
		t.Error("hour 77 NAM temperature missing, want its last value")
	}
	for name, hour := range map[string]HourlyForecast{"hour 78": day4.HourlyForecasts[6], "day 5": day5.HourlyForecasts[0]} {
		if _, ok := hour.Temperature[ModelNcepNamConus]; ok {
			t.Errorf("%s NAM temperature present, want none after the run ends", name)
		}
		if _, ok := hour.Wind[ModelNcepNamConus]; ok {
			t.Errorf("%s NAM wind present, want none after the run ends", name)
		}
		if _, ok := hour.Temperature[ModelGfsSeamless]; !ok {
			t.Errorf("%s GFS temperature missing, want it kept", name)
		}
	}
	if !day4.PartialDay[ModelNcepNamConus] {
		t.Error("day 4 NAM has 6 hours, want it marked partial")
	}
	if total, ok := day5.TotalSnowfall[ModelNcepNamConus]; ok {
		t.Errorf("day 5 NAM snowfall total = %v, want no value", total.Inches)
	}
}
