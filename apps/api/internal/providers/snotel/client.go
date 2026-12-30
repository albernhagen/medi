// Package snotel calls the USDA NRCS Air and Water Database (AWDB) REST API for SNOTEL stations, the
// automatic snow stations in the mountains of the western US and Alaska. The API needs no key (ADR-0077).
package snotel

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"medi/internal/providers/httpclient"
)

// API docs: https://wcc.sc.egov.usda.gov/awdbRestApi/swagger-ui/index.html
const (
	baseURL = "https://wcc.sc.egov.usda.gov/awdbRestApi/services/v1"
	// Timeout bounds one request. The station list takes about 2 seconds.
	Timeout = 15 * time.Second
	// maxStationsBytes caps the station list body. It is about 400 KB.
	maxStationsBytes = 8 << 20
	// maxDataBytes caps one station's daily values. 30 days of one element is about 2 KB.
	maxDataBytes = 1 << 20
	// SnowDepthElement is AWDB's element code for snow depth, in inches.
	SnowDepthElement = "SNWD"
	// WaterEquivalentElement is AWDB's element code for snow water equivalent, in inches.
	WaterEquivalentElement = "WTEQ"
	// AirTempObservedElement is AWDB's element code for the observed air temperature, in degrees F.
	AirTempObservedElement = "TOBS"
	// PrecipIncrementElement is AWDB's element code for the day's measured precipitation (water), in inches.
	PrecipIncrementElement = "PRCP"
)

// allowedElements are the element codes the client asks for. Any other is refused without a request.
var allowedElements = map[string]bool{
	SnowDepthElement: true, WaterEquivalentElement: true, AirTempObservedElement: true, PrecipIncrementElement: true,
}

// ErrInvalidElement means an element code is not one the client asks for; no request is made.
var ErrInvalidElement = errors.New("not a known SNOTEL element")

// tripletPattern is a SNOTEL station triplet, such as 713:CO:SNTL.
var tripletPattern = regexp.MustCompile(`^[0-9A-Za-z]{1,12}:[A-Z]{2}:SNTL$`)

// ErrInvalidTriplet means a station triplet is not a SNOTEL one; no request is made.
var ErrInvalidTriplet = errors.New("not a SNOTEL station triplet")

// Client calls the AWDB REST API.
type Client struct {
	httpClient *http.Client
	baseURL    string
	logger     *slog.Logger
}

// NewClient creates a client that sends userAgent on every request.
func NewClient(logger *slog.Logger, userAgent string) *Client {
	httpClient := httpclient.New(userAgent)
	httpClient.Timeout = Timeout
	httpClient.CheckRedirect = httpsOnly
	return &Client{httpClient: httpClient, baseURL: baseURL, logger: logger.With("component", "snotel-client")}
}

// GetSnowDepthStations returns every active SNOTEL station that reports snow depth.
func (c *Client) GetSnowDepthStations() ([]Station, error) {
	q := url.Values{}
	q.Set("stationTriplets", "*:*:SNTL")
	q.Set("elements", SnowDepthElement)
	q.Set("activeOnly", "true")
	var stations []Station
	if err := c.get("/stations", q, maxStationsBytes, &stations); err != nil {
		return nil, err
	}
	return stations, nil
}

// GetDailySnowDepth returns one station's daily snow depth from begin to end, both YYYY-MM-DD and included.
func (c *Client) GetDailySnowDepth(triplet, begin, end string) ([]StationData, error) {
	return c.GetDailyData(triplet, []string{SnowDepthElement}, begin, end)
}

// GetDailyData returns one station's daily values of the given elements from begin to end, both YYYY-MM-DD
// and included, in one request. Elements must be SnowDepthElement, WaterEquivalentElement,
// AirTempObservedElement or PrecipIncrementElement.
func (c *Client) GetDailyData(triplet string, elements []string, begin, end string) ([]StationData, error) {
	if !tripletPattern.MatchString(triplet) {
		return nil, fmt.Errorf("%w: %q", ErrInvalidTriplet, triplet)
	}
	if len(elements) == 0 {
		return nil, fmt.Errorf("%w: none given", ErrInvalidElement)
	}
	for _, el := range elements {
		if !allowedElements[el] {
			return nil, fmt.Errorf("%w: %q", ErrInvalidElement, el)
		}
	}
	q := url.Values{}
	q.Set("stationTriplets", triplet)
	q.Set("elements", strings.Join(elements, ","))
	q.Set("duration", "DAILY")
	q.Set("beginDate", begin)
	q.Set("endDate", end)
	var data []StationData
	if err := c.get("/data", q, maxDataBytes, &data); err != nil {
		return nil, err
	}
	return data, nil
}

// httpsOnly refuses a redirect off HTTPS, and stops after 5 redirects like the default.
func httpsOnly(req *http.Request, via []*http.Request) error {
	if req.URL.Scheme != "https" {
		return errors.New("refused a redirect off HTTPS")
	}
	if len(via) >= 5 {
		return errors.New("stopped after 5 redirects")
	}
	return nil
}

func (c *Client) get(path string, q url.Values, maxBytes int64, out any) error {
	u := c.baseURL + path + "?" + q.Encode()
	c.logger.Debug("fetching SNOTEL data", "url", u)
	resp, err := c.httpClient.Get(u)
	if err != nil {
		c.logger.Error("failed to fetch SNOTEL data", "path", path, "error", err)
		return fmt.Errorf("failed to fetch %s: %w", path, err)
	}
	defer func(Body io.ReadCloser) {
		_ = Body.Close()
	}(resp.Body)

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		c.logger.Error("SNOTEL API returned an error", "path", path, "status_code", resp.StatusCode, "response_body", string(body))
		return fmt.Errorf("%s returned status %d", path, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return fmt.Errorf("failed to read %s: %w", path, err)
	}
	if int64(len(body)) > maxBytes {
		return fmt.Errorf("%s answered more than %d bytes", path, maxBytes)
	}
	if err := json.Unmarshal(body, out); err != nil {
		c.logger.Error("failed to decode SNOTEL response", "path", path, "error", err)
		return fmt.Errorf("failed to decode %s: %w", path, err)
	}
	return nil
}
