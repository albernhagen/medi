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
	// maxRecordBytes caps one station's whole daily record of one element, from RecordBegin to today. Station
	// 713's water record was 1.05 MB on 2026-12-30.
	maxRecordBytes = 4 << 20
	// RecordBegin is the first day a whole-record request asks for: the start of the 1980 water year.
	RecordBegin = "1979-10-01"
	// MaxBatchTriplets is the most stations one batched data request asks for.
	MaxBatchTriplets = 25
	// MaxMapTriplets is the most stations one data request for a map asks for (MEDI-810).
	MaxMapTriplets = 60
	// maxBatchBytes caps a batched data answer: 25 stations, 2 elements, 10 days is about 40 KB, and 60
	// stations, 2 elements, 5 days about 60 KB.
	maxBatchBytes = 2 << 20
	// SnowDepthElement is AWDB's element code for snow depth, in inches.
	SnowDepthElement = "SNWD"
	// WaterEquivalentElement is AWDB's element code for snow water equivalent, in inches.
	WaterEquivalentElement = "WTEQ"
	// AirTempObservedElement is AWDB's element code for the observed air temperature, in degrees F.
	AirTempObservedElement = "TOBS"
	// AirTempMaxElement and AirTempMinElement are AWDB's element codes for the day's highest and lowest air
	// temperature, in degrees F.
	AirTempMaxElement = "TMAX"
	AirTempMinElement = "TMIN"
	// PrecipIncrementElement is AWDB's element code for the day's measured precipitation (water), in inches.
	PrecipIncrementElement = "PRCP"
	// PrecipitationElement is AWDB's element code for the gauge's precipitation accumulation, in inches.
	PrecipitationElement = "PREC"
)

// allowedElements are the element codes the client asks for. Any other is refused without a request.
var allowedElements = map[string]bool{
	SnowDepthElement: true, WaterEquivalentElement: true, AirTempObservedElement: true,
	AirTempMaxElement: true, AirTempMinElement: true, PrecipIncrementElement: true, PrecipitationElement: true,
}

// ErrInvalidElement means an element code is not one the client asks for; no request is made.
var ErrInvalidElement = errors.New("not a known SNOTEL element")

// tripletPattern is a SNOTEL station triplet, such as 713:CO:SNTL.
var tripletPattern = regexp.MustCompile(`^[0-9A-Za-z]{1,12}:[A-Z]{2}:SNTL$`)

// ValidTriplet reports whether t is a SNOTEL station triplet the client will send.
func ValidTriplet(t string) bool { return tripletPattern.MatchString(t) }

// ErrInvalidTriplet means a station triplet is not a SNOTEL one; no request is made.
var ErrInvalidTriplet = errors.New("not a SNOTEL station triplet")

// ErrBatchSize means a batched request names no station or too many; no request is made.
var ErrBatchSize = errors.New("wrong number of stations in one batch")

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

// GetWaterStations returns every active SNOTEL station that reports snow water equivalent or
// precipitation, in one request.
func (c *Client) GetWaterStations() ([]Station, error) {
	q := url.Values{}
	q.Set("stationTriplets", "*:*:SNTL")
	q.Set("elements", WaterEquivalentElement+","+PrecipitationElement)
	q.Set("activeOnly", "true")
	var stations []Station
	if err := c.get("/stations", q, maxStationsBytes, &stations); err != nil {
		return nil, err
	}
	return stations, nil
}

// GetDailyDataBatch returns several stations' daily values of the given elements from begin to end, both
// YYYY-MM-DD and included, in one request. Every triplet must match the SNOTEL triplet pattern, and there
// must be 1 to MaxBatchTriplets of them; otherwise no request is made.
func (c *Client) GetDailyDataBatch(triplets []string, elements []string, begin, end string) ([]StationData, error) {
	return c.dailyData(triplets, MaxBatchTriplets, elements, begin, end)
}

// GetDailyDataForMap is GetDailyDataBatch for every station of a map in one request: 1 to MaxMapTriplets.
func (c *Client) GetDailyDataForMap(triplets []string, elements []string, begin, end string) ([]StationData, error) {
	return c.dailyData(triplets, MaxMapTriplets, elements, begin, end)
}

