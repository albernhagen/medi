package openmeteo

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// API Docs: https://open-meteo.com/en/docs/ensemble-api
// Sample request: https://ensemble-api.open-meteo.com/v1/ensemble?latitude=39.12&longitude=-107.66&hourly=snowfall,precipitation,wind_speed_10m,wind_gusts_10m&models=gfs025,ecmwf_ifs025,gem_global&forecast_days=7&timezone=America%2FDenver&timeformat=iso8601&wind_speed_unit=mph&precipitation_unit=inch
const baseEnsembleURL = "https://ensemble-api.open-meteo.com/v1/ensemble"

// Ensemble variables Medi asks for. Each is a key prefix in the response.
const (
	EnsembleSnowfall      = "snowfall"
	EnsemblePrecipitation = "precipitation"
	EnsembleWindSpeed     = "wind_speed_10m"
	EnsembleWindGusts     = "wind_gusts_10m"
)

// Ensemble model keys as they appear in the response. They differ from the names in the request.
const (
	EnsembleKeyGFS   = "ncep_gefs025"
	EnsembleKeyECMWF = "ecmwf_ifs025_ensemble"
	EnsembleKeyGEM   = "gem_global_ensemble"
)

var ensembleHourlyVars = []string{EnsembleSnowfall, EnsemblePrecipitation, EnsembleWindSpeed, EnsembleWindGusts}

// ensembleModelVars are the request's model names: GFS (gfs025), ECMWF (ecmwf_ifs025) and GEM (gem_global).
var ensembleModelVars = []string{"gfs025", "ecmwf_ifs025", "gem_global"}

// ensembleMemberColumns is the columns each variable has across the three models: the control run plus
// 30 GFS, 50 ECMWF and 20 GEM members.
const ensembleMemberColumns = 31 + 51 + 21

// EnsembleForecastDays is how many days Medi asks the ensemble for.
const EnsembleForecastDays = 7

// EnsembleRequestCost is the weighted call count of one GetEnsemble request for days days. Open-Meteo does
// not say how members count, so it errs high: each member column counts as its own model (ADR-0052).
func EnsembleRequestCost(days int) float64 {
	return RequestCost(len(ensembleHourlyVars), ensembleMemberColumns, days)
}

// EnsembleAPIResponse is the Open-Meteo ensemble response.
type EnsembleAPIResponse struct {
	// FetchedAt is when Medi got this answer. It is not part of Open-Meteo's JSON; the caching client sets it.
	FetchedAt        time.Time      `json:"-"`
	Latitude         float64        `json:"latitude"`
	Longitude        float64        `json:"longitude"`
	Elevation        float64        `json:"elevation"`
	Timezone         string         `json:"timezone"`
	UtcOffsetSeconds int            `json:"utc_offset_seconds"`
	Hourly           EnsembleHourly `json:"hourly"`
}

// EnsembleHourly holds the hourly times and every value column by its key, such as
// "snowfall_member01_ncep_gefs025". A nil element is a null: no value, not 0.
type EnsembleHourly struct {
	Time    []string
	Columns map[string][]*float64
}

// UnmarshalJSON reads "time" and keeps every other key as a value column, so members are found by key
// pattern rather than one struct field each.
func (h *EnsembleHourly) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	h.Time = nil
	h.Columns = make(map[string][]*float64, len(raw))
	for key, value := range raw {
		if key == "time" {
			if err := json.Unmarshal(value, &h.Time); err != nil {
				return fmt.Errorf("hourly time: %w", err)
			}
			continue
		}
		var column []*float64
		if err := json.Unmarshal(value, &column); err != nil {
			return fmt.Errorf("hourly %s: %w", key, err)
		}
		h.Columns[key] = column
	}
	return nil
}

// Members returns the model's columns for variable by member number: 0 is the control run, 1 and up the
// numbered members. A model the response doesn't have gives an empty map.
func (r *EnsembleAPIResponse) Members(variable, modelKey string) map[int][]*float64 {
	members := map[int][]*float64{}
	suffix := "_" + modelKey
	prefix := variable + "_member"
	for key, column := range r.Hourly.Columns {
		stem, ok := strings.CutSuffix(key, suffix)
		if !ok {
			continue
		}
		if stem == variable {
			members[0] = column
			continue
		}
		digits, ok := strings.CutPrefix(stem, prefix)
		if !ok {
			continue
		}
		if n, err := strconv.Atoi(digits); err == nil && n >= 1 {
			members[n] = column
		}
	}
	return members
}

