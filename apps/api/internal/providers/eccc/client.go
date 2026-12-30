// Package eccc is the client for Environment and Climate Change Canada's open data API (api.weather.gc.ca):
// town forecasts (citypageweather-realtime) and weather alerts (weather-alerts). No key is needed.
//
// Usage policy: stay under 86,400 requests a day, send a meaningful User-Agent, and send no no-cache
// headers. The client counts its requests per UTC day and stops at TownDailyCap and AlertDailyCap.
package eccc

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
	"sync"
	"time"
)

// Sample requests:
// - https://api.weather.gc.ca/collections/citypageweather-realtime/items?f=json&bbox=-118.5,50.7,-116.5,51.9
// - https://api.weather.gc.ca/collections/weather-alerts/items?f=json&bbox=-117.55,51.25,-117.45,51.35
const (
	baseURL = "https://api.weather.gc.ca"
	// maxCityPageBytes caps a town forecast response. One town's page is tens of KB; a box holds a few.
	maxCityPageBytes = 8 << 20
	// maxAlertBytes caps an alert response. Alerts for one point are a few KB; the whole country is 1.4 MB.
	maxAlertBytes = 2 << 20
	// TownDailyCap and AlertDailyCap are the most requests one API instance sends in one UTC day. They are
	// counted in memory, apart, so town lookups can't use up the alerts' calls. Up to 3 instances together
	// send at most 84,000, under the policy's 86,400 (ADR-0140).
	TownDailyCap  = 14000
	AlertDailyCap = 14000
	// maxFeatures is asked for in every request. It is the API's own default, sent so that a change there
	// can't cut an answer short; a cut answer fails.
	maxFeatures = 500

	townPath  = "/collections/citypageweather-realtime/items"
	alertPath = "/collections/weather-alerts/items"
)

// ErrDailyLimit means the client already sent the day's cap of requests. It is a failure, not "no data".
var ErrDailyLimit = errors.New("the daily Environment Canada request cap is reached")

// Client calls api.weather.gc.ca.
type Client struct {
	httpClient *http.Client
	baseURL    string
	logger     *slog.Logger
	now        func() time.Time
	caps       map[string]int // per collection path

	mu     sync.Mutex
	day    string
	counts map[string]int
}

// NewClient creates a client that sends userAgent on every request.
func NewClient(logger *slog.Logger, userAgent string) *Client {
	return &Client{
		httpClient: httpclient.New(userAgent),
		baseURL:    baseURL,
		logger:     logger.With("component", "eccc-client"),
		now:        time.Now,
		caps:       map[string]int{townPath: TownDailyCap, alertPath: AlertDailyCap},
	}
}

// spend counts one request against today's cap for the collection.
func (c *Client) spend(path string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	day := c.now().UTC().Format(time.DateOnly)
	if day != c.day {
		c.day, c.counts = day, map[string]int{}
	}
	if c.counts[path] >= c.caps[path] {
		return ErrDailyLimit
	}
	c.counts[path]++
	return nil
}

// GetCityPages returns the town forecasts inside the box.
func (c *Client) GetCityPages(west, south, east, north float64) (*CityPageResponse, error) {
	var out CityPageResponse
	bbox := fmt.Sprintf("%.4f,%.4f,%.4f,%.4f", west, south, east, north)
	if err := c.getJSON(townPath, bbox, maxCityPageBytes, &out); err != nil {
		return nil, err
	}
	if err := out.complete(len(out.Features)); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetAlerts returns the alerts whose area touches the box. Ask for a small one, never the whole country.
func (c *Client) GetAlerts(west, south, east, north float64) (*AlertResponse, error) {
	var out AlertResponse
	bbox := fmt.Sprintf("%.4f,%.4f,%.4f,%.4f", west, south, east, north)
	if err := c.getJSON(alertPath, bbox, maxAlertBytes, &out); err != nil {
		return nil, err
	}
	if err := out.complete(len(out.Features)); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) getJSON(path, bbox string, maxBytes int64, out any) error {
	u, err := url.Parse(c.baseURL)
	if err != nil {
		return fmt.Errorf("failed to parse base URL: %w", err)
	}
	u.Path = path
	u.RawQuery = url.Values{"f": {"json"}, "bbox": {bbox}, "limit": {strconv.Itoa(maxFeatures)}}.Encode()

	if err := c.spend(path); err != nil {
		c.logger.Warn("environment canada daily cap reached", "path", path, "cap", c.caps[path])
		return err
	}
	c.logger.Debug("fetching environment canada data", "url", u.String())

	resp, err := c.httpClient.Get(u.String())
	if err != nil {
		c.logger.Error("failed to fetch environment canada data", "path", path, "error", err)
		return fmt.Errorf("failed to fetch: %w", err)
	}
	defer func(Body io.ReadCloser) {
		_ = Body.Close()
	}(resp.Body)

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		c.logger.Error("environment canada API returned error",
			"status_code", resp.StatusCode, "path", path, "response_body", string(body))
		return fmt.Errorf("fetch returned status %d", resp.StatusCode)
	}

	// Read one byte past the cap so a response that is too big fails instead of being cut short.
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return fmt.Errorf("failed to read response: %w", err)
	}
	if int64(len(body)) > maxBytes {
		return fmt.Errorf("response is larger than %d bytes", maxBytes)
	}
	if err := json.Unmarshal(body, out); err != nil {
		c.logger.Error("failed to decode environment canada response", "path", path, "error", err)
		return fmt.Errorf("failed to decode response: %w", err)
	}
	return nil
}
