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
			columns := []modelColumns{{model: ModelEcmwfAifs025Single, hourly: hourlyColumns{rain: tt.rain, showers: tt.showers}}}
			got, ok := mapHourlyForecast(columns, 0, missingValuesNow).LiquidPrecipitation[ModelEcmwfAifs025Single]
			if ok != tt.wantOK || got.Inches < tt.want-1e-9 || got.Inches > tt.want+1e-9 {
				t.Errorf("hourly liquid = %v (present %v), want %v (present %v)", got.Inches, ok, tt.want, tt.wantOK)
			}
		})
	}
}

// The committed Grand Mesa sample was recorded when Medi still asked for GraphCast and NAM (MEDI-74 dropped
// them). It still reads: their columns are ignored, and the five models left map from their own columns, so
// a Colorado point gets the same values for them as before.
func TestMapForecast_RecordedSampleWithDroppedModelsMapsTheFiveLeft(t *testing.T) {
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
	if raw.Hourly["temperature_2m_ncep_nam_conus"] == nil || raw.Hourly["temperature_2m_gfs_graphcast025"] == nil {
		t.Fatal("sample has no NAM or GraphCast column: this test no longer checks that old recordings still read")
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
	if len(hour0.Temperature) != 5 {
		t.Errorf("hour 0 has temperatures for %d models (%v), want the 5 Medi asks for", len(hour0.Temperature), hour0.Temperature.Models())
	}
	suffix := map[string]string{
		ModelGemSeamless:        "gem_seamless",
		ModelEcmwIfs:            "ecmwf_ifs",
		ModelGfsSeamless:        "gfs_seamless",
		ModelNcepNbmConus:       "ncep_nbm_conus",
		ModelEcmwfAifs025Single: "ecmwf_aifs025_single",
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
}
