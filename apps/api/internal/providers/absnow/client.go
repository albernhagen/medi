// Package absnow reads Alberta's automatic snow pillow stations (MEDI-495, ADR-0188): each station's last 5
// days from the province's rivers site, one JSON file a station, with no key, and its past years from the
// CanSWE data file that ships with the package (data/README.md). It implements snowpack.WaterRecordNetwork, in
// inches, and snowpack.RecentReadings, for the days the digest command saves (MEDI-496). The province calls its readings provisional.
package absnow

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"sync"
	"time"

	"medi/internal/providers/httpclient"
	"medi/internal/snowpack"
	"medi/internal/ttlcache"
)

const (
	readingsBaseURL = "https://rivers.alberta.ca/apps/Basins/data/figures/river/abrivers/envdata/"
	// StationPageURL is every station's link: the province's rivers site, never a URL from the feed.
	StationPageURL = "https://rivers.alberta.ca/"

	// Timeout bounds one request.
	Timeout = 20 * time.Second
	// MaxFileBytes caps one station's file. It was about 60 KB on 2026-12-30.
	MaxFileBytes = 1 << 20
	// ReadingsTTL is how long one station's file is reused.
	ReadingsTTL = time.Hour
	// DailyCallCap is the most calls one API process makes to rivers.alberta.ca in one UTC day. With the cache,
	// normal use is at most one call a station an hour, 384 for the 16 stations; the rest leaves room for
	// retries after failures.
	DailyCallCap = 600
	// retryTTL is how long a first failure is remembered. Each further failure in a row doubles it, up to
	// maxRetryTTL.
	retryTTL    = time.Minute
	maxRetryTTL = time.Hour
)

// ErrDailyCap means the day's calls to Alberta's host are used up; none is made until the next UTC day.
var ErrDailyCap = errors.New("reached the daily cap of calls to Alberta's snow data host")

// Client serves the embedded stations and past years and fetches and caches each station's recent days.
type Client struct {
	httpClient *http.Client
	baseURL    string
	logger     *slog.Logger
	now        func() time.Time

	pastOnce sync.Once
	past     *pastData
	pastErr  error

	live     *ttlcache.Cache[[]snowpack.DailyReading]
	mu       sync.Mutex
	day      string
	used     int
	refused  bool
	failures map[string]int
}

var (
	_ snowpack.WaterRecordNetwork = (*Client)(nil)
	_ snowpack.RecentReadings     = (*Client)(nil)
)

// NewClient creates a client that sends userAgent on every request.
func NewClient(logger *slog.Logger, userAgent string) *Client {
	httpClient := httpclient.New(userAgent)
	httpClient.Timeout = Timeout
	httpClient.CheckRedirect = httpsOnly
	return newClient(httpClient, readingsBaseURL, logger, time.Now)
}

func newClient(httpClient *http.Client, baseURL string, logger *slog.Logger, now func() time.Time) *Client {
	return &Client{
		httpClient: httpClient,
		baseURL:    baseURL,
		logger:     logger.With("component", "absnow-client"),
		now:        now,
		live:       ttlcache.New[[]snowpack.DailyReading](100),
		failures:   map[string]int{},
	}
}

// loadPast reads the embedded data file once.
func (c *Client) loadPast() (*pastData, error) {
	c.pastOnce.Do(func() {
		c.past, c.pastErr = parsePast(stationsCSV, pastWaterCSV)
		if c.pastErr != nil {
			c.logger.Error("failed to read Alberta's embedded snow data", "error", c.pastErr)
		}
	})
	return c.past, c.pastErr
}

// Stations returns the stations in the data file. It makes no call.
func (c *Client) Stations() ([]snowpack.NetworkStation, error) {
	past, err := c.loadPast()
	if err != nil {
		return nil, err
	}
	return append([]snowpack.NetworkStation(nil), past.stations...), nil
}

