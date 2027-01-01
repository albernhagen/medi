package bcsnow

import (
	"bytes"
	"cmp"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"medi/internal/snowpack"
)

const (
	// maxColumns and maxRows bound a readings file. On 2026-12-29 the files had 123 to 163 station columns;
	// a water year is at most 8,784 hours.
	maxColumns = 1000
	maxRows    = 20000
	// maxFeatures bounds the station list. It had 183 stations on 2026-12-29.
	maxFeatures = 2000
	// maxNameRunes bounds a station name.
	maxNameRunes = 100
	// keepBefore is how far before the fetch the hourly readings reach: the service's window plus the hour
	// the file may be cached for.
	keepBefore = snowpack.BCRecentWindow + ReadingsTTL

	dateHeader = "DATE(UTC)"
	timeLayout = "2006-01-02 15:04"
	dateLayout = "2006-01-02"
	mmPerInch  = 25.4
	cmPerInch  = 2.54
	ftPerMetre = 3.28084

	// A depth is checked against the snow water of its hour, or of the closest hour at most pairHours away,
	// when that water is at least checkedWaterIn inches (MEDI-934).
	pairHours      = 3
	checkedWaterIn = 2
)

// stationIDPattern is a station id, such as 1A01P or 2B08P.
var stationIDPattern = regexp.MustCompile(`^[0-9A-Z]{3,10}$`)

// unit is how one file's values are checked and converted.
type unit struct {
	// min and max bound a plausible value in the file's own unit; anything outside is missing.
	min, max float64
	convert  func(float64) float64
}

var units = map[File]unit{
	SnowWater:     {min: 0, max: 5000, convert: func(mm float64) float64 { return round1(mm / mmPerInch) }},
	SnowDepth:     {min: 0, max: 2000, convert: func(cm float64) float64 { return round1(cm / cmPerInch) }},
	Precipitation: {min: 0, max: 10000, convert: func(mm float64) float64 { return round1(mm / mmPerInch) }},
	AirTemp:       {min: -60, max: 50, convert: func(c float64) float64 { return round1(c*9/5 + 32) }},
}

// table is one readings file, converted and kept small: the recent hours, and the last reading of each day.
type table struct {
	// recent is each station's readings from keepBefore before fetchedAt on, oldest first.
	recent map[string][]snowpack.Reading
	// daily is each station's last reading of each UTC day, oldest first.
	daily map[string][]dailyValue
	// localDays is each station's readings of each day in snowpack.BCDayZone, by date (MEDI-682). It is
	// empty for Precipitation, which no history reads.
	localDays map[string]map[string]localDay
	// hourly is each station's readings of the whole file, oldest first, to check depths against. Only SnowWater has
	// it (ADR-0934).
	hourly map[string][]hourValue
	// firstFullDay is the first day in snowpack.BCDayZone the file covers from midnight on; empty when it has
	// no row.
	firstFullDay string
	// columns is every station the file has a column for, whether or not it has a value.
	columns map[string]bool
	// firstDate and lastDate are the oldest and newest UTC days with a row, not after fetchedAt's day. Both
	// are empty when there is none.
	firstDate, lastDate string
	fetchedAt           time.Time
}

type dailyValue struct {
	date  string
	value float64
	at    time.Time
}

// hourValue is one reading, kept small: a season of every station's is over a million.
type hourValue struct {
	// hour counts from the Unix epoch.
	hour  int32
	value float32
}

func hourOf(at time.Time) int32 { return int32(at.Unix() / 3600) }

