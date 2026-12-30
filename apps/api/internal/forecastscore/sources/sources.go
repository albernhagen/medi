// Package sources holds the adapters behind forecastscore's ports: the nearest SNOTEL station from the
// snowpack service, the station's measured water from SNOTEL, and the models' past forecasts from
// Open-Meteo's Previous Runs API (MEDI-345, ADR-0160). Where no SNOTEL station is in range, a British
// Columbia station stands in, with its measured water from the province's files (MEDI-373, ADR-0178).
package sources

import (
	"errors"
	"fmt"
	"math"
	"time"

	"medi/internal/forecastscore"
	"medi/internal/measuredwater"
	"medi/internal/providers/openmeteo"
	"medi/internal/providers/snotel"
	"medi/internal/snowpack"
)

const (
	dateLayout   = "2006-01-02"
	metersPerFt  = 0.3048
	hoursInADay  = 24
	maxDailyRain = 30.0 // inches; more in one day is a bad value, not weather
)

// SnowDepthFinder is the part of snowpack.Service the station finder uses.
type SnowDepthFinder interface {
	GetSnowDepth(latitude, longitude float64) (*snowpack.SnowDepth, error)
}

// BCStationsPrefix starts a British Columbia station's Triplet, such as BC:2A06P, so it can't share a cache
// key or a stored document with a SNOTEL station.
const BCStationsPrefix = "BC:"

// BCNetwork is the part of British Columbia's snow station source the scores use. bcsnow.Client implements
// it, through the same instance as GET /snow/stations, so both share one download and one daily call cap.
type BCNetwork interface {
	Stations() ([]snowpack.NetworkStation, error)
	DailyWater(stationID string) ([]snowpack.DailyWater, error)
}

// Stations finds the nearest SNOTEL station within snowpack.MaxDistanceMiles (25 miles), the same station
// GET /snow/depth shows, through its cached station list. When none is in range and the point is near
// British Columbia, it finds the nearest British Columbia station within the same 25 miles. SNOTEL comes
// first, so a US area's station never changes. BC nil means SNOTEL only.
type Stations struct {
	Depths SnowDepthFinder
	BC     BCNetwork
}

// NearestStation returns forecastscore.ErrNoStation when no station is in range.
func (s Stations) NearestStation(latitude, longitude float64) (forecastscore.Station, error) {
	d, err := s.Depths.GetSnowDepth(latitude, longitude)
	if errors.Is(err, snowpack.ErrNoStation) {
		return s.nearestBC(latitude, longitude)
	}
	if err != nil {
		return forecastscore.Station{}, err
	}
	if d == nil {
		return forecastscore.Station{}, errors.New("the snow depth service answered with nothing")
	}
	st := d.Station
	return forecastscore.Station{
		ID: st.ID, Triplet: st.Triplet, Network: snowpack.NetworkSNOTEL, Name: st.Name, ElevationFt: st.ElevationFt,
		Latitude: st.Latitude, Longitude: st.Longitude, DistanceMiles: st.DistanceMiles, URL: st.URL,
		TimeZone: st.TimeZone(),
	}, nil
}

// nearestBC is the British Columbia station for a point with no SNOTEL station in range. Its days are UTC
// days, the days the province's daily water is dated in, so the forecasts are summed over the same days.
func (s Stations) nearestBC(latitude, longitude float64) (forecastscore.Station, error) {
	if s.BC == nil || !snowpack.InBCArea(latitude, longitude) {
		return forecastscore.Station{}, forecastscore.ErrNoStation
	}
	raw, err := s.BC.Stations()
	if err != nil {
		return forecastscore.Station{}, fmt.Errorf("failed to get the British Columbia station list: %w", err)
	}
	st, ok := snowpack.NearestBCStation(raw, latitude, longitude, snowpack.MaxDistanceMiles)
	if !ok {
		return forecastscore.Station{}, forecastscore.ErrNoStation
	}
	return forecastscore.Station{
		ID: st.ID, Triplet: BCStationsPrefix + st.ID, Network: snowpack.NetworkBC, Name: st.Name,
		ElevationFt: st.ElevationFt, Latitude: st.Latitude, Longitude: st.Longitude,
		DistanceMiles: st.DistanceMiles, URL: st.URL, TimeZone: time.UTC,
	}, nil
}

// DailyDataProvider is the SNOTEL call the measured water uses. snotel.Client implements it.
type DailyDataProvider interface {
	GetDailyData(triplet string, elements []string, begin, end string) ([]snotel.StationData, error)
}

// MeasuredWater reads a SNOTEL station's daily precipitation (element PRCP), in inches, and a British
// Columbia station's daily water from BC.
type MeasuredWater struct {
	Provider DailyDataProvider
	BC       BCNetwork
}

