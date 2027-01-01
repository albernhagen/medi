// Package bcsnow reads British Columbia's Automated Snow Weather Stations: the province's station list from
// its open map service, the current water year's hourly readings from four CSV files, and every station's
// daily snow water from two more, this season's and the archive back to 1967 (MEDI-474). A seventh file, the
// hourly precipitation archive since 2003, is read only for WaterBetween (MEDI-366, ADR-0215). None needs a
// key. The data is under the Open Government Licence - British Columbia, which asks for attribution (MEDI-354,
// ADR-0174). It implements snowpack.HourlyNetwork, snowpack.WaterRecordNetwork, snowpack.DailySeasonNetwork and
// benchmark.StationWater, and converts every value to inches, feet and degrees F.
package bcsnow

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"medi/internal/providers/httpclient"
	"medi/internal/snowpack"
	"medi/internal/ttlcache"
)

const (
	readingsBaseURL = "https://www.env.gov.bc.ca/wsd/data_searches/snow/asws/data/"
	stationsURL     = "https://openmaps.gov.bc.ca/geo/pub/WHSE_WATER_MANAGEMENT.SSL_SNOW_ASWS_STNS_SP/ows?service=WFS&version=2.0.0&request=GetFeature&typeName=WHSE_WATER_MANAGEMENT.SSL_SNOW_ASWS_STNS_SP&outputFormat=application/json&srsName=EPSG:4326"

	// Timeout bounds one request, except the precipitation archive's (PrecipArchiveTimeout).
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
	// DailyCallCap is the most calls one API process makes to www.env.gov.bc.ca and openmaps.gov.bc.ca
	// together in one UTC day (MEDI-371, ADR-0176). With the caches, normal use is at most 5 files an hour
	// (the 4 readings files and the daily snow water), the 2 archives and the list once a day, 123 calls; the
	// rest leaves room for retries after failures.
	DailyCallCap = 300
	// retryTTL is how long a first failure is remembered, so a source that is down is not asked on every
	// request. Each further failure in a row doubles it, up to maxRetryTTL, so a source that stays down costs
	// at most about 29 calls a day per file and the cap keeps room for the hourly refresh once it recovers.
	retryTTL = time.Minute
	// maxRetryTTL is the longest a failure is remembered.
	maxRetryTTL = time.Hour
	// maxDays bounds the days DailyWater returns: a water year has at most 366.
	maxDays = 366
)

// ErrDailyCap means the day's calls to British Columbia's hosts are used up; none is made until the next UTC
// day.
var ErrDailyCap = errors.New("reached the daily cap of calls to British Columbia's snow data hosts")

// File is one of the readings files.
type File string

// The readings files, each in its own unit.
const (
	// SnowWater is snow water equivalent, in millimetres.
	SnowWater File = "SW"
	// SnowDepth is snow depth, in centimetres.
	SnowDepth File = "SD"
	// Precipitation is the gauge's reading, in millimetres. It rises with precipitation and drops when the
	// gauge is emptied, at any time of year. It does not restart on October 1 (ADR-0215).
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
	calls           *dailyCap
	failures        *failureCount

	tables   *ttlcache.Cache[*table]
	stations *ttlcache.Cache[[]snowpack.NetworkStation]
	// dailyWater is this season's daily snow water file (MEDI-474). archives holds the snow water and the
	// precipitation archive; archiveLast keeps the last good copy of each.
	dailyWater  *ttlcache.Cache[*waterFile]
	archives    *ttlcache.Cache[archiveResult]
	archiveLast *archiveCache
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
		calls:           &dailyCap{limit: DailyCallCap},
		failures:        &failureCount{inRow: map[string]int{}},
		tables:          ttlcache.New[*table](4),
		stations:        ttlcache.New[[]snowpack.NetworkStation](1),
		dailyWater:      ttlcache.New[*waterFile](1),
		archives:        ttlcache.New[archiveResult](2),
		archiveLast:     &archiveCache{lastGood: map[string]*waterFile{}},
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
		return c.failures.ttl("stations", err, StationsTTL)
	})
}