// WaterHistory returns one station's daily snow water, in inches, oldest first: its past years from the data
// file and its last 5 days from the province, which win on a day both have. A day with neither has no entry.
// A station not in the data file has none, and no call is made. It fails when the station's file fails.
func (c *Client) WaterHistory(stationID string) ([]snowpack.WaterValue, error) {
	past, err := c.loadPast()
	if err != nil {
		return nil, err
	}
	if !stationIDPattern.MatchString(stationID) || !past.known[stationID] {
		return nil, nil
	}
	recent, err := c.recent(stationID)
	if err != nil {
		return nil, err
	}
	byDate := map[string]float64{}
	for _, v := range past.water[stationID] {
		byDate[v.Date] = v.WaterIn
	}
	for _, v := range recent {
		byDate[v.Date] = v.WaterMM / mmPerInch
	}
	out := make([]snowpack.WaterValue, 0, len(byDate))
	for date, w := range byDate {
		out = append(out, snowpack.WaterValue{Date: date, WaterIn: w})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return out, nil
}

// RecentReadings returns the last snow water reading of each of one station's last days, straight from its
// file: one call, not cached, so ctx bounds it. A station not in the data file has none, and no call is made.
func (c *Client) RecentReadings(ctx context.Context, stationID string) ([]snowpack.DailyReading, error) {
	past, err := c.loadPast()
	if err != nil {
		return nil, err
	}
	if !stationIDPattern.MatchString(stationID) || !past.known[stationID] {
		return nil, nil
	}
	return c.fetch(ctx, stationID, c.now())
}

// fetch reads one station's file from the source.
func (c *Client) fetch(ctx context.Context, stationID string, now time.Time) ([]snowpack.DailyReading, error) {
	body, err := c.get(ctx, c.baseURL+"envdata_"+stationID+"_table.json")
	if err != nil {
		return nil, err
	}
	days, err := parseLive(body, stationID, now)
	if err != nil {
		c.logger.Error("failed to read an Alberta station's file", "station", stationID, "error", err)
		return nil, fmt.Errorf("failed to read station %s's file: %w", stationID, err)
	}
	return days, nil
}

// recent returns one station's daily water from its file, from the cache or the source once an hour.
func (c *Client) recent(stationID string) ([]snowpack.DailyReading, error) {
	now := c.now()
	return c.live.Load(stationID, now, func() ([]snowpack.DailyReading, error) {
		return c.fetch(context.Background(), stationID, now)
	}, func(_ []snowpack.DailyReading, err error) time.Duration {
		return c.ttl(stationID, err)
	})
}

// ttl returns how long a station's result is kept: ReadingsTTL after a success, which resets its failure
// count, else retryTTL doubled for each earlier failure in a row, at most maxRetryTTL.
func (c *Client) ttl(stationID string, err error) time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err == nil {
		delete(c.failures, stationID)
		return ReadingsTTL
	}
	n := c.failures[stationID]
	c.failures[stationID] = n + 1
	d := retryTTL
	for i := 0; i < n && d < maxRetryTTL; i++ {
		d *= 2
	}
	return min(d, maxRetryTTL)
}

// take spends one call of now's UTC day. ok is false when the day's calls are used up; first is true on the
// day's first refusal, so it is logged once.
func (c *Client) take(now time.Time) (first, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if day := now.UTC().Format(dateLayout); day != c.day {
		c.day, c.used, c.refused = day, 0, false
	}
	if c.used >= DailyCallCap {
		first = !c.refused
		c.refused = true
		return first, false
	}
	c.used++
	return false, true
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

// get fetches u and returns its body; a body over MaxFileBytes fails.
func (c *Client) get(ctx context.Context, u string) ([]byte, error) {
	if first, ok := c.take(c.now()); !ok {
		if first {
			c.logger.Warn("reached the daily cap of calls to Alberta's snow data host; none until the next UTC day",
				"cap", DailyCallCap)
		}
		return nil, fmt.Errorf("%w (%d calls); no more until the next UTC day", ErrDailyCap, DailyCallCap)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to build a request for %s: %w", u, err)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		c.logger.Error("failed to fetch Alberta snow data", "url", u, "error", err)
		return nil, fmt.Errorf("failed to fetch %s: %w", u, err)
	}
	defer func(Body io.ReadCloser) {
		_ = Body.Close()
	}(resp.Body)
	if resp.StatusCode != http.StatusOK {
		c.logger.Error("Alberta snow data returned an error", "url", u, "status_code", resp.StatusCode)
		return nil, fmt.Errorf("%s returned status %d", u, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("failed to read %s: %w", u, err)
	}
	if len(body) > MaxFileBytes {
		return nil, fmt.Errorf("%s answered more than %d bytes", u, MaxFileBytes)
	}
	return body, nil
}