// DailyWater returns one value per day the station sent a reading for. A missing, negative or implausible
// value is left out.
func (m MeasuredWater) DailyWater(st forecastscore.Station, begin, end string) (map[string]float64, error) {
	if st.Network == snowpack.NetworkBC {
		return m.bcDailyWater(st, begin, end)
	}
	data, err := m.Provider.GetDailyData(st.Triplet, []string{snotel.PrecipIncrementElement}, begin, end)
	if err != nil {
		return nil, fmt.Errorf("failed to get measured water for station %s: %w", st.Triplet, err)
	}
	out := map[string]float64{}
	for _, sd := range data {
		if sd.StationTriplet != st.Triplet {
			continue
		}
		for _, el := range sd.Data {
			if el.StationElement.ElementCode != snotel.PrecipIncrementElement {
				continue
			}
			for _, v := range el.Values {
				if v.Value == nil || !plausible(*v.Value) || v.Date < begin || v.Date > end {
					continue
				}
				out[v.Date] = *v.Value
			}
		}
	}
	return out, nil
}

// bcDailyWater applies MEDI-344's rule to a British Columbia station: each UTC day's end-of-day reading
// minus the previous day's, the larger of the precipitation gain and the snow water gain, floored at 0; the
// pillow alone where the station has no gauge. A day with neither gain is left out.
func (m MeasuredWater) bcDailyWater(st forecastscore.Station, begin, end string) (map[string]float64, error) {
	if m.BC == nil {
		return nil, fmt.Errorf("no British Columbia source for station %s", st.ID)
	}
	days, err := m.BC.DailyWater(st.ID)
	if err != nil {
		return nil, fmt.Errorf("failed to get measured water for British Columbia station %s: %w", st.ID, err)
	}
	return BCDailyWater(days, begin, end), nil
}

// BCDailyWater turns British Columbia's daily readings into measured water per day, from begin to end. The
// readings must be one entry per day, oldest first, as snowpack.HourlyNetwork.DailyWater returns them; a
// reading that is not a number or is below 0 counts as missing.
func BCDailyWater(days []snowpack.DailyWater, begin, end string) map[string]float64 {
	clean := func(v *float64) *float64 {
		if v == nil || math.IsNaN(*v) || math.IsInf(*v, 0) || *v < 0 {
			return nil
		}
		return v
	}
	out := map[string]float64{}
	for i := 1; i < len(days); i++ {
		before, day := days[i-1], days[i]
		if day.Date < begin || day.Date > end || !consecutive(before.Date, day.Date) {
			continue
		}
		_, _, water := measuredwater.Gains(clean(before.PrecipIn), clean(day.PrecipIn), clean(before.WaterIn), clean(day.WaterIn))
		if water != nil && plausible(*water) {
			out[day.Date] = *water
		}
	}
	return out
}

// consecutive reports whether after is the day after before.
func consecutive(before, after string) bool {
	b, err := time.Parse(dateLayout, before)
	if err != nil {
		return false
	}
	return b.AddDate(0, 0, 1).Format(dateLayout) == after
}

func plausible(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 && v <= maxDailyRain
}

// Forecasts reads every model's past forecasts at the station's point and elevation from Open-Meteo's
// Previous Runs API, in one budgeted request (openmeteo.BudgetedPreviousRunsClient).
type Forecasts struct{ Provider openmeteo.PreviousRunsFetcher }

// PastForecasts returns one entry per model and days-ahead value, in openmeteo.PreviousRunsModels order,
// each summing the hours of a station day. A day with any hour missing has no value.
func (f Forecasts) PastForecasts(st forecastscore.Station, begin, end string) ([]forecastscore.ModelForecast, error) {
	from, err := time.Parse(dateLayout, begin)
	if err != nil {
		return nil, err
	}
	to, err := time.Parse(dateLayout, end)
	if err != nil {
		return nil, err
	}
	// The request is in UTC days; one day each side covers a station day at any offset.
	runs, err := f.Provider.GetPreviousRuns(st.Latitude, st.Longitude, st.ElevationFt*metersPerFt,
		from.AddDate(0, 0, -1).Format(dateLayout), to.AddDate(0, 0, 1).Format(dateLayout))
	if err != nil {
		return nil, err
	}
	loc := st.TimeZone
	if loc == nil {
		loc = time.UTC
	}
	var out []forecastscore.ModelForecast
	for _, model := range openmeteo.PreviousRunsModels() {
		for _, ahead := range openmeteo.PreviousRunsDaysAhead {
			out = append(out, forecastscore.ModelForecast{
				Model: model, DaysAhead: ahead,
				Daily: dailySums(runs.Times, runs.Values[model][ahead], loc, begin, end),
			})
		}
	}
	return out, nil
}

// dailySums sums hourly values into days in loc, from begin to end. Open-Meteo's precipitation at hour T is
// the hour before T, so it belongs to the day T-1h falls on. A day counts only with all 24 hours present.
func dailySums(times []time.Time, values []*float64, loc *time.Location, begin, end string) map[string]float64 {
	type day struct {
		total float64
		hours int
		bad   bool
	}
	days := map[string]*day{}
	for i, t := range times {
		if i >= len(values) {
			break
		}
		date := t.Add(-time.Hour).In(loc).Format(dateLayout)
		if date < begin || date > end {
			continue
		}
		d := days[date]
		if d == nil {
			d = &day{}
			days[date] = d
		}
		v := values[i]
		if v == nil || !plausible(*v) {
			d.bad = true
			continue
		}
		d.total += *v
		d.hours++
	}
	out := map[string]float64{}
	for date, d := range days {
		if !d.bad && d.hours == hoursInADay {
			out[date] = d.total
		}
	}
	return out
}
