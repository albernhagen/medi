package absnow

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"medi/internal/snowpack"
)

const (
	// snowWaterParameter names the automatic snow pillow's snow water column. SW-SS is a manual survey and is
	// never read.
	snowWaterParameter = "SW"
	// snowWaterUnits is the only unit the snow water column is read in.
	snowWaterUnits = "mm"
	// timeLayout is the first column's time, in Mountain Standard Time.
	timeLayout = "2006-01-02 15:04:05"
	// maxRows bounds one station's file: 5 days of 15-minute rows is 480.
	maxRows = 5000
	// maxColumns bounds the series one file lists.
	maxColumns = 50
	// futureSlack is how far past now a reading may be dated before it is ignored as wrong.
	futureSlack = time.Hour
)

// liveFile is one station's file: the last 5 days of 15-minute rows.
type liveFile struct {
	StationNo  string `json:"station_no"`
	TsMetadata []struct {
		Sequence  int    `json:"ts_data_sequence"`
		Parameter string `json:"parameter_name"`
		Units     string `json:"ts_units"`
	} `json:"ts_metadata"`
	Data []struct {
		Values []json.RawMessage `json:"values"`
	} `json:"data"`
}

// parseLive reads one station's file and returns its daily snow water in inches: the last valid reading of
// each Mountain Standard Time day, oldest first. The snow water column is the ts_metadata entry whose
// parameter_name is exactly SW, never a fixed position. A file for another station, or with no SW column or
// one not in mm, fails. A null, non-number or implausible value, a row whose time does not parse, and a row
// dated more than an hour after now are skipped.
func parseLive(body []byte, stationID string, now time.Time) ([]snowpack.WaterValue, error) {
	var f liveFile
	if err := json.Unmarshal(body, &f); err != nil {
		return nil, fmt.Errorf("not the station's JSON: %w", err)
	}
	if strings.TrimSpace(f.StationNo) != stationID {
		return nil, fmt.Errorf("the file is for station %q, not %s", f.StationNo, stationID)
	}
	if len(f.Data) > maxRows {
		return nil, fmt.Errorf("%d rows, more than %d", len(f.Data), maxRows)
	}
	column := 0
	for _, m := range f.TsMetadata {
		if m.Parameter != snowWaterParameter {
			continue
		}
		if column != 0 {
			return nil, errors.New("more than one SW column")
		}
		if m.Sequence < 1 || m.Sequence > maxColumns {
			return nil, fmt.Errorf("the SW column's position %d is out of range", m.Sequence)
		}
		if m.Units != snowWaterUnits {
			return nil, fmt.Errorf("the SW column is in %q, not %s", m.Units, snowWaterUnits)
		}
		column = m.Sequence
	}
	if column == 0 {
		return nil, errors.New("no SW column")
	}

	zone := snowpack.ABDayZone()
	until := now.Add(futureSlack)
	type last struct {
		at time.Time
		mm float64
	}
	byDate := map[string]last{}
	for _, row := range f.Data {
		if len(row.Values) <= column {
			continue
		}
		var stamp string
		if err := json.Unmarshal(row.Values[0], &stamp); err != nil {
			continue
		}
		at, err := time.ParseInLocation(timeLayout, stamp, zone)
		if err != nil || at.After(until) {
			continue
		}
		var mm *float64
		if err := json.Unmarshal(row.Values[column], &mm); err != nil || mm == nil || !plausible(*mm) {
			continue
		}
		date := at.Format(dateLayout)
		if l, ok := byDate[date]; !ok || !at.Before(l.at) {
			byDate[date] = last{at: at, mm: *mm}
		}
	}
	out := make([]snowpack.WaterValue, 0, len(byDate))
	for date, l := range byDate {
		out = append(out, snowpack.WaterValue{Date: date, WaterIn: l.mm / mmPerInch})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return out, nil
}