// GetEnsemble fetches the ensemble forecast for the point: snowfall, precipitation, wind and gusts from
// every GFS, ECMWF and GEM member, hourly, in inches and mph.
func (c *Client) GetEnsemble(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) (*EnsembleAPIResponse, error) {
	body, err := c.GetEnsembleRaw(latitude, longitude, elevationMeters, forecastDays, timezone)
	if err != nil {
		return nil, err
	}
	var resp EnsembleAPIResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("failed to decode ensemble response: %w", err)
	}
	return &resp, nil
}

// GetEnsembleRaw fetches the same answer as GetEnsemble and returns the body unchanged, for fixtures.
func (c *Client) GetEnsembleRaw(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) ([]byte, error) {
	u, err := url.Parse(c.ensembleURL)
	if err != nil {
		return nil, fmt.Errorf("failed to parse ensemble URL: %w", err)
	}
	if timezone == "" {
		timezone = "GMT"
	}
	q := u.Query()
	q.Set("latitude", fmt.Sprintf("%f", latitude))
	q.Set("longitude", fmt.Sprintf("%f", longitude))
	q.Set("elevation", fmt.Sprintf("%f", elevationMeters))
	q.Set("hourly", strings.Join(ensembleHourlyVars, ","))
	q.Set("models", strings.Join(ensembleModelVars, ","))
	q.Set("timezone", timezone)
	q.Set("forecast_days", strconv.Itoa(forecastDays))
	q.Set("timeformat", "iso8601")
	q.Set("wind_speed_unit", "mph")
	q.Set("precipitation_unit", "inch")
	u.RawQuery = q.Encode()

	fullUrl := u.String()
	c.logger.Debug("fetching ensemble", "url", fullUrl)
	return c.fetch(fullUrl, EnsembleRequestCost(forecastDays))
}

// EnsembleFetcher is the raw ensemble call EnsembleCachingClient wraps. *Client implements it.
type EnsembleFetcher interface {
	GetEnsembleRaw(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) ([]byte, error)
}

// EnsembleCachingClient is CachingClient for the ensemble host: the same cache rules, and it spends from
// a share of the same DailyBudget, so ensemble calls count toward the one daily cap and can't use it all.
//
// Answers are shared between callers: treat them as read-only.
type EnsembleCachingClient struct {
	*pointCache[EnsembleAPIResponse]
	next EnsembleFetcher
}

// NewEnsembleCachingClient wraps next. budget must be a share of the one the forecast's
// CachingClient spends from. A zero opts.TTL is DefaultEnsembleCacheTTL.
func NewEnsembleCachingClient(next EnsembleFetcher, budget *DailyBudget, opts CacheOptions, logger *slog.Logger) *EnsembleCachingClient {
	if opts.TTL <= 0 {
		opts.TTL = DefaultEnsembleCacheTTL
	}
	return &EnsembleCachingClient{
		pointCache: newPointCache(budget, opts, logger.With("component", "openmeteo-ensemble-cache"), "ensemble",
			func(r *EnsembleAPIResponse) *time.Time { return &r.FetchedAt }),
		next: next,
	}
}

// GetEnsemble returns the ensemble for the point, from the cache when it has a fresh answer. It sends the
// rounded point, like CachingClient.
func (c *EnsembleCachingClient) GetEnsemble(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) (*EnsembleAPIResponse, error) {
	key := newCacheKey(latitude, longitude, elevationMeters, forecastDays, timezone, requestVariables(ensembleHourlyVars, nil), ensembleModelVars)
	return c.get(key, EnsembleRequestCost(key.days), func() ([]byte, error) {
		return c.next.GetEnsembleRaw(float64(key.latE2)/100, float64(key.lonE2)/100, float64(key.elevM), key.days, key.timezone)
	})
}
