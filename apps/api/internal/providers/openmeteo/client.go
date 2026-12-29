package openmeteo

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"medi/internal/providers/httpclient"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// API Docs: https://open-meteo.com/en/docs
// Sample forecast request: https://api.open-meteo.com/v1/forecast?latitude=39.11&longitude=-107.65&hourly=temperature_2m,precipitation,rain,snowfall,wind_speed_10m,wind_direction_10m,wind_gusts_10m,freezing_level_height,cloud_cover,snow_depth&models=ncep_nbm_conus,ecmwf_ifs,ecmwf_aifs025_single,gfs_seamless,ncep_aigfs025,gem_seamless,icon_seamless,ncep_rrfs_conus&timezone=GMT&forecast_days=14&timeformat=iso8601&wind_speed_unit=mph&temperature_unit=fahrenheit&precipitation_unit=inch
// Sample conditions request: the same without models, with hourly=apparent_temperature,relative_humidity_2m,precipitation_probability,cloud_cover_low,cloud_cover_mid,cloud_cover_high,visibility,weather_code,is_day&daily=sunrise,sunset
const (
	baseForecastURL = "https://api.open-meteo.com/v1/forecast"
	// maxResponseBytes caps the body read. A 14-day, 8-model response is under 1 MB.
	maxResponseBytes = 32 << 20
	// maxErrorBodyBytes caps the body read from a non-200 answer.
	maxErrorBodyBytes = 4 << 10
	// dailyLimitMessage is the reason Open-Meteo sends with a 429 once the day's calls are used up.
	dailyLimitMessage = "Daily API request limit exceeded"
	// hourlyLimitMessage is the reason it sends once the hour's calls are used up.
	hourlyLimitMessage = "Hourly API request limit exceeded"
)

// ErrUpstreamDailyLimit means Open-Meteo answered 429 because the day's calls are used up.
var ErrUpstreamDailyLimit = errors.New("open-meteo refused the call: daily API request limit exceeded")

// RateLimitError means Open-Meteo answered 429 for a limit shorter than a day.
type RateLimitError struct {
	Hourly bool // the hour's calls are used up; false means the minute's, or a reason it didn't name
	Body   string
}

func (e *RateLimitError) Error() string {
	return fmt.Sprintf("fetch returned status %d: %s", http.StatusTooManyRequests, e.Body)
}

// hourlyVars and modelVars are the forecast request (request 1) every GetForecast sends: ten hourly
// variables for every model, no daily ones. ForecastRequestCost counts them (ADR-0123).
var hourlyVars = []string{
	"temperature_2m",
	"precipitation",
	"rain",
	"snowfall",
	"wind_speed_10m",
	"wind_direction_10m",
	"wind_gusts_10m",
	"freezing_level_height",
	"cloud_cover",
	"snow_depth",
}

// modelVars are the forecast's models, in the order the page shows them.
var modelVars = []string{
	"ncep_nbm_conus",
	"ecmwf_ifs",
	"ecmwf_aifs025_single",
	"gfs_seamless",
	"ncep_aigfs025",
	"gem_seamless",
	"icon_seamless",
	"ncep_rrfs_conus",
}

// conditionsHourlyVars and conditionsDailyVars are the conditions request (request 2): one value set for
// the point, with no models parameter, so Open-Meteo picks its best match. ConditionsRequestCost counts it.
var conditionsHourlyVars = []string{
	"apparent_temperature",
	"relative_humidity_2m",
	"precipitation_probability",
	"cloud_cover_low",
	"cloud_cover_mid",
	"cloud_cover_high",
	"visibility",
	"weather_code",
	"is_day",
}

var conditionsDailyVars = []string{"sunrise", "sunset"}

// snowWindHourlyVars, snowWindModelVars and SnowWindDays are the small request GetSnowWind sends.
// SnowWindRequestCost counts it. precipitation and temperature_2m let the weather package turn snowfall into
// snow depth with the same ratios as the full forecast (ADR-0109). The dashboard keeps its own five models
// (MEDI-275): the forecast's eight would double the cost of every line on it.
var snowWindHourlyVars = []string{"snowfall", "wind_gusts_10m", "precipitation", "temperature_2m"}

var snowWindModelVars = []string{
	"gem_seamless",
	"ecmwf_ifs",
	"gfs_seamless",
	"ncep_nbm_conus",
	"ecmwf_aifs025_single",
}

