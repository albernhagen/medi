// Package caic reads the Colorado Avalanche Information Center's Regional Discussion from the JSON
// its own map page reads (MEDI-84, ADR-0068). It only makes requests; when to ask, the account
// check, robots.txt rules and caching live in internal/avalanche.
package caic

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

// BaseURL is CAIC's site.
const BaseURL = "https://avalanche.state.co.us"

const (
	// RobotsPath is the site's robots.txt.
	RobotsPath = "/robots.txt"
	// ProductsPath lists the Regional Discussions, one per mountain region.
	ProductsPath = "/avid/products/all"
	// AreasPath gives each region's outline.
	AreasPath = "/avid/products/all/area"
)

const (
	// requestTimeout bounds each call to CAIC.
	requestTimeout = 15 * time.Second
	// maxRobotsBytes caps robots.txt.
	maxRobotsBytes = 64 << 10
	// maxProductsBytes caps the products list (about 17 KB today).
	maxProductsBytes = 1 << 20
	// maxAreasBytes caps the areas (about 90 KB today).
	maxAreasBytes = 4 << 20
)

// Client calls CAIC's site with the API's normal User-Agent.
type Client struct {
	httpClient *http.Client
	baseURL    string
	logger     *slog.Logger
}

// NewClient returns a client that sends userAgent on every request.
func NewClient(logger *slog.Logger, userAgent string) *Client {
	return NewClientWithBaseURL(logger, userAgent, BaseURL)
}

// NewClientWithBaseURL is NewClient for another base URL, such as a test server.
func NewClientWithBaseURL(logger *slog.Logger, userAgent, baseURL string) *Client {
	hc := httpclient.New(userAgent)
	hc.Timeout = requestTimeout
	return &Client{httpClient: hc, baseURL: baseURL, logger: logger.With("component", "caic-client")}
}

// GetRobots reads robots.txt. Any HTTP status is an answer, not an error: the caller decides what
// it means. The body is kept only for a 200.
func (c *Client) GetRobots() (*RobotsResponse, error) {
	resp, err := c.httpClient.Get(c.baseURL + RobotsPath)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch robots.txt: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	out := &RobotsResponse{StatusCode: resp.StatusCode}
	if resp.StatusCode == http.StatusOK {
		body, err := io.ReadAll(io.LimitReader(resp.Body, maxRobotsBytes))
		if err != nil {
			return nil, fmt.Errorf("failed to read robots.txt: %w", err)
		}
		out.Body = string(body)
	}
	return out, nil
}

// GetRegionalDiscussions lists every Regional Discussion, expired ones included.
func (c *Client) GetRegionalDiscussions() ([]Product, error) {
	var products []Product
	if err := c.getJSON(ProductsPath, maxProductsBytes, &products); err != nil {
		return nil, err
	}
	return products, nil
}

// GetRegionalAreas returns the outline of each Regional Discussion's region.
func (c *Client) GetRegionalAreas() (*AreaCollection, error) {
	var areas AreaCollection
	if err := c.getJSON(AreasPath, maxAreasBytes, &areas); err != nil {
		return nil, err
	}
	return &areas, nil
}

// getJSON reads path with the Regional Discussion query. A non-200 answer is a *StatusError.
func (c *Client) getJSON(path string, maxBytes int64, into any) error {
	q := url.Values{}
	q.Set("productType", "regionaldiscussion")
	q.Set("includeExpired", "true")
	u := c.baseURL + path + "?" + q.Encode()

	c.logger.Debug("fetching CAIC regional discussion data", "path", path)
	resp, err := c.httpClient.Get(u)
	if err != nil {
		return fmt.Errorf("failed to fetch %s: %w", path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 512))
		return &StatusError{StatusCode: resp.StatusCode}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return fmt.Errorf("failed to read %s: %w", path, err)
	}
	if int64(len(body)) > maxBytes {
		return fmt.Errorf("%s answer is over %d bytes", path, maxBytes)
	}
	if err := json.Unmarshal(body, into); err != nil {
		return fmt.Errorf("failed to decode %s: %w", path, err)
	}
	return nil
}
