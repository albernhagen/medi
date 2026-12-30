// Package bcsnow reads British Columbia's Automated Snow Weather Stations: the province's station list from
// its open map service and the current water year's hourly readings from four CSV files. Neither needs a key.
// The data is under the Open Government Licence - British Columbia, which asks for attribution (MEDI-354,
// ADR-0174). It implements snowpack.HourlyNetwork and converts every value to inches, feet and degrees F.
package bcsnow

import (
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
	readingsBaseURL = "https://www.env.gov.bc.ca/wsd/data_searches/snow/asws/data/"
	stationsURL     = "https://openmaps.gov.bc.ca/geo/pub/WHSE_WATER_MANAGEMENT.SSL_SNOW_ASWS_STNS_SP/ows?service=WFS&version=2.0.0&request=GetFeature&typeName=WHSE_WATER_MANAGEMENT.SSL_SNOW_ASWS_STNS_SP&outputFormat=application/json&srsName=EPSG:4326"

	// Timeout bounds one request.
	Timeout = 20 * time.Second
	// MaxCSVBytes caps one readings file. On 2026-12-29 each was 0.8 to 1.6 MB for about 2,160 hours and
	// grows by one row an hour; the largest reaches about 6.5 MB by the end of September.
	MaxCSVBytes = 8 << 20
	// MaxStationsBytes caps the station list. It was about 77 KB for 183 stations on 2026-12-29.
	MaxStationsBytes = 1 << 20
	// ReadingsTTL is how long one readings file is reused.
	ReadingsTTL = time.Hour
	// StationsTTL is how long the station list is reused.
	StationsTTL = 24 * time.Hour
	// retryTTL is how long a failure is remembered, so a source that is down is not asked on every request.
	retryTTL = time.Minute
)

// File is one of the readings files.
type File string

// The readings files, each in its own unit.
const (
	// SnowWater is snow water equivalent, in millimetres.
	SnowWater File = "SW"
	// SnowDepth is snow depth, in centimetres.
	SnowDepth File = "SD"
	// Precipitation is cumulative precipitation since the water year began, in millimetres.
	Precipitation File = "PC"
	// AirTemp is air temperature, in degrees C.
	AirTemp File = "TA"
)

// Client fetches and caches the station list and readings files.
type Client struct {
	httpClient      *http.Client
	readingsBaseURL string
	stationsURL     string
	logger          *slog.Logger
	now             func() time.Time

	tables   *ttlcache.Cache[*table]
	stations *ttlcache.Cache[[]snowpack.NetworkStation]
}

var _ snowpack.HourlyNetwork = (*Client)(nil)

// NewClient creates a client that sends userAgent on every request.
func NewClient(logger *slog.Logger, userAgent string) *Client {
	httpClient := httpclient.New(userAgent)
	httpClient.Timeout = Timeout
	httpClient.CheckRedirect = httpsOnly
	return newClient(httpClient, readingsBaseURL, stationsURL, logger, time.Now)
}

func newClient(httpClient *http.Client, readingsBase, stations string, logger *slog.Logger, now func() time.Time) *Client {
	return &Client{
		httpClient:      httpClient,
		readingsBaseURL: readingsBase,
		stationsURL:     stations,
		logger:          logger.With("component", "bcsnow-client"),
		now:             now,
		tables:          ttlcache.New[*table](4),
		stations:        ttlcache.New[[]snowpack.NetworkStation](1),
	}
}

// Stations returns the active stations, from the cache or the source once a day.
func (c *Client) Stations() ([]snowpack.NetworkStation, error) {
	return c.stations.Load("stations", c.now(), func() ([]snowpack.NetworkStation, error) {
		body, err := c.get(c.stationsURL, MaxStationsBytes)
		if err != nil {
			return nil, err
		}
		stations, err := parseStations(body)
		if err != nil {
			c.logger.Error("failed to read the British Columbia station list", "error", err)
			return nil, err
		}
		if len(stations) == 0 {
			return nil, errors.New("the British Columbia station list had no active station")
		}
		return stations, nil
	}, func(_ []snowpack.NetworkStation, err error) time.Duration {
		if err != nil {
			return retryTTL
		}
		return StationsTTL
	})
}