// impossibleDepth reports whether a depth read at at can't be right: less than the water in the snow, which is
// what a failing depth sensor reads (MEDI-934). It compares the water of the same hour, or else of the closest
// one within pairHours, the earlier of two as close. With no such water, or under checkedWaterIn of it, the
// depth stands.
func impossibleDepth(depthIn float64, at time.Time, water []hourValue) bool {
	hour := hourOf(at)
	// water[i] is the first reading at or after the hour.
	i, _ := slices.BinarySearchFunc(water, hour, func(v hourValue, h int32) int { return cmp.Compare(v.hour, h) })
	gap, paired := int32(pairHours+1), float32(0)
	for _, v := range water[max(i-1, 0):min(i+1, len(water))] {
		if d := max(v.hour-hour, hour-v.hour); d < gap {
			gap, paired = d, v.value
		}
	}
	// Compared as float32, so a depth equal to its water stays equal.
	return gap <= pairHours && paired >= checkedWaterIn && float32(depthIn) < paired
}

// localDay is one station's readings of one day: the last one, the lowest and highest, and how many.
type localDay struct {
	last, low, high float64
	lastAt          time.Time
	count           int
}

// add takes in one reading.
func (d localDay) add(at time.Time, v float64) localDay {
	if d.count == 0 {
		return localDay{last: v, low: v, high: v, lastAt: at, count: 1}
	}
	if !at.Before(d.lastAt) {
		d.last, d.lastAt = v, at
	}
	d.low, d.high = min(d.low, v), max(d.high, v)
	d.count++
	return d
}

// firstFullDay is the first day in snowpack.BCDayZone that starts at or after at.
func firstFullDay(at time.Time) string {
	local := at.In(snowpack.BCDayZone())
	midnight := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, local.Location())
	if midnight.Before(at) {
		midnight = midnight.AddDate(0, 0, 1)
	}
	return midnight.Format(dateLayout)
}

// parseReadings reads one wide CSV file: a DATE(UTC) column, then one column per station headed
// "<id> <name>". An empty cell, a value that is not a number and a value outside the file's plausible range
// are missing. A column whose header has no valid id, or repeats one, is skipped.
func parseReadings(body []byte, f File, fetchedAt time.Time) (*table, error) {
	u, ok := units[f]
	if !ok {
		return nil, fmt.Errorf("unknown file %q", f)
	}
	r := csv.NewReader(bytes.NewReader(body))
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

	cutoff := fetchedAt.Add(-keepBefore)
	recent := map[string][]snowpack.Reading{}
	daily := map[string]map[string]dailyValue{}
	localDays := map[string]map[string]localDay{}
	hourly := map[string][]hourValue{}
	var firstAt time.Time
	today, firstDate, lastDate := fetchedAt.UTC().Format(dateLayout), "", ""
	for rows := 0; ; rows++ {
		record, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("row %d: %w", rows+2, err)
		}
		if rows >= maxRows {
			return nil, fmt.Errorf("more than %d rows", maxRows)
		}
		at, err := time.ParseInLocation(timeLayout, strings.TrimSpace(record[0]), time.UTC)
		if err != nil {
			// A row without a readable time can't be placed; skip it rather than fail the file.
			continue
		}
		date := at.Format(dateLayout)
		if date <= today {
			if firstDate == "" || date < firstDate {
				firstDate = date
			}
			lastDate = max(lastDate, date)
		}
		if firstAt.IsZero() || at.Before(firstAt) {
			firstAt = at
		}
		localDate := at.In(snowpack.BCDayZone()).Format(dateLayout)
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
			v = u.convert(v)
			id := ids[i]
			if !at.Before(cutoff) {
				recent[id] = append(recent[id], snowpack.Reading{Time: at, Value: v})
			}
			if daily[id] == nil {
				daily[id] = map[string]dailyValue{}
			}
			if old, ok := daily[id][date]; !ok || !at.Before(old.at) {
				daily[id][date] = dailyValue{date: date, value: v, at: at}
			}
			if f == Precipitation {
				continue
			}
			if f == SnowWater {
				hourly[id] = append(hourly[id], hourValue{hour: hourOf(at), value: float32(v)})
			}
			if localDays[id] == nil {
				localDays[id] = map[string]localDay{}
			}
			localDays[id][localDate] = localDays[id][localDate].add(at, v)
		}
	}

	t := &table{recent: recent, daily: map[string][]dailyValue{}, localDays: localDays, hourly: hourly,
		columns:   seen,
		firstDate: firstDate, lastDate: lastDate, fetchedAt: fetchedAt}
	if !firstAt.IsZero() {
		t.firstFullDay = firstFullDay(firstAt)
	}
	for id := range recent {
		sort.SliceStable(recent[id], func(i, j int) bool { return recent[id][i].Time.Before(recent[id][j].Time) })
	}
	for _, values := range hourly {
		slices.SortStableFunc(values, func(a, b hourValue) int { return cmp.Compare(a.hour, b.hour) })
	}
	for id, byDate := range daily {
		days := make([]dailyValue, 0, len(byDate))
		for _, d := range byDate {
			days = append(days, d)
		}
		sort.Slice(days, func(i, j int) bool { return days[i].date < days[j].date })
		t.daily[id] = days
	}
	return t, nil
}

