// Package sources holds the adapters behind forecastscore's ports: the nearest SNOTEL station from the
// snowpack service, the station's measured water from SNOTEL, and the models' past forecasts from
// Open-Meteo's Previous Runs API (MEDI-345, ADR-0160).
package sources

import (
	"errors"
	"fmt"
	"math"
	"time"

	"medi/internal/forecastscore"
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

// Stations finds the nearest SNOTEL station within snowpack.MaxDistanceMiles (25 miles), the same station
// GET /snow/depth shows, through its cached station list.
type Stations struct{ Depths SnowDepthFinder }

// NearestStation returns forecastscore.ErrNoStation when no station is in range.
func (s Stations) NearestStation(latitude, longitude float64) (forecastscore.Station, error) {
	d, err := s.Depths.GetSnowDepth(latitude, longitude)
	if errors.Is(err, snowpack.ErrNoStation) {
		return forecastscore.Station{}, forecastscore.ErrNoStation
	}
	if err != nil {
		return forecastscore.Station{}, err
	}
	if d == nil {
		return forecastscore.Station{}, errors.New("the snow depth service answered with nothing")
	}
	st := d.Station
	return forecastscore.Station{
		ID: st.ID, Triplet: st.Triplet, Name: st.Name, ElevationFt: st.ElevationFt,
		Latitude: st.Latitude, Longitude: st.Longitude, DistanceMiles: st.DistanceMiles, URL: st.URL,
		TimeZone: st.TimeZone(),
	}, nil
}

// DailyDataProvider is the SNOTEL call the measured water uses. snotel.Client implements it.
type DailyDataProvider interface {
	GetDailyData(triplet string, elements []string, begin, end string) ([]snotel.StationData, error)
}

// MeasuredWater reads the station's daily precipitation (element PRCP), in inches.
type MeasuredWater struct{ Provider DailyDataProvider }

// DailyWater returns one value per day the station sent a reading for. A missing, negative or implausible
// value is left out.
func (m MeasuredWater) DailyWater(st forecastscore.Station, begin, end string) (map[string]float64, error) {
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
