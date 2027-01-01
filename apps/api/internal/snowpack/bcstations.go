package snowpack

import (
	"math"
	"slices"
	"time"
)

// British Columbia's Automated Snow Weather Stations (MEDI-354, ADR-0174). SNOTEL stops at the border, so a
// point in British Columbia also gets the province's stations. They publish hourly readings for the whole
// network at once, so one cached answer serves every station.
const (
	// NetworkBC is the Network of every British Columbia station.
	NetworkBC = "BC snow station"
	// BCSourceName and BCSourceURL credit the data, as the Open Government Licence - British Columbia asks.
	BCSourceName = "Province of British Columbia, Automated Snow Weather Stations"
	BCSourceURL  = "https://open.canada.ca/data/en/dataset/3a34bdd1-61b2-4687-8b55-c5db5e13ff50"
	// BCAttribution is the licence's attribution statement.
	BCAttribution = "Contains information licensed under the Open Government Licence - British Columbia."

	// BCMaxReadingAge is how old a British Columbia station's newest reading may be. An older station is
	// left out.
	BCMaxReadingAge = 48 * time.Hour
	// BCRecentWindow is how far back, from now, the hourly readings the service reads reach: enough for the
	// 7-day rise from a reading BCMaxReadingAge old, plus an hour.
	BCRecentWindow = BCMaxReadingAge + 7*24*time.Hour + time.Hour
	// bcRiseSlack is how much older than exactly 24, 72 or 168 hours before the newest depth the earlier
	// depth may be.
	bcRiseSlack = time.Hour
	// bcFutureSlack is how far past now a reading may be dated before it is ignored as wrong.
	bcFutureSlack = time.Hour
)

// bcDayZone dates a British Columbia station's readings: Pacific Standard Time, the fixed offset most of the
// province keeps in winter, like SNOTEL's fixed station offsets.
var bcDayZone = time.FixedZone("UTC-8", -8*3600)

// BCDayZone is the fixed offset British Columbia's readings are dated in, for the adapter.
func BCDayZone() *time.Location { return bcDayZone }

// bcArea is British Columbia's extent plus more than NearbyMaxDistanceMiles. A point outside it never asks
// the British Columbia source, so a US point makes no call there.
var bcArea = struct{ minLat, maxLat, minLon, maxLon float64 }{47.9, 60.5, -139.6, -113.5}

// HourlyNetwork is a snow station network that publishes every station's hourly readings at once: British
// Columbia's, through bcsnow.Client. The adapter converts to inches, feet and degrees F, drops values that
// are not numbers, and caches its own answers.
type HourlyNetwork interface {
	// Stations returns the network's active stations.
	Stations() ([]NetworkStation, error)
	// Readings returns every station's hourly snow depth, snow water and air temperature from at least
	// BCRecentWindow before now, keyed by station id.
	Readings() (NetworkReadings, error)
	// DailyWater returns one station's snow water and precipitation gauge reading for each UTC day of the
	// current water year: the last reading of the day, oldest first, one entry for every day from the
	// station's first reading to the newest day (a day with no reading has nil values, never 0). An unknown
	// station has no days.
	DailyWater(stationID string) ([]DailyWater, error)
}

// NetworkStation is one station of an HourlyNetwork.
type NetworkStation struct {
	ID          string
	Name        string
	ElevationFt float64
	Latitude    float64
	Longitude   float64
	// URL is a page about the station or its data.
	URL string
}

// Reading is one hourly value.
type Reading struct {
	Time  time.Time
	Value float64
}

// StationSeries is one station's hourly readings, oldest first, with no entry for a missing hour.
type StationSeries struct {
	DepthIn  []Reading
	WaterIn  []Reading
	AirTempF []Reading
	// DepthLeftOut are the times of the depths the station sent that can't be right: less than the water in the
	// snow (MEDI-934). DepthIn has none of them.
	DepthLeftOut []time.Time
}

// NetworkReadings is the whole network's recent readings.
type NetworkReadings struct {
	Stations map[string]StationSeries
	// FetchedAt is when the oldest of the files behind them came from the source.
	FetchedAt time.Time
}

// DailyWater is one station's last snow water and precipitation gauge reading of one UTC day, in inches. A
// value is nil when the station sent none that day: never 0. The gauge's reading drops when it is emptied, at
// any time of year (ADR-0215).
type DailyWater struct {
	Date     string
	WaterIn  *float64
	PrecipIn *float64
}

// SourceStatus is one source asked for an answer, with its credit.
type SourceStatus struct {
	Network     string
	Name        string
	URL         string
	Attribution string
	// Failed is true when the source's station list or readings could not be fetched this time.
	Failed bool
}

