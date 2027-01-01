//go:build integration

package weather

import (
	"encoding/json"
	"medi/internal/livetest"
	"medi/internal/providers/openmeteo"
	"medi/internal/types"
	"net/http"
	"testing"
	"time"
)

func TestMain(m *testing.M) { livetest.Main(m) }

func TestMapForecastAPIResponseToForecast_Integration(t *testing.T) {
	// Real OpenMeteo API request for Aspen, Colorado
	url := "https://api.open-meteo.com/v1/forecast?elevation=4352.000000&forecast_days=14&hourly=temperature_2m%2Cprecipitation%2Crain%2Csnowfall%2Cwind_speed_10m%2Cwind_direction_10m%2Cwind_gusts_10m%2Cfreezing_level_height%2Ccloud_cover%2Csnow_depth&latitude=39.115390&longitude=-107.658400&models=ncep_nbm_conus%2Cecmwf_ifs%2Cecmwf_aifs025_single%2Cgfs_seamless%2Cncep_aigfs025%2Cgem_seamless%2Cicon_seamless%2Cncep_rrfs_conus&precipitation_unit=inch&temperature_unit=fahrenheit&timeformat=iso8601&timezone=America%2FDenver&wind_speed_unit=mph"

	// Make HTTP request
	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("Failed to make HTTP request: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("Expected status 200, got %d", resp.StatusCode)
	}

	// Unmarshal response
	var apiResponse openmeteo.ForecastAPIResponse
	if err := json.NewDecoder(resp.Body).Decode(&apiResponse); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	// Create forecast point
	forecastPoint := types.ForecastPoint{
		Coordinates: types.Coords{
			Latitude:  39.11539,
			Longitude: -107.6584,
		},
		Elevation: types.Elevation{
			Meters: 4352,
		},
	}

	// Map to our forecast structure
	forecast, err := mapForecastAPIResponseToForecast(forecastPoint, ModelGfsSeamless, &apiResponse, time.Now())
	if err != nil {
		t.Fatalf("Failed to map forecast: %v", err)
	}

	// Validate basic properties
	if forecast.Timezone != "America/Denver" {
		t.Errorf("Expected timezone America/Denver, got %s", forecast.Timezone)
	}

	if forecast.PrimaryModel != ModelGfsSeamless {
		t.Errorf("Expected primary model %s, got %s", ModelGfsSeamless, forecast.PrimaryModel)
	}

	// Validate current conditions were populated
	if len(forecast.CurrentConditions.Temperature) == 0 {
		t.Error("Current conditions temperature map is empty")
	}

	if len(forecast.CurrentConditions.Wind) == 0 {
		t.Error("Current conditions wind map is empty")
	}

	// Validate we have temperature for GFS model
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

	// Validate we have wind for GFS model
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

	// Validate daily forecasts
	if len(forecast.DailyForecasts) != 14 {
		t.Errorf("Expected 14 daily forecasts, got %d", len(forecast.DailyForecasts))
	}

	// Validate first daily forecast
	if len(forecast.DailyForecasts) > 0 {
		firstDay := forecast.DailyForecasts[0]

		// The service in this test has no conditions call: no sunrise.
		if firstDay.Sunrise != nil {
			t.Error("sunrise set without the conditions answer")
		}
	}

	// Validate we have multiple models
	modelCount := len(forecast.CurrentConditions.Temperature)
	if modelCount < 6 {
		t.Errorf("Expected at least 6 of the 8 models in temperature map (NBM and RRFS cover only part of the world), got %d", modelCount)
	}

	t.Logf("Successfully mapped forecast with %d daily forecasts and %d models",
		len(forecast.DailyForecasts), modelCount)
}
