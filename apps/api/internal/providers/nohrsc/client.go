// Package nohrsc reads NOAA's daily snow analysis, made by its National Operational Hydrologic Remote Sensing
// Center, from a public ArcGIS map service with no key (MEDI-809, ADR-0348). It implements snowmap.Source.
package nohrsc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"medi/internal/providers/httpclient"
	"medi/internal/snowmap"
)

const (
	baseURL = "https://mapservices.weather.noaa.gov/raster/rest/services/snow/NOHRSC_Snow_Analysis/MapServer"

	// Timeout bounds one request. The service normally answers in about 0.3 s.
	Timeout = 5 * time.Second
	// MaxAtOnce is the most requests made at the same time. With 6, the service failed 2 of 18.
	MaxAtOnce = 2
	// DailyCallCap is the most calls one API process makes in one UTC day. Every tile of the grid, in both
	// layers, is about 800 calls an analysis, and there are at most 4 analyses a day.
	DailyCallCap = 5000
	// maxPNGBytes is the size of a tile's pixels with no compression at all.
	maxPNGBytes  = 4 * snowmap.TilePixels * snowmap.TilePixels
	maxJSONBytes = 1 << 20

	// valueField holds the number in an identify answer.
	valueField = "Service Pixel Value"
)

// ErrDailyCap means the day's calls are used up; none is made until the next UTC day.
var ErrDailyCap = errors.New("reached the daily cap of calls to NOAA's snow service")

// serviceLayer is where the service keeps one of the analysis's maps.
type serviceLayer struct {
	// image is the layer with the picture and values, and footprint the one with the valid time.
	image, footprint int
	// perInch is how much of the values' unit is an inch: depth is in metres, water in millimetres.
	perInch float64
}

var layers = map[snowmap.Layer]serviceLayer{
	snowmap.Depth: {image: 3, footprint: 2, perInch: 0.0254},
	snowmap.Water: {image: 7, footprint: 6, perInch: 25.4},
}

// Client calls the map service. Use one for the process, because the limits are counted in it.
type Client struct {
	httpClient *http.Client
	baseURL    string
	logger     *slog.Logger
	now        func() time.Time
	turns      chan struct{}

	mu   sync.Mutex
	day  string
	used int
}

var _ snowmap.Source = (*Client)(nil)

// NewClient creates a client that sends userAgent on every request.
func NewClient(logger *slog.Logger, userAgent string) *Client {
	httpClient := httpclient.New(userAgent)
	httpClient.Timeout = Timeout
	httpClient.CheckRedirect = httpsOnly
	return newClient(httpClient, baseURL, logger, time.Now)
}

func newClient(httpClient *http.Client, baseURL string, logger *slog.Logger, now func() time.Time) *Client {
	return &Client{
		httpClient: httpClient, baseURL: baseURL, logger: logger.With("component", "nohrsc-client"), now: now,
		turns: make(chan struct{}, MaxAtOnce),
	}
}

// httpsOnly refuses a redirect off HTTPS, and stops after 3.
func httpsOnly(req *http.Request, via []*http.Request) error {
	if req.URL.Scheme != "https" {
		return errors.New("redirect off https refused")
	}
	if len(via) >= 3 {
		return errors.New("too many redirects")
	}
	return nil
}

// Tile returns the service's picture of a tile. Anything but a PNG of the asked size is a failure.
func (c *Client) Tile(ctx context.Context, t snowmap.Tile) ([]byte, error) {
	west, south, east, north := t.Bounds()
	q := url.Values{
		"bbox":        {numbers(west, south, east, north)},
		"bboxSR":      {"3857"},
		"imageSR":     {"3857"},
		"size":        {fmt.Sprintf("%d,%d", snowmap.TilePixels, snowmap.TilePixels)},
		"format":      {"png32"},
		"transparent": {"true"},
		"layers":      {fmt.Sprintf("show:%d", layers[t.Layer].image)},
		"f":           {"image"},
	}
	var picture []byte
	err := c.ask(ctx, "/export", q, maxPNGBytes, func(body []byte) error {
		// The service may send an HTML or JSON error with status 200.
		found, err := png.DecodeConfig(bytes.NewReader(body))
		if err != nil {
			return fmt.Errorf("the answer is not a PNG: %w", err)
		}
		if found.Width != snowmap.TilePixels || found.Height != snowmap.TilePixels {
			return fmt.Errorf("the picture is %d by %d pixels", found.Width, found.Height)
		}
		picture = body
		return nil
	})
	return picture, err
}