// inBCArea reports whether the point could have a British Columbia station in range.
func inBCArea(latitude, longitude float64) bool {
	return latitude >= bcArea.minLat && latitude <= bcArea.maxLat &&
		longitude >= bcArea.minLon && longitude <= bcArea.maxLon
}

// InBCArea reports whether the point could have a British Columbia station in range. Callers outside this
// package use it so a US point never asks the British Columbia source (MEDI-373).
func InBCArea(latitude, longitude float64) bool { return inBCArea(latitude, longitude) }

// NearestBCStation returns the British Columbia station nearest the point within maxMiles, with
// DistanceMiles set and Network NetworkBC, or false when none is in range. Stations with no id or an
// impossible position are left out.
func NearestBCStation(raw []NetworkStation, latitude, longitude, maxMiles float64) (Station, bool) {
	near := nearest(latitude, longitude, mapNetworkStations(raw), maxMiles, 1)
	if len(near) == 0 {
		return Station{}, false
	}
	return near[0], true
}

// mapNetworkStations keeps British Columbia stations with an id and a position in range.
func mapNetworkStations(raw []NetworkStation) []Station {
	return mapRecordStations(raw, NetworkBC, bcDayZone)
}

// mapRecordStations keeps stations with an id and a position in range, as stations of network dated in zone.
func mapRecordStations(raw []NetworkStation, network string, zone *time.Location) []Station {
	out := make([]Station, 0, len(raw))
	for _, r := range raw {
		if r.ID == "" || math.IsNaN(r.Latitude) || r.Latitude < -90 || r.Latitude > 90 ||
			math.IsNaN(r.Longitude) || r.Longitude < -180 || r.Longitude > 180 ||
			(r.Latitude == 0 && r.Longitude == 0) {
			continue
		}
		elevation := r.ElevationFt
		if math.IsNaN(elevation) || math.IsInf(elevation, 0) {
			elevation = 0
		}
		out = append(out, Station{
			ID: r.ID, Network: network, Name: r.Name, ElevationFt: elevation,
			Latitude: r.Latitude, Longitude: r.Longitude, URL: r.URL, timeZone: zone,
		})
	}
	return out
}

// mapHourly reads a station's current values: each the newest reading within BCMaxReadingAge of now. found
// is false when none of them has one. When the newest depth was left out, there is no depth: an earlier one is
// not the depth now. Date is the newest depth's day, or else the newest reading's, in Pacific Standard Time,
// and ReadingAt that reading's hour. The new snow is the rise in depth from 24, 72 and 168 hours before the
// newest depth, never below 0, and nil when there is no depth then.
func mapHourly(series StationSeries, now time.Time) (StationReadings, bool) {
	since := now.Add(-BCMaxReadingAge)
	until := now.Add(bcFutureSlack)
	depth := newestBetween(series.DepthIn, since, until)
	leftOut := slices.ContainsFunc(series.DepthLeftOut, func(at time.Time) bool {
		return !at.Before(since) && !at.After(until) && (depth == nil || at.After(depth.Time))
	})
	if leftOut {
		depth = nil
	}
	water := newestBetween(series.WaterIn, since, until)
	temp := newestBetween(series.AirTempF, since, until)
	var newest *Reading
	for _, r := range []*Reading{depth, water, temp} {
		if r != nil && (newest == nil || r.Time.After(newest.Time)) {
			newest = r
		}
	}
	if newest == nil {
		return StationReadings{}, false
	}
	dated := newest
	if depth != nil {
		dated = depth
	}
	rise := func(hours int) *float64 {
		if depth == nil {
			return nil
		}
		at := depth.Time.Add(-time.Duration(hours) * time.Hour)
		before := newestBetween(series.DepthIn, at.Add(-bcRiseSlack), at)
		if before == nil {
			return nil
		}
		r := math.Round(math.Max(0, depth.Value-before.Value)*10) / 10
		return &r
	}
	return StationReadings{
		Date:         dated.Time.In(bcDayZone).Format(dateLayout),
		ReadingAt:    dated.Time,
		DepthIn:      valueOf(depth),
		DepthLeftOut: leftOut,
		NewSnow24hIn: rise(24),
		NewSnow3dIn:  rise(72),
		NewSnow7dIn:  rise(168),
		WaterIn:      valueOf(water),
		AirTempF:     valueOf(temp),
	}, true
}

// newestBetween returns the newest reading from from to to, both included, or nil.
func newestBetween(readings []Reading, from, to time.Time) *Reading {
	var out *Reading
	for i := range readings {
		r := readings[i]
		if r.Time.Before(from) || r.Time.After(to) || math.IsNaN(r.Value) || math.IsInf(r.Value, 0) {
			continue
		}
		if out == nil || r.Time.After(out.Time) {
			out = &r
		}
	}
	return out
}

func valueOf(r *Reading) *float64 {
	if r == nil {
		return nil
	}
	v := r.Value
	return &v
}
