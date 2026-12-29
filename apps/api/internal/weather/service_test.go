package weather

import (
	"encoding/json"
	"medi/internal/providers/openmeteo"
	"medi/internal/types"
	"os"
	"testing"
)

func TestToPercentage(t *testing.T) {
	tests := []struct {
		name     string
		input    int
		expected float64
	}{
		{
			name:     "100 percent",
			input:    100,
			expected: 1.0,
		},
		{
			name:     "50 percent",
			input:    50,
			expected: 0.5,
		},
		{
			name:     "0 percent",
			input:    0,
			expected: 0.0,
		},
		{
			name:     "75 percent",
			input:    75,
			expected: 0.75,
		},
		{
			name:     "1 percent",
			input:    1,
			expected: 0.01,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := toPercentage(tt.input)
			if result != tt.expected {
				t.Errorf("toPercentage(%d) = %v, want %v", tt.input, result, tt.expected)
			}
		})
	}
}

func TestMinFloat(t *testing.T) {
	tests := []struct {
		name     string
		input    []float64
		expected float64
	}{
		{
			name:     "single value",
			input:    []float64{5.5},
			expected: 5.5,
		},
		{
			name:     "multiple values",
			input:    []float64{5.5, 2.2, 8.8, 1.1},
			expected: 1.1,
		},
		{
			name:     "negative values",
			input:    []float64{-5.5, -2.2, -8.8},
			expected: -8.8,
		},
		{
			name:     "mixed positive and negative",
			input:    []float64{5.5, -2.2, 8.8},
			expected: -2.2,
		},
		{
			name:     "empty slice",
			input:    []float64{},
			expected: -1,
		},
		{
			name:     "all same values",
			input:    []float64{3.0, 3.0, 3.0},
			expected: 3.0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := minFloat(tt.input)
			if result != tt.expected {
				t.Errorf("minFloat(%v) = %v, want %v", tt.input, result, tt.expected)
			}
		})
	}
}

func TestMaxFloat(t *testing.T) {
	tests := []struct {
		name     string
		input    []float64
		expected float64
	}{
		{
			name:     "single value",
			input:    []float64{5.5},
			expected: 5.5,
		},
		{
			name:     "multiple values",
			input:    []float64{5.5, 2.2, 8.8, 1.1},
			expected: 8.8,
		},
		{
			name:     "negative values",
			input:    []float64{-5.5, -2.2, -8.8},
			expected: -2.2,
		},
		{
			name:     "mixed positive and negative",
			input:    []float64{5.5, -2.2, 8.8},
			expected: 8.8,
		},
		{
			name:     "empty slice",
			input:    []float64{},
			expected: -1,
		},
		{
			name:     "all same values",
			input:    []float64{3.0, 3.0, 3.0},
			expected: 3.0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := maxFloat(tt.input)
			if result != tt.expected {
				t.Errorf("maxFloat(%v) = %v, want %v", tt.input, result, tt.expected)
			}
		})
	}
}

func TestSum(t *testing.T) {
	tests := []struct {
		name     string
		input    []float64
		expected float64
	}{
		{
			name:     "single value",
			input:    []float64{5.5},
			expected: 5.5,
		},
		{
			name:     "multiple values",
			input:    []float64{1.0, 2.0, 3.0},
			expected: 6.0,
		},
		{
			name:     "negative values",
			input:    []float64{-1.0, -2.0, -3.0},
			expected: -6.0,
		},
		{
			name:     "mixed positive and negative",
			input:    []float64{5.0, -2.0, 3.0},
			expected: 6.0,
		},
		{
			name:     "empty slice",
			input:    []float64{},
			expected: 0.0,
		},
		{
			name:     "zero values",
			input:    []float64{0.0, 0.0, 0.0},
			expected: 0.0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := sum(tt.input)
			if result != tt.expected {
				t.Errorf("sum(%v) = %v, want %v", tt.input, result, tt.expected)
			}
		})
	}
}

