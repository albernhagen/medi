package nac

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"medi/internal/providers/httpclient"
	"net/http"
	"net/url"
	"time"
)

const baseURL = "https://api.avalanche.org"

const (
	// requestTimeout bounds each call to avalanche.org.
	requestTimeout = 15 * time.Second
	// maxMapLayerBytes caps the zone map body (about 1 MB today).
	maxMapLayerBytes = 16 << 20
	// maxForecastBytes caps a forecast body (a few KB to tens of KB today).
	maxForecastBytes = 2 << 20
	// maxErrorBodyBytes caps how much of an error body is read and logged.
	maxErrorBodyBytes = 512
)

type Client struct {
	httpClient *http.Client
	baseURL    string
	logger     *slog.Logger
}

// NewClient creates a client that sends userAgent on every request.
func NewClient(logger *slog.Logger, userAgent string) *Client {
	hc := httpclient.New(userAgent)
	hc.Timeout = requestTimeout
	return &Client{
		httpClient: hc,
		baseURL:    baseURL,
		logger:     logger.With("component", "nac-client"),
	}
}

// GetMapLayer fetches the GeoJSON map layer with all forecast zone polygons.
func (c *Client) GetMapLayer() (*MapLayerResponse, error) {
	u, err := url.Parse(c.baseURL)
	if err != nil {
		return nil, fmt.Errorf("failed to parse base URL: %w", err)
	}

	u.Path = "/v2/public/products/map-layer"

	c.logger.Debug("fetching NAC map layer", "url", u.String())

	resp, err := c.httpClient.Get(u.String())
	if err != nil {
		c.logger.Error("failed to fetch NAC map layer", "error", err)
		return nil, fmt.Errorf("failed to fetch: %w", err)
	}
	defer func(Body io.ReadCloser) {
		_ = Body.Close()
	}(resp.Body)

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodyBytes))
		c.logger.Error("NAC map layer API returned error",
			"status_code", resp.StatusCode,
			"response_body", string(body),
		)
		return nil, fmt.Errorf("fetch returned status %d: %s", resp.StatusCode, string(body))
	}

	var apiResp MapLayerResponse
	if err := decodeLimited(resp.Body, maxMapLayerBytes, &apiResp); err != nil {
		c.logger.Error("failed to decode NAC map layer response", "error", err)
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}

	c.logger.Debug("successfully fetched NAC map layer", "feature_count", len(apiResp.Features))

	return &apiResp, nil
}

// GetForecast fetches an avalanche forecast for a specific center and zone.
func (c *Client) GetForecast(centerId string, zoneId int) (*ForecastResponse, error) {
	var resp ForecastResponse
	if err := c.getProduct("forecast", centerId, zoneId, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// GetWarning fetches the text of a zone's avalanche warning, watch or special bulletin. product is the
// map layer's own word for it, such as "warning".
func (c *Client) GetWarning(centerId string, zoneId int, product string) (*WarningResponse, error) {
	var resp WarningResponse
	if err := c.getProduct(product, centerId, zoneId, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// getProduct fetches a zone's product of one type and decodes it into out.
func (c *Client) getProduct(productType, centerId string, zoneId int, out any) error {
	u, err := url.Parse(c.baseURL)
	if err != nil {
		return fmt.Errorf("failed to parse base URL: %w", err)
	}

	u.Path = "/v2/public/product"
	q := u.Query()
	q.Set("type", productType)
	q.Set("center_id", centerId)
	q.Set("zone_id", fmt.Sprintf("%d", zoneId))
	u.RawQuery = q.Encode()

	logger := c.logger.With("product_type", productType, "center_id", centerId, "zone_id", zoneId)
	logger.Debug("fetching NAC product", "url", u.String())

	resp, err := c.httpClient.Get(u.String())
	if err != nil {
		logger.Error("failed to fetch NAC product", "error", err)
		return fmt.Errorf("failed to fetch: %w", err)
	}
	defer func(Body io.ReadCloser) {
		_ = Body.Close()
	}(resp.Body)

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodyBytes))
		logger.Error("NAC product API returned error",
			"status_code", resp.StatusCode,
			"response_body", string(body),
		)
		return fmt.Errorf("fetch returned status %d: %s", resp.StatusCode, string(body))
	}

	if err := decodeLimited(resp.Body, maxForecastBytes, out); err != nil {
		logger.Error("failed to decode NAC product response", "error", err)
		return fmt.Errorf("failed to decode response: %w", err)
	}

	logger.Debug("successfully fetched NAC product")

	return nil
}

// decodeLimited decodes JSON from r, failing if the body is larger than limit bytes.
func decodeLimited(r io.Reader, limit int64, v any) error {
	body, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return err
	}
	if int64(len(body)) > limit {
		return fmt.Errorf("response is larger than %d bytes", limit)
	}
	return json.Unmarshal(body, v)
}
