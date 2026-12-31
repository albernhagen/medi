package nws

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"medi/internal/providers/httpclient"
	"net/http"
	"net/url"
	"sync"
	"time"
)

// API Docs: https://www.weather.gov/documentation/services-web-api
// Sample requests:
// - https://api.weather.gov/points/39.1154,-107.65840
// - https://api.weather.gov/products/types/AFD/locations/GJT/latest
// - https://api.weather.gov/alerts/active?point=37.8986,-107.7123
const (
	baseURL = "https://api.weather.gov"
	// maxBodyBytes caps a response we decode. A discussion is a few KB.
	maxBodyBytes = 2 << 20
	// AlertDailyCap is the most alert requests one process sends in one UTC day, counted in memory. NWS
	// publishes no limit; 10 people with 6 areas each, asked every 5 minutes all day, would need 17,280.
	AlertDailyCap = 20000
)

// ErrAlertDailyLimit means the client already sent the day's cap of alert requests. It is a failure, not
// "no alerts".
var ErrAlertDailyLimit = errors.New("the daily NWS alert request cap is reached")

// ErrNotFound means NWS answered 404: it has no data for the request, such as a point it does not cover.
// It is not a failure of NWS.
var ErrNotFound = errors.New("NWS has no data for this request")

type Client struct {
	httpClient *http.Client
	baseURL    string
	logger     *slog.Logger
	now        func() time.Time
	alertCap   int

	mu         sync.Mutex
	alertDay   string
	alertCount int
}

// NewClient creates a client that sends userAgent on every request.
func NewClient(logger *slog.Logger, userAgent string) *Client {
	return &Client{
		httpClient: httpclient.New(userAgent),
		baseURL:    baseURL,
		logger:     logger.With("component", "nws-client"),
		now:        time.Now,
		alertCap:   AlertDailyCap,
	}
}

func (c *Client) GetPoint(latitude, longitude float64) (*PointAPIResponse, error) {
	// Build URL with query parameters
	u, err := url.Parse(c.baseURL)
	if err != nil {
		return nil, fmt.Errorf("failed to parse base URL: %w", err)
	}

	u.Path = fmt.Sprintf("/points/%f,%f", latitude, longitude)

	c.logger.Debug("fetching NWS point data",
		"latitude", latitude,
		"longitude", longitude,
		"url", u.String(),
	)

	// Make the HTTP request
	resp, err := c.httpClient.Get(u.String())
	if err != nil {
		c.logger.Error("failed to fetch NWS point data",
			"latitude", latitude,
			"longitude", longitude,
			"error", err,
		)
		return nil, fmt.Errorf("failed to fetch: %w", err)
	}
	defer func(Body io.ReadCloser) {
		_ = Body.Close()
	}(resp.Body)

	if resp.StatusCode == http.StatusNotFound {
		return nil, ErrNotFound
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		c.logger.Error("NWS API returned error",
			"status_code", resp.StatusCode,
			"latitude", latitude,
			"longitude", longitude,
			"response_body", string(body),
		)
		return nil, fmt.Errorf("fetch returned status %d: %s", resp.StatusCode, string(body))
	}

	// Parse the JSON response
	var apiResp PointAPIResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBodyBytes)).Decode(&apiResp); err != nil {
		c.logger.Error("failed to decode NWS response",
			"latitude", latitude,
			"longitude", longitude,
			"error", err,
		)
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}

	c.logger.Debug("successfully fetched NWS point data",
		"latitude", latitude,
		"longitude", longitude,
	)

	return &apiResp, nil
}

func (c *Client) GetAreaForecastDiscussion(locationId string) (*AFDAPIResponse, error) {
	// Build URL with query parameters
	u, err := url.Parse(c.baseURL)
	if err != nil {
		return nil, fmt.Errorf("failed to parse base URL: %w", err)
	}

	u.Path = fmt.Sprintf("/products/types/AFD/locations/%s/latest", locationId)

	c.logger.Debug("fetching NWS AFD data",
		"location_id", locationId,
		"url", u.String(),
	)

	// Make the HTTP request
	resp, err := c.httpClient.Get(u.String())
	if err != nil {
		c.logger.Error("failed to fetch NWS AFD data",
			"location_id", locationId,
			"error", err,
		)
		return nil, fmt.Errorf("failed to fetch: %w", err)
	}
	defer func(Body io.ReadCloser) {
		_ = Body.Close()
	}(resp.Body)

	if resp.StatusCode == http.StatusNotFound {
		return nil, ErrNotFound
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		c.logger.Error("NWS AFD API returned error",
			"status_code", resp.StatusCode,
			"location_id", locationId,
			"response_body", string(body),
		)
		return nil, fmt.Errorf("fetch returned status %d: %s", resp.StatusCode, string(body))
	}

	// Parse the JSON response
	var apiResp AFDAPIResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBodyBytes)).Decode(&apiResp); err != nil {
		c.logger.Error("failed to decode NWS AFD response",
			"location_id", locationId,
			"error", err,
		)
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}

	c.logger.Debug("successfully fetched NWS AFD data",
		"location_id", locationId,
	)

	return &apiResp, nil
}

// GetActiveAlerts returns the alert messages NWS counts as active at the point. An answer that is not a
// whole, readable list of alerts is an error, so it never looks like "no alerts".
func (c *Client) GetActiveAlerts(latitude, longitude float64) (*AlertsAPIResponse, error) {
	u, err := url.Parse(c.baseURL)
	if err != nil {
		return nil, fmt.Errorf("failed to parse base URL: %w", err)
	}
	u.Path = "/alerts/active"
	u.RawQuery = url.Values{"point": {fmt.Sprintf("%.4f,%.4f", latitude, longitude)}}.Encode()

	if err := c.spendAlert(); err != nil {
		c.logger.Warn("NWS alert daily cap reached", "cap", c.alertCap)
		return nil, err
	}
	resp, err := c.httpClient.Get(u.String())
	if err != nil {
		return nil, fmt.Errorf("failed to fetch: %w", err)
	}
	defer func(Body io.ReadCloser) {
		_ = Body.Close()
	}(resp.Body)

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		c.logger.Error("NWS alerts API returned error", "status_code", resp.StatusCode, "response_body", string(body))
		return nil, fmt.Errorf("fetch returned status %d", resp.StatusCode)
	}

	// A body over the cap is cut short, so it fails to decode.
	var apiResp AlertsAPIResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBodyBytes)).Decode(&apiResp); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}
	if err := apiResp.check(); err != nil {
		return nil, err
	}
	return &apiResp, nil
}

// spendAlert counts one alert request against today's cap.
func (c *Client) spendAlert() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if day := c.now().UTC().Format(time.DateOnly); day != c.alertDay {
		c.alertDay, c.alertCount = day, 0
	}
	if c.alertCount >= c.alertCap {
		return ErrAlertDailyLimit
	}
	c.alertCount++
	return nil
}