// Readings returns every station's recent hourly snow depth, snow water and air temperature. It fails when
// any of the three files fails.
func (c *Client) Readings() (snowpack.NetworkReadings, error) {
	files := []File{SnowDepth, SnowWater, AirTemp}
	tables, err := c.loadAll(files)
	if err != nil {
		return snowpack.NetworkReadings{}, err
	}
	out := snowpack.NetworkReadings{Stations: map[string]snowpack.StationSeries{}, FetchedAt: tables[0].fetchedAt}
	for _, t := range tables {
		if t.fetchedAt.Before(out.FetchedAt) {
			out.FetchedAt = t.fetchedAt
		}
	}
	for i, f := range files {
		for id, readings := range tables[i].recent {
			s := out.Stations[id]
			switch f {
			case SnowDepth:
				s.DepthIn = readings
			case SnowWater:
				s.WaterIn = readings
			case AirTemp:
				s.AirTempF = readings
			}
			out.Stations[id] = s
		}
	}
	return out, nil
}

// DailyWater returns one station's snow water and cumulative precipitation for each UTC day of the water
// year, the last reading of the day, oldest first. It fails when either file fails.
func (c *Client) DailyWater(stationID string) ([]snowpack.DailyWater, error) {
	tables, err := c.loadAll([]File{SnowWater, Precipitation})
	if err != nil {
		return nil, err
	}
	byDate := map[string]*snowpack.DailyWater{}
	for i, t := range tables {
		for _, d := range t.daily[stationID] {
			day := byDate[d.date]
			if day == nil {
				day = &snowpack.DailyWater{Date: d.date}
				byDate[d.date] = day
			}
			v := d.value
			if i == 0 {
				day.WaterIn = &v
			} else {
				day.PrecipIn = &v
			}
		}
	}
	out := make([]snowpack.DailyWater, 0, len(byDate))
	for _, d := range byDate {
		out = append(out, *d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return out, nil
}

// loadAll loads the files at the same time, so a cold cache costs one request's time, not one per file.
func (c *Client) loadAll(files []File) ([]*table, error) {
	tables := make([]*table, len(files))
	errs := make([]error, len(files))
	var wg sync.WaitGroup
	for i, f := range files {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tables[i], errs[i] = c.load(f)
		}()
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return tables, nil
}

// load returns one file's table, from the cache or the source once an hour.
func (c *Client) load(f File) (*table, error) {
	now := c.now()
	return c.tables.Load(string(f), now, func() (*table, error) {
		body, err := c.get(c.readingsBaseURL+string(f)+".csv", MaxCSVBytes)
		if err != nil {
			return nil, err
		}
		t, err := parseReadings(body, f, now)
		if err != nil {
			c.logger.Error("failed to read a British Columbia readings file", "file", f, "error", err)
			return nil, fmt.Errorf("failed to read %s.csv: %w", f, err)
		}
		return t, nil
	}, func(_ *table, err error) time.Duration {
		if err != nil {
			return retryTTL
		}
		return ReadingsTTL
	})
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

// get fetches u and returns its body, at most maxBytes.
func (c *Client) get(u string, maxBytes int64) ([]byte, error) {
	resp, err := c.httpClient.Get(u)
	if err != nil {
		c.logger.Error("failed to fetch British Columbia snow data", "url", u, "error", err)
		return nil, fmt.Errorf("failed to fetch %s: %w", u, err)
	}
	defer func(Body io.ReadCloser) {
		_ = Body.Close()
	}(resp.Body)

	if resp.StatusCode != http.StatusOK {
		c.logger.Error("British Columbia snow data returned an error", "url", u, "status_code", resp.StatusCode)
		return nil, fmt.Errorf("%s returned status %d", u, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("failed to read %s: %w", u, err)
	}
	if int64(len(body)) > maxBytes {
		return nil, fmt.Errorf("%s answered more than %d bytes", u, maxBytes)
	}
	return body, nil
}
