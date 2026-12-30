package bcsnow

import (
	"errors"
	"fmt"
	"math"
	"time"

	"medi/internal/benchmark"
)

// ErrNoStation means a file has no column for the station asked for.
var ErrNoStation = errors.New("no column for the station")

var _ benchmark.StationHistory = (*Client)(nil)

// WaterBetween returns one station's snow water and cumulative precipitation for every UTC day from from to
// to (YYYY-MM-DD, both included), oldest first; a value no file has is nil, never 0 (MEDI-366, ADR-0205).
// Each value comes from one file: this season's from the first day that file has, the archive's before it.
// The archives are read only for a range that starts before that day. It fails when a file it reads fails or
// has no column for the station.
func (c *Client) WaterBetween(stationID, from, to string) ([]benchmark.WaterDay, error) {
	start, err := time.Parse(dateLayout, from)
	if err != nil {
		return nil, fmt.Errorf("bad from date %q: %w", from, err)
	}
	end, err := time.Parse(dateLayout, to)
	if err != nil {
		return nil, fmt.Errorf("bad to date %q: %w", to, err)
	}
	if end.Before(start) || start.Before(epoch) || end.After(c.now().UTC()) {
		return nil, fmt.Errorf("bad date range %s to %s: want days in order from %s to today", from, to, epoch.Format(dateLayout))
	}
	tables, err := c.loadAll([]File{SnowWater, Precipitation})
	if err != nil {
		return nil, err
	}
	water, err := c.valuesFrom(stationID, from, SnowWater, tables[0], waterArchive)
	if err != nil {
		return nil, err
	}
	precip, err := c.valuesFrom(stationID, from, Precipitation, tables[1], precipArchive)
	if err != nil {
		return nil, err
	}
	out := []benchmark.WaterDay{}
	for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
		date := d.Format(dateLayout)
		out = append(out, benchmark.WaterDay{Date: date, WaterIn: water[date], PrecipIn: precip[date]})
	}
	return out, nil
}

// valuesFrom returns the station's value on each day that has one, in inches, from the season's table and,
// when from is before the table's first day, from the archive.
func (c *Client) valuesFrom(stationID, from string, f File, season *table, archive dailyFile) (map[string]*float64, error) {
	if !season.columns[stationID] {
		return nil, fmt.Errorf("%s.csv: %w %s", f, ErrNoStation, stationID)
	}
	out := map[string]*float64{}
	for _, d := range season.daily[stationID] {
		out[d.date] = &d.value
	}
	if season.firstDate != "" && from >= season.firstDate {
		return out, nil
	}
	past, err := c.loadArchive(archive)
	if err != nil {
		return nil, err
	}
	if !past.columns[stationID] {
		return nil, fmt.Errorf("%s: %w %s", archive.name, ErrNoStation, stationID)
	}
	s := past.stations[stationID]
	if s == nil {
		return out, nil
	}
	for i, mm := range s.mm {
		date := epoch.AddDate(0, 0, int(s.first)+i).Format(dateLayout)
		if season.firstDate != "" && date >= season.firstDate {
			break
		}
		if !math.IsNaN(float64(mm)) {
			v := units[f].convert(float64(mm))
			out[date] = &v
		}
	}
	return out, nil
}