func (c *Client) dailyData(triplets []string, maxTriplets int, elements []string, begin, end string) ([]StationData, error) {
	if len(triplets) == 0 || len(triplets) > maxTriplets {
		return nil, fmt.Errorf("%w: got %d, want 1 to %d", ErrBatchSize, len(triplets), maxTriplets)
	}
	for _, t := range triplets {
		if !tripletPattern.MatchString(t) {
			return nil, fmt.Errorf("%w: %q", ErrInvalidTriplet, t)
		}
	}
	q, err := dataQuery(elements, begin, end)
	if err != nil {
		return nil, err
	}
	q.Set("stationTriplets", strings.Join(triplets, ","))
	var data []StationData
	if err := c.get("/data", q, maxBatchBytes, &data); err != nil {
		return nil, err
	}
	return data, nil
}

// GetDailySnowDepth returns one station's daily snow depth from begin to end, both YYYY-MM-DD and included.
func (c *Client) GetDailySnowDepth(triplet, begin, end string) ([]StationData, error) {
	return c.GetDailyData(triplet, []string{SnowDepthElement}, begin, end)
}

// GetDailyData returns one station's daily values of the given elements from begin to end, both YYYY-MM-DD
// and included, in one request. Elements must be SnowDepthElement, WaterEquivalentElement,
// AirTempObservedElement, AirTempMaxElement, AirTempMinElement, PrecipIncrementElement or
// PrecipitationElement.
func (c *Client) GetDailyData(triplet string, elements []string, begin, end string) ([]StationData, error) {
	if !tripletPattern.MatchString(triplet) {
		return nil, fmt.Errorf("%w: %q", ErrInvalidTriplet, triplet)
	}
	q, err := dataQuery(elements, begin, end)
	if err != nil {
		return nil, err
	}
	q.Set("stationTriplets", triplet)
	var data []StationData
	if err := c.get("/data", q, maxDataBytes, &data); err != nil {
		return nil, err
	}
	return data, nil
}

// GetDailyDataWithNormals is GetDailyData with each day's median and average and the station's usual peak
// (centralTendencyType=ALL), in one request.
func (c *Client) GetDailyDataWithNormals(triplet string, elements []string, begin, end string) ([]StationData, error) {
	if !tripletPattern.MatchString(triplet) {
		return nil, fmt.Errorf("%w: %q", ErrInvalidTriplet, triplet)
	}
	q, err := dataQuery(elements, begin, end)
	if err != nil {
		return nil, err
	}
	q.Set("stationTriplets", triplet)
	q.Set("centralTendencyType", "ALL")
	var data []StationData
	if err := c.get("/data", q, maxDataBytes, &data); err != nil {
		return nil, err
	}
	return data, nil
}

// GetDailyRecord returns one station's daily values of one element from begin to end, both YYYY-MM-DD and
// included, in one request that may be up to 4 MB: meant for a station's whole record, from RecordBegin.
func (c *Client) GetDailyRecord(triplet, element, begin, end string) ([]StationData, error) {
	if !tripletPattern.MatchString(triplet) {
		return nil, fmt.Errorf("%w: %q", ErrInvalidTriplet, triplet)
	}
	q, err := dataQuery([]string{element}, begin, end)
	if err != nil {
		return nil, err
	}
	q.Set("stationTriplets", triplet)
	var data []StationData
	if err := c.get("/data", q, maxRecordBytes, &data); err != nil {
		return nil, err
	}
	return data, nil
}

// dataQuery checks the elements and builds the daily data query without its stations. periodRef=END asks for
// each day's closing value. It is AWDB's default, sent so the dating rule snowpack relies on can't change
// with the default.
func dataQuery(elements []string, begin, end string) (url.Values, error) {
	if len(elements) == 0 {
		return nil, fmt.Errorf("%w: none given", ErrInvalidElement)
	}
	for _, el := range elements {
		if !allowedElements[el] {
			return nil, fmt.Errorf("%w: %q", ErrInvalidElement, el)
		}
	}
	q := url.Values{}
	q.Set("elements", strings.Join(elements, ","))
	q.Set("duration", "DAILY")
	q.Set("beginDate", begin)
	q.Set("endDate", end)
	q.Set("periodRef", "END")
	return q, nil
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