func TestMapForecastAPIResponseToForecast(t *testing.T) {
	// Load real API response from testdata file
	data, err := os.ReadFile("testdata/openmeteo_forecast_response.json")
	if err != nil {
		t.Fatalf("Failed to read testdata file: %v", err)
	}

	var apiResponse openmeteo.ForecastAPIResponse
	if err := json.Unmarshal(data, &apiResponse); err != nil {
		t.Fatalf("Failed to unmarshal API response: %v", err)
	}

	// Create forecast point matching the API response (Aspen, Colorado)
	forecastPoint := types.ForecastPoint{
		Coordinates: types.Coords{
			Latitude:  39.11539,
			Longitude: -107.6584,
		},
		Elevation: types.Elevation{
			Meters: 4352,
		},
	}

	forecast, err := mapForecastAPIResponseToForecast(forecastPoint, ModelGfsSeamless, &apiResponse, snapshotNow)

	if err != nil {
		t.Fatalf("mapForecastAPIResponseToForecast returned error: %v", err)
	}

	// Verify basic forecast properties
	if forecast.Timezone != "America/Denver" {
		t.Errorf("Timezone = %v, want America/Denver", forecast.Timezone)
	}

	if forecast.PrimaryModel != ModelGfsSeamless {
		t.Errorf("PrimaryModel = %v, want %v", forecast.PrimaryModel, ModelGfsSeamless)
	}

	if forecast.ForecastPoint.Coordinates.Latitude != forecastPoint.Coordinates.Latitude {
		t.Errorf("ForecastPoint.Latitude = %v, want %v", forecast.ForecastPoint.Coordinates.Latitude, forecastPoint.Coordinates.Latitude)
	}

	// Verify current conditions were mapped (should have 5 models)
	if len(forecast.CurrentConditions.Temperature) != 8 {
		t.Errorf("CurrentConditions.Temperature has %d models, want 8", len(forecast.CurrentConditions.Temperature))
	}

	// Verify temperature mapping for GFS model (values from real API will vary)
	gfsTemp, ok := forecast.CurrentConditions.Temperature.GetForModel(ModelGfsSeamless)
	if !ok {
		t.Error("GFS model not found in temperature map")
	} else {
		// Temperature should be reasonable (between -50°F and 120°F)
		if gfsTemp.Fahrenheit < -50 || gfsTemp.Fahrenheit > 120 {
			t.Errorf("GFS temperature %v°F seems unreasonable", gfsTemp.Fahrenheit)
		}
		t.Logf("Current GFS temperature: %.1f°F", gfsTemp.Fahrenheit)
	}

	// Verify wind mapping for GFS model
	gfsWind, ok := forecast.CurrentConditions.Wind.GetForModel(ModelGfsSeamless)
	if !ok {
		t.Error("GFS model not found in wind map")
	} else {
		// Wind speed should be non-negative and reasonable (< 200 mph)
		if gfsWind.Speed.Mph < 0 || gfsWind.Speed.Mph > 200 {
			t.Errorf("GFS wind speed %v mph seems unreasonable", gfsWind.Speed.Mph)
		}
		t.Logf("Current GFS wind: %.1f mph from %.0f°", gfsWind.Speed.Mph, gfsWind.Direction.Degrees)
	}

	// Verify daily forecasts were created (should be 16 days based on real API)
	if len(forecast.DailyForecasts) != 16 {
		t.Errorf("DailyForecasts has %d days, want 16", len(forecast.DailyForecasts))
	}

	// Verify first daily forecast has valid data
	if len(forecast.DailyForecasts) > 0 {
		firstDay := forecast.DailyForecasts[0]

		// The day's main wind direction is worked out from the hours.
		if d, ok := firstDay.WindDominantDirection.GetForModel(ModelGfsSeamless); !ok || d.Degrees < 0 || d.Degrees >= 360 {
			t.Errorf("GFS main wind direction = %v (present %v), want 0 to 359", d.Degrees, ok)
		}
		// The fixture has no conditions answer: no sunrise or sunset.
		if firstDay.Sunrise != nil || firstDay.Sunset != nil {
			t.Error("sunrise or sunset set without the conditions answer")
		}
	}

	t.Logf("Successfully mapped forecast with %d daily forecasts and %d models",
		len(forecast.DailyForecasts), len(forecast.CurrentConditions.Temperature))
}