// SnowWindDays is how many days GetSnowWind asks for: today and tomorrow, so today is whole in any time zone.
const SnowWindDays = 2

// SnowWindRequestCost is the weighted call count of one GetSnowWind request: 2 (4 variables × 5 models).
func SnowWindRequestCost() float64 {
	return RequestCost(len(snowWindHourlyVars), len(snowWindModelVars), SnowWindDays)
}

// regionalModels cover only part of the world (the US and southern Canada): no values from them outside
// that area is normal, so it is logged at info level.
var regionalModels = map[string]bool{"ncep_nbm_conus": true, "ncep_rrfs_conus": true}

// ForecastRequestCost is the weighted call count of one GetForecast request for forecastDays days: 8.0
// for 14 days (10 variables × 8 models).
func ForecastRequestCost(forecastDays int) float64 {
	return RequestCost(len(hourlyVars), len(modelVars), forecastDays)
}

// ConditionsRequestCost is the weighted call count of one conditions request for forecastDays days: 1.1
// for 14 days (11 variables, one value set).
func ConditionsRequestCost(forecastDays int) float64 {
	return RequestCost(len(conditionsHourlyVars)+len(conditionsDailyVars), 1, forecastDays)
}

type Client struct {
	httpClient   *http.Client
	baseURL      string
	ensembleURL  string
	elevationURL string
	// elevationHTTPClient gives up after ElevationTimeout.
	elevationHTTPClient *http.Client
	logger              *slog.Logger
}

// NewClient creates a client that sends userAgent on every request.
func NewClient(logger *slog.Logger, userAgent string) *Client {
	elevationHTTPClient := httpclient.New(userAgent)
	elevationHTTPClient.Timeout = ElevationTimeout
	return &Client{
		elevationHTTPClient: elevationHTTPClient,
		httpClient:          httpclient.New(userAgent),
		baseURL:             baseForecastURL,
		ensembleURL:         baseEnsembleURL,
		elevationURL:        baseElevationURL,
		logger:              logger.With("component", "openmeteo-client"),
	}
}

// GetForecast fetches the weather forecast for the given latitude, longitude, and elevation in meters
func (c *Client) GetForecast(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) (*ForecastAPIResponse, error) {
	body, err := c.GetForecastRaw(latitude, longitude, elevationMeters, forecastDays, timezone)
	if err != nil {
		return nil, err
	}

	var apiResp ForecastAPIResponse
	if err := json.Unmarshal(body, &apiResp); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}
	logModelsWithoutValues(c.logger, body, latitude, longitude)

	return &apiResp, nil
}

// GetForecastRaw fetches the same forecast as GetForecast and returns the response body unchanged, so a
// fixture keeps Open-Meteo's nulls. It reads at most maxResponseBytes.
func (c *Client) GetForecastRaw(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) ([]byte, error) {
	fullUrl, err := c.forecastURL(latitude, longitude, elevationMeters, hourlyVars, nil, modelVars, forecastDays, timezone)
	if err != nil {
		return nil, err
	}
	c.logger.Debug("fetching forecast", "url", fullUrl)
	return c.fetch(fullUrl, ForecastRequestCost(forecastDays))
}

// GetConditionsRaw fetches the conditions request (request 2) for the point and returns the body unchanged:
// one value set per hour for the point, and each day's sunrise and sunset.
func (c *Client) GetConditionsRaw(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) ([]byte, error) {
	fullUrl, err := c.forecastURL(latitude, longitude, elevationMeters, conditionsHourlyVars, conditionsDailyVars, nil, forecastDays, timezone)
	if err != nil {
		return nil, err
	}
	c.logger.Debug("fetching conditions", "url", fullUrl)
	return c.fetch(fullUrl, ConditionsRequestCost(forecastDays))
}

// GetSnowWind fetches only the hourly snowfall and wind gusts of the dashboard's models for SnowWindDays days: the
// small request behind an area's line on the dashboard (MEDI-135). The answer has the same columns as the
// full forecast's, so it decodes into a ForecastAPIResponse with the other columns empty. No daily
// variables are asked for: a day's total is added up from the hours, as for the full forecast.
func (c *Client) GetSnowWind(latitude, longitude, elevationMeters float64, timezone string) (*ForecastAPIResponse, error) {
	body, err := c.GetSnowWindRaw(latitude, longitude, elevationMeters, timezone)
	if err != nil {
		return nil, err
	}
	var apiResp ForecastAPIResponse
	if err := json.Unmarshal(body, &apiResp); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}
	return &apiResp, nil
}