// Inches returns a layer's value at a point, or nil where the service has no data.
func (c *Client) Inches(ctx context.Context, layer snowmap.Layer, latitude, longitude float64) (*float64, error) {
	at := layers[layer]
	// The service wants the map the point was pressed on. It reads the cell under the point, whatever the map.
	const around = 0.1
	q := url.Values{
		"geometry":       {numbers(longitude, latitude)},
		"geometryType":   {"esriGeometryPoint"},
		"sr":             {"4326"},
		"layers":         {fmt.Sprintf("all:%d", at.image)},
		"tolerance":      {"1"},
		"mapExtent":      {numbers(longitude-around, latitude-around, longitude+around, latitude+around)},
		"imageDisplay":   {"400,400,96"},
		"returnGeometry": {"false"},
		"f":              {"json"},
	}
	var inches *float64
	err := c.ask(ctx, "/identify", q, maxJSONBytes, func(body []byte) error {
		var answer identifyResponse
		if err := decode(body, &answer, &answer.serviceError); err != nil {
			return err
		}
		if answer.Results == nil {
			return errors.New("the answer has no results field")
		}
		if len(answer.Results) == 0 {
			return nil // outside the grid
		}
		raw, ok := answer.Results[0].Attributes[valueField]
		if !ok {
			return fmt.Errorf("the answer has no %q", valueField)
		}
		value, err := cellValue(raw)
		if err != nil || value == nil {
			return err
		}
		v := *value / at.perInch
		inches = &v
		return nil
	})
	return inches, err
}

// cellValue reads a cell's number, which the service sends as text. It is nil for a cell with no data, which
// is a large negative number (-99999) or the word NoData.
func cellValue(raw json.RawMessage) (*float64, error) {
	text := strings.TrimSpace(strings.Trim(string(raw), `"`))
	if text == "" || text == "null" || strings.EqualFold(text, "NoData") {
		return nil, nil
	}
	v, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsInf(v, 0) {
		return nil, fmt.Errorf("the cell's value %.40q is not a number", text)
	}
	if math.IsNaN(v) || v < 0 {
		return nil, nil
	}
	return &v, nil
}

// ValidAt returns the time a layer's newest analysis is for.
func (c *Client) ValidAt(ctx context.Context, layer snowmap.Layer) (time.Time, error) {
	q := url.Values{"where": {"1=1"}, "outFields": {"idp_validtime"}, "returnGeometry": {"false"}, "f": {"json"}}
	var newest int64
	err := c.ask(ctx, fmt.Sprintf("/%d/query", layers[layer].footprint), q, maxJSONBytes, func(body []byte) error {
		var answer footprintResponse
		if err := decode(body, &answer, &answer.serviceError); err != nil {
			return err
		}
		for _, f := range answer.Features {
			if at := f.Attributes.ValidTime; at != nil {
				newest = max(newest, *at)
			}
		}
		if newest <= 0 {
			return errors.New("the answer has no valid time")
		}
		return nil
	})
	if err != nil {
		return time.Time{}, err
	}
	return time.UnixMilli(newest).UTC(), nil
}

// decode reads a JSON answer into v. failure is v's own error part.
func decode(body []byte, v any, failure *serviceError) error {
	if err := json.Unmarshal(body, v); err != nil {
		return fmt.Errorf("decode the answer: %w", err)
	}
	if failure.Error != nil {
		return fmt.Errorf("the service reported error %d: %.200s", failure.Error.Code, failure.Error.Message)
	}
	return nil
}

func numbers(values ...float64) string {
	parts := make([]string, len(values))
	for i, v := range values {
		parts[i] = strconv.FormatFloat(v, 'f', 6, 64)
	}
	return strings.Join(parts, ",")
}

// ask makes a request and gives its body to read, which says whether the answer is usable. Any failure is tried
// once more: the service fails now and then, and the same address then works.
func (c *Client) ask(ctx context.Context, path string, q url.Values, maxBytes int64, read func([]byte) error) error {
	var err error
	for range 2 {
		var body []byte
		if body, err = c.get(ctx, path, q, maxBytes); err == nil {
			err = read(body)
		}
		if err == nil {
			return nil
		}
		// The query holds the point someone opened: keep it out of the log and the error.
		err = fmt.Errorf("NOAA's snow service, %s: %w", path, err)
		if ctx.Err() != nil || errors.Is(err, ErrDailyCap) {
			break
		}
		c.logger.Warn("a request to NOAA's snow service failed", "path", path, "error", err)
	}
	return err
}

// get makes one request when one of the MaxAtOnce turns is free.
func (c *Client) get(ctx context.Context, path string, q url.Values, maxBytes int64) ([]byte, error) {
	select {
	case c.turns <- struct{}{}:
		defer func() { <-c.turns }()
	case <-ctx.Done():
		return nil, fmt.Errorf("waited for a turn: %w", ctx.Err())
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	if err := c.take(); err != nil {
		return nil, err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err // without the address
		}
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read the answer: %w", err)
	}
	if int64(len(body)) > maxBytes {
		return nil, fmt.Errorf("the answer is over %d bytes", maxBytes)
	}
	return body, nil
}

// take spends one of the UTC day's calls.
func (c *Client) take() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if day := c.now().UTC().Format(time.DateOnly); day != c.day {
		c.day, c.used = day, 0
	}
	if c.used >= DailyCallCap {
		return fmt.Errorf("%w (%d)", ErrDailyCap, DailyCallCap)
	}
	c.used++
	if c.used == DailyCallCap {
		c.logger.Warn("made the last call to NOAA's snow service until the next UTC day", "cap", DailyCallCap)
	}
	return nil
}