type featureCollection struct {
	Features []feature `json:"features"`
}

type feature struct {
	Geometry *struct {
		Type        string    `json:"type"`
		Coordinates []float64 `json:"coordinates"`
	} `json:"geometry"`
	Properties struct {
		LocationID   string   `json:"LOCATION_ID"`
		LocationName string   `json:"LOCATION_NAME"`
		Elevation    *float64 `json:"ELEVATION"`
		Status       string   `json:"STATUS"`
		Latitude     *float64 `json:"LATITUDE"`
		Longitude    *float64 `json:"LONGITUDE"`
	} `json:"properties"`
}

// parseStations reads the GeoJSON station list and keeps the active stations with a valid id and position.
// The position is the point geometry's, or else the LATITUDE and LONGITUDE properties. Elevation is in
// metres; a station without one has 0.
func parseStations(body []byte) ([]snowpack.NetworkStation, error) {
	var fc featureCollection
	if err := json.Unmarshal(body, &fc); err != nil {
		return nil, fmt.Errorf("failed to decode the station list: %w", err)
	}
	if len(fc.Features) > maxFeatures {
		return nil, fmt.Errorf("the station list had %d stations, more than %d", len(fc.Features), maxFeatures)
	}
	out := []snowpack.NetworkStation{}
	seen := map[string]bool{}
	for _, f := range fc.Features {
		p := f.Properties
		id := strings.TrimSpace(p.LocationID)
		if !strings.EqualFold(strings.TrimSpace(p.Status), "Active") || !stationIDPattern.MatchString(id) || seen[id] {
			continue
		}
		var lat, lon float64
		switch {
		case f.Geometry != nil && f.Geometry.Type == "Point" && len(f.Geometry.Coordinates) >= 2:
			lon, lat = f.Geometry.Coordinates[0], f.Geometry.Coordinates[1]
		case p.Latitude != nil && p.Longitude != nil:
			lat, lon = *p.Latitude, *p.Longitude
		default:
			continue
		}
		if math.IsNaN(lat) || lat < -90 || lat > 90 || math.IsNaN(lon) || lon < -180 || lon > 180 {
			continue
		}
		elevation := 0.0
		if p.Elevation != nil && !math.IsNaN(*p.Elevation) && !math.IsInf(*p.Elevation, 0) && *p.Elevation >= 0 && *p.Elevation < 9000 {
			elevation = math.Round(*p.Elevation * ftPerMetre)
		}
		seen[id] = true
		out = append(out, snowpack.NetworkStation{
			ID: id, Name: cleanName(p.LocationName, id), ElevationFt: elevation,
			Latitude: lat, Longitude: lon, URL: snowpack.BCSourceURL,
		})
	}
	return out, nil
}

// cleanName keeps a station name as plain text: control characters dropped, spaces collapsed, at most
// maxNameRunes. An empty name becomes the id.
func cleanName(name, id string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, name)
	name = strings.Join(strings.Fields(name), " ")
	if runes := []rune(name); len(runes) > maxNameRunes {
		name = string(runes[:maxNameRunes])
	}
	if name == "" {
		return id
	}
	return name
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