// GetSnowWindRaw fetches the same answer as GetSnowWind and returns the body unchanged, for the cache.
func (c *Client) GetSnowWindRaw(latitude, longitude, elevationMeters float64, timezone string) ([]byte, error) {
	fullUrl, err := c.forecastURL(latitude, longitude, elevationMeters, snowWindHourlyVars, nil, snowWindModelVars, SnowWindDays, timezone)
	if err != nil {
		return nil, err
	}
	c.logger.Debug("fetching snow and wind", "url", fullUrl)
	return c.fetch(fullUrl, SnowWindRequestCost())
}

// forecastURL builds a forecast request for the given models, in US units. No daily variables leaves the
// daily parameter out; no models leaves the models parameter out, for Open-Meteo's best match.
func (c *Client) forecastURL(latitude, longitude, elevationMeters float64, hourly, daily, models []string, forecastDays int, timezone string) (string, error) {
	u, err := url.Parse(c.baseURL)
	if err != nil {
		return "", fmt.Errorf("failed to parse base URL: %w", err)
	}

	q := u.Query()

	q.Set("latitude", fmt.Sprintf("%f", latitude))
	q.Set("longitude", fmt.Sprintf("%f", longitude))
	q.Set("elevation", fmt.Sprintf("%f", elevationMeters))
	q.Set("hourly", strings.Join(hourly, ","))
	if len(daily) > 0 {
		q.Set("daily", strings.Join(daily, ","))
	}
	if len(models) > 0 {
		q.Set("models", strings.Join(models, ","))
	}

	if timezone == "" {
		timezone = "GMT"
	}

	q.Set("timezone", timezone)
	q.Set("forecast_days", strconv.Itoa(forecastDays))
	q.Set("timeformat", "iso8601")
	q.Set("wind_speed_unit", "mph")
	q.Set("temperature_unit", "fahrenheit")
	q.Set("precipitation_unit", "inch")
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// fetch GETs fullURL and returns the body of a 200, or the error for any other answer: a daily-limit 429
// wraps ErrUpstreamDailyLimit, another 429 is a *RateLimitError. It reads at most maxResponseBytes.
// estimate is what Medi counts for the call; it is logged beside the cost Open-Meteo says it charged.
func (c *Client) fetch(fullUrl string, estimate float64) ([]byte, error) {
	body, charged, err := fetchWith(c.httpClient, fullUrl)
	if charged != "" {
		c.logger.Info("open-meteo call cost", "estimated", estimate, "charged", charged)
	}
	return body, err
}

// costHeader is the response header in which Open-Meteo says what a call cost, in weighted calls.
const costHeader = "X-RateLimit-Cost"

// fetchWith is fetch through a client with its own timeout. charged is the costHeader value, empty
// when Open-Meteo sent none.
func fetchWith(httpClient *http.Client, fullUrl string) (body []byte, charged string, err error) {
	resp, err := httpClient.Get(fullUrl)
	if err != nil {
		return nil, "", fmt.Errorf("failed to fetch: %w", err)
	}
	defer func(Body io.ReadCloser) {
		_ = Body.Close()
	}(resp.Body)
	body, err = readAnswer(resp)
	return body, resp.Header.Get(costHeader), err
}

// readAnswer returns the body of a 200 answer, or the error for any other.
func readAnswer(resp *http.Response) ([]byte, error) {

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodyBytes))
		if resp.StatusCode == http.StatusTooManyRequests {
			if strings.Contains(string(body), dailyLimitMessage) {
				return nil, fmt.Errorf("%w: %s", ErrUpstreamDailyLimit, string(body))
			}
			return nil, &RateLimitError{Hourly: strings.Contains(string(body), hourlyLimitMessage), Body: string(body)}
		}
		return nil, fmt.Errorf("fetch returned status %d: %s", resp.StatusCode, string(body))
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}
	if len(body) > maxResponseBytes {
		return nil, fmt.Errorf("response is larger than %d bytes", maxResponseBytes)
	}

	return body, nil
}
