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
// Sample request: https://api.open-meteo.com/v1/forecast?latitude=39.11&longitude=-107.65&daily=snowfall_water_equivalent_sum,weather_code,sunrise,sunset,wind_direction_10m_dominant&hourly=freezing_level_height,is_day,temperature_2m,weather_code,apparent_temperature,precipitation_probability,precipitation,cloud_cover,cloud_cover_low,cloud_cover_mid,cloud_cover_high,visibility,wind_speed_10m,wind_direction_10m,wind_gusts_10m,relative_humidity_2m,rain,showers,snowfall,snow_depth&models=gem_seamless,ecmwf_ifs,gfs_seamless,ncep_nbm_conus,ecmwf_aifs025_single&timezone=GMT&forecast_days=16&timeformat=iso8601&wind_speed_unit=mph&temperature_unit=fahrenheit&precipitation_unit=inch
const (
	baseForecastURL = "https://api.open-meteo.com/v1/forecast"
	// maxResponseBytes caps the body read. A 16-day, 5-model response is under 1 MB.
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

// hourlyVars, dailyVars and modelVars are the request every GetForecast sends. RequestCost counts them.
var hourlyVars = []string{
	"freezing_level_height",
	"is_day",
	"temperature_2m",
	"weather_code",
	"apparent_temperature",
	"precipitation_probability",
	"precipitation",
	"cloud_cover",
	"cloud_cover_low",
	"cloud_cover_mid",
	"cloud_cover_high",
	"visibility",
	"wind_speed_10m",
	"wind_direction_10m",
	"wind_gusts_10m",
	"relative_humidity_2m",
	"rain",
	"showers",
	"snowfall",
	"snow_depth",
}

var dailyVars = []string{
	"snowfall_water_equivalent_sum",
	"weather_code",
	"sunrise",
	"sunset",
	"wind_direction_10m_dominant",
}

var modelVars = []string{
	"gem_seamless",
	"ecmwf_ifs",
	"gfs_seamless",
	"ncep_nbm_conus",
	"ecmwf_aifs025_single",
}

// snowWindHourlyVars and SnowWindDays are the small request GetSnowWind sends. SnowWindRequestCost counts it.
// precipitation and temperature_2m let the weather package turn snowfall into snow depth with the same
// ratios as the full forecast (ADR-0109).
var snowWindHourlyVars = []string{"snowfall", "wind_gusts_10m", "precipitation", "temperature_2m"}

// SnowWindDays is how many days GetSnowWind asks for: today and tomorrow, so today is whole in any time zone.
const SnowWindDays = 2

// SnowWindRequestCost is the weighted call count of one GetSnowWind request: 2 (4 variables × 5 models).
func SnowWindRequestCost() float64 {
	return RequestCost(len(snowWindHourlyVars), len(modelVars), SnowWindDays)
}

// modelNbm is the one model in modelVars that covers only part of the world (the US and southern Canada):
// no values from it outside that area is normal.
const modelNbm = "ncep_nbm_conus"

// ForecastRequestCost is the weighted call count of one GetForecast request for forecastDays days.
func ForecastRequestCost(forecastDays int) float64 {
	return RequestCost(len(hourlyVars)+len(dailyVars), len(modelVars), forecastDays)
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
	fullUrl, err := c.forecastURL(latitude, longitude, elevationMeters, hourlyVars, dailyVars, forecastDays, timezone)
	if err != nil {
		return nil, err
	}
	c.logger.Debug("fetching forecast", "url", fullUrl)
	return c.fetch(fullUrl, ForecastRequestCost(forecastDays))
}

// GetSnowWind fetches only the hourly snowfall and wind gusts of every model for SnowWindDays days: the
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
	fullUrl, err := c.forecastURL(latitude, longitude, elevationMeters, snowWindHourlyVars, nil, SnowWindDays, timezone)
	if err != nil {
		return nil, err
	}
	c.logger.Debug("fetching snow and wind", "url", fullUrl)
	return c.fetch(fullUrl, SnowWindRequestCost())
}

// forecastURL builds a forecast request for every model in modelVars, in US units. No daily variables
// leaves the daily parameter out.
func (c *Client) forecastURL(latitude, longitude, elevationMeters float64, hourly, daily []string, forecastDays int, timezone string) (string, error) {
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
	q.Set("models", strings.Join(modelVars, ","))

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
