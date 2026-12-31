package openmeteo

import (
	"encoding/json"
	"fmt"
	"time"
)

// The upper-air request (request 3, ADR-0278) asks one model for the temperature and wind at five pressure
// levels, for the snow ratio of an hour with no usable NBM ratio.
// Sample request: https://api.open-meteo.com/v1/forecast?latitude=39.11&longitude=-107.65&hourly=temperature_850hPa,wind_speed_850hPa&models=gfs_global&timezone=GMT&forecast_days=14&timeformat=iso8601&wind_speed_unit=mph&temperature_unit=fahrenheit

// upperAirAnswer names the upper-air request's answers in errors and Store keys.
const upperAirAnswer = "upper-air"

// upperAirModel is the model and UpperAirLevels the pressure levels, in hPa, that the snow ratio was fitted
// with (scripts/snow-ratio-data/fetch.mjs). Fit it again before changing either.
var (
	upperAirModel  = []string{"gfs_global"}
	UpperAirLevels = []int{850, 800, 750, 700, 650}
)

func upperAirTemperature(hPa int) string { return fmt.Sprintf("temperature_%dhPa", hPa) }
func upperAirWind(hPa int) string        { return fmt.Sprintf("wind_speed_%dhPa", hPa) }

// upperAirVars are the request's ten hourly variables: temperature and wind speed at each level.
func upperAirVars() []string {
	vars := make([]string, 0, 2*len(UpperAirLevels))
	for _, level := range UpperAirLevels {
		vars = append(vars, upperAirTemperature(level), upperAirWind(level))
	}
	return vars
}

// UpperAirRequestCost is the weighted call count of one upper-air request for forecastDays days: 1.0 for 14
// days (10 variables, one model).
func UpperAirRequestCost(forecastDays int) float64 {
	return RequestCost(len(upperAirVars()), len(upperAirModel), forecastDays)
}

// UpperAirFetcher is the upper-air call. A ForecastFetcher that also implements it, as *Client does, gets
// its upper air added to every forecast.
type UpperAirFetcher interface {
	GetUpperAirRaw(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) ([]byte, error)
}

// GetUpperAirRaw fetches the upper-air request for the point and returns the body unchanged.
func (c *Client) GetUpperAirRaw(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) ([]byte, error) {
	fullUrl, err := c.forecastURL(latitude, longitude, elevationMeters, upperAirVars(), nil, upperAirModel, forecastDays, timezone)
	if err != nil {
		return nil, err
	}
	c.logger.Debug("fetching upper air", "url", fullUrl)
	return c.fetch(fullUrl, UpperAirRequestCost(forecastDays))
}

// UpperAirAPIResponse is the Open-Meteo answer to the upper-air request. Times are local to the point, like
// the forecast's; temperatures are in °F and winds in mph.
type UpperAirAPIResponse struct {
	// FetchedAt is when Medi got this answer; the caching client sets it.
	FetchedAt time.Time      `json:"-"`
	Hourly    EnsembleHourly `json:"hourly"`
}

// Level returns the temperature and wind speed columns at a pressure level; nil for one the answer lacks.
func (r *UpperAirAPIResponse) Level(hPa int) (temperature, windSpeed []*float64) {
	return r.Hourly.Columns[upperAirTemperature(hPa)], r.Hourly.Columns[upperAirWind(hPa)]
}

// upperAirKey is the upper-air request's cache key: the forecast's point, elevation, days and time zone.
func upperAirKey(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) cacheKey {
	return newCacheKey(latitude, longitude, elevationMeters, forecastDays, timezone, requestVariables(upperAirVars(), nil), upperAirModel)
}

// UpperAirKey is the Store key of the upper air fetched beside a saved forecast for the point. The forecast
// answer gives the rest of the request: its elevation, days (24 rows each) and time zone.
func (p RoundedPoint) UpperAirKey(forecast *ForecastAPIResponse) string {
	return upperAirKey(p.Latitude(), p.Longitude(), forecast.Elevation, len(forecast.Hourly.Time)/24, forecast.Timezone).storeKey(upperAirAnswer)
}

// DecodeUpperAir reads an upper-air answer from a Store, with its fetch time.
func DecodeUpperAir(answer StoredAnswer) (*UpperAirAPIResponse, error) {
	resp := new(UpperAirAPIResponse)
	if err := json.Unmarshal(answer.Body, resp); err != nil {
		return nil, fmt.Errorf("the saved upper air does not decode: %w", err)
	}
	resp.FetchedAt = answer.FetchedAt.UTC()
	return resp, nil
}
