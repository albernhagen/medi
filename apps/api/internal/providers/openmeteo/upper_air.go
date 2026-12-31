package openmeteo

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"
)

// The upper-air request (request 3, ADR-0263): one model's temperature and wind above the ground, for the
// snow ratio of hours where NBM has none. It is the model MEDI-470 fetched the fit's data from.
var upperAirModels = []string{"gfs_global"}

// upperAirHourlyVars are temperature and wind speed at six pressure levels, about 760 to 3,600 m up.
// UpperAirRequestCost counts them; UpperAirAPIResponse has a column for each.
var upperAirHourlyVars = []string{
	"temperature_925hPa", "temperature_850hPa", "temperature_800hPa",
	"temperature_750hPa", "temperature_700hPa", "temperature_650hPa",
	"wind_speed_925hPa", "wind_speed_850hPa", "wind_speed_800hPa",
	"wind_speed_750hPa", "wind_speed_700hPa", "wind_speed_650hPa",
}

const upperAirAnswer = "upper air"

// UpperAirAPIResponse is the Open-Meteo answer to the upper-air request: °F and mph. With one model in the
// request, Open-Meteo adds no model name to the columns. A null, absent or short column is a missing value.
type UpperAirAPIResponse struct {
	// FetchedAt is when Medi got this answer from Open-Meteo; the caching client sets it.
	FetchedAt time.Time `json:"-"`
	Hourly    struct {
		Time              []string   `json:"time"`
		Temperature925hPa []*float64 `json:"temperature_925hPa"`
		Temperature850hPa []*float64 `json:"temperature_850hPa"`
		Temperature800hPa []*float64 `json:"temperature_800hPa"`
		Temperature750hPa []*float64 `json:"temperature_750hPa"`
		Temperature700hPa []*float64 `json:"temperature_700hPa"`
		Temperature650hPa []*float64 `json:"temperature_650hPa"`
		WindSpeed925hPa   []*float64 `json:"wind_speed_925hPa"`
		WindSpeed850hPa   []*float64 `json:"wind_speed_850hPa"`
		WindSpeed800hPa   []*float64 `json:"wind_speed_800hPa"`
		WindSpeed750hPa   []*float64 `json:"wind_speed_750hPa"`
		WindSpeed700hPa   []*float64 `json:"wind_speed_700hPa"`
		WindSpeed650hPa   []*float64 `json:"wind_speed_650hPa"`
	} `json:"hourly"`
}

// UpperAirFetcher is the upper-air call. A ForecastFetcher that also implements it, as *Client does, gets
// its upper air added to every forecast.
type UpperAirFetcher interface {
	GetUpperAirRaw(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) ([]byte, error)
}

// UpperAirRequestCost is the weighted call count of one upper-air request for forecastDays days: 1.2 for
// 14 days (12 variables, 1 model).
func UpperAirRequestCost(forecastDays int) float64 {
	return RequestCost(len(upperAirHourlyVars), len(upperAirModels), forecastDays)
}

// GetUpperAirRaw fetches the upper-air request (request 3) for the point and returns the body unchanged.
func (c *Client) GetUpperAirRaw(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) ([]byte, error) {
	fullUrl, err := c.forecastURL(latitude, longitude, elevationMeters, upperAirHourlyVars, nil, upperAirModels, forecastDays, timezone)
	if err != nil {
		return nil, err
	}
	c.logger.Debug("fetching upper air", "url", fullUrl)
	return c.fetch(fullUrl, UpperAirRequestCost(forecastDays))
}

// logUpperAirWithoutValues warns when an upper-air answer lacks any variable altogether, such as after
// Open-Meteo renames a level: snow ratios would quietly go back to surface temperature alone.
func logUpperAirWithoutValues(logger *slog.Logger, body []byte, latitude, longitude float64) {
	var answer struct {
		Hourly map[string]json.RawMessage `json:"hourly"`
	}
	if err := json.Unmarshal(body, &answer); err != nil {
		return // the cache reports the decode error itself
	}
	var missing []string
	for _, v := range upperAirHourlyVars {
		if !columnHasValue(answer.Hourly[v]) {
			missing = append(missing, v)
		}
	}
	if len(missing) > 0 {
		logger.Warn("open-meteo sent no values for some upper-air variables",
			"variables", strings.Join(missing, ","), "latitude", latitude, "longitude", longitude)
	}
}

// upperAirKey is the upper-air request's cache key.
func upperAirKey(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) cacheKey {
	return newCacheKey(latitude, longitude, elevationMeters, forecastDays, timezone,
		requestVariables(upperAirHourlyVars, nil), upperAirModels)
}

// UpperAirStoreKey is the Store key of the upper air fetched with a saved forecast, worked out from the
// point and what the forecast answer says of its own request.
func UpperAirStoreKey(point RoundedPoint, forecast *ForecastAPIResponse) string {
	days := int(math.Round(float64(len(forecast.Hourly.Time)) / 24))
	return upperAirKey(point.Latitude(), point.Longitude(), forecast.Elevation, days, forecast.Timezone).storeKey(upperAirAnswer)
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
