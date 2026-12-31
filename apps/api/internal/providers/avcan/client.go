// Package avcan calls Avalanche Canada's public API (api.avalanche.ca): the forecast for a point and
// the public reports. It needs no key.
package avcan

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"medi/internal/providers/httpclient"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

const baseURL = "https://api.avalanche.ca"

const (
	// requestTimeout bounds each call to Avalanche Canada.
	requestTimeout = 15 * time.Second
	// maxForecastBytes caps a forecast body (tens of KB today).
	maxForecastBytes = 2 << 20
	// maxErrorBodyBytes caps how much of an error body is read and logged.
	maxErrorBodyBytes = 512
)

// StatusError is an answer from Avalanche Canada with any status but 200.
type StatusError struct {
	Status int
}

func (e *StatusError) Error() string { return fmt.Sprintf("fetch returned status %d", e.Status) }

// Client calls Avalanche Canada.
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
		logger:     logger.With("component", "avcan-client"),
	}
}

// GetPointForecast fetches the forecast that covers a point. A point outside every zone comes back
// with a blank ID, not an error. Any status but 200 (a 401 or 403 included) is an error.
func (c *Client) GetPointForecast(latitude, longitude float64) (*PointForecastResponse, error) {
	u, err := url.Parse(c.baseURL)
	if err != nil {
		return nil, fmt.Errorf("failed to parse base URL: %w", err)
	}
	u.Path = "/forecasts/en/products/point"
	q := u.Query()
	q.Set("lat", strconv.FormatFloat(latitude, 'f', -1, 64))
	// Avalanche Canada's parameter is "long", not "lon".
	q.Set("long", strconv.FormatFloat(longitude, 'f', -1, 64))
	u.RawQuery = q.Encode()

	body, err := c.get(context.Background(), u.String(), maxForecastBytes, "forecast")
	if err != nil {
		return nil, err
	}
	var out PointForecastResponse
	if err := json.Unmarshal(body, &out); err != nil {
		c.logger.Error("failed to decode avalanche canada forecast", "error", err)
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}
	return &out, nil
}

// get fetches url and returns its body, at most maxBytes long. what names the call in log lines.
// Any status but 200 (a 401 or 403 included) is an error.
func (c *Client) get(ctx context.Context, url string, maxBytes int, what string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to build request: %w", err)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		c.logger.Error("failed to fetch from avalanche canada", "call", what, "error", err)
		return nil, fmt.Errorf("failed to fetch: %w", err)
	}
	defer func(Body io.ReadCloser) {
		_ = Body.Close()
	}(resp.Body)

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodyBytes))
		c.logger.Error("avalanche canada API returned error",
			"call", what,
			"status_code", resp.StatusCode,
			"response_body", string(body),
		)
		return nil, &StatusError{Status: resp.StatusCode}
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, int64(maxBytes)+1))
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}
	if len(body) > maxBytes {
		return nil, fmt.Errorf("response is larger than %d bytes", maxBytes)
	}
	return body, nil
}
