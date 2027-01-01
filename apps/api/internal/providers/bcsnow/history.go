package bcsnow

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"medi/internal/snowpack"
)

// Every station's daily snow water, this season's and every past one's (MEDI-474, ADR-0187): the service
// works out British Columbia's normals from them. And every past season's precipitation (MEDI-366, ADR-0215).
const (
	dailyWaterFile    = "SWDaily.csv"
	waterArchiveFile  = "SW_DailyArchive.csv"
	precipArchiveFile = "PC_Archive.csv"

	// MaxDailyWaterBytes caps this season's daily file. It was 47 KB for 121 stations on 2026-12-30 and
	// grows by one row a day.
	MaxDailyWaterBytes = 1 << 20
	// MaxArchiveBytes caps the archive. It was 5.8 MB for 25,683 days and 135 stations on 2026-12-30 and
	// grows by about 0.2 MB a year.
	MaxArchiveBytes = 20 << 20
	// MaxPrecipArchiveBytes caps the precipitation archive. It was 70.7 MB for 200,958 hours and 127
	// stations on 2026-12-31 and grows by about 4.5 MB a year.
	MaxPrecipArchiveBytes = 256 << 20
	// PrecipArchiveTimeout bounds the precipitation archive's request: it took 41 seconds on 2026-12-31.
	PrecipArchiveTimeout = 3 * time.Minute
	// DailyWaterTTL is how long this season's daily file is reused.
	DailyWaterTTL = time.Hour
	// ArchiveTTL is how long an archive is reused. The province refreshes the snow water one about weekly.
	ArchiveTTL = 24 * time.Hour

	// These bound the files' rows: a season has at most 366 days, the snow water archive held 25,683 rows
	// from 1967 and the precipitation archive 200,958 hours from 2003.
	maxDailyRows         = 1000
	maxArchiveRows       = 60000
	maxPrecipArchiveRows = 600000
)

// dailyFile is one file kept as a value a day, with its caps.
type dailyFile struct {
	name string
	// values says how the file's values are checked and converted.
	values   File
	maxBytes int64
	maxRows  int
	// timeout bounds the whole request, the body included.
	timeout time.Duration
}

var (
	seasonWater   = dailyFile{dailyWaterFile, SnowWater, MaxDailyWaterBytes, maxDailyRows, Timeout}
	waterArchive  = dailyFile{waterArchiveFile, SnowWater, MaxArchiveBytes, maxArchiveRows, Timeout}
	precipArchive = dailyFile{precipArchiveFile, Precipitation, MaxPrecipArchiveBytes, maxPrecipArchiveRows, PrecipArchiveTimeout}
)

// epoch is day 0 of the compact day numbers.
var epoch = time.Date(1960, time.January, 1, 0, 0, 0, 0, time.UTC)

// waterFile is one dailyFile's content, kept as numbers: for each station, the value of each day from its
// first day on, in millimetres, NaN when missing.
type waterFile struct {
	stations map[string]*stationWater
	// columns is every station the file has a column for, whether or not it has a value.
	columns   map[string]bool
	fetchedAt time.Time
}

type stationWater struct {
	first int32
	mm    []float32
}

// set stores one day's value, growing the series either way as needed.
func (s *stationWater) set(day int32, mm float32) {
	switch {
	case len(s.mm) == 0:
		s.first, s.mm = day, []float32{mm}
	case day < s.first:
		grown := make([]float32, int(s.first-day)+len(s.mm))
		for i := range grown {
			grown[i] = float32(math.NaN())
		}
		copy(grown[s.first-day:], s.mm)
		s.first, s.mm = day, grown
		s.mm[0] = mm
	default:
		i := int(day - s.first)
		for len(s.mm) <= i {
			s.mm = append(s.mm, float32(math.NaN()))
		}
		s.mm[i] = mm
	}
}

// at returns one day's value in millimetres; ok is false when it is missing.
func (s *stationWater) at(day int32) (mm float64, ok bool) {
	if s == nil || day < s.first || int(day-s.first) >= len(s.mm) {
		return 0, false
	}
	mm = float64(s.mm[day-s.first])
	return mm, !math.IsNaN(mm)
}

// dayNumber is d's day number, counted from epoch.
func dayNumber(d time.Time) int32 { return int32(d.Sub(epoch).Hours() / 24) }

// archiveCache keeps the last copy of each archive that came back, by file name, served when a refresh
// fails.
type archiveCache struct {
	mu       sync.Mutex
	lastGood map[string]*waterFile
}