// Readings returns every station's recent hourly snow depth, snow water and air temperature. A depth that
// can't be right for its water (impossibleDepth) is left out of DepthIn and its time put in DepthLeftOut. It
// fails when any of the three files fails.
func (c *Client) Readings() (snowpack.NetworkReadings, error) {
	files := []File{SnowDepth, SnowWater, AirTemp}
	tables, err := c.loadAll(files)
	if err != nil {
		return snowpack.NetworkReadings{}, err
	}
	water := tables[1]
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
				s.DepthIn, s.DepthLeftOut = checkDepths(readings, water.hourly[id])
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

// checkDepths splits a station's depths into those that can be right and the times of those that can't. It
// leaves readings, which is cached, as it is.
func checkDepths(readings []snowpack.Reading, water []hourValue) (kept []snowpack.Reading, leftOut []time.Time) {
	for _, r := range readings {
		if impossibleDepth(r.Value, r.Time, water) {
			leftOut = append(leftOut, r.Time)
		} else {
			kept = append(kept, r)
		}
	}
	return kept, leftOut
}

// DailyWater returns one station's snow water and precipitation gauge reading for each UTC day of the water
// year, the last reading of the day, oldest first. There is one entry for every day from the station's first
// reading to the files' newest day (at most maxDays); a value with no valid reading that day is nil, never 0.
// Both files are read from the cache, so asking for many stations downloads each file once. It fails when
// either file fails.
func (c *Client) DailyWater(stationID string) ([]snowpack.DailyWater, error) {
	tables, err := c.loadAll([]File{SnowWater, Precipitation})
	if err != nil {
		return nil, err
	}
	values := make([]map[string]float64, len(tables))
	first, last := "", ""
	for i, t := range tables {
		values[i] = map[string]float64{}
		for _, d := range t.daily[stationID] {
			values[i][d.date] = d.value
			if first == "" || d.date < first {
				first = d.date
			}
		}
		if t.lastDate > last {
			last = t.lastDate
		}
	}
	out := []snowpack.DailyWater{}
	from, err1 := time.Parse(dateLayout, first)
	to, err2 := time.Parse(dateLayout, last)
	if err1 != nil || err2 != nil || from.After(to) {
		return out, nil
	}
	if earliest := to.AddDate(0, 0, -(maxDays - 1)); from.Before(earliest) {
		from = earliest
	}
	value := func(i int, date string) *float64 {
		if v, ok := values[i][date]; ok {
			return &v
		}
		return nil
	}
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		date := d.Format(dateLayout)
		out = append(out, snowpack.DailyWater{Date: date, WaterIn: value(0, date), PrecipIn: value(1, date)})
	}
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
		return c.failures.ttl(string(f), err, ReadingsTTL)
	})
}

// dailyCap counts calls to both hosts per UTC day.
type dailyCap struct {
	mu      sync.Mutex
	limit   int
	day     string
	used    int
	refused bool
}

// take spends one call of now's UTC day. ok is false when the day's calls are used up; first is true on the
// day's first refusal, so it is logged once.
func (d *dailyCap) take(now time.Time) (first, ok bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if day := now.UTC().Format(dateLayout); day != d.day {
		d.day, d.used, d.refused = day, 0, false
	}
	if d.used >= d.limit {
		first = !d.refused
		d.refused = true
		return first, false
	}
	d.used++
	return false, true
}

// failureCount counts each key's failures in a row, to back off retries.
type failureCount struct {
	mu    sync.Mutex
	inRow map[string]int
}

// ttl returns how long key's result is kept: ok after a success, which resets the count, else retryTTL
// doubled for each earlier failure in a row, at most maxRetryTTL.
func (f *failureCount) ttl(key string, err error, ok time.Duration) time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err == nil {
		delete(f.inRow, key)
		return ok
	}
	n := f.inRow[key]
	f.inRow[key] = n + 1
	d := retryTTL
	for i := 0; i < n && d < maxRetryTTL; i++ {
		d *= 2
	}
	return min(d, maxRetryTTL)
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
	var body []byte
	err := c.stream(u, maxBytes, c.httpClient.Timeout, func(r io.Reader) error {
		var err error
		body, err = io.ReadAll(r)
		if err != nil {
			return fmt.Errorf("failed to read %s: %w", u, err)
		}
		return nil
	})
	return body, err
}

// stream fetches u and hands its body to read as it arrives. A body over maxBytes fails, whatever read
// returned. timeout bounds the whole request, the body included.
func (c *Client) stream(u string, maxBytes int64, timeout time.Duration, read func(io.Reader) error) error {
	if first, ok := c.calls.take(c.now()); !ok {
		if first {
			c.logger.Warn("reached the daily cap of calls to British Columbia's snow data hosts; none until the next UTC day",
				"cap", c.calls.limit)
		}
		return fmt.Errorf("%w (%d calls); no more until the next UTC day", ErrDailyCap, c.calls.limit)
	}
	// A copy with its own timeout; it shares the transport and the redirect check.
	hc := *c.httpClient
	hc.Timeout = timeout
	resp, err := hc.Get(u)
	if err != nil {
		c.logger.Error("failed to fetch British Columbia snow data", "url", u, "error", err)
		return fmt.Errorf("failed to fetch %s: %w", u, err)
	}
	defer func(Body io.ReadCloser) {
		_ = Body.Close()
	}(resp.Body)

	if resp.StatusCode != http.StatusOK {
		c.logger.Error("British Columbia snow data returned an error", "url", u, "status_code", resp.StatusCode)
		return fmt.Errorf("%s returned status %d", u, resp.StatusCode)
	}
	counted := &countingReader{r: io.LimitReader(resp.Body, maxBytes+1)}
	err = read(counted)
	if counted.n > maxBytes {
		return fmt.Errorf("%s answered more than %d bytes", u, maxBytes)
	}
	return err
}

// countingReader counts the bytes read through it.
type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}
