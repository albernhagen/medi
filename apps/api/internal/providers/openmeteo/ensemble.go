package openmeteo

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// API Docs: https://open-meteo.com/en/docs/ensemble-api
// Sample request: https://ensemble-api.open-meteo.com/v1/ensemble?latitude=39.12&longitude=-107.66&hourly=snowfall,precipitation,temperature_2m,wind_gusts_10m&models=gfs_seamless,ecmwf_ifs025&forecast_days=14&timezone=America%2FDenver&timeformat=iso8601&temperature_unit=fahrenheit&wind_speed_unit=mph&precipitation_unit=inch
const baseEnsembleURL = "https://ensemble-api.open-meteo.com/v1/ensemble"

// Ensemble variables Medi asks for. Each is a key prefix in the response.
const (
	EnsembleSnowfall      = "snowfall"
	EnsemblePrecipitation = "precipitation"
	EnsembleTemperature   = "temperature_2m"
	EnsembleWindGusts     = "wind_gusts_10m"
)

// Ensemble model keys as they appear in the response. They differ from the names in the request.
const (
	EnsembleKeyGFS     = "ncep_gefs_seamless"
	EnsembleKeyECMWF   = "ecmwf_ifs025_ensemble"
	EnsembleKeyGEM     = "gem_global_ensemble"
	EnsembleKeyECMWFAI = "ecmwf_aifs025_ensemble"
	EnsembleKeyGFSAI   = "ncep_aigefs025"
)

// EnsembleRequest is one ensemble request's variables and models. Medi makes two (ADR-0130): the models
// that send gusts, and the models that don't, so no request pays for a variable a model leaves empty.
type EnsembleRequest struct {
	// Name says which request it is in logs and saved answers.
	Name string
	// Variables and Models are the request's hourly variables and model names.
	Variables []string
	Models    []string
	// MemberColumns is the columns each variable has across the models, control runs included.
	MemberColumns int
}

// Cost is the weighted call count of the request for days days. Open-Meteo counts each member column as
// its own model (ADR-0052, ADR-0115).
func (r EnsembleRequest) Cost(days int) float64 {
	return RequestCost(len(r.Variables), r.MemberColumns, days)
}

var (
	// EnsembleWithGusts is GFS (gfs_seamless: the 0.25 degree GEFS for 10 days, then the 0.5 degree one)
	// and ECMWF: the control run plus 30 and 50 members. 4 × 82 / 10 = 32.8 weighted calls for 14 days
	// (ADR-0341).
	EnsembleWithGusts = EnsembleRequest{
		Name:          "with-gusts",
		Variables:     []string{EnsembleSnowfall, EnsemblePrecipitation, EnsembleTemperature, EnsembleWindGusts},
		Models:        []string{"gfs_seamless", "ecmwf_ifs025"},
		MemberColumns: 31 + 51,
	}
	// EnsembleWithoutGusts is GEM and the ECMWF and GFS AI ensembles, none of which send gusts: the control
	// run plus 20, 50 and 30 members. 3 × 103 / 10 = 30.9 weighted calls for 14 days (ADR-0341).
	EnsembleWithoutGusts = EnsembleRequest{
		Name:          "without-gusts",
		Variables:     []string{EnsembleSnowfall, EnsemblePrecipitation, EnsembleTemperature},
		Models:        []string{"gem_global", "ecmwf_aifs025", "ncep_aigefs025"},
		MemberColumns: 21 + 51 + 31,
	}
	// EnsembleRequests are the requests one set of probabilities makes.
	EnsembleRequests = []EnsembleRequest{EnsembleWithGusts, EnsembleWithoutGusts}
)

// EnsembleForecastDays is how many days Medi asks the ensembles for: as far as the forecast goes, at the
// same cost as 7 days.
const EnsembleForecastDays = 14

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
// "snowfall_member01_ncep_gefs_seamless". A nil element is a null: no value, not 0.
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

// GetEnsemble fetches one ensemble request for the point: its variables from every member of its models,
// hourly, in inches, mph and °F.
func (c *Client) GetEnsemble(request EnsembleRequest, latitude, longitude, elevationMeters float64, forecastDays int, timezone string) (*EnsembleAPIResponse, error) {
	body, err := c.GetEnsembleRaw(request, latitude, longitude, elevationMeters, forecastDays, timezone)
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
func (c *Client) GetEnsembleRaw(request EnsembleRequest, latitude, longitude, elevationMeters float64, forecastDays int, timezone string) ([]byte, error) {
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
	q.Set("hourly", strings.Join(request.Variables, ","))
	q.Set("models", strings.Join(request.Models, ","))
	q.Set("timezone", timezone)
	q.Set("forecast_days", strconv.Itoa(forecastDays))
	q.Set("timeformat", "iso8601")
	q.Set("wind_speed_unit", "mph")
	q.Set("precipitation_unit", "inch")
	if slices.Contains(request.Variables, EnsembleTemperature) {
		q.Set("temperature_unit", "fahrenheit")
	}
	u.RawQuery = q.Encode()

	fullUrl := u.String()
	c.logger.Debug("fetching ensemble", "request", request.Name, "url", fullUrl)
	return c.fetch(fullUrl, request.Cost(forecastDays))
}

// EnsembleFetcher is the raw ensemble call EnsembleCachingClient wraps. *Client implements it.
type EnsembleFetcher interface {
	GetEnsembleRaw(request EnsembleRequest, latitude, longitude, elevationMeters float64, forecastDays int, timezone string) ([]byte, error)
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

// SpendingFrom is CachingClient.SpendingFrom for the ensemble answers.
func (c *EnsembleCachingClient) SpendingFrom(budget *DailyBudget) *EnsembleCachingClient {
	return &EnsembleCachingClient{pointCache: c.spendingFrom(budget), next: c.next}
}

// GetEnsemble returns one ensemble request's answer for the point, from the cache when it has a fresh
// answer. It sends the rounded point, like CachingClient. Each request has its own cache entry and saved
// answer, since its variables and models are in the key.
func (c *EnsembleCachingClient) GetEnsemble(request EnsembleRequest, latitude, longitude, elevationMeters float64, forecastDays int, timezone string) (*EnsembleAPIResponse, error) {
	key := newCacheKey(latitude, longitude, elevationMeters, forecastDays, timezone, requestVariables(request.Variables, nil), request.Models)
	return c.get(key, request.Cost(key.days), func() ([]byte, error) {
		return c.next.GetEnsembleRaw(request, float64(key.latE2)/100, float64(key.lonE2)/100, float64(key.elevM), key.days, key.timezone)
	})
}