// archiveResult is one archive, stale when a refresh failed and the last good one is served.
type archiveResult struct {
	file  *waterFile
	stale bool
}

var _ snowpack.WaterRecordNetwork = (*Client)(nil)

// errStale marks a refresh that failed while an older archive is served, so retries back off.
var errStale = errors.New("served the last good archive")

// WaterHistory returns one station's daily snow water, in inches, for every day either file has a value,
// oldest first. This season's daily file wins over the archive on a day both have. An unknown station has
// none. It fails when the daily file fails, or the archive fails with no earlier copy to serve.
func (c *Client) WaterHistory(stationID string) ([]snowpack.WaterValue, error) {
	var archive, daily *waterFile
	var archiveErr, dailyErr error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		archive, archiveErr = c.loadArchive(waterArchive)
	}()
	go func() {
		defer wg.Done()
		daily, dailyErr = c.loadDailyWater()
	}()
	wg.Wait()
	if err := errors.Join(archiveErr, dailyErr); err != nil {
		return nil, err
	}
	byDay := map[int32]float32{}
	minDay, maxDay := int32(math.MaxInt32), int32(math.MinInt32)
	for _, f := range []*waterFile{archive, daily} {
		s := f.stations[stationID]
		if s == nil {
			continue
		}
		for i, mm := range s.mm {
			if math.IsNaN(float64(mm)) {
				continue
			}
			day := s.first + int32(i)
			byDay[day] = mm
			minDay, maxDay = min(minDay, day), max(maxDay, day)
		}
	}
	out := make([]snowpack.WaterValue, 0, len(byDay))
	for day := minDay; day <= maxDay && len(byDay) > 0; day++ {
		if mm, ok := byDay[day]; ok {
			out = append(out, snowpack.WaterValue{
				Date:    epoch.AddDate(0, 0, int(day)).Format(dateLayout),
				WaterIn: float64(mm) / mmPerInch,
			})
		}
	}
	return out, nil
}

// loadDailyWater returns this season's daily file, from the cache or the source once an hour.
func (c *Client) loadDailyWater() (*waterFile, error) {
	now := c.now()
	return c.dailyWater.Load(dailyWaterFile, now, func() (*waterFile, error) {
		return c.fetchWaterFile(seasonWater, now)
	}, func(_ *waterFile, err error) time.Duration {
		return c.failures.ttl(dailyWaterFile, err, DailyWaterTTL)
	})
}

// loadArchive returns one archive, from the cache or the source once a day. When a refresh fails it serves
// the last good copy, and tries again after the failure back-off.
func (c *Client) loadArchive(d dailyFile) (*waterFile, error) {
	now := c.now()
	got, err := c.archives.Load(d.name, now, func() (archiveResult, error) {
		f, err := c.fetchWaterFile(d, now)
		c.archiveLast.mu.Lock()
		defer c.archiveLast.mu.Unlock()
		if err == nil {
			c.archiveLast.lastGood[d.name] = f
			return archiveResult{file: f}, nil
		}
		if old := c.archiveLast.lastGood[d.name]; old != nil {
			c.logger.Warn("failed to refresh a British Columbia archive: serving the last good one", "file", d.name, "error", err)
			return archiveResult{file: old, stale: true}, nil
		}
		return archiveResult{}, err
	}, func(r archiveResult, err error) time.Duration {
		if err == nil && r.stale {
			err = errStale
		}
		return c.failures.ttl(d.name, err, ArchiveTTL)
	})
	return got.file, err
}

// fetchWaterFile downloads and reads one file as a stream.
func (c *Client) fetchWaterFile(d dailyFile, now time.Time) (*waterFile, error) {
	var f *waterFile
	err := c.stream(c.readingsBaseURL+d.name, d.maxBytes, d.timeout, func(r io.Reader) error {
		var err error
		f, err = parseWaterFile(r, d, now)
		return err
	})
	if err != nil {
		c.logger.Error("failed to read a British Columbia daily file", "file", d.name, "error", err)
		return nil, fmt.Errorf("failed to read %s: %w", d.name, err)
	}
	return f, nil
}