func TestMapForecastAPIResponseToForecast_AspenSnapshot(t *testing.T) {
	// Load the refreshed snapshot captured from the live API
	data, err := os.ReadFile("testdata/openmeteo_forecast_response.json")
	if err != nil {
		t.Fatalf("Failed to read testdata file: %v", err)
	}

	var apiResponse openmeteo.ForecastAPIResponse
	if err := json.Unmarshal(data, &apiResponse); err != nil {
		t.Fatalf("Failed to unmarshal API response: %v", err)
	}

	forecastPoint := types.ForecastPoint{
		Coordinates: types.Coords{
			Latitude:  39.11539,
			Longitude: -107.6584,
		},
		Elevation: types.Elevation{
			Meters: 2743.5 * 0.3048,
		},
	}

	// Test with each model that we know should work
	models := []string{
		ModelGfsSeamless,
		ModelGemSeamless,
		ModelEcmwIfs,
		ModelNcepNbmConus,
		ModelEcmwfAifs025Single,
	}

	for _, model := range models {
		t.Run(model, func(t *testing.T) {
			forecast, err := mapForecastAPIResponseToForecast(forecastPoint, model, &apiResponse, snapshotNow)
			if err != nil {
				t.Fatalf("mapForecastAPIResponseToForecast(%s) error: %v", model, err)
			}

			// Timezone should be America/Denver
			if forecast.Timezone != "America/Denver" {
				t.Errorf("Timezone = %q, want America/Denver", forecast.Timezone)
			}

			// Should have 16 daily forecasts
			if len(forecast.DailyForecasts) != 16 {
				t.Errorf("DailyForecasts = %d, want 16", len(forecast.DailyForecasts))
			}

			// Primary model should match
			if forecast.PrimaryModel != model {
				t.Errorf("PrimaryModel = %q, want %q", forecast.PrimaryModel, model)
			}
		})
	}

	// Detailed validation with GFS model
	forecast, err := mapForecastAPIResponseToForecast(forecastPoint, ModelGfsSeamless, &apiResponse, snapshotNow)
	if err != nil {
		t.Fatalf("mapForecastAPIResponseToForecast error: %v", err)
	}

	// All 8 models have current conditions at the snapshot's hour (RRFS's 90 hours include it).
	if len(forecast.CurrentConditions.Temperature) != 8 {
		t.Errorf("CurrentConditions.Temperature has %d models, want 8", len(forecast.CurrentConditions.Temperature))
	}
	if len(forecast.CurrentConditions.Wind) != 8 {
		t.Errorf("CurrentConditions.Wind has %d models, want 8", len(forecast.CurrentConditions.Wind))
	}
	if len(forecast.CurrentConditions.CloudCover) != 8 {
		t.Errorf("CurrentConditions.CloudCover has %d models, want 8", len(forecast.CurrentConditions.CloudCover))
	}

	// Validate temperature ranges are reasonable for all models
	for model, temp := range forecast.CurrentConditions.Temperature {
		if temp.Fahrenheit < -60 || temp.Fahrenheit > 130 {
			t.Errorf("Model %s: temperature %.1f°F is out of reasonable range", model, temp.Fahrenheit)
		}
	}

	// Validate wind values
	for model, wind := range forecast.CurrentConditions.Wind {
		if wind.Speed.Mph < 0 || wind.Speed.Mph > 200 {
			t.Errorf("Model %s: wind speed %.1f mph is out of reasonable range", model, wind.Speed.Mph)
		}
		if wind.Direction.Degrees < 0 || wind.Direction.Degrees > 360 {
			t.Errorf("Model %s: wind direction %.0f° is out of range", model, wind.Direction.Degrees)
		}
	}

	// Validate first daily forecast
	if len(forecast.DailyForecasts) > 0 {
		day := forecast.DailyForecasts[0]

		// No AIFS or AIGFS gusts and no ECMWF freezing level: left out, never 0.
		for _, model := range []string{ModelEcmwfAifs025Single, ModelNcepAigfs025} {
			if g, ok := day.MaxWindGusts[model]; ok {
				t.Errorf("%s gusts = %v, want none", model, g.Mph)
			}
		}
		if f, ok := day.HighestFreezingLevelHeightFt[ModelEcmwIfs]; ok {
			t.Errorf("ECMWF freezing level = %v, want none", f)
		}
		swe := 0.0
		for _, h := range day.HourlyForecasts {
			swe += h.SnowWater[ModelGfsSeamless].Inches
		}

		// High/low temps should make sense
		high, hok := day.HighTemperature.GetForModel(ModelGfsSeamless)
		low, lok := day.LowTemperature.GetForModel(ModelGfsSeamless)
		if hok && lok {
			if high.Fahrenheit < low.Fahrenheit {
				t.Errorf("High temp (%.1f°F) < Low temp (%.1f°F)", high.Fahrenheit, low.Fahrenheit)
			}
		}

		t.Logf("Day 1: high=%.1f°F low=%.1f°F swe=%.3fin",
			high.Fahrenheit, low.Fahrenheit, swe)
	}

	t.Logf("Successfully validated forecast with %d daily forecasts across %d models",
		len(forecast.DailyForecasts), len(forecast.CurrentConditions.Temperature))
}

func TestMapForecastAPIResponseToForecast_InvalidTimezone(t *testing.T) {
	apiResponse := &openmeteo.ForecastAPIResponse{Timezone: "Invalid/Timezone"}
	apiResponse.Hourly.Time = []string{"2025-01-23T00:00"}

	forecastPoint := types.ForecastPoint{}

	_, err := mapForecastAPIResponseToForecast(forecastPoint, ModelGfsSeamless, apiResponse, snapshotNow)

	if err == nil {
		t.Fatal("Expected error for invalid timezone, got nil")
	}
}
