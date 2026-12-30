package weather

import (
	"encoding/json"
	"math"
	"os"
	"testing"
	"time"

	"medi/internal/providers/openmeteo"
	"medi/internal/types"
)

func TestDailyWaterAndSnowMatchesTheForecastPageOnWholeDays(t *testing.T) {
	raw, err := os.ReadFile("testdata/openmeteo_forecast_response.json")
	if err != nil {
		t.Fatal(err)
	}
	var resp openmeteo.ForecastAPIResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatal(err)
	}
	page, err := mapForecastAPIResponseToForecast(types.ForecastPoint{}, ModelGfsSeamless, &resp, time.Date(2026, 2, 19, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	days := DailyWaterAndSnow(&resp)
	if len(days) != 16 || days[0].Date != "2026-02-19" || days[15].Date != "2026-03-06" {
		t.Fatalf("got %d days: %+v", len(days), days)
	}
	for i, day := range days {
		for model, inches := range day.Water {
			if want := page.DailyForecasts[i].TotalPrecipitation[model].Inches; math.Abs(inches-want) > 1e-9 {
				t.Errorf("%s %s water = %v, the page shows %v", day.Date, model, inches, want)
			}
		}
		for model, inches := range day.Snow {
			if want := page.DailyForecasts[i].TotalSnowfall[model].Inches; math.Abs(inches-want) > 1e-9 {
				t.Errorf("%s %s snow = %v, the page shows %v", day.Date, model, inches, want)
			}
		}
	}
	// GEM's values stop 8 hours into day 10, so day 9 is its last whole one. GFS has every hour.
	if _, ok := days[9].Water[ModelGemSeamless]; !ok {
		t.Error("GEM has every hour of day 9")
	}
	for _, i := range []int{10, 11} {
		if v, ok := days[i].Water[ModelGemSeamless]; ok {
			t.Errorf("GEM day %d = %v, want none", i, v)
		}
		if v, ok := days[i].Snow[ModelGemSeamless]; ok {
			t.Errorf("GEM day %d snow = %v, want none", i, v)
		}
	}
	if _, ok := days[15].Water[ModelGfsSeamless]; !ok {
		t.Error("GFS has every hour of day 15")
	}
}