// parseWaterFile reads one wide CSV file, daily or hourly, as a value a day: a DATE(UTC) column, then one
// column per station headed "<id> <name>". A row's day is the calendar date at the start of its first column;
// its time is ignored. An empty cell, a value that is not a number, and a value outside d.values' plausible
// range are missing. A column whose header has no valid id, or repeats one, is skipped; columns are matched
// to stations by id, never position. A station's value for a day is its last one in file order, so an hourly
// file, which the province writes oldest first, gives the day's last reading.
func parseWaterFile(body io.Reader, d dailyFile, fetchedAt time.Time) (*waterFile, error) {
	u := units[d.values]
	r := csv.NewReader(body)
	r.FieldsPerRecord = -1
	r.ReuseRecord = true
	header, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("no header: %w", err)
	}
	if len(header) > maxColumns+1 {
		return nil, fmt.Errorf("%d columns, more than %d", len(header), maxColumns+1)
	}
	if strings.TrimSpace(strings.TrimPrefix(header[0], "\ufeff")) != dateHeader {
		return nil, fmt.Errorf("first column is %q, not %s", header[0], dateHeader)
	}
	ids := make([]string, len(header))
	seen := map[string]bool{}
	for i := 1; i < len(header); i++ {
		id, _, _ := strings.Cut(strings.TrimSpace(header[i]), " ")
		if !stationIDPattern.MatchString(id) || seen[id] {
			continue
		}
		seen[id] = true
		ids[i] = id
	}

	out := &waterFile{stations: map[string]*stationWater{}, columns: seen, fetchedAt: fetchedAt}
	for rows := 0; ; rows++ {
		record, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("row %d: %w", rows+2, err)
		}
		if rows >= d.maxRows {
			return nil, fmt.Errorf("more than %d rows", d.maxRows)
		}
		datePart, _, _ := strings.Cut(strings.TrimSpace(record[0]), " ")
		date, err := time.Parse(dateLayout, datePart)
		if err != nil || date.Before(epoch) || date.After(fetchedAt.AddDate(0, 0, 1)) {
			// A row without a readable date can't be placed; skip it rather than fail the file.
			continue
		}
		day := dayNumber(date)
		for i := 1; i < len(record) && i < len(ids); i++ {
			if ids[i] == "" {
				continue
			}
			cell := strings.TrimSpace(record[i])
			if cell == "" {
				continue
			}
			v, err := strconv.ParseFloat(cell, 64)
			if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < u.min || v > u.max {
				continue
			}
			s := out.stations[ids[i]]
			if s == nil {
				s = &stationWater{}
				out.stations[ids[i]] = s
			}
			s.set(day, float32(v))
		}
	}
	return out, nil
}

// minTempReadings is how many hourly temperatures a day needs, of 24, for its low and high to be given. A few
// hours' lowest and highest are not the day's.
const minTempReadings = 18

var _ snowpack.DailySeasonNetwork = (*Client)(nil)

// DailySeason returns one station's depth, water, low and high temperature for each day of the current-season
// files, which run from October 1 to now, dated in snowpack.BCDayZone (MEDI-682, ADR-0272). A day whose last
// depth can't be right for its water has no depth. It reads the same three cached files as Readings, and fails
// when any of them fails. No archive of past depths or temperatures is known, so past seasons have neither here.
func (c *Client) DailySeason(stationID string) (snowpack.DailySeason, error) {
	tables, err := c.loadAll([]File{SnowDepth, SnowWater, AirTemp})
	if err != nil {
		return snowpack.DailySeason{}, err
	}
	depth, water, temp := tables[0], tables[1], tables[2]
	from := func(t *table) string {
		if !t.columns[stationID] {
			return ""
		}
		return t.firstFullDay
	}
	out := snowpack.DailySeason{DepthFrom: from(depth), WaterFrom: from(water), TempFrom: from(temp),
		Days: map[string]snowpack.DayReadings{}}
	for date, d := range depth.localDays[stationID] {
		// A day whose last depth can't be right has none: an earlier one is not the day's last (MEDI-934).
		if impossibleDepth(d.last, d.lastAt, water.hourly[stationID]) {
			continue
		}
		day := out.Days[date]
		day.DepthIn = &d.last
		out.Days[date] = day
	}
	for date, d := range water.localDays[stationID] {
		day := out.Days[date]
		day.WaterIn = &d.last
		out.Days[date] = day
	}
	for date, d := range temp.localDays[stationID] {
		if d.count < minTempReadings {
			continue
		}
		day := out.Days[date]
		day.LowF, day.HighF = &d.low, &d.high
		out.Days[date] = day
	}
	return out, nil
}
